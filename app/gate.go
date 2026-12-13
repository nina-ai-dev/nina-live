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

// newGate: the dialogue gate (dialoguegate) by the config's gate: "" or "enforce" refuses what it does not
// commit (the maintainer, 2026-12-06: the gate is enforced), "shadow" records its verdicts and blocks nothing,
// "off" none.
func newGate(mode string, L *nlog.Log) *dialoguegate.Gate {
	switch strings.TrimSpace(mode) {
	case "off":
		return nil
	}
	g := dialoguegate.New(mode != "shadow", func(kind, key string, data any) {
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
	// consider (core/loop.go) asks nothing of a device, but what it says of the world is kept as the person's word: it
	// goes through the same door as a request, so it is said in a person's turn, backed by their words, and claimed and
	// judged in the gate's journal like everything else she takes from a turn.
	asks := map[string]bool{"attended": true, "delegate": true, "memory": true, "keep_in_mind": true, "consider": true}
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
	acts := make([]any, len(dialoguegate.Forces))
	for i, f := range dialoguegate.Forces {
		acts[i] = f
	}
	props["act"] = map[string]any{"type": "string", "enum": acts,
		"description": "what the person's turn was, for this call: request (they ask for it now, or wish it: I would like, I want) · question (they ask about it) · " +
			"supposition (would you, what if) · condition (if/when/unless something not known yet) · withdrawal (they took it " +
			"back: no, wait, leave it, don't) · report (somebody else's words) · farewell · statement (they tell you how " +
			"something is and ask for nothing) · step (they asked for something else, and this call is a step of your own " +
			"toward it that their words do not name: to put a guest on an event, taking the event off and making it " +
			"again are steps; a step that cannot be undone waits for their yes)"}
	props["for_minutes"] = map[string]any{"type": "number",
		"description": "only when the person asked for it for a limited time (\"for ten minutes\", \"for an hour\"): how long, in minutes. It is then taken back by itself. Omit otherwise"}
	if req, ok := s["required"].([]any); ok {
		out["required"] = append(append([]any{}, req...), "act")
	} else {
		out["required"] = []any{"act"}
	}
	props["evidence"] = map[string]any{"type": "string",
		"description": "the person's own words in this turn that this call is about, quoted as they said them (omit: the whole turn)"}
	props["also"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"},
		"description": "any other step or option the person's words name that this call does not do (empty when none)"}
	out["properties"] = props
	return out
}
