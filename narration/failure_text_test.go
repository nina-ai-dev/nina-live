package narration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/timers"
)

func TestFailureRowsExcludeHostDiagnostics(t *testing.T) {
	const endpoint = "https://provider.invalid/private?token=fixture-only"
	const local = "/var/lib/fixture/private.db"
	const opaque = "fixture-provider-response-body"
	bad := map[string]any{"intent": "REPEAT", "at": "12:00", "every": endpoint}
	for _, tc := range []struct {
		name string
		row  Row
		want string
	}{
		{"tool transport", row(t, "dialog", "tool", "", map[string]any{
			"name": "home_lights", "args": map[string]any{"intent": "ON"},
			"result": map[string]any{"status": "error", "text": `Post "` + endpoint + `": ` + opaque},
			"trace": map[string]any{"call": "fixture", "verdicts": []any{
				map[string]any{"outcome": "rejected", "reason": "open " + local},
			}},
		}), "I couldn't complete that request."},
		{"failed rule with private details", row(t, "reasoning", "result", "music", map[string]any{
			"status": "failed", "text": "open " + local + ": permission denied", "rule": "play[File=" + local + "]",
		}), "I couldn't complete that request."},
		{"protocol error", row(t, "reasoning", "error", "agenda", map[string]any{
			"line": "agenda error: " + opaque,
		}), "I couldn't complete that request."},
		{"historical tick error", row(t, "tick", "tick-error", "", map[string]any{
			"domain": "agenda", "error": "chdir " + local, "lines": []string{opaque},
		}), "I couldn't complete that request."},
		{"director protocol error", row(t, "tick", "tick-question", "", map[string]any{
			"director": "director", "error": opaque, "atoms": []string{endpoint},
		}), "I couldn't complete that request."},
		{"validator with an endpoint as input", row(t, "dialog", "tool", "", map[string]any{
			"name": "home_timers", "args": bad,
			"result": map[string]any{"status": "error", "text": timers.Check("home_timers", bad)},
		}), "days I can't read"},
		{"provider refusal", row(t, "reasoning", "result", "lights", map[string]any{
			"status": "failed", "text": "The device provider rejected the command.",
		}), "The device provider rejected the command."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			told := Told{Rows: []Row{tc.row}}
			told.itself()
			if !strings.Contains(told.Text, tc.want) {
				t.Errorf("the spoken result missed %q", tc.want)
			}
			b, err := json.Marshal(told)
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range []string{"provider.invalid", "fixture-only", local, opaque} {
				if strings.Contains(string(b), secret) {
					t.Error("the narration retained a host diagnostic")
				}
			}
		})
	}
}

func TestNarratorServiceErrorsDoNotPublishTheServiceResponse(t *testing.T) {
	const body = "fixture-provider-response-body"
	for _, provider := range []string{Local, OpenRouter, Google} {
		t.Run(provider, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if provider != Local {
					http.Error(w, body, http.StatusBadGateway)
					return
				}
				json.NewEncoder(w).Encode(map[string]string{"error": body})
			})
			var n *Narrator
			if provider == Google {
				quick(t)
				n, _, _ = googled(t, handler)
			} else {
				srv := httptest.NewServer(handler)
				defer srv.Close()
				L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
				if err != nil {
					t.Fatal(err)
				}
				defer L.Close()
				n = &Narrator{Log: L, Cfg: Config{URL: srv.URL, RemoteURL: srv.URL}}
				n.defaults()
				n.set = Settings{On: true, Provider: provider}
				n.state = State{Available: true, Using: provider, Model: "fixture"}
			}
			reading := row(t, "reasoning", "event", "lights", map[string]any{"text": "The hall light is on."})
			n.tell(context.Background(), [][]Row{{reading}})
			told := n.last(t)
			if told.Err == "" || !strings.Contains(told.Text, "The hall light is on.") {
				t.Fatal("an unavailable narrator should still report the recorded reading")
			}
			b, err := json.Marshal(told)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), body) {
				t.Fatal("the narrator published a host's response body")
			}
			found := false
			if err := n.Log.Read(context.Background(), 0, func(ev nlog.Event) error {
				found = found || strings.Contains(string(ev.Data), body)
				return nil
			}, nlog.DiagnosticStream); err != nil || !found {
				t.Fatal("the original response was missing from the diagnostics log")
			}
		})
	}
}

func TestAuthoredRefusalsKeepTheirExactWords(t *testing.T) {
	for _, sentence := range []string{
		"The lamp is already on/off as you asked.",
		"Nothing is set for 6/12.",
		"I can do that 24/7, but not now.",
		"The fan runs at 2 m/s already.",
		"The station and/or its stream is gone.",
		"The password: I never keep those.",
	} {
		t.Run(sentence, func(t *testing.T) {
			rule := row(t, "reasoning", "result", "lights", map[string]any{"status": "refused", "text": sentence})
			call := row(t, "dialog", "tool", "", map[string]any{"name": "home_lights",
				"result": map[string]any{"status": "refused", "text": sentence}})
			for _, r := range []Row{rule, call} {
				told := Told{Rows: []Row{r}}
				told.itself()
				if told.Text != sentence || r.Result != sentence {
					t.Error("an authored refusal lost its original words")
				}
			}
		})
	}
}
