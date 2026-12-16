package core

import (
	"fmt"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
)

// A plugin's own tool as a deed (nina-narratives methodology/ONTOLOGY-FIRST.md, step 4): its adapter says which deed
// on which class a call is, and her rules are asked before it is called, as they are for a verb of her domains. A
// task carries a person's request, so it asks as they do (asksAs); a mild deed goes, a lasting one is weighed, a
// doubted or barred one is refused with the reason, and what was done is noted. Without the home's gate (off, or no
// director) nothing can be asked: the call passes, as before.

// JudgeDeed → done (what became of the call, when admitted), or the refusal for the task. Asked as a request.
func (k *Core) JudgeDeed(plugin, tool, deed, class string) (done func(ok bool), refusal string) {
	return k.JudgeDeedAs(plugin, tool, deed, class, dialoguegate.Said{})
}

// JudgeDeedAs: JudgeDeed with the force of the turn behind the call (the gate's, on a task's call: "", a request): a
// deed a question's task only mentions is left, as a home tool's is (2026-12-11: plugins' deeds were asked with an
// empty frame, so as requests, whatever the person's turn had been).
func (k *Core) JudgeDeedAs(plugin, tool, deed, class string, said dialoguegate.Said) (done func(ok bool), refusal string) {
	return k.judgeDeed(plugin, tool, deed, class, said, true)
}

// judgeDeed: JudgeDeedAs; way: whether an admitted deed is offered to her loop as a way to carry it out (a plugin's
// tool is; her own memory is not her idea's to write).
func (k *Core) judgeDeed(plugin, tool, deed, class string, said dialoguegate.Said, way bool) (done func(ok bool), refusal string) {
	g := k.gate
	if g == nil || k.Home == nil {
		return func(bool) {}, ""
	}
	named := class
	class = k.classOf(class) // a class of the vocabulary her rules do not compile: judged as the one of hers it reduces to (judged.go)
	if g.L.T.Pruned[class] { // a class her image dropped because no plugin of hers reaches it: nothing here is of it,
		// and it is never judged as a class above it (a smart plug's function would then do it: the nearest class)
		k.Log.Append(k.Cfg.Now(), "ontology", "tool-deed", "", "", map[string]any{"plugin": plugin, "tool": tool,
			"deed": deed, "class": class, "said": named, "status": "unreached"}, 1)
		return nil, fmt.Sprintf("Not done: nothing here does %s (no device of that kind is part of her home). Say so; do not try another way.", class)
	}
	name := strings.Join([]string{"tool", plugin, tool, deed, class}, ":")
	// its offer beside her domains' (Add refuses a name she has: the same offer, added by an earlier call)
	_ = g.L.Add(name, &ontolink.Plugin{Bridge: &ontolink.Bridge{Plugin: name, Offers: map[string]ontolink.Offer{tool: {Deed: deed, Class: class}}}})
	var t ontolink.Ticket
	var o ontolink.Outcome
	var err error
	role := k.asksAs("owner")
	frame := ontolink.Frame{}
	if said.Force != "" {
		frame["force"] = said.Force
	}
	if said.Quote != "" { // where a request's reading comes from: none, and her rules hold it for the yes (dialogue)
		frame["quote"] = said.Quote
	}
	k.Home.Hold(func() { t, o, err = g.L.Ask(role, name, tool, frame) }) // the director asked as in a request of the home's own
	log := func(status string) {
		k.Log.Append(k.Cfg.Now(), "ontology", "tool-deed", "", "", map[string]any{"plugin": plugin, "tool": tool,
			"deed": deed, "class": class, "said": named, "status": status, "reason": o.Reason, "because": o.Because}, 1)
	}
	switch {
	case err != nil:
		log("failed")
		return nil, fmt.Sprintf("Not done: her rules could not be asked about it now (%v). Say so; do not try another way.", err)
	case o.Said != "": // doubted, and the rule that held it says what to ask (agency's unheard, influence's object)
		log(o.Status)
		return nil, o.Asking()
	case o.Status != "admitted":
		log(o.Status)
		why := o.Reason
		if len(o.Because) > 0 {
			why += ": " + strings.Join(o.Because, ", ")
		}
		return nil, fmt.Sprintf("Not done: to %s a %s was %s by her rules (%s). Say so, and why; do not try another way.", deed, class, o.Status, why)
	}
	log("admitted")
	if way {
		k.loopOffers(plugin, tool, deed, class) // a way to carry the deed out, for her own ideas (core/loop.go)
	}
	return func(ok bool) {
		status := "confirmed"
		if !ok {
			status = "failed"
		}
		var err error
		k.Home.Hold(func() { err = g.L.Done(t, ontolink.Outcome{Status: status}) })
		if err != nil {
			k.Log.Diagnostic(k.Cfg.Now(), "core", "tool deed", err.Error())
		}
		if ok { // an entry on a list: the stock looked at again (stock.go)
			k.stockAfter(class, fmt.Sprintf("%s %s done (%s)", deed, class, tool))
		}
	}, ""
}
