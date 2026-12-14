package core

import (
	"strings"
	"testing"
)

type linesVoice struct{ lines map[string]string }

func (v *linesVoice) Context(key, line string)      { v.lines[key] = line }
func (v *linesVoice) Note(level, text string) error { return nil }

// Who is here is called by her own name in her lines and her words' addresses, never "Nina" when another persona
// stands in (the user, 2026-12-14: "SYSTEM is you, Nina" and "the wake word is still Nina" reached Solenne).
// CONTROL: with no one named here, Nina as before.
func TestTheNameOfWhoIsHere(t *testing.T) {
	v := &linesVoice{lines: map[string]string{}}
	k := &Core{voice: v}
	if got := k.explanationSubject("Hey Nina, why is it warm?"); got != "why is it warm?" {
		t.Fatalf("CONTROL: Nina's address not taken off: %q", got)
	}
	here := "Solenne"
	k.SetHere(func() string { return here })
	if got := k.explanationSubject("Solenne, why is it warm?"); got != "why is it warm?" {
		t.Errorf("her address not taken off her question: %q", got)
	}
	if got := k.explanationSubject("Hey Solenne, why is it warm?"); got != "why is it warm?" {
		t.Errorf("her address with hey not taken off: %q", got)
	}
	if err := k.applySettings(Settings{Name: "Lumi"}); err != nil {
		t.Fatal(err)
	}
	if l := v.lines["name"]; !strings.Contains(l, `"Solenne"`) || strings.Contains(l, "Nina") {
		t.Errorf("the name line told who is here another name: %q", l)
	}
	if got := k.explanationSubject("Lumi, why is it warm?"); got != "why is it warm?" {
		t.Errorf("the name the people gave her not taken off: %q", got)
	}
	here = "" // before her start: Nina
	if k.wakeName() != "Lumi" && k.wakeName() != "Nina" {
		t.Errorf("no one here yet: %q", k.wakeName())
	}
}
