package setup

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// An integration's own code (a plugin's) reaches the engine only through its hooks: its verbs (Act), its view
// fields (View), its step's (Extra), the guide closed (Close); the engine's helpers carry its outcome back.
func TestAnIntegrationsHooks(t *testing.T) {
	s := New(Paths{Gemini: t.TempDir() + "/none.key"})
	var acted, closed []string
	s.List = append(s.List, Integration{ID: "thing", Title: "A thing",
		Act: func(ctx context.Context, s *Setup, verb, arg string) (bool, error) {
			if verb != "poke" {
				return false, nil
			}
			acted = append(acted, arg)
			s.SetStatus("thing", Result{OK: true, Detail: "poked"})
			s.WantRestart()
			s.StepResult("signin", Result{OK: true, Detail: "come back"})
			return true, nil
		},
		View:  func(s *Setup, v map[string]any) { v["thing"] = len(acted) },
		Close: func(*Setup) { closed = append(closed, "closed") },
		Steps: []Step{{ID: "signin", Title: "Sign in", Input: "signin", Extra: func(s *Setup, a map[string]any) { a["page"] = "https://x" }}},
	})
	if ok, err := s.Action("setup_add", "thing"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := s.Action("setup_poke", "hello"); !ok || err != nil || len(acted) != 1 || acted[0] != "hello" {
		t.Fatalf("its verb: %v %v %v", ok, err, acted)
	}
	v := s.View()
	a, _ := v["active"].(map[string]any)
	if v["thing"] != 1 || v["restart"] != true || a["page"] != "https://x" || a["result"].(Result).Detail != "come back" {
		t.Fatalf("its view: %v", v)
	}
	for _, e := range v["integrations"].([]map[string]any) {
		if e["id"] == "thing" && e["status"].(Result).Detail != "poked" {
			t.Fatalf("its status: %v", e)
		}
	}
	if ok, err := s.Action("setup_nonsense", ""); !ok || err == nil {
		t.Fatal("a verb no one has: an error")
	}
	s.Action("setup_close", "")
	if len(closed) != 1 {
		t.Fatal("its close")
	}
}

// PROTOTYPE (s-5621d2ba): her setup mode opens the guide that gives her keys: Google's where its plugin is in her list
// (her keys made in the person's projects), else her own Gemini key's.
func TestTheKeysGuide(t *testing.T) {
	s := New(Paths{Gemini: t.TempDir() + "/none.key"})
	if g := s.KeysGuide(); g != "gemini" {
		t.Fatalf("without Google: %q", g)
	}
	s.List = append(s.List, Integration{ID: "google", Title: "Google", Steps: []Step{{ID: "x"}}})
	if g := s.KeysGuide(); g != "google" {
		t.Fatalf("with Google: %q", g)
	}
	if ok, err := s.Action("setup_add", s.KeysGuide()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if a, _ := s.View()["active"].(map[string]any); a == nil || a["integration"] != "google" {
		t.Fatalf("the guide opened: %v", s.View()["active"])
	}
}

// The click that goes on opens the page of the step the engine lands on: a step that does not apply (When false)
// lends its place to the next one, its own page never opened (Google's personal setup after Nina's own sign-in, seen
// on the local harness 2026-12-05). A step that applies with no page opens nothing. A When that asks the setup itself
// (its lock) does not deadlock the view. CONTROL: with every step applying, each step's own page.
func TestAStepPassedOverOpensNoPage(t *testing.T) {
	s := New(Paths{Gemini: t.TempDir() + "/none.key"})
	apply := false
	s.List = append(s.List, Integration{ID: "g", Title: "G", Steps: []Step{
		{ID: "signin", Title: "Sign in", Input: "signin"},
		{ID: "client", Title: "Their own client", URL: "https://personal", When: func(s *Setup) bool { s.Current(); return apply }},
		{ID: "apis", Title: "APIs", URL: "https://apis", When: func(*Setup) bool { return apply }},
		{ID: "cloud", Title: "Keys", URL: "https://cloud"},
		{ID: "wait", Title: "Wait"},
		{ID: "end", Title: "End", URL: "https://end"},
	}})
	pages := func() []string {
		for _, e := range s.View()["integrations"].([]map[string]any) {
			if e["id"] == "g" {
				return e["pages"].([]string)
			}
		}
		t.Fatal("no g")
		return nil
	}
	if p := pages(); p[1] != "https://cloud" || p[2] != "https://cloud" || p[3] != "https://cloud" || p[4] != "" || p[5] != "https://end" {
		t.Errorf("passed over: %q", p)
	}
	apply = true
	if p := pages(); p[1] != "https://personal" || p[2] != "https://apis" {
		t.Errorf("CONTROL: %q", p)
	}
}

// PROTOTYPE (s-5621d2ba; the maintainer, 2026-12-05): no Restart button. An integration that wrote what her start
// reads (WantRestart) restarts her by itself once its last step is passed, after saying so; her screens see
// "restarting". CONTROL: where she cannot restart herself, she says to restart her, and nothing restarts.
func TestSheRestartsByHerself(t *testing.T) {
	old := RestartAfter
	RestartAfter = 10 * time.Millisecond
	defer func() { RestartAfter = old }()
	for _, can := range []bool{true, false} {
		s := New(Paths{Gemini: t.TempDir() + "/none.key"})
		var said []string
		s.Say = func(x string) { said = append(said, x) }
		restarted := make(chan bool, 1)
		if can {
			s.Restart = func() { restarted <- true }
		}
		s.List = append(s.List, Integration{ID: "thing", Title: "A thing",
			Steps: []Step{{ID: "keys", Title: "Keys", Input: "cloud", Check: func(ctx context.Context, s *Setup, v string) Result {
				s.WantRestart()
				return Result{OK: true, Detail: "made"}
			}}},
			Status: func(ctx context.Context, s *Setup) Result { return Result{OK: true, Detail: "made"} }})
		s.Action("setup_add", "thing")
		s.Action("setup_next", "")
		last := strings.Join(said, " | ")
		if !can {
			if !strings.Contains(last, "restart me when you are ready") || s.View()["restarting"] == true {
				t.Errorf("cannot restart: %s", last)
			}
			continue
		}
		if !strings.Contains(last, "I restart now") || s.View()["restarting"] != true {
			t.Fatalf("restart: %s %v", last, s.View()["restarting"])
		}
		select {
		case <-restarted:
		case <-time.After(2 * time.Second):
			t.Fatal("she did not restart")
		}
	}
}

// PROTOTYPE (s-5621d2ba; the maintainer, 2026-12-05). A value typed (her place for the weather): checked, kept, used at
// once: no restart (the user, 2026-12-09: only an API key restarts her); what is there already is said and kept with
// Next. No step is skipped: Skip is no action, Next waits for the step's check.
func TestATypedValue(t *testing.T) {
	var kept string
	in := Integration{ID: "place", Title: "Her place", Optional: true, Steps: []Step{{ID: "place", Title: "Her place",
		Say: "Type where you are.", Input: "text", Placeholder: "48.85, 2.35",
		Check: func(_ context.Context, _ *Setup, v string) Result {
			if v == "" {
				v = kept
			}
			if v == "" || !strings.Contains(v, ",") {
				return Result{Detail: "no place", Hint: "Type its latitude and longitude."}
			}
			return Result{OK: true, Detail: "her place is " + v}
		},
		Save: func(_ *Setup, v string) error { kept = v; return nil }}}}
	s := New(Paths{})
	s.List = []Integration{in}
	var said []string
	s.Say = func(x string) { said = append(said, x) }
	if _, err := s.Action("setup_add", "place"); err != nil {
		t.Fatal(err)
	}
	cur := s.View()["active"].(map[string]any)["current"].(map[string]any)
	if cur["input"] != "text" || cur["placeholder"] != "48.85, 2.35" {
		t.Fatalf("current: %v", cur)
	}
	if _, err := s.Action("setup_skip", ""); err == nil {
		t.Fatal("a step skipped")
	}
	if _, err := s.Action("setup_next", ""); err == nil {
		t.Fatal("on without her place")
	}
	if _, err := s.Action("setup_value", "48.85, 2.35"); err != nil || kept != "48.85, 2.35" {
		t.Fatalf("kept %q: %v", kept, err)
	}
	if _, err := s.Action("setup_next", ""); err != nil {
		t.Fatal(err)
	}
	if v := s.View(); v["restart"] != false || v["restarting"] != false {
		t.Fatalf("a restart for a place: %v", v)
	}
	if last := said[len(said)-1]; !strings.Contains(last, "set and works") || strings.Contains(last, "restart") {
		t.Fatalf("said: %q", last)
	}
	s.Action("setup_add", "place") // again: what is there is said, Next keeps it
	if last := said[len(said)-1]; !strings.Contains(last, "type a new one") {
		t.Fatalf("said: %q", last)
	}
}

// Her keys' guide is on her settings page whatever else is (the maintainer, 2026-12-07: with her key set, her setup's
// card was gone: nothing to run again or to take her key away with), and forgetting her key takes its file away
// (kept as .prev) and restarts her.
func TestHerKeyCanBeSetAgainOrForgotten(t *testing.T) {
	key := t.TempDir() + "/gemini.key"
	if err := os.WriteFile(key, []byte("k\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(Paths{Gemini: key})
	s.Only = true
	restarted := make(chan bool, 1)
	s.Restart = func() { restarted <- true }
	old := RestartAfter
	RestartAfter = 10 * time.Millisecond
	defer func() { RestartAfter = old }()
	v := s.View()
	list, _ := v["integrations"].([]map[string]any)
	if len(list) != 1 || list[0]["id"] != "gemini" || list[0]["forget"] != true || v["keys"] != "gemini" || v["only"] != true {
		t.Fatalf("view: %+v", v)
	}
	if _, err := s.Action("setup_forget", "gemini"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(key); err == nil {
		t.Fatal("her key is still there")
	}
	if _, err := os.Stat(key + ".prev"); err != nil {
		t.Fatal("her key was not kept as .prev")
	}
	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatal("she did not restart")
	}
	if _, err := s.Action("setup_forget", "search"); err == nil {
		t.Fatal("what cannot be forgotten was")
	}
}
