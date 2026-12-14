package core

// Her planner (plan-and-choose step 1, 2026-12-09): which deeds, in which order, would bring a state about, and what
// her rules would say to each, asked before she speaks. A read: it searches the ontology's planning sandbox (its
// effect rules, nina-narratives ontology/plan, built by build.sh; metis-runtime pkg/plan), never the home, from what
// the home's director holds now and what the asker says is so. One step ahead is the director's own remedy; this is
// the whole way, for the model to weigh and say in its own words. Nothing is done and nothing is offered by it: a
// step is taken through its own card, and the gate is asked then.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/plan"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// openPlanner loads the sandbox built beside the ontology (its plan unit's build/: one image). No ontology, no
// sandbox or no image: an error for her log, and no plan tool.
func openPlanner(c Config) (*plan.Planner, error) {
	ont := ontologyOf(c)
	if ont == "" {
		return nil, fmt.Errorf("no ontology")
	}
	dir := unitDir(ont, "plan") // behavior/plan, or plan/ before the groups (units.go)
	images, _ := filepath.Glob(filepath.Join(dir, "build", "plan.image.v-*"))
	if len(images) != 1 {
		return nil, fmt.Errorf("%d sandbox images in %s (build.sh makes the one)", len(images), filepath.Join(dir, "build"))
	}
	return plan.OpenImage(images[0], "plan", filepath.Join(dir, "plan.yaml"))
}

// PlanTool is her planner as a tool, the voice's and the tasks'; false with why when it cannot be had here.
func (k *Core) PlanTool() (tasks.Tool, error) {
	if k.Cfg.PlanOff { // a small device: the planner is loaded whole when opened, more than the device has for it
		return tasks.Tool{}, fmt.Errorf("off on this machine (plan.off)")
	}
	pl, err := openPlanner(k.Cfg)
	if err != nil {
		return tasks.Tool{}, err
	}
	world := k.planWorld // what her director holds and the home's levels now (core/levels.go)
	k.planner = pl
	t := planTool(pl, &k.planMu, world, func() string { return k.asksAs("owner") }, func(d map[string]any) {
		k.Log.Append(k.Cfg.Now(), "plan", "asked", "", "", d, 1)
	}, func(ps []plan.Found) string { return stepsHow(ps, k.stepTools()) }, func(ctx context.Context, r plan.Result, role string) bool {
		// the voice's plan in a person's turn: several ways are theirs to choose (core/ways.go); her tasks' are not asked
		return dialoguegate.Force(ctx) != "" && k.offerWays(r, role)
	})
	return t, nil
}

// planTool: the tool over a planner, the home's atoms now, who asks, and her log.
func planTool(pl *plan.Planner, mu *sync.Mutex, world func() []string, role func() string, log func(map[string]any),
	stepsOf func([]plan.Found) string, offer func(context.Context, plan.Result, string) bool) tasks.Tool {
	v := pl.Vocabulary()
	said := func(kind, slot string) string { return strings.Join(v.Facts[kind][slot], "|") }
	var how []string
	for _, s := range v.Says {
		how = append(how, "'"+s+"'")
	}
	return tasks.Tool{Name: "plan", Domain: "plan", Bound: true,
		Description: "Think ahead before you answer: which deeds, in which order, would bring about what the person wants " +
			"from how the home is now, and what your rules would say to each step. Use it when one deed may not be enough or " +
			"may be the wrong one: something is wrong and may have several causes (too loud, too damp, too warm, stale air), " +
			"or something wanted needs things first (a meal with food short, a washing with no powder). It changes nothing " +
			"and promises nothing: read the answer, then tell the person the way in your own words (never its wording, " +
			"never 'her rules'), every needed step in order, and do or offer the steps through their own tools. No way " +
			"found: answer as you would without it.",
		Parameters: map[string]any{"type": "object", "required": []any{"want"}, "properties": map[string]any{
			"want": map[string]any{"type": "string", "description": "the state to bring about, one of: " + strings.Join(v.Wants, "; ") +
				" ('fair' is the level that is right)"},
			"now": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
				"description": "only what the person has just told you is so now, and that bears on this: one fact a phrase, a few at most. " +
					"What the home reads (its levels, what is going on) is known to the plan already: do not repeat it, and a reading " +
					"stands against what you say. Never a guess, never how it may be elsewhere (outside, another room) unless you " +
					"were told, never what you hope for (a thing done, a supply there). Leave it out when you were told nothing. Short phrases like " + strings.Join(how, ", ") +
					" (qualities: " + said("quality", "quality") + "; levels: " + said("quality", "level") + "; where: " + said("quality", "where") + ")"},
			"without": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
				"description": "deeds the person does not want used, as 'deed thing' (e.g. 'end music')"}}},
		Call: func(ctx context.Context, a map[string]any) (string, string) {
			strs := func(key string) (out []string) {
				xs, _ := a[key].([]any)
				for _, x := range xs {
					if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
						out = append(out, s)
					}
				}
				return
			}
			want, _ := a["want"].(string)
			if strings.TrimSpace(want) == "" {
				return "error", "want: the state to bring about"
			}
			q := plan.Question{Want: want, Now: strs("now"), Without: strs("without"), As: role()}
			mu.Lock()
			r, err := pl.Ask(world(), q)
			mu.Unlock()
			d := map[string]any{"want": want, "now": q.Now, "as": q.As}
			if err != nil {
				d["refused"] = err.Error()
				log(d)
				return "done", "Not planned: " + err.Error()
			}
			d["goal"], d["world"], d["plans"], d["states"] = r.Goal, r.World, len(r.Plans), r.States
			if len(r.Supposed) > 0 { // said to be so and nothing here holds it: on her word (the brief says so to her)
				d["supposed"] = r.Supposed
			}
			if len(r.Notes) > 0 {
				d["notes"] = r.Notes
			}
			text := r.Brief()
			if stepsOf != nil && !r.Already {
				if h := stepsOf(r.Plans); h != "" { // each step's tool here, or that it is nobody's (core/plan_steps.go)
					text += "\n" + h
				}
			}
			if offer != nil && offer(ctx, r, q.As) {
				d["offered"] = true
				text += "\nThese ways are now an open choice for the person: ask which they want, each way in the words you are given, " +
					"and give their answer with choose. Take no step of any way before they have chosen."
			}
			log(d)
			return "done", text
		}}
}

// Replan: a thing held is threatened (held/): the way her rules know to make it safe, for what she is told to say;
// "" when there is no planner here or no way. Several ways are offered as a choice (core/ways.go). It does nothing.
func (k *Core) Replan(class, by string) string {
	if k.planner == nil {
		return ""
	}
	role := k.asksAs("owner")
	world := k.planWorld()
	q := plan.Question{Want: class + " safe", Now: []string{class + " threatened " + by}, As: role}
	k.planMu.Lock()
	r, err := k.planner.Ask(world, q)
	k.planMu.Unlock()
	r.Supposed = nil // the threat is her host's own report (held/), nobody's word
	d := map[string]any{"want": q.Want, "now": q.Now, "as": role, "from": "held"}
	if err != nil {
		d["refused"] = err.Error()
		k.Log.Append(k.Cfg.Now(), "plan", "asked", "", "", d, 1)
		return ""
	}
	d["goal"], d["plans"], d["states"] = r.Goal, len(r.Plans), r.States
	if len(r.Plans) == 0 || r.Already {
		k.Log.Append(k.Cfg.Now(), "plan", "asked", "", "", d, 1)
		return ""
	}
	text := " What your rules know to do about it, for you to say as a suggestion (nothing of it is done or allowed):\n" + r.Brief()
	if h := stepsHow(r.Plans, k.stepTools()); h != "" {
		text += "\n" + h
	}
	if k.offerWays(r, role) {
		d["offered"] = true
		text += "\nThese ways are an open choice for the person: ask which, and give their answer with choose."
	}
	k.Log.Append(k.Cfg.Now(), "plan", "asked", "", "", d, 1)
	return text
}
