package app

import (
	"context"
	"maps"
	"strings"
	"sync"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-core/dialoguegate"
	"github.com/nina-ai-dev/nina-core/display"
	nlog "github.com/nina-ai-dev/nina-core/log"
	"github.com/nina-ai-dev/nina-core/tasks"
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
//
// reads: her voice's reads. One that is Asked (the web) is judged as a card's call, so it carries the turn's act and
// is made only on a question or a request; a read (Bound) is no deed, so it takes no quote from a card's call.
func gateTools(t dialogue.Tools, g *dialoguegate.Gate, k *core.Core, reads ...tasks.Tool) dialogue.Tools {
	out, _ := gateToolsLive(t, g, k, reads...)
	return out
}

// noDeeds: her reads by name, the gate's NoDeed (a read takes no quote: the same words may carry a request); a plugin's
// reads added while she runs join it (gateRead).
type noDeeds struct {
	mu    sync.RWMutex
	bound map[string]bool
	once  map[string]bool // those one wish calls once (their plugin's once: true), the gate's Once
	k     *core.Core
}

func (n *noDeeds) isOnce(tool string) bool {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.once[tool]
}

func (n *noDeeds) check(tool string, args map[string]any) bool {
	n.mu.RLock()
	b := n.bound[tool]
	n.mu.RUnlock()
	return b || n.k != nil && n.k.NoDeed(tool, args)
}

func (n *noDeeds) add(reads ...tasks.Tool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, r := range reads {
		n.bound[r.Name], n.once[r.Name] = r.Bound, r.Once
	}
}

// gateRead: reads added while she runs (a plugin installed or turned on: wireReads), wrapped as gateTools wraps hers
// at her start, and told to the gate as reads. With no gate, as they are.
func gateRead(t dialogue.Tools, g *dialoguegate.Gate, nd *noDeeds, reads ...tasks.Tool) dialogue.Tools {
	if g == nil || nd == nil {
		return t
	}
	nd.add(reads...)
	asks := map[string]bool{}
	for _, r := range reads {
		if r.Asked && t.Funcs[r.Name] != nil {
			asks[r.Name], t.Funcs[r.Name] = true, askedOnly(t.Funcs[r.Name])
		}
	}
	return gateDecls(t, g, asks)
}

// gateToolsLive: gateTools, and the gate's reads, to add to while she runs (gateRead).
func gateToolsLive(t dialogue.Tools, g *dialoguegate.Gate, k *core.Core, reads ...tasks.Tool) (dialogue.Tools, *noDeeds) {
	if g == nil {
		return t, nil
	}
	nd := &noDeeds{bound: map[string]bool{}, once: map[string]bool{}, k: k}
	asked := map[string]bool{}
	for _, r := range reads {
		asked[r.Name] = r.Asked
	}
	nd.add(reads...)
	g.NoDeed, g.Once = nd.check, nd.isOnce
	// consider (core/loop.go) asks nothing of a device, but what it says of the world is kept as the person's word: it
	// goes through the same door as a request, so it is said in a person's turn, backed by their words, and claimed and
	// judged in the gate's journal like everything else she takes from a turn.
	asks := map[string]bool{"attended": true, "delegate": true, "memory": true, "keep_in_mind": true, "consider": true}
	for name, a := range asked {
		if a && t.Funcs[name] != nil {
			asks[name], t.Funcs[name] = true, askedOnly(t.Funcs[name])
		}
	}
	if k != nil {
		for _, h := range k.HomeTools() {
			asks[h.Name] = true
		}
	}
	return gateDecls(t, g, asks), nd
}

// gateDecls: each tool's gate: one that asks (asks) judged whole (Wrap, its schema with the shared arguments); every
// other its addressee alone (Addressed); and every result says what became of it.
func gateDecls(t dialogue.Tools, g *dialoguegate.Gate, asks map[string]bool) dialogue.Tools {
	for _, tl := range t.Decls {
		for _, d := range tl.FunctionDeclarations {
			if !asks[d.Name] { // every other tool of hers: the addressee alone (Addressed); one that has it already as is
				if f := t.Funcs[d.Name]; f != nil && !hasProperty(d.ParametersJsonSchema, dialoguegate.SaidTo) {
					d.ParametersJsonSchema = withAddressee(d.ParametersJsonSchema)
					t.Funcs[d.Name] = g.Addressed(d.Name, f)
				}
				continue
			}
			d.ParametersJsonSchema = withEvidence(d.ParametersJsonSchema)
			if f := t.Funcs[d.Name]; f != nil {
				t.Funcs[d.Name] = g.Wrap(d.Name, f)
			}
		}
	}
	for name, f := range t.Funcs { // every result, the gate's own refusals too: what became of it beside its words
		t.Funcs[name] = func(ctx context.Context, args map[string]any) map[string]any {
			return core.SaysWhatBecame(f(ctx, args))
		}
	}
	return t
}

// askedOnly: an Asked read made only on the person's question or request (the force its gate names); a remark, small
// talk, a statement or a farewell searches nothing (the user, 2026-12-19: "The search is kind of too active"). A call
// with no force named (a task's) is made.
func askedOnly(f dialogue.ToolFunc) dialogue.ToolFunc {
	return func(ctx context.Context, args map[string]any) map[string]any {
		if force := dialoguegate.Force(ctx); force != "" && force != dialoguegate.Request && force != dialoguegate.Question {
			return map[string]any{"status": "refused", "text": notLookedUp}
		}
		return f(ctx, args)
	}
}

// notLookedUp: what a refused Asked read tells her voice.
const notLookedUp = "Not looked up: the person asked nothing to be looked up (they told you something, or only talked). " +
	"Answer them in your own words, from what you know and what they said; bring nothing from outside into it."

// addressee: the argument that names whom the person's turn was said to (dialoguegate.SaidTo), told once in Acts.
func addressee() map[string]any {
	tos := make([]any, len(dialoguegate.Addressees))
	for i, a := range dialoguegate.Addressees {
		tos[i] = a
	}
	return map[string]any{"type": "string", "enum": tos, "description": "whom the person's turn was said to (Acts)"}
}

// withAddressee: a tool's schema with the addressee beside its own arguments, not required (none named: as before).
func withAddressee(schema any) any {
	s, ok := schema.(map[string]any)
	if !ok {
		return schema
	}
	out := maps.Clone(s)
	if out == nil { // a tool with no arguments of its own
		out = map[string]any{"type": "object"}
	}
	props := map[string]any{}
	if p, ok := s["properties"].(map[string]any); ok {
		maps.Copy(props, p)
	}
	props[dialoguegate.SaidTo] = addressee()
	out["properties"] = props
	return out
}

// hasProperty: does the schema declare the argument already?
func hasProperty(schema any, name string) bool {
	s, _ := schema.(map[string]any)
	p, _ := s["properties"].(map[string]any)
	_, ok := p[name]
	return ok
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
	// these arguments' meaning is told once, in the voice's protocol (prompts/voice.md, Acts), not on each of her
	// some twenty tools (the user, 2026-12-14, "please check tokens they occupy": they were about 9 000 of the 18 500
	// tokens her voice's tools cost on every call)
	props["act"] = map[string]any{"type": "string", "enum": acts, "description": "what the person's turn was, for this call (Acts)"}
	props[dialoguegate.SaidTo] = addressee()
	props["for_minutes"] = map[string]any{"type": "number", "description": "only for a limited time they asked for: its minutes (Acts)"}
	// act and evidence are required on every call: a model fills a required field far more often than it follows a
	// sentence asking for it (before 2026-12-16, 56 of 89 logged requests came with no quote, and a request with none
	// is now held for the person's yes: s-2d98c0b9 step 6 slice 2)
	req, _ := s["required"].([]any)
	out["required"] = append(append([]any{}, req...), "act", dialoguegate.SaidTo, "evidence")
	props["evidence"] = map[string]any{"type": "string", "description": "their words this call is about, quoted exactly (Acts)"}
	props["also"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"},
		"description": "other steps their words name that this call does not do (Acts)"}
	out["properties"] = props
	return out
}
