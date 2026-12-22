package app

import (
	"context"
	"testing"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-core/dialoguegate"
	"github.com/nina-ai-dev/nina-core/tasks"
	"google.golang.org/genai"
)

// The web is searched only on the person's question or request (the user, 2026-12-19: "When search plugin enabled,
// anything what I say, she do the search and mix the result from the search into conversation"): web_search is an
// Asked read, judged by her voice's gate with the turn's act. Small talk ("I had a long day at work", "I like jazz":
// a statement) searches nothing; "who won the 2022 World Cup?" (a question) and "search the web for the Mars rover"
// (a request) do. CONTROL: a read that is not Asked (the weather) takes no act and is called as before; a card's call
// on the same words as a search is no second deed.
func TestTheWebIsSearchedOnlyWhenAsked(t *testing.T) {
	g := dialoguegate.New(true, nil)
	searched := 0
	search := func(context.Context, map[string]any) map[string]any {
		searched++
		return map[string]any{"status": "done", "text": "found"}
	}
	done := func(context.Context, map[string]any) map[string]any { return map[string]any{"status": "done"} }
	decl := func(name string) *genai.FunctionDeclaration {
		return &genai.FunctionDeclaration{Name: name, ParametersJsonSchema: map[string]any{"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}}}}
	}
	tl := dialogue.Tools{Decls: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{decl("web_search"), decl("weather"), decl("attended")}}},
		Funcs: map[string]dialogue.ToolFunc{"web_search": search, "weather": done, "attended": done}}
	tl = gateTools(tl, g, nil, tasks.Tool{Name: "web_search", Bound: true, Asked: true}, tasks.Tool{Name: "weather", Bound: true})
	props := func(i int) map[string]any {
		return tl.Decls[0].FunctionDeclarations[i].ParametersJsonSchema.(map[string]any)["properties"].(map[string]any)
	}
	if _, ok := props(0)["act"]; !ok {
		t.Fatal("web_search carries no act")
	}
	if _, ok := props(1)["act"]; ok {
		t.Fatal("CONTROL: the weather is no Asked read")
	}
	turn := func(id, words string) {
		g.Observe(map[string]any{"ev": "turn", "turn": id, "text": words})
	}
	ask := func(words, act string) map[string]any {
		return tl.Funcs["web_search"](context.Background(), map[string]any{"query": words, "act": act, "evidence": words})
	}
	for i, w := range []string{"I had a long day at work", "I like jazz"} {
		turn(string(rune('a'+i)), w)
		if r := ask(w, "statement"); r["status"] != "refused" || searched != 0 {
			t.Fatalf("small talk %q searched: %v", w, r)
		}
	}
	turn("q", "who won the 2022 World Cup?")
	if r := ask("who won the 2022 World Cup?", "question"); r["status"] != "done" || searched != 1 {
		t.Fatalf("a question: %v", r)
	}
	turn("r", "search the web for the Mars rover")
	if r := ask("search the web for the Mars rover", "request"); r["status"] != "done" || searched != 2 {
		t.Fatalf("a request: %v", r)
	}
	if r := tl.Funcs["attended"](context.Background(), map[string]any{"intent": "PLAY", "act": "request", "evidence": "search the web for the Mars rover"}); r["gate"] == dialoguegate.Clarify {
		t.Fatalf("CONTROL: a search takes no quote from a card's call: %v", r)
	}
}
