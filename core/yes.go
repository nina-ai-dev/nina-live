package core

import (
	"context"
	"errors"
	"fmt"
	"sort"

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
func (k *Core) askRules(q metishome.Request, t ontolink.Ticket) {
	what := fmt.Sprintf("%s %s (%s %s", t.Deed, t.Class, q.Domain, q.Verb)
	keys := make([]string, 0, len(q.Args))
	for key := range q.Args {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if v := q.Args[key]; v != nil && v != "" {
			what += fmt.Sprintf(", %s %v", key, v)
		}
	}
	what += ")"
	k.HoldForConfirmation(Held{ID: "r-" + q.ID, Demander: "rules", Plugin: q.Domain, Tool: q.Verb, Deed: t.Deed, Class: t.Class, What: what,
		Answer: func(choice string) (string, error) {
			if choice == ConfirmNo {
				return "", nil // left: it waits no more than its time
			}
			role := k.asksAs(Owner)
			k.Log.Append(k.Cfg.Now(), "gate", "yes", q.ID, "", map[string]any{"domain": q.Domain, "verb": q.Verb, "role": role}, 1)
			if role != Owner {
				return "", ErrNotTheirs
			}
			o := k.Home.Yes(metishome.WithRole(context.Background(), role), q.ID)
			if o.Status != "done" {
				return o.Text, fmt.Errorf("%s", firstNonEmpty(o.Text, o.Status))
			}
			return o.Text, nil
		}})
}

// ErrNotTheirs: a yes from somebody whose yes does not count here (not the administrator, in an office): she still
// waits for one that does.
var ErrNotTheirs = errors.New("only the administrator can say yes to this: if the person is the administrator, they say so first, then yes")
