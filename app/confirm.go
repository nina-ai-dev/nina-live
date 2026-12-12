package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// A plugin's call that a provider asks the person to confirm (wasmplug Confirmation: Google's Drive before a share or
// a trash) is held for her registry (core/confirm.go): its deed and class are the plugin's ontology.yaml's (tied puts
// them on the call), and the person's own request is the yes when the turn that started the task asked for exactly
// this deed. Her rules release it (the call completes in the task that made it), drop it, or ask the person; a later
// answer completes or declines it through the plugin (Plugin.Answer). Her model has no path to it.

// heldDeed: a plugin's tool as a task calls it, with its deed (tied: its ontology.yaml).
type heldDeed struct {
	plugin, tool, deed, class string
	args                      map[string]any
	// admitted: her rules' host makes the call for a deed her gate has already let through (the agenda's write after
	// its rule fired): the provider's prompt is answered by that admission, never asked again (nina-controller,
	// 2026-12-13: Google's delete_event prompt was declined as uncovered, and her event stayed)
	admitted bool
}

type heldKey struct{}

func withDeed(ctx context.Context, d heldDeed) context.Context {
	return context.WithValue(ctx, heldKey{}, d)
}

func deedOf(ctx context.Context) (heldDeed, bool) {
	d, ok := ctx.Value(heldKey{}).(heldDeed)
	return d, ok
}

// confirmFor: the plugin host's Confirm for the plugin named (mod: its module once loaded): the held call to her
// registry; a decision her rules make at once (the person's request, a locked deed, no rules) is carried out in the call
// itself, else the call waits for the person's answer.
func (p *procs) confirmFor(name string, mod func() *wasmplug.Plugin) func(context.Context, wasmplug.Confirmation) (wasmplug.Choice, bool) {
	return func(ctx context.Context, cf wasmplug.Confirmation) (wasmplug.Choice, bool) {
		if p == nil || p.confirm == nil {
			return wasmplug.No, true // nobody to ask: nothing held goes
		}
		d, ok := deedOf(ctx)
		if !ok { // a call no adapter tied to a deed (her host's own, a read): not hers to let go
			p.logf("plugin %s: %s asks to confirm %s, which no deed of its ontology.yaml covers: declined", name, cf.Server, cf.Tool)
			return wasmplug.No, true
		}
		if d.admitted {
			p.logf("plugin %s: %s asks to confirm %s: %s %s, which her rules admitted (%s): yes", name, cf.Server, cf.Tool, d.deed, d.class, d.tool)
			return wasmplug.Once, true
		}
		requested := false
		if task := tasks.TaskOf(ctx); task != "" && p.turnOf != nil {
			if words, ok := p.turnOf(task); ok {
				requested = core.NamesDeed(words, d.deed)
			}
		}
		h := core.Held{ID: cf.ID, Demander: "provider", Plugin: name, Tool: d.tool, Deed: d.deed, Class: d.class,
			What: callWords(d, cf), Requested: requested,
			Answer: func(choice string) (string, error) {
				m := mod()
				if m == nil {
					return "", fmt.Errorf("plugin %s is not loaded", name)
				}
				c := map[string]wasmplug.Choice{core.ConfirmYes: wasmplug.Once, core.ConfirmAlways: wasmplug.Always}[choice]
				b, err := m.Answer(context.Background(), cf.ID, c)
				return string(b), err
			}}
		switch p.confirm(h) {
		case "released":
			return wasmplug.Once, true
		case "asked":
			return 0, false
		}
		return wasmplug.No, true // dropped, refused
	}
}

// callWords: the exact call, as she names it when she asks: the plugin's tool, its arguments, the provider's own
// question.
func callWords(d heldDeed, cf wasmplug.Confirmation) string {
	var args []string
	for k, v := range d.args {
		if k == "evidence" || k == "force" {
			continue
		}
		b, _ := json.Marshal(v)
		args = append(args, k+" "+string(b))
	}
	sort.Strings(args)
	w := fmt.Sprintf("%s %s (%s: %s)", d.deed, d.class, d.tool, strings.Join(args, ", "))
	if cf.Question != "" {
		w += fmt.Sprintf("; %s asks: %q", cf.Server, cf.Question)
	}
	return w
}
