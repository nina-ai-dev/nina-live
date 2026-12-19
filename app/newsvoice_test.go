package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
	"google.golang.org/genai"
)

// "What is the news today?" is a question: her rules leave a deed a question names, and handing it to a task is one
// (nina-narratives ontology/agency, unchanged). Her news tool is a read her voice makes itself (a plugin that
// provides news: nina-feeds-plugin 0.2.0), so the question is answered by it, publishers named, with no task: her gate
// passes a read as it is. CONTROLS: no provider, no news tool; the gate still wraps delegate (a question to it is
// judged); the call reaches the provider's nina_news_headlines and nothing else.
func TestAQuestionAboutTheNewsIsAnsweredByHerNewsTool(t *testing.T) {
	listed := plugins(t, "name: feeds\nmodule: {wasm: nina-feeds.wasm, mcp: true}\nprovides: {news: [headlines]}\n")
	srv, got := fakeMedia(t)
	p := &procs{logf: t.Logf, running: map[string]string{"feeds": strings.TrimPrefix(srv.URL, "http://")}}
	_ = listed
	ts := withNews(func() *procs { return p })
	if len(ts) != 1 || ts[0].Name != "news" || !ts[0].Bound {
		t.Fatalf("her news tool: %+v", ts)
	}
	if liveOffer(func() *procs { return p }, false)("news") {
		t.Error("CONTROL: her news tool offered to her voice with no provider running")
	}
	runs(p, "feeds", strings.TrimPrefix(srv.URL, "http://"), Provides{News: []string{"headlines"}})

	delegated := 0
	voice := dialogue.Tools{Decls: []*genai.Tool{{FunctionDeclarations: []*genai.FunctionDeclaration{
		{Name: "news", Description: ts[0].Description, ParametersJsonSchema: ts[0].Parameters},
		{Name: "delegate", Description: "Hand a goal over.", ParametersJsonSchema: map[string]any{"type": "object", "properties": map[string]any{}}}}}},
		Funcs: map[string]dialogue.ToolFunc{
			"news": func(ctx context.Context, a map[string]any) map[string]any {
				s, text := ts[0].Call(ctx, a)
				return map[string]any{"status": s, "text": text}
			},
			"delegate": func(context.Context, map[string]any) map[string]any {
				delegated++
				return map[string]any{"status": "accepted"}
			},
		}}
	voice = gateTools(voice, dialoguegate.New(true, func(string, string, any) {}), nil)
	decls := voice.Decls[0].FunctionDeclarations
	if props, _ := decls[0].ParametersJsonSchema.(map[string]any)["properties"].(map[string]any); props["act"] != nil {
		t.Error("her news tool is put behind the gate: a question to it would be judged as a deed")
	}
	if props, _ := decls[1].ParametersJsonSchema.(map[string]any)["properties"].(map[string]any); props["act"] == nil {
		t.Error("CONTROL: delegate is not behind the gate")
	}
	r := voice.Funcs["news"](context.Background(), map[string]any{"act": "question"})
	if r["status"] != "done" || !strings.Contains(r["text"].(string), "- Testville Herald: Bridge reopens") || !strings.Contains(r["text"].(string), "- A Test Blog:") {
		t.Errorf("the news, asked as a question: %v", r)
	}
	if delegated != 0 {
		t.Errorf("a task was started for the news: %d", delegated)
	}
	if calls := got(); len(calls) != 1 || !strings.HasPrefix(calls[0], "nina_news_headlines ") {
		t.Errorf("the provider was asked: %v", calls)
	}
}

// With her news tool, the voice's words send the news to it: web search's words name it first, and the words of the
// tool that hands her tasks a goal leave them only following and unfollowing a feed. CONTROL: without it, the news is
// her tasks' as before (2026-12-13's words).
func TestHerWordsSendTheNewsToHerNewsTool(t *testing.T) {
	can := []string{"feed: read, add, remove"}
	search := tasks.Tool{Name: "web_search", Description: "Search the web for news and current events."}
	with := newsToTasks([]tasks.Tool{search, {Name: "news"}}, can)
	if !strings.Contains(with[0].Description, "is your news tool's first") || strings.Contains(with[0].Description, "is your tasks' first") {
		t.Errorf("web search's words with her news tool: %q", with[0].Description)
	}
	if d := delegateWordsOf(can, true); !strings.Contains(d, "following or unfollowing one of the news sites or blogs") ||
		!strings.Contains(d, "the news itself is your news tool's, never a task's") || strings.Contains(d, `the news ("what's the news"`) {
		t.Errorf("delegate's words with her news tool: %q", d)
	}
	if d := delegateWordsOf(can, false); !strings.Contains(d, `the news ("what's the news"`) {
		t.Errorf("CONTROL: delegate's words without it: %q", d)
	}
	if w := newsToTasks([]tasks.Tool{search}, can); !strings.Contains(w[0].Description, "is your tasks' first") {
		t.Errorf("CONTROL: web search's words without it: %q", w[0].Description)
	}
}

// Following a feed stays a deed her rules judge, with the turn's force, as before: asked as a question it is left to
// her rules, and the plugin is not called unless they admit it. CONTROL: as a request it goes.
func TestFollowingAFeedStillGoesThroughHerRules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte("tools:\n  feeds_read: {read: statement}\n  feeds_follow: {deed: add, class: feed}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := 0
	follow := tasks.Tool{Name: "feeds_follow", Call: func(context.Context, map[string]any) (string, string) { called++; return "done", "following BBC News" }}
	var judged []string
	judge := func(_ context.Context, plugin, tool, deed, class string, said dialoguegate.Said) (func(bool), string) {
		judged = append(judged, strings.Join([]string{plugin, tool, deed, class, said.Force}, " "))
		if said.Force == "question" {
			return func(bool) {}, "Nobody asked me to add that feed."
		}
		return func(bool) {}, ""
	}
	ts := tied("feeds", dir, []tasks.Tool{follow}, judge, nil, nil, t.Logf)
	if s, text := ts[0].Call(context.Background(), map[string]any{"address": "https://news.test/rss", "force": "question"}); s != "refused" || called != 0 {
		t.Errorf("following, asked as a question: %s %q, called %d", s, text, called)
	}
	if s, _ := ts[0].Call(context.Background(), map[string]any{"address": "https://news.test/rss", "force": "request"}); s != "done" || called != 1 {
		t.Errorf("CONTROL: following, asked for: %s, called %d", s, called)
	}
	if len(judged) != 2 || judged[0] != "feeds feeds_follow add feed question" {
		t.Errorf("her rules were asked: %v", judged)
	}
}
