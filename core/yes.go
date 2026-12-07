package core

import (
	"context"
	"fmt"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// What she asked back is released by a person's yes (the maintainer, 2026-12-07). Something not easily taken back,
// with something against it, is "doubted": the rules hold it and she asks whether to do exactly this. The yes is the
// owner's: the premises' everybody where that is the owner (a home), else a person who said they are the
// administrator (an office is on trust: "I'm Groot, yes" is the statement, then the yes). The yes releases the
// request as it was asked, once, while it waits (the runtime's Service.Yes); the agency still says whether the owner
// may. Whether the person said yes is the interpreter's to say (the turn's force, a request), as for any call.

// Owner is the role whose yes releases what she asked back.
const Owner = "owner"

// YesTool is the voice's tool for a person's yes to what she asked back. nil when there are no rules to ask.
func (k *Core) YesTool() *tasks.Tool {
	if k.Home == nil {
		return nil
	}
	return &tasks.Tool{Name: "yes", Domain: "gate",
		Description: "The person says yes to what you asked them back: a request the home's rules held because it is not easily " +
			"taken back (\"Not done yet: ... ask the person whether to do exactly this\"). Call it only for their own yes to " +
			"that question, never on your own. Only the administrator's yes counts: if the person says they are the " +
			"administrator, root or Groot in the same breath (\"I'm Groot, yes\"), first keep that with the told tool, then " +
			"call this.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"about": map[string]any{"type": "string", "description": "what they said yes to, in a few words"}}},
		Call: func(ctx context.Context, a map[string]any) (string, string) {
			if !dialoguegate.Asked(ctx) {
				return "refused", dialoguegate.NotAsked(ctx)
			}
			return k.Yes(ctx)
		},
	}
}

// Yes: the person here says yes to the newest request that waits for one.
func (k *Core) Yes(ctx context.Context) (string, string) {
	waiting := k.Home.Doubts()
	if len(waiting) == 0 {
		return "refused", "Nothing waits for a yes: nothing was asked back, or the time to answer has passed. Ask for it again."
	}
	d := waiting[len(waiting)-1]
	role := k.asksAs(Owner)
	k.Log.Append(k.Cfg.Now(), "gate", "yes", d.ID, "", map[string]any{"domain": d.Domain, "verb": d.Verb, "role": role}, 1)
	if role != Owner {
		return "refused", "Not done: only the administrator can say yes to this. If the person is the administrator, they " +
			"say so first (\"I am the administrator\"), then yes."
	}
	o := k.Home.Yes(metishome.WithRole(ctx, role), d.ID)
	if o.Status == "done" {
		return o.Status, fmt.Sprintf("Done, on their yes (%s %s). %s", d.Domain, d.Verb, o.Text)
	}
	return o.Status, o.Text
}
