package tasks

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sky-valley/pi/ai"
)

type hBlock struct {
	kind int
	name string
	text string
}

// parsed: the blocks the parser makes of out, fed in pieces of n bytes (0: whole).
func parsed(out string, n int) []hBlock {
	var bs []hBlock
	p := &harmonyParser{
		begin: func(kind int, name string) { bs = append(bs, hBlock{kind: kind, name: name}) },
		delta: func(s string) { bs[len(bs)-1].text += s },
		end:   func() {},
	}
	if n <= 0 {
		n = len(out)
	}
	for i := 0; i < len(out); i += n {
		p.add(out[i:min(i+n, len(out))])
	}
	p.close()
	return bs
}

func words(bs []hBlock) string {
	var w []string
	for _, b := range bs {
		if b.kind == blockWords {
			w = append(w, b.text)
		}
	}
	return strings.Join(w, "|")
}

// The recorded leak (the release check's P5 feeds, 2026-12-18): the model's preamble, then its answer. Ollama gave
// both as content; here only the final channel is her words, in whatever pieces the output arrives.
const leakReasoning = "The result shows one story. Probably just one? It's the feed's own story. We'll answer in voice: \"New stories: …\" We should keep concise."
const leakAnswer = "New story: “Invented headline 1797603461892: the release check’s own feed” from The release check’s feed."

func TestHarmonyOnlyTheFinalChannelIsHerWords(t *testing.T) {
	cases := []struct {
		name, out, want string
	}{
		{"analysis then final", "<|channel|>analysis<|message|>" + leakReasoning + "<|end|><|start|>assistant<|channel|>final<|message|>" + leakAnswer, leakAnswer},
		{"a preamble (commentary, no recipient) then final, as recorded", "<|channel|>commentary<|message|>" + leakReasoning + "<|end|><|start|>assistant<|channel|>final<|message|>" + leakAnswer + "<|return|>", leakAnswer},
		{"a message with no channel, then final", "<|message|>" + leakReasoning + "<|end|><|start|>assistant<|channel|>final<|message|>" + leakAnswer, leakAnswer},
		{"CONTROL: analysis only (no final): no words", "<|channel|>analysis<|message|>" + leakReasoning + "<|end|>", ""},
		{"CONTROL: a header never finished: no words", "<|channel|>fin", ""},
	}
	for _, c := range cases {
		for _, n := range []int{0, 1, 3, 7} {
			bs := parsed(c.out, n)
			if got := words(bs); got != c.want {
				t.Errorf("%s (pieces of %d): her words %q, want %q", c.name, n, got, c.want)
			}
			for _, b := range bs {
				if b.kind == blockWords && strings.Contains(b.text, "Probably just one") {
					t.Errorf("%s (pieces of %d): the reasoning is in her words", c.name, n)
				}
			}
		}
	}
	// the reasoning is kept, as thinking (her log's), not lost
	bs := parsed(cases[1].out, 1)
	if len(bs) != 2 || bs[0].kind != blockThinking || bs[0].text != leakReasoning {
		t.Errorf("the preamble is not kept as thinking: %+v", bs)
	}
}

func TestHarmonyARecipientIsACall(t *testing.T) {
	for _, out := range []string{
		"<|channel|>analysis<|message|>Read it.<|end|><|start|>assistant<|channel|>commentary to=functions.feeds_read <|constrain|>json<|message|>{\"feed\":\"http://127.0.0.1:1/f\"}<|call|>",
		"<|channel|>analysis<|message|>Read it.<|end|><|start|>assistant to=functions.feeds_read<|channel|>commentary json<|message|>{\"feed\":\"http://127.0.0.1:1/f\"}",
	} {
		bs := parsed(out, 2)
		if len(bs) != 2 || bs[1].kind != blockCall || bs[1].name != "feeds_read" || bs[1].text != `{"feed":"http://127.0.0.1:1/f"}` {
			t.Errorf("not a call of feeds_read: %+v", bs)
		}
		if words(bs) != "" {
			t.Errorf("a call's turn has words: %q", words(bs))
		}
	}
}

// The prompt is what gpt-oss's own Ollama template renders (ollama show gpt-oss:20b --template).
func TestHarmonyPromptAsTheTemplateRendersIt(t *testing.T) {
	sys := ai.SystemMessage{Content: ai.ContentList{ai.TextContent{Text: "You work for her voice."}},
		ToolsAdded: []ai.Tool{{Name: "feeds_read", Description: "The newest stories.", Parameters: &ai.Schema{Type: "object",
			Properties:    map[string]*ai.Schema{"feed": {Type: "string", Description: "one feed's address"}, "top": {Type: "integer"}},
			PropertyOrder: []string{"feed", "top"}}}}}
	req := ai.TranscriptContext{Messages: []ai.Message{sys,
		ai.UserMessage{Content: ai.ContentList{ai.TextContent{Text: "What's new?"}}},
		ai.AssistantMessage{Content: ai.ContentList{ai.ThinkingContent{Thinking: "Read the feed."}, ai.ToolCall{ID: "c1", Name: "feeds_read", Arguments: map[string]any{"top": 5}}}},
		ai.ToolResultMessage{ToolCallID: "c1", ToolName: "feeds_read", Content: ai.ContentList{ai.TextContent{Text: "done: {}"}}},
	}}
	want := "<|start|>system<|message|>You are ChatGPT, a large language model trained by OpenAI.\nKnowledge cutoff: 2024-06\nCurrent date: 2026-12-18\n\nReasoning: low\n\n" +
		"# Valid channels: analysis, commentary, final. Channel must be included for every message.\nCalls to these tools must go to the commentary channel: 'functions'.<|end|>" +
		"<|start|>developer<|message|># Tools\n\n## functions\n\nnamespace functions {\n\n// The newest stories.\ntype feeds_read = (_: {\n  // one feed's address\n  feed: string,\n  top: number,\n}) => any;\n\n} // namespace functions\n\n# Instructions\n\nYou work for her voice.<|end|>" +
		"<|start|>user<|message|>What's new?<|end|>" +
		"<|start|>assistant<|channel|>analysis<|message|>Read the feed.<|end|>" +
		"<|start|>assistant<|channel|>commentary to=functions.feeds_read <|constrain|>json<|message|>{\"top\":5}<|call|>" +
		"<|start|>functions.feeds_read to=assistant<|message|>done: {}<|end|><|start|>assistant"
	if got := harmonyPrompt(req, harmonyLevel(ai.ThinkingLow), "2026-12-18"); got != want {
		t.Errorf("prompt:\n%q\nwant\n%q", got, want)
	}
}

// fakeOllama answers /api/show (harmony or not) and /api/generate (out, in pieces); a chat completion counts.
func fakeOllama(t *testing.T, harmony bool, out string) (base string, chats *atomic.Int32, prompts chan string) {
	chats = &atomic.Int32{}
	prompts = make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/show":
			src := ""
			if harmony {
				src = hTemplate
			}
			json.NewEncoder(w).Encode(map[string]any{"template_source": src})
		case "/api/generate":
			var req struct {
				Prompt string `json:"prompt"`
				Raw    bool   `json:"raw"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			if !req.Raw {
				http.Error(w, "not raw", 400)
				return
			}
			prompts <- req.Prompt
			rs := []rune(out) // in pieces of whole characters, as Ollama sends them (valid UTF-8 in JSON)
			for i := 0; i < len(rs); i += 5 {
				json.NewEncoder(w).Encode(map[string]any{"response": string(rs[i:min(i+5, len(rs))]), "done": false})
			}
			json.NewEncoder(w).Encode(map[string]any{"response": "", "done": true, "done_reason": "stop", "prompt_eval_count": 10, "eval_count": 20})
		case "/v1/chat/completions":
			chats.Add(1)
			io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"plain\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, chats, prompts
}

func ollamaTask(t *testing.T, base, goal string) *Task {
	m := modelOf("ollama", "gpt-oss:20b")
	m.BaseURL = base + "/v1"
	r, err := New(Config{ModelValue: m, System: "You work for her voice.", Timeout: 20 * time.Second, Idle: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	task := r.Delegate(goal, "quiet")
	<-task.Done
	return task
}

// Her task on a local harmony model: the model's preamble is not her answer; its final is.
func TestHarmonyHerTaskSaysOnlyTheFinal(t *testing.T) {
	harmonyModels.Clear()
	base, chats, prompts := fakeOllama(t, true, "<|channel|>commentary<|message|>"+leakReasoning+"<|end|><|start|>assistant<|channel|>final<|message|>"+leakAnswer)
	task := ollamaTask(t, base, "What's new in the feed?")
	if task.Err != nil || task.Result != leakAnswer {
		t.Fatalf("her answer %q (err %v), want only the final %q", task.Result, task.Err, leakAnswer)
	}
	if p := <-prompts; !strings.Contains(p, "# Instructions\n\nYou work for her voice.") || !strings.HasSuffix(p, "<|start|>user<|message|>What's new in the feed?<|end|><|start|>assistant") {
		t.Errorf("the prompt is not her transcript in harmony: %q", p)
	}
	if chats.Load() != 0 {
		t.Errorf("a harmony model was asked through the OpenAI endpoint")
	}

	// CONTROL: reasoning alone (no final): she says nothing, and never the reasoning
	harmonyModels.Clear()
	base, _, _ = fakeOllama(t, true, "<|channel|>analysis<|message|>"+leakReasoning+"<|end|>")
	if task := ollamaTask(t, base, "What's new in the feed?"); task.Result != "" {
		t.Errorf("CONTROL: with no final she said %q", task.Result)
	}
}

// CONTROL: a local model whose template is not harmony is asked as before, through the OpenAI-compatible endpoint.
func TestHarmonyANonHarmonyModelIsAskedAsBefore(t *testing.T) {
	harmonyModels.Clear()
	base, chats, _ := fakeOllama(t, false, "")
	task := ollamaTask(t, base, "hello")
	if chats.Load() == 0 || task.Result != "plain" {
		t.Errorf("not asked through the OpenAI endpoint: %d chats, answer %q (err %v)", chats.Load(), task.Result, task.Err)
	}
}
