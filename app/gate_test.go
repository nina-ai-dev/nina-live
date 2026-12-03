package app

import (
	"context"
	"testing"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"google.golang.org/genai"
)

// The gate takes the voice's asking tools and leaves the reads and the routing as they are.
func TestGateToolsAsksOnly(t *testing.T) {
	g := dialoguegate.New(true, nil)
	n := 0
	f := func(context.Context, map[string]any) map[string]any { n++; return map[string]any{"status": "done"} }
	decl := func(name string) *genai.FunctionDeclaration {
		return &genai.FunctionDeclaration{Name: name, ParametersJsonSchema: map[string]any{"type": "object", "properties": map[string]any{"intent": map[string]any{"type": "string"}}}}
	}
	tl := dialogue.Tools{Decls: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{decl("attended"), decl("director"), decl("weather")}}},
		Funcs: map[string]dialogue.ToolFunc{"attended": f, "director": f, "weather": f}}
	tl = gateTools(tl, g, nil)
	ds := tl.Decls[0].FunctionDeclarations
	if _, ok := ds[0].ParametersJsonSchema.(map[string]any)["properties"].(map[string]any)["evidence"]; !ok {
		t.Fatal("attended has no evidence")
	}
	if _, ok := ds[1].ParametersJsonSchema.(map[string]any)["properties"].(map[string]any)["evidence"]; ok {
		t.Fatal("the director's routing is not gated")
	}
	tl.Funcs["weather"](context.Background(), nil)
	if r := tl.Funcs["attended"](context.Background(), map[string]any{"intent": "on"}); r["status"] != "refused" || n != 1 {
		t.Fatalf("attended without a turn went through: %v (n=%d)", r, n)
	}
}
