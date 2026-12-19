package core

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/nina-ai-dev/nina-live/routines"
)

// A deed asked for a while ("the radio for ten minutes") is a request with a manner. The agency says what it owes
// when the time is up (nina-narratives ontology/agency: lend; activity: undoes): the deed that takes it back, which
// the gate names as a verb of the same card (ontolink Gate.Owed). Here it is kept: one stored call, once, at its
// time, as a routine of one step on the yes of the turn that asked (so it is asked as "standing", yields to a
// person's hand like any routine's step, and is in the routines' log and card). Nothing is timed here: the world's
// schedule holds the moment.

// forMinutes: how long a call is asked for, if it names a time.
func forMinutes(args map[string]any) (float64, bool) {
	m := number(args["for_minutes"])
	return m, m > 0
}

// ownLength: for_minutes is the number a slot of the call's own already holds (a timer of two minutes: minutes 2 and
// for_minutes 2): the thing's own length, not how long it is asked for (claudia, Pocket 185, S7: "Set a timer for two
// minutes for the tea." refused as asked for a while with no way back).
func ownLength(args map[string]any) bool {
	m, ok := forMinutes(args)
	if !ok {
		return false
	}
	own := maps.Clone(args)
	delete(own, "for_minutes") // the others the gate and the agency add are words, never a number
	for _, v := range own {
		if number(v) == m {
			return true
		}
	}
	return false
}

func number(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	}
	return 0
}

// owe keeps what the call just done owes, and says so (for her to tell the person in her own words).
func (k *Core) owe(ctx context.Context, tool string, args map[string]any) string {
	domain := strings.TrimPrefix(tool, "home_")
	v, ok := k.owed.LoadAndDelete(domain)
	verb, _ := v.(string)
	minutes, _ := forMinutes(args)
	if !ok || verb == "" || k.Routines == nil {
		return "(It is done, and nothing will take it back by itself: say so.)"
	}
	back := maps.Clone(args)
	for _, own := range []string{"manner", "for_minutes", "force", "evidence", "also", "act"} {
		delete(back, own)
	}
	back["intent"] = verb
	var lasting []string
	if deed, is := k.deedOf(tool, back); is {
		lasting = []string{deed}
	}
	at := k.Cfg.Now() + minutes*60
	name := fmt.Sprintf("%s %s after %g minutes", domain, strings.ToLower(verb), minutes)
	if _, err := k.Routines.Owe(name, at, "the person", k.lastSaid(ctx), routines.Step{Card: tool, Args: back}, lasting); err != nil {
		k.Log.Diagnostic(k.Cfg.Now(), "core", tool, "owed: "+err.Error())
		return "(It is done, and I could not keep the time to take it back: say so.)"
	}
	return fmt.Sprintf("(For %g minutes: then I take it back by myself.)", minutes)
}
