package tasks

// A local model at Ollama is asked through its native API. A model whose template is OpenAI's harmony format (gpt-oss)
// is asked in raw mode, so that its channels reach her: only the final channel becomes her words.
//
// Why (2026-12-18, the release check's P5 feeds, nina-controller): her answer began "The result shows one story.
// Probably just one? … We'll answer in voice: …", the model's reasoning spoken as hers. Ollama's harmony parser
// (harmony/harmonyparser.go, v0.40.14) gives as content every message that is not analysis and not a call: final,
// commentary with no recipient (harmony's preamble) and a message with no channel. Its OpenAI and native endpoints
// both drop the channel, so no request through them can tell her answer from the model's preamble. Raw mode returns
// the tags: here final is text, every other message without a recipient is thinking (kept in her log, never said),
// and a message with a recipient is a call. With no final, the turn has no text: she says nothing.
//
// The prompt is rendered as the model's own Ollama template renders it (ollama show gpt-oss:20b --template; its tool
// types as Ollama's api.ToolProperty.ToTypeScriptType), so the model reads what it read before. A model whose template
// is not harmony is asked as before, through Ollama's OpenAI-compatible endpoint.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sky-valley/pi/ai"

	"github.com/nina-ai-dev/nina-live/safehttp"
)

// ollamaAPI: pi's api for a local model at Ollama (modelOf). openaiAPI: the api it hands a non-harmony model to.
const (
	ollamaAPI ai.Api = "ollama-local"
	openaiAPI ai.Api = "openai-completions"
)

// harmony's tags, and Ollama's words for them.
const (
	hStart      = "<|start|>"
	hMessage    = "<|message|>"
	hChannel    = "<|channel|>"
	hEnd        = "<|end|>"
	hCall       = "<|call|>"
	hReturn     = "<|return|>"
	hFinal      = "final"
	hFunctions  = "functions."
	hTo         = "to="     // a header's recipient
	openaiPath  = "/v1"     // Ollama's OpenAI-compatible endpoint, under its base
	hTemplate   = "harmony" // /api/show's template_source for a harmony template
	ollamaCutAt = "length"  // a done_reason: the answer was cut at num_predict
)

func init() {
	ai.RegisterApiProvider(ai.ApiProvider{
		Api: ollamaAPI,
		Stream: func(ctx context.Context, m *ai.Model, req ai.TranscriptContext, o *ai.StreamOptions) *ai.AssistantMessageEventStream {
			s := &ai.SimpleStreamOptions{}
			if o != nil {
				s.StreamOptions = *o
			}
			return ollamaStream(ctx, m, req, s)
		},
		StreamSimple: ollamaStream,
	}, "nina-live")
}

// harmonyModels: per base URL and model, whether its template is harmony (asked once; a failed ask is not kept).
var harmonyModels sync.Map

func ollamaBase(m *ai.Model) string {
	return strings.TrimSuffix(strings.TrimRight(m.BaseURL, "/"), openaiPath)
}

func isHarmony(ctx context.Context, c ai.HTTPDoer, m *ai.Model) (bool, error) {
	key := ollamaBase(m) + " " + m.ID
	if v, ok := harmonyModels.Load(key); ok {
		return v.(bool), nil
	}
	body, _ := json.Marshal(map[string]string{"model": m.ID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ollamaBase(m)+"/api/show", bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return false, fmt.Errorf("ollama /api/show %s: %d %s", m.ID, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var show struct {
		Source   string `json:"template_source"`
		Template string `json:"template"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&show); err != nil {
		return false, err
	}
	h := show.Source == hTemplate || strings.Contains(show.Template, hChannel)
	harmonyModels.Store(key, h)
	return h, nil
}

func ollamaStream(ctx context.Context, m *ai.Model, req ai.TranscriptContext, o *ai.SimpleStreamOptions) *ai.AssistantMessageEventStream {
	if o == nil {
		o = &ai.SimpleStreamOptions{}
	}
	var c ai.HTTPDoer = o.HTTPClient
	if c == nil {
		c = safehttp.Client(StartIn)
	}
	h, err := isHarmony(ctx, c, m)
	if err == nil && !h {
		p, ok := ai.GetApiProvider(openaiAPI)
		if !ok {
			err = errors.New("pi has no openai-completions provider")
		} else {
			mm := *m
			mm.Api = openaiAPI
			return p.StreamSimple(ctx, &mm, req, o)
		}
	}
	out := ai.NewAssistantMessageEventStream()
	if err != nil {
		go failed(out, m, err, ctx)
		return out
	}
	go harmonyRun(ctx, c, m, req, o, out)
	return out
}

func failed(out *ai.AssistantMessageEventStream, m *ai.Model, err error, ctx context.Context) {
	msg := &ai.AssistantMessage{Api: m.Api, Provider: m.Provider, Model: m.ID, StopReason: ai.StopError,
		ErrorMessage: err.Error(), Timestamp: time.Now().UnixMilli(), Content: ai.ContentList{}}
	if ctx.Err() != nil {
		msg.StopReason = ai.StopAborted
	}
	out.Push(ai.AssistantMessageEvent{Type: ai.EventError, Reason: msg.StopReason, Error: msg})
	out.End()
}

// harmonyLevel: her thinking level as the template's Reasoning line has it (none set: the template's medium).
func harmonyLevel(l ai.ThinkingLevel) string {
	switch l {
	case ai.ThinkingMinimal, ai.ThinkingLow:
		return string(ai.ThinkingLow)
	case ai.ThinkingHigh, ai.ThinkingXHigh, ai.ThinkingMax:
		return string(ai.ThinkingHigh)
	}
	return string(ai.ThinkingMedium)
}

// JSON Schema's types, and the TypeScript ones Ollama writes for them.
const (
	jsString  = "string"
	jsNumber  = "number"
	jsInteger = "integer"
	jsBoolean = "boolean"
	jsArray   = "array"
	jsObject  = "object"
	jsNull    = "null"
	tsArray   = "any[]"
	tsObject  = "Record<string, any>"
	tsAny     = "any"
)

// tsType: a property's type as Ollama's ToTypeScriptType writes it.
func tsType(s *ai.Schema) string {
	if s == nil {
		return tsAny
	}
	if len(s.AnyOf) > 0 {
		var ts []string
		for _, a := range s.AnyOf {
			ts = append(ts, tsType(a))
		}
		return strings.Join(ts, " | ")
	}
	var t string
	switch s.Type {
	case jsString, jsBoolean, jsNull:
		t = s.Type
	case jsNumber, jsInteger:
		t = jsNumber
	case jsArray:
		t = tsArray
	case jsObject:
		t = tsObject
	default:
		return tsAny
	}
	if s.Nullable {
		return t + " | null"
	}
	return t
}

func propertyNames(s *ai.Schema) []string {
	names := slices.Clone(s.PropertyOrder)
	var rest []string
	for n := range s.Properties {
		if !slices.Contains(names, n) {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	return append(names, rest...)
}

func textsOf(cl ai.ContentList) string {
	var b strings.Builder
	for _, c := range cl {
		switch x := c.(type) {
		case ai.TextContent:
			b.WriteString(x.Text)
		case *ai.TextContent:
			b.WriteString(x.Text)
		}
	}
	return b.String()
}

// harmonyPrompt renders the transcript as the gpt-oss template does, ending where the model writes next.
func harmonyPrompt(req ai.TranscriptContext, level, today string) string {
	var b strings.Builder
	b.WriteString(hStart + "system" + hMessage + "You are ChatGPT, a large language model trained by OpenAI.\nKnowledge cutoff: 2024-06\nCurrent date: " +
		today + "\n\nReasoning: " + level + "\n\n# Valid channels: analysis, commentary, final. Channel must be included for every message.")
	tools := ai.GetCurrentTools(req.Messages)
	if len(tools) > 0 {
		b.WriteString("\nCalls to these tools must go to the commentary channel: 'functions'.")
	}
	b.WriteString(hEnd)
	system := ""
	if head, ok := ai.GetCurrentSystemMessage(req.Messages); ok {
		system = ai.GetSystemMessageText(head)
	}
	if len(tools) > 0 || system != "" {
		b.WriteString(hStart + "developer" + hMessage)
		if len(tools) > 0 {
			b.WriteString("# Tools\n\n## functions\n\nnamespace functions {\n")
			for _, t := range tools {
				if t.Description != "" {
					b.WriteString("\n// " + t.Description)
				}
				if p := t.Parameters; p != nil && len(p.Properties) > 0 {
					b.WriteString("\ntype " + t.Name + " = (_: {")
					for _, n := range propertyNames(p) {
						if d := p.Properties[n].Description; d != "" {
							b.WriteString("\n  // " + d)
						}
						b.WriteString("\n  " + n + ": " + tsType(p.Properties[n]) + ",")
					}
					b.WriteString("\n}) => any;")
				} else {
					b.WriteString("\ntype " + t.Name + " = () => any;")
				}
			}
			b.WriteString("\n\n} // namespace functions")
		}
		if system != "" {
			b.WriteString("\n\n# Instructions\n\n" + system)
		}
		b.WriteString(hEnd)
	}
	lastUser := -1
	for i, m := range req.Messages {
		if m.MessageRole() == ai.RoleUser {
			lastUser = i
		}
	}
	for i, m := range req.Messages {
		switch x := m.(type) {
		case ai.UserMessage:
			b.WriteString(hStart + "user" + hMessage + textsOf(x.Content) + hEnd)
		case *ai.UserMessage:
			b.WriteString(hStart + "user" + hMessage + textsOf(x.Content) + hEnd)
		case ai.ToolResultMessage:
			b.WriteString(hStart + hFunctions + x.ToolName + " to=assistant" + hMessage + textsOf(x.Content) + hEnd)
		case *ai.ToolResultMessage:
			b.WriteString(hStart + hFunctions + x.ToolName + " to=assistant" + hMessage + textsOf(x.Content) + hEnd)
		case ai.AssistantMessage:
			assistantHarmony(&b, x, i > lastUser)
		case *ai.AssistantMessage:
			assistantHarmony(&b, *x, i > lastUser)
		}
	}
	b.WriteString(hStart + "assistant")
	return b.String()
}

// assistantHarmony: an earlier answer of the model's, as the template replays it (its thinking only after the last
// user message; its words as final; its calls on commentary).
func assistantHarmony(b *strings.Builder, m ai.AssistantMessage, afterUser bool) {
	var thinking, text []string
	var calls []ai.ToolCall
	for _, c := range m.Content {
		switch x := c.(type) {
		case ai.ThinkingContent:
			thinking = append(thinking, x.Thinking)
		case *ai.ThinkingContent:
			thinking = append(thinking, x.Thinking)
		case ai.TextContent:
			text = append(text, x.Text)
		case *ai.TextContent:
			text = append(text, x.Text)
		case ai.ToolCall:
			calls = append(calls, x)
		case *ai.ToolCall:
			calls = append(calls, *x)
		}
	}
	if t := strings.Join(thinking, ""); t != "" && afterUser {
		b.WriteString(hStart + "assistant" + hChannel + "analysis" + hMessage + t + hEnd)
	}
	if t := strings.Join(text, ""); t != "" {
		b.WriteString(hStart + "assistant" + hChannel + hFinal + hMessage + t + hEnd)
	}
	for _, c := range calls {
		args, _ := json.Marshal(c.Arguments)
		if c.Arguments == nil {
			args = []byte("{}")
		}
		b.WriteString(hStart + "assistant" + hChannel + "commentary to=" + hFunctions + c.Name + " <|constrain|>json" + hMessage + string(args) + hCall)
	}
}

// harmonyHeader: a message's header (between <|start|> and <|message|>), as its kind of block: a call (its tool's
// name), her words (final, no recipient), or thinking (everything else: analysis, a preamble, no channel).
func harmonyHeader(h string) (call, words bool) {
	channel, recipient := "", harmonyRecipient(h)
	if i := strings.Index(h, hChannel); i >= 0 {
		channel = strings.TrimSpace(h[i+len(hChannel):])
		if j := strings.IndexAny(channel, " <"); j >= 0 {
			channel = channel[:j]
		}
	}
	return recipient != "", recipient == "" && channel == hFinal
}

// harmonyRecipient: a header's recipient, its functions. prefix dropped ("": none).
func harmonyRecipient(h string) string {
	i := strings.Index(h, hTo)
	if i < 0 {
		return ""
	}
	r := h[i+len(hTo):]
	if j := strings.IndexAny(r, " <"); j >= 0 {
		r = r[:j]
	}
	return strings.TrimPrefix(r, hFunctions)
}

// harmonyParser turns the model's raw output, as it streams, into her blocks: each message's body is sent on as
// it comes, as text only when it is the final channel's.
type harmonyParser struct {
	buf    string
	inBody bool
	kind   int // in a body: 0 thinking, 1 words, 2 call
	header string
	// begin, delta and end are told of each block; name is a call's tool.
	begin func(kind int, name string)
	delta func(s string)
	end   func()
}

const (
	blockThinking = iota
	blockWords
	blockCall
)

var harmonyEnds = []string{hEnd, hCall, hReturn}

// keep: how much of the buffer's tail may be the start of a tag, held back until the next piece.
func keep(s string) int {
	i := strings.LastIndex(s, "<|")
	if i < 0 {
		if strings.HasSuffix(s, "<") {
			return 1
		}
		return 0
	}
	if strings.Contains(s[i:], "|>") {
		return 0
	}
	return len(s) - i
}

func (p *harmonyParser) add(s string) {
	p.buf += s
	for {
		if !p.inBody {
			i := strings.Index(p.buf, hMessage)
			if i < 0 {
				return
			}
			h := strings.TrimPrefix(p.header+p.buf[:i], hStart)
			p.header, p.buf, p.inBody = "", p.buf[i+len(hMessage):], true
			call, words := harmonyHeader(h)
			switch {
			case call:
				p.kind = blockCall
				p.begin(blockCall, harmonyRecipient(h))
			case words:
				p.kind = blockWords
				p.begin(blockWords, "")
			default:
				p.kind = blockThinking
				p.begin(blockThinking, "")
			}
			continue
		}
		at, tag := -1, ""
		for _, e := range harmonyEnds {
			if j := strings.Index(p.buf, e); j >= 0 && (at < 0 || j < at) {
				at, tag = j, e
			}
		}
		if at < 0 {
			n := len(p.buf) - keep(p.buf)
			if n > 0 {
				p.delta(p.buf[:n])
				p.buf = p.buf[n:]
			}
			return
		}
		if at > 0 {
			p.delta(p.buf[:at])
		}
		p.end()
		p.buf, p.inBody = p.buf[at+len(tag):], false
	}
}

// close: the output ended (a stop token is not returned): an open body ends; text outside any message (a header
// never finished) is thinking, never her words.
func (p *harmonyParser) close() {
	if p.inBody {
		if p.buf != "" {
			p.delta(p.buf)
		}
		p.end()
	} else if rest := strings.TrimSpace(strings.TrimPrefix(p.header+p.buf, hStart)); rest != "" {
		p.begin(blockThinking, "")
		p.delta(rest)
		p.end()
	}
	p.buf, p.header, p.inBody = "", "", false
}

func callID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return "call_" + hex.EncodeToString(b)
}

func harmonyRun(ctx context.Context, c ai.HTTPDoer, m *ai.Model, req ai.TranscriptContext, o *ai.SimpleStreamOptions, out *ai.AssistantMessageEventStream) {
	options := map[string]any{"num_ctx": m.ContextWindow}
	if o.MaxTokens != nil && *o.MaxTokens > 0 {
		options["num_predict"] = *o.MaxTokens
	} else if m.MaxTokens > 0 {
		options["num_predict"] = m.MaxTokens
	}
	if o.Temperature != nil {
		options["temperature"] = *o.Temperature
	}
	body, _ := json.Marshal(map[string]any{"model": m.ID, "raw": true, "stream": true, "options": options,
		"prompt": harmonyPrompt(req, harmonyLevel(o.Reasoning), time.Now().Format("2006-01-02"))})
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, ollamaBase(m)+"/api/generate", bytes.NewReader(body))
	if err != nil {
		failed(out, m, err, ctx)
		return
	}
	hr.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(hr)
	if err != nil {
		failed(out, m, err, ctx)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		failed(out, m, fmt.Errorf("ollama /api/generate: %d %s", resp.StatusCode, strings.TrimSpace(string(b))), ctx)
		return
	}

	msg := &ai.AssistantMessage{Api: m.Api, Provider: m.Provider, Model: m.ID, StopReason: ai.StopPending,
		Timestamp: time.Now().UnixMilli(), Content: ai.ContentList{}}
	snapshot := func() *ai.AssistantMessage {
		s := *msg
		s.Content = slices.Clone(msg.Content)
		return &s
	}
	out.Push(ai.AssistantMessageEvent{Type: ai.EventStart, Partial: snapshot()})
	var (
		acc   strings.Builder
		args  ai.ToolCallArgumentsStream
		calls int
	)
	p := &harmonyParser{}
	p.begin = func(kind int, name string) {
		acc.Reset()
		i := len(msg.Content)
		switch kind {
		case blockWords:
			msg.Content = append(msg.Content, ai.TextContent{})
			out.Push(ai.AssistantMessageEvent{Type: ai.EventTextStart, ContentIndex: i, Partial: snapshot()})
		case blockCall:
			args = ai.ToolCallArgumentsStream{}
			msg.Content = append(msg.Content, ai.ToolCall{ID: callID(), Name: name, Arguments: map[string]any{}})
			out.Push(ai.AssistantMessageEvent{Type: ai.EventToolCallStart, ContentIndex: i, Partial: snapshot()})
		default:
			msg.Content = append(msg.Content, ai.ThinkingContent{})
			out.Push(ai.AssistantMessageEvent{Type: ai.EventThinkingStart, ContentIndex: i, Partial: snapshot()})
		}
	}
	p.delta = func(s string) {
		i := len(msg.Content) - 1
		acc.WriteString(s)
		switch x := msg.Content[i].(type) {
		case ai.TextContent:
			msg.Content[i] = ai.TextContent{Text: acc.String()}
			out.Push(ai.AssistantMessageEvent{Type: ai.EventTextDelta, ContentIndex: i, Delta: s, Partial: snapshot()})
		case ai.ToolCall:
			a, order := args.Append(s)
			msg.Content[i] = ai.ToolCall{ID: x.ID, Name: x.Name, Arguments: a, ArgumentsOrder: order}
			out.Push(ai.AssistantMessageEvent{Type: ai.EventToolCallDelta, ContentIndex: i, Delta: s, Partial: snapshot()})
		default:
			msg.Content[i] = ai.ThinkingContent{Thinking: acc.String()}
			out.Push(ai.AssistantMessageEvent{Type: ai.EventThinkingDelta, ContentIndex: i, Delta: s, Partial: snapshot()})
		}
	}
	p.end = func() {
		i := len(msg.Content) - 1
		switch x := msg.Content[i].(type) {
		case ai.TextContent:
			out.Push(ai.AssistantMessageEvent{Type: ai.EventTextEnd, ContentIndex: i, Content: x.Text, Partial: snapshot()})
		case ai.ToolCall:
			a, order, _ := args.Finish()
			if a == nil {
				a = map[string]any{}
			}
			tc := ai.ToolCall{ID: x.ID, Name: x.Name, Arguments: a, ArgumentsOrder: order}
			msg.Content[i] = tc
			calls++
			out.Push(ai.AssistantMessageEvent{Type: ai.EventToolCallEnd, ContentIndex: i, ToolCall: &tc, Partial: snapshot()})
		case ai.ThinkingContent:
			out.Push(ai.AssistantMessageEvent{Type: ai.EventThinkingEnd, ContentIndex: i, Content: x.Thinking, Partial: snapshot()})
		}
	}

	var last struct {
		Response   string `json:"response"`
		Done       bool   `json:"done"`
		DoneReason string `json:"done_reason"`
		Prompt     int    `json:"prompt_eval_count"`
		Eval       int    `json:"eval_count"`
		Error      string `json:"error"`
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		last.Response, last.Error = "", ""
		if err := json.Unmarshal(sc.Bytes(), &last); err != nil {
			continue
		}
		if last.Error != "" {
			failed(out, m, errors.New("ollama: "+last.Error), ctx)
			return
		}
		p.add(last.Response)
		if last.Done {
			break
		}
	}
	if err := sc.Err(); err != nil || ctx.Err() != nil {
		if err == nil {
			err = ctx.Err()
		}
		failed(out, m, err, ctx)
		return
	}
	if !last.Done {
		failed(out, m, errors.New("ollama: the answer ended before it was done"), ctx)
		return
	}
	p.close()
	msg.Usage = ai.Usage{Input: last.Prompt, Output: last.Eval, TotalTokens: last.Prompt + last.Eval}
	msg.RawStopReason = last.DoneReason
	switch {
	case calls > 0:
		msg.StopReason = ai.StopToolUse
	case last.DoneReason == ollamaCutAt:
		msg.StopReason = ai.StopLength
	default:
		msg.StopReason = ai.StopStop
	}
	out.Push(ai.AssistantMessageEvent{Type: ai.EventDone, Reason: msg.StopReason, Message: snapshot()})
	out.End()
}
