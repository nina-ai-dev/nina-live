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
	"github.com/nina-ai-dev/nina-live/tasks"
)

// openPlanner loads the sandbox built beside the ontology (<ontology>/plan/build: one image). No ontology, no
// sandbox or no image: an error for her log, and no plan tool.
func openPlanner(c Config) (*plan.Planner, error) {
	ont := ontologyOf(c)
	if ont == "" {
		return nil, fmt.Errorf("no ontology")
	}
	dir := filepath.Join(ont, "plan")
	images, _ := filepath.Glob(filepath.Join(dir, "build", "plan.image.v-*"))
	if len(images) != 1 {
		return nil, fmt.Errorf("%d sandbox images in %s (build.sh makes the one)", len(images), filepath.Join(dir, "build"))
	}
	return plan.OpenImage(images[0], "plan", filepath.Join(dir, "plan.yaml"))
}

// PlanTool is her planner as a tool, the voice's and the tasks'; false with why when it cannot be had here.
func (k *Core) PlanTool() (tasks.Tool, error) {
	pl, err := openPlanner(k.Cfg)
	if err != nil {
		return tasks.Tool{}, err
	}
	world := func() []string {
		if k.Home == nil {
			return nil
		}
		return k.Home.DirectorHolds()
	}
	return planTool(pl, world, func() string { return k.asksAs("owner") }, func(d map[string]any) {
		k.Log.Append(k.Cfg.Now(), "plan", "asked", "", "", d, 1)
	}), nil
}

// planTool: the tool over a planner, the home's atoms now, who asks, and her log.
func planTool(pl *plan.Planner, world func() []string, role func() string, log func(map[string]any)) tasks.Tool {
	v := pl.Vocabulary()
	var mu sync.Mutex // one search at a time: the sandbox is one program
	said := func(kind, slot string) string { return strings.Join(v.Facts[kind][slot], "|") }
	var how []string
	for _, s := range v.Says {
		how = append(how, "'"+s+"'")
	}
	return tasks.Tool{Name: "plan", Domain: "plan",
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
				"description": "only what your home's lines or the person have told you is so now, and that bears on this: one fact a " +
					"phrase, a few at most, never a guess and never what you hope for (a thing done, a supply there). Short phrases like " + strings.Join(how, ", ") +
					" (qualities: " + said("quality", "quality") + "; levels: " + said("quality", "level") + "; where: " + said("quality", "where") + ")"},
			"without": map[string]any{"type": "array", "items": map[string]any{"type": "string"},
				"description": "deeds the person does not want used, as 'deed thing' (e.g. 'end music')"}}},
		Call: func(_ context.Context, a map[string]any) (string, string) {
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
			log(d)
			return "done", r.Brief()
		}}
}
