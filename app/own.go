package app

import (
	_ "embed"
	"fmt"
	"sort"
)

// ontology.yaml: her own skills' ties, as a plugin's adapter has them (adhoc-to-rules T12, T13).
//
//go:embed ontology.yaml
var ownOntology []byte

// own: her own skills' ties, read once; a file that does not read is a build's error (TestHerOwnSkillsAreTied).
var own = func() map[string]toolTie {
	t, err := parseAdapter(ownOntology)
	if err != nil {
		panic(fmt.Sprintf("app/ontology.yaml: %v", err))
	}
	return t
}()

// ownDeed: the deed and class of her own skill's call (args: the call's, for a tool whose by-value says which).
func ownDeed(tool string, args map[string]any) (deed, class string) {
	return own[tool].deed(args)
}

// reachedBy: which of her own skills does deed on what reaches part, and how it is called for it ("mail, action
// draft"): for a refusal that names the way that does. "" none.
func reachedBy(deed, part string) (tool, by, value string) {
	names := make([]string, 0, len(own))
	for n := range own {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		t := own[n]
		if len(t.Reaches) == 0 || !t.reaches(part) {
			continue
		}
		if t.Deed == deed {
			return n, "", ""
		}
		vs := make([]string, 0, len(t.Deeds))
		for v := range t.Deeds {
			vs = append(vs, v)
		}
		sort.Strings(vs)
		for _, v := range vs {
			if t.Deeds[v].Deed == deed {
				return n, t.By, v
			}
		}
	}
	return "", "", ""
}
