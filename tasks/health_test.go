package tasks

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/sky-valley/pi/ai"
	"github.com/sky-valley/pi/ai/providers"
)

// A model's rest grows with its failures (5, 10, 20, then 30 minutes at most), a success forgets them, an hour
// without a failure leaks one, a daily quota rests it until Google's day turns, and it is kept across her restarts.
// CONTROL: a model that never failed is not resting.
func TestAModelRestsLongerEachTimeItFails(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	file := filepath.Join(t.TempDir(), "health.json")
	h := newHealth(file, clock)
	busy := errors.New("503 This model is currently experiencing high demand.")
	if h.resting("google/x") {
		t.Fatal("CONTROL: a model that never failed rests")
	}
	for i, want := range []time.Duration{5, 10, 20, 30, 30, 30} {
		h.fail("google/x", busy)
		if got := h.until("google/x").Sub(now); got != want*time.Minute {
			t.Errorf("failure %d: rests %v, want %v min", i+1, got, want)
		}
		now = h.until("google/x") // its rest over: the next task tries it again, and it fails
		if h.resting("google/x") {
			t.Errorf("failure %d: still resting when its rest is over", i+1)
		}
	}
	if again := newHealth(file, clock); again.view()["google/x"].Strikes != 6 {
		t.Errorf("after her restart: %+v", again.view())
	}
	h.ok("google/x")
	if v := h.view(); len(v) != 0 {
		t.Errorf("answered: still %+v", v)
	}
	h.fail("google/x", busy)
	h.fail("google/x", busy)
	now = now.Add(90 * time.Minute) // an hour and a half without a failure: one strike leaked
	h.fail("google/x", busy)
	if s := h.view()["google/x"]; s.Strikes != 2 || s.Until.Sub(now) != 10*time.Minute {
		t.Errorf("a strike leaked: %+v", s)
	}
	h.fail("google/q", errors.New("429 RESOURCE_EXHAUSTED: quota GenerateRequestsPerDayPerProjectPerModel-FreeTier"))
	if u := h.until("google/q"); !u.Equal(time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("a daily quota: rests until %v, want Pacific midnight (08:00 UTC)", u)
	}
}

// Her tasks stay on the model that answers while the preferred one rests, and go back to it when its rest is over;
// answering again, it is forgotten. Each request carries the thinking level the person chose. CONTROL: a level not
// offered is refused, and the one in use stays.
func TestHerTasksStayOnTheModelThatAnswersThenTryThePreferredAgain(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	os.WriteFile(key, []byte("faux"), 0o600)
	first := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: "faux_pref",
		Models: []providers.FauxModelDefinition{{ID: "pref", Reasoning: true}}})
	t.Cleanup(first.Unregister)
	next := providers.RegisterFauxProvider(providers.RegisterFauxProviderOptions{Provider: "faux_next",
		Models: []providers.FauxModelDefinition{{ID: "next", Reasoning: true}}})
	t.Cleanup(next.Unregister)
	var mu sync.Mutex
	var levels []string
	step := func(text string, fail bool) providers.FauxResponseStep {
		return func(_ ai.TranscriptContext, o *ai.SimpleStreamOptions, _ *providers.FauxState, _ *ai.Model) *ai.AssistantMessage {
			mu.Lock()
			levels = append(levels, string(o.Reasoning))
			mu.Unlock()
			if fail {
				return providers.FauxAssistantMessage(nil, ai.StopError, providers.FauxMessageOptions{ErrorMessage: "This model is currently experiencing high demand."})
			}
			return providers.FauxAssistantMessage(ai.ContentList{providers.FauxText(text)}, ai.StopStop)
		}
	}
	first.SetResponses([]providers.FauxResponseStep{step("", true), step("preferred", false)})
	next.SetResponses([]providers.FauxResponseStep{step("fallback", false), step("fallback", false)})
	r, err := New(Config{ModelValue: first.GetModel(), KeyFile: key, System: "test", Thinking: "medium",
		Fallbacks: []Fallback{{ModelValue: next.GetModel(), KeyFile: key}}, Timeout: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r.health.now = func() time.Time { return now }

	a := r.Delegate("one", "info") // the preferred fails: the fallback answers
	<-a.Done
	b := r.Delegate("two", "info") // the preferred rests: begun on the fallback
	<-b.Done
	if a.Result != "fallback" || b.Result != "fallback" || b.start != 1 {
		t.Fatalf("a %q, b %q began at %d (want the fallback, 1)", a.Result, b.Result, b.start)
	}
	if inUse, hv := r.Health(); inUse != "faux_next/next" || hv["faux_pref/pref"].Strikes != 1 {
		t.Errorf("her screens: in use %s, %+v", inUse, hv)
	}
	if err := r.SetThinking("xhigh"); err == nil || r.thinking() != "medium" {
		t.Errorf("CONTROL: xhigh: %v, in use %s", err, r.thinking())
	}
	if err := r.SetThinking("high"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(6 * time.Minute) // its rest over: tried again, and it answers
	c := r.Delegate("three", "info")
	<-c.Done
	if c.Result != "preferred" || c.start != 0 {
		t.Fatalf("after its rest: %q began at %d (want the preferred, 0)", c.Result, c.start)
	}
	if _, hv := r.Health(); len(hv) != 0 {
		t.Errorf("answered: still %+v", hv)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(levels) != 4 || levels[0] != "medium" || levels[3] != "high" {
		t.Errorf("thinking levels sent: %q", levels)
	}
}

// Refresh keeps the text models a key's list names (Google's list of 2026-12-09, in part), never asking any of them.
// CONTROL: speech, images, music, live voice, embeddings and robotics are left out.
func TestRefreshKeepsTheModelsForTasks(t *testing.T) {
	gen := []string{"generateContent"}
	keep := map[string]bool{"gemini-4-hydrogen": true, "gemini-4-carbon": true, "gemini-3.8-flash": true, "gemini-3.5-flash-lite": true,
		"gemini-pro-latest": true, "gemini-flash-lite-latest": true, "gemma-4-31b-it": true, "gemini-3.1-pro-preview": true,
		"gemini-3.8-flash-tts": false, "gemini-3.1-flash-image": false, "gemini-nano-banana-3": false, "gemini-3.5-transcribe": false,
		"gemini-robotics-er-2-preview": false, "lyria-3.5": false, "gemini-embedding-2": false, "gemini-2.5-computer-use-preview-10-2025": false,
		"deep-research-preview-04-2026": false, "gemini-3.1-pro-preview-customtools": false}
	for id, want := range keep {
		if got := forTasks(id, gen); got != want {
			t.Errorf("%s: kept %v", id, got)
		}
	}
	if forTasks("gemini-4-live", []string{"bidiGenerateContent"}) {
		t.Error("CONTROL: a live voice model kept")
	}
}

// Refresh reads the key's list from its provider (Google's models.list, the key in its header) and offers the text
// models among her choices; none is asked anything. CONTROL: a refusal of the list is an error, and the choices stay.
func TestRefreshOffersTheModelsTheKeyLists(t *testing.T) {
	var gotKey string
	var asked []string // every path asked: the list only, never a model (nina-controller's case 2, 2026-12-09)
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		gotKey = q.Header.Get("x-goog-api-key")
		asked = append(asked, q.URL.Path)
		if refuse {
			w.WriteHeader(403)
			w.Write([]byte(`{"error":{"message":"API key not valid"}}`))
			return
		}
		if q.URL.Path != "/models" {
			http.NotFound(w, q)
			return
		}
		w.Write([]byte(`{"models":[{"name":"models/gemini-4-carbon","supportedGenerationMethods":["generateContent"]},
			{"name":"models/gemini-3.8-flash-tts","supportedGenerationMethods":["generateContent"]},
			{"name":"models/gemini-4-live","supportedGenerationMethods":["bidiGenerateContent"]}]}`))
	}))
	defer srv.Close()
	key := filepath.Join(t.TempDir(), "key")
	os.WriteFile(key, []byte("the-key"), 0o600)
	m := *ai.GetModel("google", "gemini-4-hydrogen")
	m.BaseURL = srv.URL
	r, err := New(Config{ModelValue: &m, KeyFile: key, System: "test", Health: filepath.Join(t.TempDir(), "h.json")})
	if err != nil {
		t.Fatal(err)
	}
	found, err := r.Refresh(context.Background())
	if err != nil || len(found) != 1 || found[0] != "google/gemini-4-carbon" || gotKey != "the-key" {
		t.Fatalf("found %v, %v; key sent %v", found, err, gotKey == "the-key")
	}
	if all, _ := r.Models(); len(all) != 2 || all[1] != "google/gemini-4-carbon" {
		t.Errorf("her choices: %v", all)
	}
	for _, p := range asked {
		if p != "/models" {
			t.Errorf("a model asked by Refresh: %s", p)
		}
	}
	if err := r.SetChain([]string{"google/gemini-4-carbon", "google/gemini-4-hydrogen"}); err != nil {
		t.Errorf("a found model chosen: %v", err)
	}
	refuse = true
	if _, err := r.Refresh(context.Background()); err == nil {
		t.Error("CONTROL: a refused list taken")
	}
	if all, _ := r.Models(); len(all) != 2 {
		t.Errorf("CONTROL: after a refusal, her choices: %v", all)
	}
}
