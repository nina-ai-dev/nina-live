package core

import (
	"context"
	"encoding/json"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"strings"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// A plugin's tool as a deed, asked of her real rules: a mild deed the ontology knows (begin a function) is admitted
// and its outcome taken; CONTROL: a deed that makes no sense on the class (open a function) is refused, with words
// for the task.
func TestAToolsDeedIsAskedOfHerRules(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	done, refusal := r.k.JudgeDeed("tuya", "tuya_control", "begin", "function")
	if refusal != "" || done == nil {
		t.Fatalf("begin function: refused %q", refusal)
	}
	done(true)
	if done, refusal := r.k.JudgeDeed("tuya", "tuya_control", "begin", "function"); refusal != "" { // asked again: the same offer
		t.Fatalf("a second time: %q", refusal)
	} else {
		done(false)
	}
	// the same deed in a task a question started is only mentioned: left, not carried out (2026-12-11)
	if done, refusal := r.k.JudgeDeedAs("tuya", "tuya_control", "begin", "function", dialoguegate.Said{Force: "question"}); refusal == "" || done != nil {
		t.Fatalf("a question's task began a function: refused %q", refusal)
	}
	if _, refusal := r.k.JudgeDeed("tuya", "tuya_pry", "open", "function"); !strings.Contains(refusal, "Not done") {
		t.Fatalf("CONTROL: open a function was let through (%q)", refusal)
	}
}

// One of her own calendar events taken off (the Google plugin's google_calendar_remove: remove appointment), asked of
// her real rules (nina-controller, 2026-12-12: "It is a lasting deed, so the ontology must weigh it; check the gate
// gives it a concept and no second offer"). It is admitted for the owner as a list's item's removal is (lasting: held
// and weighed, nothing against it, no yes needed: the user's decision, 2026-12-01), under the class it was asked
// with. Asked twice it is the same one offer. CONTROLS: a guest may not remove, so the call is never made; a
// question's task only mentions it; a deed the ontology has not for an appointment (open) is refused.
func TestRemovingAnAppointmentIsWeighedByHerRules(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	last := func() map[string]any {
		ev, ok, err := r.k.Log.Latest(context.Background(), "ontology", "tool-deed")
		if err != nil || !ok {
			t.Fatalf("no tool-deed in her log: %v", err)
		}
		var d map[string]any
		if err := json.Unmarshal(ev.Data, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	done, refusal := r.k.JudgeDeed("google-services", "google_calendar_remove", "remove", "appointment")
	if refusal != "" || done == nil {
		t.Fatalf("remove appointment, the owner asking: refused %q", refusal)
	}
	if d := last(); d["status"] != "admitted" || d["deed"] != "remove" || d["class"] != "appointment" || d["tool"] != "google_calendar_remove" {
		t.Fatalf("her log: %v", d)
	}
	done(true)
	if done, refusal := r.k.JudgeDeed("google-services", "google_calendar_remove", "remove", "appointment"); refusal != "" {
		t.Fatalf("a second time: %q", refusal)
	} else {
		done(true)
	}
	// one offer of it beside her domains': her link refuses the name a second time
	name := "tool:google-services:google_calendar_remove:remove:appointment"
	again := &ontolink.Plugin{Bridge: &ontolink.Bridge{Plugin: name, Offers: map[string]ontolink.Offer{"google_calendar_remove": {Deed: "remove", Class: "appointment"}}}}
	if err := r.k.gate.L.Add(name, again); err == nil {
		t.Fatal("a second offer of the same deed was taken")
	}
	if done, refusal := r.k.JudgeDeedAs("google-services", "google_calendar_remove", "remove", "appointment", dialoguegate.Said{Force: "question"}); refusal == "" || done != nil {
		t.Fatalf("CONTROL: a question's task removed an appointment (%q)", refusal)
	}
	r.k.Cfg.Everybody = "guest"
	if done, refusal := r.k.JudgeDeed("google-services", "google_calendar_remove", "remove", "appointment"); done != nil || !strings.Contains(refusal, "Not done") {
		t.Fatalf("CONTROL: a guest removed an appointment (%q)", refusal)
	}
	if d := last(); d["status"] == "admitted" {
		t.Fatalf("CONTROL: a guest's removal in her log as %v", d)
	}
	r.k.Cfg.Everybody = ""
	if _, refusal := r.k.JudgeDeed("google-services", "google_calendar_pry", "open", "appointment"); !strings.Contains(refusal, "Not done") {
		t.Fatalf("CONTROL: open an appointment was let through (%q)", refusal)
	}
}

// A plugin may name any class of the united vocabulary (nina-narratives ontology3): her rules are asked with the
// class of hers it is judged as (the ontology's classes/above.tsv). A luminaire serves lighting, so to set a
// luminaire is to set lighting: admitted, logged under lighting with the plugin's own word beside it. CONTROLS: a
// thermostat serves nothing she knows and is judged as a device, which takes no deed as such: refused; a word of no
// vocabulary is asked as it is, and refused; a class of hers is asked as itself.
func TestAVocabularyClassIsJudgedAsOneOfHers(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	for said, want := range map[string]string{"luminaire": "lighting", "ceiling_fan": "airing", "bus_stop": "stop",
		"thermostat": "device", "lighting": "lighting", "lampion": "lampion"} {
		if got := r.k.classOf(said); got != want {
			t.Fatalf("%s is judged as %q, want %q", said, got, want)
		}
	}
	done, refusal := r.k.JudgeDeed("lamps", "lamp_set", "set", "luminaire")
	if refusal != "" || done == nil {
		t.Fatalf("set a luminaire: refused %q", refusal)
	}
	done(true)
	ev, ok, err := r.k.Log.Latest(context.Background(), "ontology", "tool-deed")
	if err != nil || !ok {
		t.Fatalf("no tool-deed in her log: %v", err)
	}
	var d map[string]any
	if err := json.Unmarshal(ev.Data, &d); err != nil {
		t.Fatal(err)
	}
	if d["class"] != "lighting" || d["said"] != "luminaire" {
		t.Fatalf("logged as %v (said %v), want lighting (said luminaire)", d["class"], d["said"])
	}
	if _, refusal := r.k.JudgeDeed("lamps", "thermo_set", "set", "thermostat"); !strings.Contains(refusal, "Not done") {
		t.Fatalf("CONTROL: set a thermostat (a device as such) was let through (%q)", refusal)
	}
	if _, refusal := r.k.JudgeDeed("lamps", "lamp_set", "set", "lampion"); !strings.Contains(refusal, "Not done") {
		t.Fatalf("CONTROL: a class of no vocabulary was let through (%q)", refusal)
	}
	if !r.k.within("luminaire", "function") || r.k.within("thermostat", "function") {
		t.Fatalf("within: a luminaire is under function as lighting is, a thermostat is not")
	}
}

// A class her image pruned (no plugin of hers reaches it: metis-lang spec 21 §11) is declined as unreached, and never
// judged as a class above it, where another device's deed would match (the nearest class the user ruled out,
// 2026-12-15). Two unrelated classes, lighting and airing, each pruned on the rig's gate: a luminaire's set and a
// ceiling fan's begin are both "nothing here does". CONTROL: unpruned, the same deeds are admitted.
func TestAPrunedClassIsDeclinedAsUnreached(t *testing.T) {
	r := newRig(t, tasks.All)
	if r.k.gate == nil {
		t.Skip("no ontology")
	}
	cases := []struct{ plugin, tool, deed, said, class string }{
		{"lamps", "lamp_set", "set", "luminaire", "lighting"},
		{"fans", "fan_on", "begin", "ceiling_fan", "airing"},
	}
	for _, c := range cases { // CONTROL first: reached, admitted
		done, refusal := r.k.JudgeDeed(c.plugin, c.tool, c.deed, c.said)
		if done == nil || refusal != "" {
			t.Fatalf("CONTROL: %s a %s was refused while %s is reached: %q", c.deed, c.said, c.class, refusal)
		}
		done(true)
	}
	r.k.gate.Prune([]string{"lighting", "airing"})
	for _, c := range cases {
		done, refusal := r.k.JudgeDeed(c.plugin, c.tool+"_again", c.deed, c.said)
		if done != nil || !strings.Contains(refusal, "nothing here does "+c.class) {
			t.Fatalf("%s a %s with %s pruned: %q, want nothing here does %s", c.deed, c.said, c.class, refusal, c.class)
		}
	}
}
