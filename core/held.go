package core

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/held"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Things held for the person (held/): a provider's adapter lets her hold a thing of a class (its watch: section,
// Config.Holds); it is read again on her world's schedule, its provider's statement watched, its firing told to her
// rules and said when they conclude it is threatened.

// openHeld: the things held, rebuilt from the log (stream held), before the world opens.
func (k *Core) openHeld(ctx context.Context, c Config) {
	var past []held.Event
	c.Log.Read(ctx, 0, func(e nlog.Event) error {
		var he held.Event
		if json.Unmarshal(e.Data, &he) == nil {
			past = append(past, he)
		}
		return nil
	}, held.Owner)
	k.Held = held.New(c.Now, func(e held.Event) { c.Log.Append(c.Now(), held.Owner, e.Kind, e.ID, "", e, 1) }, past)
	for key, s := range c.Holds {
		if err := s.Check(); err != nil {
			c.Log.Diagnostic(c.Now(), "core", "held", fmt.Sprintf("%s: %v: not held", key, err))
			continue
		}
		k.Held.Specs[key] = s
	}
	k.Held.Read = c.HoldRead
}

// attachHeld: the world's schedule, watches and statements are the held things' (once the world is open).
func (k *Core) attachHeld() error {
	if k.Held == nil {
		return nil
	}
	k.Held.Apply = func(e semhome.Event) error {
		_, err := k.World.Apply(e)
		return err
	}
	k.Held.Tell = func(atoms ...string) ([]string, error) {
		g := k.gate
		if g == nil {
			return nil, nil
		}
		// with the home held (stock.go: tellHeld): held calls it only from a goroutine of its own (Changed, Due), never
		// inside a beat or a Hold, so holding waits for the beat, never for itself
		return k.tellHeld(g, atoms...)
	}
	k.Held.Say = func(level, text string) { k.View.Say("held", level, text) }
	k.Held.Replan = k.Replan // what her rules know to do about a thing threatened (core/plan.go)
	return k.Held.Attach(k.World.Schedule(held.Owner), k.World.Watches(held.Owner))
}

// HoldTools: her tools to hold a thing and let it go (none when no provider lets her hold anything).
func (k *Core) HoldTools() []tasks.Tool {
	if k.Held == nil || len(k.Held.Specs) == 0 {
		return nil
	}
	var kinds []string
	for _, s := range k.Held.Specs {
		kinds = append(kinds, fmt.Sprintf("%s's %s (provider %q, thing %q; args: %s; its time %s as 2026-12-10T08:00:00+01:00)",
			s.Provider, s.Class, s.Provider, s.Class, s.Hold, s.Time))
	}
	sort.Strings(kinds)
	hold := tasks.Tool{Name: "nina_hold", Domain: "held", Description: "Hold a thing the person has settled on, so that " +
		"its provider is asked about it again before its time and while it goes, and you are told if it is disrupted: " +
		strings.Join(kinds, "; ") + ". Hold only what the person said they will take; it reserves and buys nothing. " +
		"Its answer has the thing's id (to let it go) and what its provider says now.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"provider": map[string]any{"type": "string", "description": "the plugin's name, as above (travel), not its tool's"},
			"thing":    map[string]any{"type": "string", "description": "its class"},
			"name":     map[string]any{"type": "string", "description": "what it is, in the person's words (\"the 8:27 to Bern\")"},
			"args":     map[string]any{"type": "object", "description": "its read tool's arguments for it, as above, from that tool's answer: its time with its date and offset"},
		}, "required": []any{"provider", "thing", "args"}},
		Call: func(ctx context.Context, args map[string]any) (string, string) {
			p, _ := args["provider"].(string)
			c, _ := args["thing"].(string)
			n, _ := args["name"].(string)
			a, _ := args["args"].(map[string]any)
			out, err := k.Held.Hold(ctx, strings.TrimSpace(p), strings.TrimSpace(c), n, a)
			if err != nil {
				return "error", err.Error()
			}
			return "done", out
		}}
	release := tasks.Tool{Name: "nina_release", Domain: "held", Description: "Let go of a thing held (nina_hold): the " +
		"person no longer takes it. Without an id: the things held now, each with its id.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"id": map[string]any{"type": "string", "description": "its id, from nina_hold's answer"}}},
		Call: func(ctx context.Context, args map[string]any) (string, string) {
			id, _ := args["id"].(string)
			if id = strings.TrimSpace(id); id == "" {
				var b strings.Builder
				for _, t := range k.Held.Things() {
					fmt.Fprintf(&b, "%s: %s (%s's %s)\n", t.ID, firstNonEmpty(t.Name, "no name"), t.Spec.Provider, t.Spec.Class)
				}
				if b.Len() == 0 {
					return "done", "nothing is held"
				}
				return "done", b.String()
			}
			if err := k.Held.Release(id); err != nil {
				return "error", err.Error()
			}
			return "done", "let go: " + id
		}}
	return []tasks.Tool{hold, release}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
