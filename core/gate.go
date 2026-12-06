package core

import (
	"path/filepath"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// Where a request comes from, as the gate's log says it. It is not who may ask: for now everybody asks as the owner
// (the user, 2026-12-01, until there is a security ontology).
const (
	FromVoice    = "voice"    // the dialogue's tools
	FromTask     = "task"     // a background task's (a message's answer is a task's too)
	FromReplay   = "replay"   // "again", "the usual": an earlier request, asked as itself
	FromRoutine  = "routine"  // her day's plan turns the home's mood
	FromStanding = "standing" // a routine's step: asked when its moment came, on the yes its routine was kept with
	FromPanel    = "panel"    // a button on her screens
	FromDevice   = "device"   // its own player stopped by itself (a station that failed)
)

// gateOf makes the home's gate (Config.Ontology: off when empty): every request is asked of the composition's own
// director, which has the ontology, before its package's rules see it. Its crossings go to the log (stream
// ontology). What the ontology would say or do by itself is only logged: she neither says nor does it yet.
func (k *Core) gateOf(rules []string) (metishome.DirectorGate, error) {
	g, err := ontolink.HomeGate(rules, k.Cfg.Ontology, filepath.Join(k.Cfg.Root, "domains"), k.gated())
	if err != nil {
		return nil, err
	}
	g.As = ontolink.Everybody
	log := func(kind string, d map[string]any) { k.Log.Append(k.Cfg.Now(), "ontology", kind, "", "", d, 1) }
	g.L.Log = func(c ontolink.Crossing) {
		log("crossing", map[string]any{"from": c.From, "to": c.To, "what": c.What, "cause": c.Cause})
	}
	g.L.Say = func(s ontolink.Said) {
		log("not-said", map[string]any{"kind": s.Kind, "deed": s.Deed, "class": s.Class, "why": s.Why, "because": s.Because})
	}
	return g, nil
}

// gated are the packages that take requests.
func (k *Core) gated() (out []string) {
	for _, d := range k.Cfg.Packages {
		if _, err := metishome.ToolFor(k.Cfg.Root, d); err == nil {
			out = append(out, d)
		}
	}
	return out
}
