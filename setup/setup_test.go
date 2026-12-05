package setup

import (
	"context"
	"testing"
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
