package core

import (
	"slices"
	"strconv"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// The machine she runs on, past its limit (the maintainer, 2026-12-07): a provider (the host plugin) reads its
// temperature and the person's limit into her world (its port overheating); her rules hold it a hazard (the ontology's
// overheating), told at once to whoever is near, quiet or not. The machine may be shut down by a watch of its own
// (the office Pi's); her part is to tell the people around while there is time to give it air. Once per crossing: it
// is said again only after it cooled (below one chance in five) and went past its limit again.

const (
	hotFrom = 0.5 // P(past its limit) from which it is overheating
	hotTill = 0.2 // and under which it cooled
)

// checkMachine: each beat, whether her machine has just gone past its limit.
func (k *Core) checkMachine() {
	s, ok := k.World.Self()
	if !ok {
		return
	}
	p, ok := s.Overheating()
	if !ok {
		return
	}
	k.mu.Lock()
	was := k.machineHot
	switch {
	case p >= hotFrom:
		k.machineHot = true
	case p < hotTill:
		k.machineHot = false
	}
	now := k.machineHot && !was
	k.mu.Unlock()
	if now {
		k.overheated()
	}
}

// overheated: the occasion, to her rules; what is said is hers.
func (k *Core) overheated() {
	var c, limit float64
	if s, ok := k.World.Self(); ok {
		c, limit, _ = s.Machine()
	}
	said := false
	if g := k.gate; g != nil {
		var out []string
		var err error
		tell := func() { out, err = g.L.Tell(ontolink.Frame{}, "arose(overheating,here)") }
		if k.Home != nil { // her director is asked with the home held, as every question (CI, 2026-12-11: a beat's
			k.Home.Hold(tell) // checkpoint ran beside this question: concurrent map iteration and map write)
		} else {
			tell()
		}
		if err != nil {
			k.Log.Diagnostic(k.Cfg.Now(), "core", "overheating", err.Error())
			return
		}
		said = slices.Contains(out, "say_now(overheating)")
	}
	k.Log.Append(k.Cfg.Now(), "machine", "overheating", "", "", map[string]any{"said": said, "celsius": c, "limit": limit}, 1)
	if !said {
		return
	}
	k.View.Say("machine", "urgent", "The machine you run on is at "+strconv.FormatFloat(c, 'f', 0, 64)+" °C, past its limit of "+
		strconv.FormatFloat(limit, 'f', 0, 64)+" °C. Tell the people around now, in a sentence or two: it may slow down or be "+
		"shut down; ask someone to give it air (open its cupboard or a window, check that nothing covers it).")
}
