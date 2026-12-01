package main

// The rules as the running Nina gives them to the explainer: metishome Service.Script(pkg) =
// dagent.ScriptText(pkg, <the member's sidecar script>, identity, false). dagent is internal to metis-agent, so
// its renderer is copied here (metis-agent db3b6a2, internal/dagent/modelnarr.go and lines.go words), only for
// this measurement; checked against a dump of the running Nina's own prompt (lights).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type scriptTerm struct {
	Atom string `json:"atom"`
	N    int    `json:"n"`
	Kept bool   `json:"kept"`
}

type scriptClause struct {
	Name     string       `json:"name"`
	Doc      string       `json:"doc"`
	Premises []scriptTerm `json:"premises"`
	Effects  []scriptTerm `json:"effects"`
	Target   *string      `json:"target"`
}

type scriptCard struct {
	Name     string         `json:"name"`
	Relation string         `json:"relation"`
	Text     string         `json:"text"`
	Clauses  []scriptClause `json:"clauses"`
	Atoms    []struct {
		Name string `json:"name"`
		Doc  string `json:"doc"`
	} `json:"atoms"`
}

func sidecarRules(image string) func(string) string {
	if image == "" {
		return nil
	}
	return func(d string) string {
		b, err := os.ReadFile(filepath.Join(image, "members", d, "sidecar.json"))
		if err != nil {
			return ""
		}
		var sc struct {
			Script []scriptCard `json:"script"`
		}
		if json.Unmarshal(b, &sc) != nil {
			return ""
		}
		return scriptText(d, sc.Script)
	}
}

func words(s string) string { return strings.ReplaceAll(s, "_", " ") }

func scriptTerms(ts []scriptTerm) string {
	var out []string
	for _, t := range ts {
		w := words(t.Atom)
		if t.N > 1 {
			w = fmt.Sprintf("%d %s", t.N, w)
		}
		if t.Kept {
			w += " (kept)"
		}
		out = append(out, w)
	}
	return strings.Join(out, ", ")
}

func pyQuote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func clauseEntry(card scriptCard, cl scriptClause) string {
	head := "move " + words(cl.Name)
	if card.Relation != "served" {
		head += " (sibling card " + words(card.Name) + ")"
	}
	if cl.Target != nil && *cl.Target != "" {
		head += ", acts on " + *cl.Target
	}
	var parts []string
	if cl.Doc != "" {
		parts = append(parts, pyQuote(cl.Doc))
	}
	if t := scriptTerms(cl.Premises); t != "" {
		parts = append(parts, "needs "+t)
	}
	if t := scriptTerms(cl.Effects); t != "" {
		parts = append(parts, "leaves "+t)
	}
	return head + ": " + strings.Join(parts, "; ") + "."
}

func scriptText(path string, cards []scriptCard) string {
	if len(cards) == 0 {
		return ""
	}
	sv := 0
	for i, c := range cards {
		if c.Relation == "served" {
			sv = i
			break
		}
	}
	out := []string{fmt.Sprintf("Script of %s (%s): %s", path, words(path), cards[sv].Text)}
	for _, cl := range cards[sv].Clauses {
		out = append(out, "- "+clauseEntry(cards[sv], cl))
	}
	var things []string
	seen := map[string]bool{}
	for _, c := range cards {
		for _, a := range c.Atoms {
			if !seen[a.Name] {
				seen[a.Name] = true
				e := words(a.Name)
				if a.Doc != "" {
					e += " = " + a.Doc
				}
				things = append(things, e)
			}
		}
	}
	if len(things) > 0 {
		out = append(out, "- things it counts: "+strings.Join(things, "; "))
	}
	for i, c := range cards {
		if i == sv {
			continue
		}
		out = append(out, fmt.Sprintf("Sibling card %s of %s (an explanation it may use): %s", words(c.Name), path, c.Text))
		for _, cl := range c.Clauses {
			out = append(out, "- "+clauseEntry(c, cl))
		}
	}
	return strings.Join(out, "\n")
}
