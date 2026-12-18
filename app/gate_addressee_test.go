package app

import (
	"context"
	"testing"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"google.golang.org/genai"
)

// Every voice tool of hers carries the addressee (case 6): the home's tools required, with act and evidence; every
// other one (her screen, her mail) beside its own arguments, not required, and checked alone (Addressed). A tool's own
// "to" (a mail's recipients) is its own: the gate's argument is said_to. CONTROLS: a schema that has said_to already
// (choose) is left as it is; the mail's own "to" still reaches it.
func TestEveryToolOfHersCarriesTheAddressee(t *testing.T) {
	obj := func(props map[string]any) map[string]any {
		return map[string]any{"type": "object", "properties": props}
	}
	var mailArgs map[string]any
	tools := dialogue.Tools{
		Decls: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{
			{Name: "screen", ParametersJsonSchema: obj(map[string]any{"show": map[string]any{"type": "string"}})},
			{Name: "mail", ParametersJsonSchema: obj(map[string]any{"to": map[string]any{"type": "string"}})},
			{Name: "choose", ParametersJsonSchema: withEvidence(obj(map[string]any{"card": map[string]any{"type": "string"}}))},
		}}},
		Funcs: map[string]dialogue.ToolFunc{
			"screen": func(context.Context, map[string]any) map[string]any { return map[string]any{"status": "done"} },
			"mail": func(_ context.Context, a map[string]any) map[string]any {
				mailArgs = a
				return map[string]any{"status": "done"}
			},
			"choose": func(context.Context, map[string]any) map[string]any { return map[string]any{"status": "done"} },
		},
	}
	choose := tools.Decls[0].FunctionDeclarations[2].ParametersJsonSchema
	g := dialoguegate.New(true, nil)
	out := gateTools(tools, g, nil)
	for _, d := range out.Decls[0].FunctionDeclarations[:2] {
		s := d.ParametersJsonSchema.(map[string]any)
		if !hasProperty(s, dialoguegate.SaidTo) {
			t.Errorf("%s: no addressee: %v", d.Name, s)
		}
		if req, _ := s["required"].([]any); len(req) > 0 {
			t.Errorf("%s: the addressee required: %v", d.Name, req)
		}
	}
	if !hasProperty(out.Decls[0].FunctionDeclarations[1].ParametersJsonSchema, "to") {
		t.Error("CONTROL: the mail's own to was lost")
	}
	if d := out.Decls[0].FunctionDeclarations[2]; d.ParametersJsonSchema.(map[string]any)["properties"].(map[string]any)["card"] == nil ||
		len(d.ParametersJsonSchema.(map[string]any)["required"].([]any)) != len(choose.(map[string]any)["required"].([]any)) {
		t.Errorf("CONTROL: choose's schema changed: %v", d.ParametersJsonSchema)
	}
	r := out.Funcs["screen"](context.Background(), map[string]any{"show": "photos", dialoguegate.SaidTo: "someone else"})
	if r["status"] != "refused" {
		t.Errorf("the screen, said to someone else: %v", r)
	}
	out.Funcs["mail"](context.Background(), map[string]any{"to": "kit.ora@example.org", dialoguegate.SaidTo: "you"})
	if mailArgs["to"] != "kit.ora@example.org" || mailArgs[dialoguegate.SaidTo] != nil {
		t.Errorf("CONTROL: the mail's own to, or the gate's argument: %v", mailArgs)
	}
}
