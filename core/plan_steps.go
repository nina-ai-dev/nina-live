package core

// A plan's steps as her tools (plan-and-choose step 3, 2026-12-10): her planner speaks of deeds on classes ("add
// entry", "end music"), and so do the things that carry a deed out: a home card's verbs (its bridge's offers) and a
// plugin's tools (its adapter, ontology.yaml: {deed, class}). So each step of a plan is told with the tools that
// are that deed on that class here, now, or told as nobody's: a step no tool of hers does is the person's own to do,
// and she says so instead of promising it. The match is the pair itself, as written: no class stands for another.
// Naming a tool allows nothing: its call is asked of her rules as any call is.

import (
	"sort"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/plan"
)

// stepTools: "deed class" → the tools that do it here: her home's cards, then what Config.StepTools gives (her
// plugins', by their adapters).
func (k *Core) stepTools() map[string][]string {
	out := map[string][]string{}
	if g := k.gate; g != nil {
		for name, p := range g.L.Plugins {
			if p == nil || p.Bridge == nil {
				continue
			}
			if _, err := metishome.ToolFor(k.Cfg.Root, name); err != nil { // not a card of her home (a plugin the link runs)
				continue
			}
			for verb, o := range p.Bridge.Offers {
				if o.Deed != "" && o.Class != "" {
					key := o.Deed + " " + o.Class
					out[key] = append(out[key], "home_"+name+" (intent "+verb+")")
				}
			}
		}
	}
	if k.Cfg.StepTools != nil {
		for key, ts := range k.Cfg.StepTools() {
			out[key] = append(out[key], ts...)
		}
	}
	for key := range out {
		sort.Strings(out[key])
	}
	return out
}

// stepsHow: for the steps of these plans, each once, the tools that take it, or that none does.
func stepsHow(plans []plan.Found, tools map[string][]string) string {
	var lines []string
	seen := map[string]bool{}
	for _, p := range plans {
		for _, s := range p.Steps {
			key := s.Option.Deed + " " + s.Option.Class
			if seen[key] {
				continue
			}
			seen[key] = true
			if ts := tools[key]; len(ts) > 0 {
				if len(ts) > 4 {
					ts = append(append([]string(nil), ts[:4]...), "…")
				}
				lines = append(lines, "  "+s.Option.String()+": "+strings.Join(ts, ", "))
			} else {
				lines = append(lines, "  "+s.Option.String()+": no tool of yours does this here. It is the person's own to do: say so, "+
					"and never say you will do it or have done it.")
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "How each step can be taken here (a tool named is still asked of your rules when you call it):\n" + strings.Join(lines, "\n")
}
