package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// What she asked back is released by a person's yes (the maintainer, 2026-12-07; since her trust model, 2026-12-11,
// the yes is her registry's: a person's own words or a tap, never a tool of her model's). Something not easily taken back,
// with something against it, is "doubted": the rules hold it and she asks whether to do exactly this. The yes is the
// owner's: the premises' everybody where that is the owner (a home), else a person who said they are the
// administrator (an office is on trust: "I'm Groot, yes" is the statement, then the yes). The yes releases the
// request as it was asked, once, while it waits (the runtime's Service.Yes); the agency still says whether the owner
// may.

// Owner is the role whose yes releases what she asked back.
const Owner = "owner"

// askRules opens her rules' question for a doubted request: the exact deed said and on every screen; a person's yes
// (only the administrator's where her premises say so: an office is on trust) releases the request as it was asked,
// once, while it waits; a no, or nobody, leaves it.
//
// A person's turn behind the request (its quote, from her home tool's call) hears the question in the call's own
// result (ontolink Outcome.Asking): no note asks it again (Held.Spoken, F4b: the office harness, 2026-12-19, "I need
// fresh consent… Shall I go ahead?" then "Shall I remove…?").
func (k *Core) askRules(q metishome.Request, t ontolink.Ticket) {
	what := heldWords(t.Deed, t.Class, q.Args)
	quote, _ := q.Args["quote"].(string)
	k.HoldForConfirmation(Held{ID: "r-" + q.ID, Demander: "rules", Plugin: q.Domain, Tool: q.Verb, Deed: t.Deed, Class: t.Class, What: what,
		Spoken: len(quote) > 0,
		Answer: func(choice string) (string, error) {
			if choice == ConfirmNo {
				return "", nil // left: it waits no more than its time
			}
			role := k.asksAs(Owner)
			if choice == ConfirmOwnerNear { // her rules' own answer: the owner is here, no person's words to place
				role = Owner
			}
			k.Log.Append(k.Cfg.Now(), "gate", "yes", q.ID, "", map[string]any{"domain": q.Domain, "verb": q.Verb, "role": role}, 1)
			if role != Owner {
				return "", ErrNotTheirs
			}
			from := k.Log.Last()
			o := k.Home.Yes(metishome.WithRole(context.Background(), role), q.ID)
			if o.Status != "done" {
				return o.Text, fmt.Errorf("%s", firstNonEmpty(o.Text, o.Status))
			}
			if bad, failed := k.keepDone(context.Background(), from, "home_"+q.Domain, requestArgs(q)); failed {
				return bad.Text, fmt.Errorf("%s", firstNonEmpty(bad.Text, bad.Status))
			}
			return o.Text, nil
		}})
}

// askInstead opens her rules' question whether to do a request otherwise (asked for a while, and nothing would take it
// back: done and left so) on her one confirm card, as askRules does (nina-controller, 2026-12-19: claudia's timer for
// a while was a refusal asked in words only, so no question of hers was open and her attention did not wait for it).
// The person's yes carries that request as theirs, weighed by her rules again; a no leaves it. A request whose verb
// is no deed of her rules' opens nothing.
func (k *Core) askInstead(q, in metishome.Request) {
	tool := "home_" + in.Domain
	deed, class := k.offerOf(in.Domain, in.Verb)
	if len(deed) == 0 {
		return
	}
	quote, _ := q.Args["quote"].(string)
	k.HoldForConfirmation(Held{ID: "i-" + q.ID, Demander: "rules", Plugin: in.Domain, Tool: in.Verb, Deed: deed, Class: class,
		What: ontolink.LeftSo(heldWords(deed, class, in.Args)), Spoken: len(quote) > 0,
		Answer: func(choice string) (string, error) {
			if choice == ConfirmNo {
				return "", nil
			}
			o := k.Home.Call(metishome.WithRole(context.Background(), q.Role), tool, requestArgs(in))
			if !o.Done() {
				return o.Text, fmt.Errorf("%s", firstNonEmpty(o.Text, o.Status))
			}
			return o.Text, nil
		}})
}

// ErrNotTheirs: a yes from somebody whose yes does not count here (not the administrator, in an office): she still
// waits for one that does.
var ErrNotTheirs = errors.New("only the administrator can say yes to this: if the person is the administrator, they say so first, then yes")

// heldWords: a doubted request as the person is asked it, on every screen's card and in her voice's question
// (choice-cards explore run 1, defect 5: "remove entry (agenda REMOVE, calendar nina, force request, quote heard,
// summary water the plants)"): the deed and the class in words, then what the person named, slot by slot. Never the
// domain, the verb or the gate's own arguments (the force and quote of the turn, its manner, its act). → "remove the
// entry: calendar “nina”, summary “water the plants”". The person's slots are personsFrame's (packages.go).
func heldWords(deed, class string, args map[string]any) string {
	what := plainWord(deed) + " the " + plainWord(class)
	f := personsFrame(args)
	keys := make([]string, 0, len(f))
	for key := range f {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var named []string
	for _, key := range keys {
		if v := strings.TrimSpace(f[key]); v != "" {
			named = append(named, plainWord(key)+" “"+v+"”")
		}
	}
	if len(named) > 0 {
		what += ": " + strings.Join(named, ", ")
	}
	return what
}

// requestArgs: a held request's arguments as her tool gave them (its verb is the tool's intent).
func requestArgs(q metishome.Request) map[string]any {
	args := make(map[string]any, len(q.Args)+1)
	for key, v := range q.Args {
		args[key] = v
	}
	if _, ok := args["intent"]; !ok {
		args["intent"] = q.Verb
	}
	return args
}
