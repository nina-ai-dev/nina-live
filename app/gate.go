package app

import (
	"context"
	"strings"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/internal/display"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// withPersonWords uses the source turn attached by the dialogue transport in every gate mode.
func withPersonWords(t dialogue.Tools) dialogue.Tools {
	for name, fn := range t.Funcs {
		t.Funcs[name] = func(ctx context.Context, args map[string]any) map[string]any {
			if strings.HasPrefix(name, "home_") || name == "attended" {
				dialogue.TraceTool(ctx)
			}
			return fn(dialoguegate.WithPersonWords(ctx, dialogue.ToolTurnWords(ctx)), args)
		}
	}
	return t
}

// withToolDiagnostics gives all dialogue tools a private sink, including adapters
// that do not own a log themselves.
func withToolDiagnostics(t dialogue.Tools, L *nlog.Log, now func() float64) dialogue.Tools {
	for name, fn := range t.Funcs {
		t.Funcs[name] = func(ctx context.Context, args map[string]any) map[string]any {
			ctx = nlog.WithDiagnostics(ctx, L, now)
			result := fn(ctx, args)
			status, _ := result["status"].(string)
			text, _ := result["text"].(string)
			if safe := display.Result(status, text); safe != text {
				nlog.ReportDiagnostic(ctx, "voice tool", name, text)
				result["text"] = safe
			}
			return result
		}
	}
	return t
}

// newGate: the dialogue gate (dialoguegate) by the config's gate: "" or "shadow" records its
// verdicts and blocks nothing, "enforce" refuses what it does not commit, "off" none.
func newGate(mode string, L *nlog.Log) *dialoguegate.Gate {
	switch strings.TrimSpace(mode) {
	case "off":
		return nil
	}
	g := dialoguegate.New(mode == "enforce", func(kind, key string, data any) {
		if L != nil {
			L.Append(now(), "gate", kind, key, "", data, 1)
		}
	})
	// her reading of the conversation's moment (catalog/domains/temperament: "call this, silently
	// and before you answer"): her claim, not the person's request; the card's tool is named by its
	// package (home_temperament; home_persona in logs before 2026-12)
	g.Observations = map[string]bool{"home_persona MOMENT": true, "home_temperament MOMENT": true}
	return g
}

// gateTools puts the gate in front of the voice's tools that ask the home for something: the
// attended card, a package's card (cards: ""), delegate. Their declarations get the gate's two
// arguments, evidence and also; the reads and the director's routing pass as they are.
func gateTools(t dialogue.Tools, g *dialoguegate.Gate, k *core.Core) dialogue.Tools {
	if g == nil {
		return t
	}
	asks := map[string]bool{"attended": true, "delegate": true}
	if k != nil {
		for _, h := range k.HomeTools() {
			asks[h.Name] = true
		}
	}
	for _, tl := range t.Decls {
		for _, d := range tl.FunctionDeclarations {
			if !asks[d.Name] {
				continue
			}
			d.ParametersJsonSchema = withEvidence(d.ParametersJsonSchema)
			if f := t.Funcs[d.Name]; f != nil {
				t.Funcs[d.Name] = g.Wrap(d.Name, f)
			}
		}
	}
	return t
}

func withEvidence(schema any) any {
	s, ok := schema.(map[string]any)
	if !ok {
		return schema
	}
	out := map[string]any{}
	for k, v := range s {
		out[k] = v
	}
	props := map[string]any{}
	if p, ok := s["properties"].(map[string]any); ok {
		for k, v := range p {
			props[k] = v
		}
	}
	props["evidence"] = map[string]any{"type": "string",
		"description": "the person's own words in this turn that ask for this, quoted as they said them"}
	props["also"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"},
		"description": "any other step or option the person's words name that this call does not do (empty when none)"}
	out["properties"] = props
	return out
}
