package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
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
	return k.JudgeDeedIn(context.Background(), plugin, tool, deed, class, said)
}

// JudgeDeedIn: JudgeDeedAs for the call's own context. A call of her own acting task (pursuit.go herOwnTask) is her
// own idea, and is asked as her agency's nina, as her home's tools in that task are (core.go FromHerTask): one path
// for every deed of hers, whichever tool carries it (nina-controller, 2026-12-19; decided 2026-12-15: a task acts
// under her role, a lasting deed by the card). Before, a plugin's deed in her own task was asked as the owner's
// request, so a lasting one was weighed as theirs instead of put to them.
func (k *Core) JudgeDeedIn(ctx context.Context, plugin, tool, deed, class string, said dialoguegate.Said) (done func(ok bool), refusal string) {
	return k.judgeDeed(ctx, plugin, tool, deed, class, said, true)
}

// judgeDeed: JudgeDeedAs; way: whether an admitted deed is offered to her loop as a way to carry it out (a plugin's
// tool is; her own memory is not her idea's to write).
func (k *Core) judgeDeed(ctx context.Context, plugin, tool, deed, class string, said dialoguegate.Said, way bool) (done func(ok bool), refusal string) {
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
	if ctx.Value(herOwnTask{}) != nil { // her own idea: asked as her agency's nina (JudgeDeedIn)
		role = FromHer
	}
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
		if !t.Expires.IsZero() { // held, a yes may release it until then: HoldDoubted asks it on her card
			k.doubts.keep(name, t, o)
		}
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

// A deed her rules doubted is asked on her confirm card, as a doubted request of her domains' is (askRules), never in
// words alone (the user's decision, choice-cards item B: "wherever her rules hold a call for consent, the same
// confirm card opens at the hold"; R9 found google_calendar_remove's hold asked in words, with no card). The ticket her
// rules doubted is kept by judgeDeed; the caller that can carry the call out asks it here.

type doubtBook struct {
	mu   sync.Mutex
	last map[string]doubted // by the deed's offer name (judgeDeed's): the latest doubted, not yet asked
}

type doubted struct {
	t ontolink.Ticket
	o ontolink.Outcome
}

func (b *doubtBook) keep(name string, t ontolink.Ticket, o ontolink.Outcome) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.last == nil {
		b.last = map[string]doubted{}
	}
	b.last[name] = doubted{t, o}
}

func (b *doubtBook) take(name string) (doubted, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok := b.last[name]
	delete(b.last, name)
	return d, ok
}

// HoldDoubted: the deed just doubted by her rules for this plugin's tool, asked on her confirm card, named with the
// call's own arguments (heldWords, as a held request of her domains is); carry: the call itself, made on their yes once her rules release the ticket (Link.Confirm), its
// outcome told them (Done). → the words for the caller, and whether it was asked (false: nothing doubted is kept, or
// her registry would not ask it: the refusal stands).
//
// ctx: the call's; a person's turn behind it (a quote of theirs: her voice's tool, a task she was handed, their
// message) hears the question in the call's result, and no note asks it again (Held.Spoken).
func (k *Core) HoldDoubted(ctx context.Context, plugin, tool, deed, class string, args map[string]any, carry func() metishome.Outcome) (string, bool) {
	g := k.gate
	if g == nil || carry == nil {
		return "", false
	}
	d, ok := k.doubts.take(strings.Join([]string{"tool", plugin, tool, deed, class}, ":"))
	if !ok {
		return "", false
	}
	end := func(status string) {
		var err error
		k.Home.Hold(func() { err = g.L.Done(d.t, ontolink.Outcome{Status: status}) })
		if err != nil {
			k.Log.Diagnostic(k.Cfg.Now(), "core", "held deed", err.Error())
		}
	}
	id, carried := fmt.Sprintf("d-%d", d.t.ID), ""
	k.HoldForConfirmation(Held{ID: id, Demander: "rules", Plugin: plugin, Tool: tool, Deed: deed, Class: class,
		What: heldWords(deed, class, args), Ask: d.o.Said, Spoken: len(dialoguegate.SaidOf(ctx).Quote) > 0,
		Answer: func(choice string) (string, error) {
			if choice == ConfirmNo {
				end("dropped")
				return "", nil
			}
			role := k.asksAs(Owner)
			if choice == ConfirmOwnerNear {
				role = Owner
			}
			var t ontolink.Ticket
			var o ontolink.Outcome
			var err error
			k.Home.Hold(func() { t, o, err = g.L.Confirm(d.t, role) })
			switch {
			case err != nil:
				return "", err
			case t.ID == 0: // declined: no ticket released
				return "", fmt.Errorf("her rules did not release it (%s)", firstNonEmpty(o.Reason, o.Status))
			}
			r := carry()
			if r.Failed() {
				end("failed")
				return "", fmt.Errorf("%s", r.Text)
			}
			end("confirmed")
			carried = firstNonEmpty(r.Text, "done")
			return r.Text, nil
		}})
	switch {
	case slices.Contains(k.Asking(), id): // open: her card asks it
		return d.o.Asking() + " Ask the person this, once. Her screens show it as a card (yes, no, always); it goes only on the person's own yes.", true
	case carried != "": // her rules' own yes (the owner near): done at once
		return carried, true
	}
	return "", false
}
