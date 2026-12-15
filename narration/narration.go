// Package narration tells, as it happens, what Nina's domain models do and why (narration Part B, subject
// s-968cccb5, 2026-12-01): her trace rows, grouped into chains (a request and what came of it; a reading and
// what she concluded), each told in one or two plain sentences by a LOCAL model, with the rows and the rules
// it came from kept beside it. That link is the accountability: a sentence opens to its rules and rows.
//
// Source: the trace rows as her log keeps them, read as they are appended (Log.Subscribe):
//   - reasoning: a member's reply, with the rule that fired (its name and bindings), its line and status
//   - tick: the director's routing (tick-relay goal), its beats (tick-director), a question to it and its
//     answer (tick-question), a request it holds (tick-held), a card, an error
//   - surprise: something nobody expected: a reading, or what was heard in a conversation
//   - dialog tool (home_*): Nina's proposal, its source turn, and its outcome
//
// Dropped: the clock's beats with nothing fired (tick-relay status, tick-status), the world's settles and
// states, the dialog's other rows (the person's own words are not narrated).
//
// Model: the machine's Ollama only; nothing of the trace leaves the machine. Every domain's whole rule record
// (Script: the image's record) is the system prompt, given once and kept resident (the same prefix on every
// call: the model's cache keeps it); each chain's rows are the user turn. When chains come faster than the
// model tells them, the waiting ones are told together, as one batch, and the card says so: none is dropped.
package narration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nina-ai-dev/nina-live/internal/display"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Config is nina.yaml's narration: section.
type Config struct {
	Enabled bool  `yaml:"enabled"`  // the narration on this device at all (its switch then in her settings)
	On      *bool `yaml:"start_on"` // the switch's first position (default off: only the person switches it on; OpenRouter is paid, and a chain then leaves the device), before her settings change it
	// Provider: auto (local when Ollama has the model, else OpenRouter), local, openrouter, google (Gemma with the
	// person's own Gemini key). Default local: a chain leaves the device only where this device's own config says so
	Provider    string `yaml:"provider"`
	RemoteModel string `yaml:"remote_model"` // OpenRouter's (default openai/gpt-oss-20b)
	RemoteURL   string `yaml:"remote_url"`   // default https://openrouter.ai/api/v1
	Key         string `yaml:"key"`          // OpenRouter's key file (default: her tasks' OpenRouter key)
	GoogleModel string `yaml:"google_model"` // google's (default gemma-4-26b-a4b-it)
	GoogleURL   string `yaml:"google_url"`   // default https://generativelanguage.googleapis.com/v1beta
	GoogleKey   string `yaml:"google_key"`   // the Gemini key's file, read at each use
	URL         string `yaml:"url"`          // Ollama (default http://127.0.0.1:11434)
	Model       string `yaml:"model"`        // default gpt-oss:20b
	Think       string `yaml:"think"`        // the model's thinking: low, medium, high, true, false (default low)
	File        string `yaml:"file"`         // one line per chain (default narration.jsonl beside the log)
	Quiet       string `yaml:"quiet"`        // a chain ends after this long with no row (default 1.5s)
	Batch       int    `yaml:"batch"`        // chains waiting before they are told together (default 2)
	NumCtx      int    `yaml:"num_ctx"`      // the model's context (default 8192: the instructions, about 650 tokens, and a chain; 2.8k at 128 rooms). Past it Ollama cuts the prompt to about half without a word: speak tells the chain by its rows then
	Lang        string `yaml:"language"`     // her screens' card's language (unset: the card shows her English telling, no second call)
}

// Row is one trace row of a chain.
type Row struct {
	Seq    int64   `json:"seq"`
	At     float64 `json:"at"`
	Domain string  `json:"domain"`
	Kind   string  `json:"kind"`           // request, rule, route, director, question, held, surprise, card, error
	Rule   string  `json:"rule,omitempty"` // the rule that fired, with its bindings (light_on[L=l1])
	Status string  `json:"status,omitempty"`
	Text   string  `json:"text"`             // the row as the model reads it (on this device)
	Result string  `json:"result,omitempty"` // the recorded words of an unsuccessful outcome
	// a request's verb and device, and its other words (a timer's subject, a to-do, a message): those never
	// go to OpenRouter (Remote)
	Verb       string   `json:"verb,omitempty"`
	Device     string   `json:"device,omitempty"`
	private    []string // not kept in the file either
	localTrace string
	safeTrace  string
}

// Rule is a rule a chain's rows name, with its entry in its domain's script.
type Rule struct {
	Domain string `json:"domain"`
	Name   string `json:"name"`
	Entry  string `json:"entry"`
}

// Told is one narrated chain (or batch of chains): the card's item and the file's line.
type Told struct {
	At      float64 `json:"at"`       // the chain's first row
	End     float64 `json:"end"`      // its last row
	Told    float64 `json:"told"`     // when the sentence was ready
	Lag     float64 `json:"lag_s"`    // told - end: how far behind the narration runs
	ModelMS float64 `json:"model_ms"` // the model's time for it
	Text    string  `json:"text"`
	Shown   string  `json:"shown,omitempty"` // Text in the person's language, for her screens' card only (none: Text is shown)
	SeqFrom int64   `json:"seq_from"`
	SeqTo   int64   `json:"seq_to"`
	Chains  int     `json:"chains"`  // chains told in it (more than 1: a batch)
	Batched bool    `json:"batched"` // the model was behind: several chains told together
	Kind    string  `json:"kind"`    // request, refusal, doubt, held, surprise, reading
	Rows    []Row   `json:"rows"`
	Rules   []Rule  `json:"rules"`
	Model   string  `json:"model"`
	Where   string  `json:"where"` // here (this device's model), openrouter or google (the trace left the device)
	Err     string  `json:"error,omitempty"`
}

// Narrator follows the log and tells its chains.
type Narrator struct {
	Log     *nlog.Log
	Rules   func(domain string) string // a domain's script (Explainer.Rules: the image's record)
	Domains []string                   // the domains whose scripts are resident
	Emit    func(kind string, data map[string]any)
	Cfg     Config
	HTTP    *http.Client

	key        string // OpenRouter's, read from Cfg.Key at the start ("" none)
	refused    string // the Gemini key Google refused, and why (refusedWhy): not asked again until either changes
	refusedWhy string
	call       context.CancelFunc // google's call under way: narration switched off ends it
	set        Settings
	state      State
	mu         sync.Mutex
	open       []Row
	timer      *time.Timer
	gen        int // the open chain's: a quiet timer of an earlier chain closes nothing
	queue      [][]Row
	wake       chan struct{}
	history    []Told
	system     string
}

func (n *Narrator) defaults() {
	if n.Cfg.URL == "" {
		n.Cfg.URL = "http://127.0.0.1:11434"
	}
	if n.Cfg.Model == "" {
		n.Cfg.Model = "gpt-oss:20b"
	}
	if n.Cfg.Think == "" {
		n.Cfg.Think = "low"
	}
	if n.Cfg.RemoteModel == "" {
		n.Cfg.RemoteModel = "openai/gpt-oss-20b"
	}
	if n.Cfg.RemoteURL == "" {
		n.Cfg.RemoteURL = "https://openrouter.ai/api/v1"
	}
	if n.Cfg.GoogleModel == "" {
		n.Cfg.GoogleModel = "gemma-4-26b-a4b-it"
	}
	if n.Cfg.GoogleURL == "" {
		n.Cfg.GoogleURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	if n.Cfg.Batch <= 0 {
		n.Cfg.Batch = 2
	}
	if n.Cfg.NumCtx <= 0 {
		n.Cfg.NumCtx = 8192
	}
	if n.HTTP == nil {
		n.HTTP = &http.Client{Timeout: 5 * time.Minute}
	}
	n.wake = make(chan struct{}, 1)
}

func (n *Narrator) quiet() time.Duration {
	if d, err := time.ParseDuration(n.Cfg.Quiet); err == nil && d > 0 {
		return d
	}
	return 1500 * time.Millisecond
}

// Instructions is the narrator's doctrine, the whole of its system prompt (revisor's lean prompt v4, 2026-12-15,
// s-bc9a6dee steps/narration-prompt.md): no scripts resident; each chain carries its own moves, each once. The language
// is named only in the request's last line, so narration inside her loop stays English.
const Instructions = `You tell a person what their home's rules just did and why, as the home ("I…"), in one or two short plain sentences, in the language the request's last line names. Nothing else.

You get the moves behind the rows (each with its meaning in quotes, what it needs and what it leaves), then the chain's rows, oldest first. A row "fired N times" is one thing said of N things: say it once, with the count. Each rule row is marked:
- [did]: I acted; its line says "I …". Say it as done.
- [asked]: a command I sent, not yet confirmed. Say "I asked …", never that it is done.
- [noticed]: a state seen, or a scene passed on. It is never my deed: do not say I stopped, set, switched or checked anything for it.
- [refused], [failed], [doubted], [busy], [expired]: say it as that, with the reason its line gives; nothing changed.
Other rows: a request (Nina's proposal, the person's words, and how the home treated it), a route (a wish carried to a part of the home), a question and its answer, a held request, a surprise (only from the source in its brackets: from "conversation" it came up while talking, and is not a sensor's reading).

Be exact:
1. Say only what the rows show, and only the reasons the rows or the moves' meanings give.
2. "is stopped", "is already on", "nothing to do", "gets its wish" tell how a thing was: it was already so, and nothing changed.
3. Say things as a person would: never a move's or rule's name, a code like home_mode(night), an id like u2, or an underscore. Name things only as the rows name them, and group what repeats ("all six lamps").
4. An unsuccessful outcome is no sign that anything changed.

Examples (rows shortened):
Rows: route: home_mode(evening) to lights | [noticed] fired 6 times: The evening scene: the hall lamp gets its wish. | … | [noticed] fired 6 times: the hall lamp is off: nothing to dim. | …
Say: The home went into its evening scene; all six lamps were already off, so nothing changed.

Rows: [noticed] Nobody has been in the study for a while. | [did] I turn the study light off.
Say: Nobody had been in the study for a while, so I turned its light off.

Rows: request: Nina proposed "the dentist on Thursday at 9" (answered done) | [asked] I asked for this (sent, not yet confirmed): I put it on my calendar.
Say: At Nina's proposal I asked for the dentist on Thursday at 9 to go on my calendar; it is not confirmed yet.

Rows: request: Nina proposed "remove the team lunch" (answered refused) | [refused] That calendar is yours: I take only my own events off a calendar. You remove yours.
Say: I didn't remove the team lunch: it is on your calendar, and I take only my own events off.`

func (n *Narrator) systemPrompt() string {
	n.system = Instructions // no scripts resident: a chain's own moves go with it (tell)
	return n.system
}

// Run follows the log until ctx ends.
func (n *Narrator) Run(ctx context.Context) {
	n.defaults()
	if n.Cfg.Key != "" && n.remoteAllowed() { // the key is not even read where the config names no OpenRouter
		if k, err := tasks.Key("openrouter", n.Cfg.Key); err == nil {
			n.key = k
		}
	}
	n.systemPrompt()
	n.loadSettings(ctx)
	n.check(ctx) // warms the local model when it is the one
	go n.teller(ctx)
	evs := n.Log.Subscribe(4096)
	recheck := time.NewTicker(60 * time.Second) // Ollama started, a model pulled or removed: the switch follows
	defer recheck.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-recheck.C:
			n.check(ctx)
		case e, ok := <-evs:
			if !ok {
				return
			}
			if r, ok := rowOf(e); ok {
				n.add(r)
			}
		}
	}
}

// warm loads the local model with its instructions, before the first chain.
func (n *Narrator) warm(ctx context.Context) {
	st, _ := n.active()
	t0 := time.Now()
	_, err := n.speak(ctx, "Nothing has happened yet. Answer only: ready.")
	fmt.Fprintf(os.Stderr, "narration: %s warmed with %d chars resident in %.1fs (%v)\n", st.Model, len(n.system), time.Since(t0).Seconds(), err)
}

// rowOf is the trace row of a log event, if it is one the narration takes.
func rowOf(e nlog.Event) (Row, bool) {
	var d map[string]any
	if json.Unmarshal(e.Data, &d) != nil {
		return Row{}, false
	}
	s := func(k string) string { v, _ := d[k].(string); return v }
	r := Row{Seq: e.Seq, At: e.At}
	switch e.Stream {
	case "reasoning":
		r.Domain, r.Kind, r.Rule, r.Status = e.Key, "rule", s("rule"), s("status")
		if e.Kind == "error" && r.Status == "" {
			r.Status = "error"
		}
		line := firstNonEmpty(s("text"), s("line"))
		if r.unsuccessful() {
			if e.Kind == "error" {
				// With no separate result text, a protocol error's line is diagnostic.
				line = s("text")
			}
			line = display.Result(r.Status, line)
			r.Result = line
			if display.AdapterFailure(r.Status) && display.Diagnostics(r.Rule) {
				r.Rule, _, _ = strings.Cut(r.Rule, "[")
				if display.Diagnostics(r.Rule) {
					r.Rule = ""
				}
			}
		}
		move := ""
		if r.Rule != "" {
			base, binds, _ := strings.Cut(r.Rule, "[")
			move = " [" + label(r.Status, line) + "] by move " + strings.ReplaceAll(base, "_", " ")
			if binds != "" {
				move += " [" + binds
			}
		}
		r.Text = fmt.Sprintf("%s (%s%s)%s: %s", r.Domain, e.Kind, map[bool]string{true: ", " + r.Status, false: ""}[r.Status != ""], move, line)
		return r, true
	case "dialog":
		name, a := nlog.ToolProposal(d)
		if e.Kind != "tool" || name == "" {
			return r, false
		}
		args, _ := json.Marshal(a)
		res, _ := d["result"].(map[string]any)
		st, _ := res["status"].(string)
		ms, _ := d["ms"].(float64)
		r.At = e.At - ms/1000
		r.Domain, r.Kind, r.Status = strings.TrimPrefix(name, "home_"), "request", st
		r.localTrace, r.safeTrace = nlog.ToolTraceText(d, true), nlog.ToolTraceText(d, false)
		r.Verb, _ = a["intent"].(string)
		r.Device, _ = a["device"].(string)
		if r.unsuccessful() {
			text, _ := res["text"].(string)
			r.Result = display.Result(r.Status, text)
		}
		if display.AdapterFailure(r.Status) {
			if display.Diagnostics(string(args)) {
				args = nil
			}
			if display.Diagnostics(r.localTrace) {
				r.localTrace = r.safeTrace
			}
			if display.Diagnostics(r.Device) {
				r.Device = ""
			}
			if display.Diagnostics(r.Verb) {
				r.Verb = ""
			}
		}
		proposal := r.Domain
		if words := nlog.ToolArgsWords(r.Domain, a); len(args) > 0 && words != "" {
			proposal += ": " + words
		}
		r.Text = fmt.Sprintf("request: Nina proposed %s (answered %s)%s", proposal, st, r.localTrace)
		if words := nlog.ToolSourceWords(d); words != "" {
			r.private = append(r.private, words)
		}
		for k, v := range a {
			if x, ok := v.(string); ok && k != "intent" && k != "device" && len(strings.TrimSpace(x)) >= 2 {
				r.private = append(r.private, x)
			}
		}
		return r, true
	case "surprise":
		if e.Kind == "dropped" {
			return r, false // "dropped": the copy handed to the Metis loop's workspace, bookkeeping
		}
		r.Domain, r.Kind = e.Key, "surprise"
		r.Text = surpriseText(e.Key, d)
		return r, true
	case "tick":
		switch e.Kind {
		case "tick-relay":
			if d["what"] != "goal" {
				return r, false // the clock's status lines
			}
			r.Domain, r.Kind = "director", "route"
			r.Text = fmt.Sprintf("route: the director carried %v to %v", firstNonEmpty(fmt.Sprint(d["goal"]), fmt.Sprint(d["kind"])), d["domain"])
			return r, true
		case "tick-director":
			eff, _ := json.Marshal(d["effects"])
			if string(eff) == "null" || string(eff) == "[]" {
				return r, false // a beat that changed nothing
			}
			r.Domain, r.Kind = "director", "director"
			r.Text = fmt.Sprintf("director: on %v it concluded %s%s", d["arrival"], eff, map[bool]string{true: fmt.Sprintf(" (outcome %v)", d["outcome"]), false: ""}[d["outcome"] != nil])
			return r, true
		case "tick-question":
			r.Domain, r.Kind = fmt.Sprint(d["director"]), "question"
			if s("error") != "" {
				r.Kind, r.Result, r.Text = "error", display.Failed, display.Failed
				return r, true
			}
			b, _ := json.Marshal(d)
			r.Text = fmt.Sprintf("question to the director: %.400s", b)
			return r, true
		case "tick-held":
			// the move by its name as a move, and in the moves block with its meaning (r.Rule), never a bare word the
			// model takes for the thing ("music's something waits": revisor's narration-heldout.md row 2)
			r.Domain, r.Kind, r.Rule = s("domain"), "held", s("rule")
			base, _, _ := strings.Cut(r.Rule, "[")
			r.Text = fmt.Sprintf("held: %s's move %s waits (%s)", s("domain"), strings.ReplaceAll(base, "_", " "), s("why"))
			return r, true
		case "tick-error":
			r.Domain, r.Kind = s("domain"), "error"
			r.Result = display.Failed
			r.Text = r.Result
			return r, true
		}
	}
	return r, false
}

func (n *Narrator) add(r Row) {
	if _, on := n.active(); !on { // off, or no model here: nothing is told, nothing is sent
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if r.Kind == "request" && len(n.open) > 0 && !hasRequest(n.open) && r.At-n.open[len(n.open)-1].At > 0.2 {
		// a request starts its own chain (its rows were not yet open: it is logged when it is answered)
		n.closeLocked()
	}
	n.open = append(n.open, r)
	if n.timer != nil {
		n.timer.Stop()
	}
	n.gen++
	g := n.gen
	n.timer = time.AfterFunc(n.quiet(), func() {
		n.mu.Lock()
		if g == n.gen { // still the last row's timer: the quiet is real
			n.closeLocked()
		}
		n.mu.Unlock()
	})
}

func hasRequest(rs []Row) bool {
	for _, r := range rs {
		if r.Kind == "request" {
			return true
		}
	}
	return false
}

func (r Row) unsuccessful() bool {
	return r.Kind == "error" || display.Unsuccessful(r.Status)
}

func hasUnsuccessfulOutcome(rows []Row) bool {
	return slices.ContainsFunc(rows, Row.unsuccessful)
}

func (n *Narrator) closeLocked() {
	if len(n.open) == 0 {
		return
	}
	ch := n.open
	n.open = nil
	sort.SliceStable(ch, func(i, j int) bool { return ch[i].At < ch[j].At })
	n.queue = append(n.queue, ch)
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

// teller tells the queued chains, one call at a time; when several wait, together.
func (n *Narrator) teller(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-n.wake:
		}
		for {
			n.mu.Lock()
			if len(n.queue) == 0 {
				n.mu.Unlock()
				break
			}
			var batch [][]Row
			if len(n.queue) >= n.Cfg.Batch && !hasUnsuccessfulOutcome(n.queue[0]) {
				// together, as many waiting chains as fit one prompt (MaxRows rows); the rest wait for the next
				// call, in order: none is dropped, none is cut by the model's context
				k, rows := 0, 0
				for k < len(n.queue) && (k == 0 || rows+len(n.queue[k]) <= MaxRows && !hasUnsuccessfulOutcome(n.queue[k])) {
					rows += len(n.queue[k])
					k++
				}
				batch, n.queue = n.queue[:k], n.queue[k:]
			} else {
				batch, n.queue = n.queue[:1], n.queue[1:]
			}
			n.mu.Unlock()
			n.tell(ctx, batch)
		}
	}
}

// MaxRows: the rows of chains told together in one call (a night scene is about 45; the scripts and this many
// rows stay well inside the model's context: 13k + about 8k tokens of 32k).
const MaxRows = 240

// told is a chain's (or some chains') Told, before anybody tells it.
func (n *Narrator) told(chains [][]Row, rows []Row) Told {
	t := Told{At: rows[0].At, End: rows[len(rows)-1].At, SeqFrom: rows[0].Seq, SeqTo: rows[0].Seq, Chains: len(chains),
		Batched: len(chains) > 1, Rows: rows, Rules: n.rulesOf(rows), Kind: kindOf(rows), Where: "here"}
	for _, r := range rows {
		if r.Seq < t.SeqFrom {
			t.SeqFrom = r.Seq
		}
		if r.Seq > t.SeqTo {
			t.SeqTo = r.Seq
		}
	}
	return t
}

// itself makes t its rows' own words: nobody told it, nothing is lost and nothing made up. They are the device's full
// rows (not what Remote lets out), and a command that is only sent still says so.
func (t *Told) itself() {
	var ls []string
	for _, r := range asked(append([]Row(nil), t.Rows...)) {
		ls = append(ls, firstNonEmpty(r.Result, r.Text))
	}
	t.Text, t.Model = strings.Join(ls, " · "), ""
}

func (n *Narrator) tell(ctx context.Context, chains [][]Row) {
	var rows []Row
	for _, c := range chains {
		rows = append(rows, c...)
	}
	t := n.told(chains, rows)
	st, on := n.active()
	if !on { // switched off while it waited
		return
	}
	if hasUnsuccessfulOutcome(rows) {
		t.itself()
		t.Told = float64(time.Now().UnixNano()) / 1e9
		t.Lag = t.Told - t.End
		n.publish(t)
		return
	}
	t.Model, t.Where = st.Model, "here"
	leaves := st.Using == OpenRouter || st.Using == Google
	if leaves {
		t.Where = st.Using
		// OpenRouter (a paid third party): only the verbs, the domains and the rules' lines, none of the person's words.
		// Google (Gemma with the person's own key): the rows as the local model reads them, the rooms' and the rules' own
		// words too (the user, 2026-12-05: the filter left Gemma "r1" for the bedroom and made its sentences wrong)
		if st.Using == OpenRouter {
			rows = Remote(rows)
		} else {
			rows = append([]Row(nil), rows...)
			for i := range rows {
				r := &rows[i]
				r.Text = strings.TrimSuffix(r.Text, r.localTrace) + r.safeTrace
			}
		}
	}
	var u strings.Builder
	if moves := n.rulesOf(thin(t.Rows)); len(moves) > 0 { // no scripts resident anywhere: the moves of the rows the model reads, each once
		u.WriteString("The moves that fired in this chain, with their meanings:\n")
		for _, r := range moves {
			fmt.Fprintf(&u, "- %s: %s\n", r.Domain, firstNonEmpty(r.Entry, r.Name))
		}
		u.WriteString("\n")
	}
	if len(chains) > 1 {
		fmt.Fprintf(&u, "%d chains came close together; tell them together, in order, in at most three sentences.\n\n", len(chains))
	}
	u.WriteString("The chain's rows, oldest first (a move that fired many times is one line, with each of its lines):\n")
	for _, g := range grouped(rows) {
		u.WriteString(g + "\n")
	}
	// English always: her voice ("why?") and the record read it, and the voice speaks it in the person's own language
	// itself (the user, 2026-12-15: Nina is English inside); her screens' card gets its own rendering (Shown)
	u.WriteString("\nTell this chain to the person in English, in one or two sentences.")
	t0 := time.Now()
	var text string
	var err error
	switch st.Using {
	case OpenRouter:
		c, cancel := context.WithTimeout(ctx, 60*time.Second)
		text, err = n.speakRemote(c, st.Model, Instructions, u.String())
		cancel()
	case Google:
		var sent bool
		c, cancel := context.WithCancel(ctx)
		if beforeCall != nil {
			beforeCall()
		}
		n.mu.Lock()
		if !n.set.On || n.set.Provider != Google { // switched off, or away from Google, since it was looked at
			n.mu.Unlock()
			cancel()
			return
		}
		n.call = cancel // from here on a switch ends the call
		n.mu.Unlock()
		if text, sent, err = n.speakGoogle(c, st.Model, Instructions, u.String()); !sent {
			t.Where = "here" // nothing left the device
		}
		n.mu.Lock()
		n.call = nil
		n.mu.Unlock()
		cancel()
		// switched off meanwhile, or away from Google: a late answer is not shown. The person's switch only: a refusal
		// of this very call makes Google unavailable (check), and this chain is still told, as its rows
		n.mu.Lock()
		off := !n.set.On || n.set.Provider != Google
		n.mu.Unlock()
		if off {
			return
		}
	default:
		text, err = n.speak(ctx, u.String())
	}
	// Google unavailable (a 503, a refusal, no answer): told on this machine when its model is there, nothing leaving
	// it, so the narration keeps going (the user, 2026-12-05: Gemma answered 503 all morning and her card showed only
	// rows). The failure stays in the record.
	if st.Using == Google && strings.TrimSpace(text) == "" && err != nil && n.Status().LocalThere {
		if lt, lerr := n.speak(ctx, u.String()); lerr == nil && strings.TrimSpace(lt) != "" {
			text, t.Model, t.Where = lt, n.localModel(), "here"
			err = fmt.Errorf("%v: told on this machine instead", err)
		}
	}
	t.ModelMS = float64(time.Since(t0).Microseconds()) / 1000
	t.Told = float64(time.Now().UnixNano()) / 1e9
	t.Lag = t.Told - t.End
	t.Text = strings.TrimSpace(text)
	if err != nil {
		t.Err = err.Error()
	}
	if t.Text == "" { // no model: the rows themselves, so nothing is lost
		t.itself()
	} else if n.localized() { // the card reaches the person with no voice between: in their language
		if shown, err := n.render(ctx, st, t.Text); err == nil {
			t.Shown = strings.TrimSpace(shown)
		} else {
			n.diagnostic("narration shown", err.Error()) // the card shows the English
		}
	}
	n.publish(t)
}

// localized: her screens' card has a language of its own (the config's narration language; unset, the card shows
// her English telling). No language is detected in Go, and a turn's transcript names none.
func (n *Narrator) localized() bool {
	return n.Cfg.Lang != ""
}

// Render is the system prompt of the card's rendering: the English line in the person's language, nothing added.
const Render = `You render one line, told by a home to the person who lives in it, in %s. Keep its meaning, every name, number,
device and room as it is, and its person ("I" is the home). Add nothing and leave nothing out. Answer with the line only.`

// render: the told line in the card's language, by the model that told it (nothing leaves this machine that the
// telling did not already send).
func (n *Narrator) render(ctx context.Context, st State, text string) (string, error) {
	system := fmt.Sprintf(Render, strings.TrimSpace(n.Cfg.Lang))
	switch st.Using { // each call ends with its client's own timeout (n.HTTP)
	case OpenRouter:
		return n.speakRemote(ctx, st.Model, system, text)
	case Google:
		out, _, err := n.speakGoogle(ctx, st.Model, system, text)
		return out, err
	}
	return n.speakSys(ctx, system, text)
}

// grouped: the rows as the model reads them, a move that fired three times or more in a domain as one line
// with each of its lines (a night scene's 13 lights: one line, not 13), at the place of its first firing.
func grouped(rows []Row) []string {
	rows = asked(thin(rows))
	type key struct{ dom, base string }
	count := map[key]int{}
	for _, r := range rows {
		if r.Rule != "" {
			base, _, _ := strings.Cut(r.Rule, "[")
			count[key{r.Domain, base}]++
		}
	}
	var out []string
	done := map[key]bool{}
	for _, r := range rows {
		hm := time.Unix(int64(r.At), 0).Format("15:04:05")
		if r.Rule == "" {
			out = append(out, hm+" "+r.Text)
			continue
		}
		base, _, _ := strings.Cut(r.Rule, "[")
		k := key{r.Domain, base}
		if count[k] < 3 {
			out = append(out, hm+" "+r.Text)
			continue
		}
		if done[k] {
			continue
		}
		done[k] = true
		var lines []string
		for _, x := range rows {
			if xb, _, _ := strings.Cut(x.Rule, "["); x.Domain == r.Domain && xb == base {
				_, t, _ := strings.Cut(x.Text, ": ")
				lines = append(lines, t)
			}
		}
		_, line, _ := strings.Cut(r.Text, ": ")
		out = append(out, fmt.Sprintf("%s %s: move %s [%s] fired %d times: %s", hm, r.Domain, strings.ReplaceAll(base, "_", " "), label(r.Status, line), count[k], strings.Join(lines, " | ")))
	}
	return out
}

// did: a rule's line in the first person is something the home did ("I turn the hall light off"); any other
// line is a state it saw or passed on ("the desk lamp was already off", "the night scene: X gets its wish").
// The catalog's own convention for its lines.
func did(line string) bool {
	return firstPerson.MatchString(line)
}

// notDone are the statuses of an act the home did not do, whatever its line says ("I can't turn the living
// room light on: it does not answer." is a refusal, not a deed).
var notDone = map[string]bool{"refused": true, "failed": true, "doubted": true, "busy": true, "expired": true, "cancelled": true}

// label is how the model reads a rule row: did (the home acted: a first-person line with no refusing status),
// its status when it is one of notDone (refused, failed…), or noticed (a state it saw or passed on).
func label(status, line string) string {
	switch {
	case notDone[status]:
		return status
	case status == "done": // a command answered done is sent to the device, not yet seen there
		return "asked"
	case did(line):
		return "did"
	}
	return "noticed"
}

// firstPerson: "I turn…" at the start of the line or of a clause ("Nobody has been in the hall for a while:
// I turn the hall light off.")
var firstPerson = regexp.MustCompile(`(^|[:;.,] )I(['’]|\s)`)

// thin is the rows the model reads (the card keeps them all): a noticed row whose thing (its rule's first
// binding) a later row of the same domain speaks of is left out, as a step that row completes (a scene passed
// on to a light, then what the light did with it); the director's routes of one wish are one line. Measured
// 2026-12-01: with every row, gpt-oss:20b (low) told "the night scene: X gets its wish" as X switched.
func thin(rows []Row) []Row {
	// the thing a row is about: its rule's first binding, name and value (L=l1), never a value alone
	first := func(r Row) string {
		_, b, ok := strings.Cut(r.Rule, "[")
		if !ok {
			return ""
		}
		b, _, _ = strings.Cut(strings.TrimSuffix(b, "]"), ",")
		if !strings.Contains(b, "=") {
			return ""
		}
		return b
	}
	var out, routes []Row
	for i, r := range rows {
		if r.Kind == "route" {
			routes = append(routes, r)
			continue
		}
		// only a plain noticed rule row: never a refusal (or any status), a surprise, a held request, an error, or
		// something the home did
		if fb := first(r); r.Kind == "rule" && r.Status == "" && fb != "" && strings.Contains(r.Text, "[noticed]") {
			later := false
			for _, x := range rows[i+1:] {
				if x.Domain == r.Domain && first(x) == fb {
					later = true
					break
				}
			}
			if later {
				continue
			}
		}
		out = append(out, r)
	}
	if len(routes) > 0 {
		goal, _, _ := strings.Cut(strings.TrimPrefix(routes[0].Text, "route: the director carried "), " to ")
		var to []string
		for _, x := range routes {
			_, d, _ := strings.Cut(strings.TrimPrefix(x.Text, "route: the director carried "), " to ")
			to = append(to, d)
		}
		at := 0
		if len(out) > 0 && out[0].Kind == "request" {
			at = 1
		}
		r := routes[0]
		r.Text = "route: the director carried " + goal + " to " + strings.Join(to, ", ")
		out = append(out[:at], append([]Row{r}, out[at:]...)...)
	}
	return out
}

// rulesOf: the rules the rows name, each once, in order, with their entries.
func (n *Narrator) rulesOf(rows []Row) []Rule {
	var out []Rule
	seen := map[string]bool{}
	scripts := map[string][]string{}
	for _, r := range rows {
		if r.Rule == "" {
			continue
		}
		base, _, _ := strings.Cut(r.Rule, "[")
		k := r.Domain + "/" + base
		if seen[k] {
			continue
		}
		seen[k] = true
		if scripts[r.Domain] == nil {
			scripts[r.Domain] = strings.Split(n.Rules(r.Domain), "\n")
		}
		entry := ""
		w := strings.ReplaceAll(base, "_", " ")
		for _, l := range scripts[r.Domain] {
			t := strings.TrimSpace(l)
			if strings.HasPrefix(t, "- move "+w+":") || strings.HasPrefix(t, "- move "+w+" (") || strings.HasPrefix(t, "- move "+w+",") {
				entry = strings.TrimPrefix(t, "- ")
				break
			}
		}
		out = append(out, Rule{Domain: r.Domain, Name: base, Entry: entry})
	}
	return out
}

// kindOf: what the chain is, for the card (a refusal, a doubt, a held request and a surprise said as such).
func kindOf(rows []Row) string {
	k := "reading"
	for _, r := range rows {
		switch {
		case r.Kind == "surprise":
			return "surprise"
		case r.Kind == "held":
			k = "held"
		case r.unsuccessful():
			if k != "held" {
				k = "refusal"
			}
		case r.Kind == "request" && k == "reading":
			k = "request"
		}
	}
	return k
}

// History is the chains told last (newest last): her explanation of "why?" reads one that covers the act asked about
// before asking a model (core's Readings).
func (n *Narrator) History() []Told {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]Told(nil), n.history...)
}

func (n *Narrator) publish(t Told) {
	n.mu.Lock()
	n.history = append(n.history, t)
	if len(n.history) > 12 {
		n.history = n.history[len(n.history)-12:]
	}
	hist := append([]Told(nil), n.history...)
	n.mu.Unlock()
	if n.Cfg.File != "" {
		n.keep(t)
	}
	if n.Emit != nil {
		st := n.Status()
		b, _ := json.Marshal(map[string]any{"item": t, "history": hist, "state": st, "model": st.Model, "resident_chars": st.ResidentChars})
		var m map[string]any
		json.Unmarshal(b, &m)
		n.Emit("narration", m)
	}
}

func (n *Narrator) diagnostic(operation, message string) {
	n.Log.Diagnostic(float64(time.Now().UnixNano())/1e9, "narration", operation, message)
}

// speak is one turn on Ollama's chat: the resident scripts as the system message (the same prefix every
// time: Ollama keeps its cache), the chain as the user's; kept loaded.
// cutBytes: the most bytes a token of her rows takes (measured 4.7 on qwen3:4b; English runs 3.5-5): a prompt that
// evaluated to fewer tokens than its bytes over this was cut.
const cutBytes = 6

func (n *Narrator) speak(ctx context.Context, user string) (string, error) {
	return n.speakSys(ctx, n.system, user)
}

// speakSys: speak with a system prompt of its own (the card's rendering).
func (n *Narrator) speakSys(ctx context.Context, system, user string) (string, error) {
	if !loopback(n.Cfg.URL) { // local means this machine: no other host gets the trace
		n.diagnostic("ollama address", n.Cfg.URL)
		return "", fmt.Errorf("narration: the configured address is not this machine")
	}
	model := n.localModel()
	// thinking: gpt-oss's "low" (measured 2026-12-01 on a night scene, 13k tokens resident: 0.7 s warm, 60
	// tokens); this machine's qwen3:4b is the thinking build, which writes its thinking into the answer when
	// told not to think and thought 2,500 tokens (33 s) without an answer when let
	var think any = n.Cfg.Think
	switch n.Cfg.Think {
	case "true":
		think = true
	case "false":
		think = false
	}
	body, _ := json.Marshal(map[string]any{"model": model, "stream": true, "think": think, "keep_alive": "60m",
		"options":  map[string]any{"num_ctx": n.Cfg.NumCtx, "temperature": 0.2, "num_predict": 2000},
		"messages": []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": user}}})
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(n.Cfg.URL, "/")+"/api/chat", bytes.NewReader(body))
	if err != nil {
		n.diagnostic("ollama request", err.Error())
		return "", fmt.Errorf("ollama: the model did not answer")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.HTTP.Do(req)
	if err != nil {
		n.diagnostic("ollama request", err.Error())
		return "", fmt.Errorf("ollama: the model did not answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			n.diagnostic("ollama response", err.Error())
		}
		n.diagnostic("ollama HTTP", resp.Status+": "+string(body))
		return "", fmt.Errorf("ollama: HTTP %d", resp.StatusCode)
	}
	var out strings.Builder
	done, reason, kept := false, "", 0
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var ch struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Done       bool   `json:"done"`
			DoneReason string `json:"done_reason"`
			Error      string `json:"error"`
			PromptEval int    `json:"prompt_eval_count"`
		}
		if json.Unmarshal(sc.Bytes(), &ch) != nil {
			continue
		}
		if ch.Error != "" {
			n.diagnostic("ollama response", ch.Error)
			return "", fmt.Errorf("ollama: the model returned an error")
		}
		out.WriteString(ch.Message.Content)
		if ch.Done {
			done, reason, kept = true, ch.DoneReason, ch.PromptEval
		}
	}
	if err := sc.Err(); err != nil {
		n.diagnostic("ollama response", err.Error())
		return "", fmt.Errorf("ollama: the answer could not be read")
	}
	// a cut answer is not told as if whole: the card then shows the rows themselves
	if !done {
		return "", fmt.Errorf("ollama: the answer ended before it was done")
	}
	if reason == "length" {
		return "", fmt.Errorf("ollama: the answer reached its token limit")
	}
	// a prompt longer than num_ctx is cut by Ollama without a word: it keeps about half of the context (0.40.14:
	// 4098 of 8192, 514 of 1024) and answers from what is left, so every answer is wrong. The tokens it evaluated
	// (cached ones too) are what it kept; English rows run 4-5 bytes a token, so fewer than one a 6 bytes of what was
	// sent means it got less than all of it: the chain is told by its rows, and the cut is logged
	if sent := len(system) + len(user); kept > 0 && kept*cutBytes < sent {
		n.diagnostic("ollama prompt cut", fmt.Sprintf("kept %d tokens of a %d-byte prompt (num_ctx %d)", kept, sent, n.Cfg.NumCtx))
		return "", fmt.Errorf("ollama: the prompt was cut to %d tokens (num_ctx %d): told by its rows", kept, n.Cfg.NumCtx)
	}
	return stripThink(out.String()), nil
}

func stripThink(s string) string {
	for {
		i := strings.Index(s, "<think>")
		if i < 0 {
			return s
		}
		j := strings.Index(s[i:], "</think>")
		if j < 0 {
			return s[:i]
		}
		s = s[:i] + s[i+j+len("</think>"):]
	}
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

// FileMax: narration.jsonl's size before it is moved to narration.jsonl.1 (the one before it is gone): what
// people asked is in it (the home tool calls' arguments), so it is the owner's only (0600) and kept short.
const FileMax = 4 << 20

func (n *Narrator) keep(t Told) {
	if st, err := os.Stat(n.Cfg.File); err == nil && st.Size() > FileMax {
		os.Rename(n.Cfg.File, n.Cfg.File+".1")
	}
	f, err := os.OpenFile(n.Cfg.File, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Chmod(0o600) // a file made before (0644) is the owner's from now on
	b, _ := json.Marshal(t)
	f.Write(append(b, '\n'))
}

func (n *Narrator) localModel() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return firstNonEmpty(n.set.Local, n.Cfg.Model)
}

// loopback: the URL is this machine's (127.0.0.0/8, ::1, localhost).
func loopback(u string) bool {
	x, err := url.Parse(u)
	if err != nil {
		return false
	}
	h := x.Hostname()
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// homeLines are the domains whose lines say only what the home's own map names (its rooms and devices). Any other
// domain's line may hold a person's words (what a timer is for, an item of a list), long after the request that said
// them: taking out the words known is not enough. A domain not here keeps its lines on the device.
var homeLines = map[string]bool{"devices": true, "lights": true, "air": true, "comfort": true, "scenes": true, "glow": true}

var (
	plainVerb   = regexp.MustCompile(`^[A-Z_]{1,24}$`)
	plainDomain = regexp.MustCompile(`^[a-z_]{1,24}$`)
)

// Remote is the rows as they may leave the device (to OpenRouter): a request as its domain, verb and status; a rule
// as its name, status and, for homeLines only, its line; the director's routes and beats; of anything else, only
// that it was and whose. No argument of a request leaves, not its device either: the model wrote it, from the
// person's words.
func Remote(rows []Row) []Row {
	var private []string // the words a request of these rows said: taken out of what is left, too (the longest first)
	for _, r := range rows {
		private = append(private, r.private...)
	}
	sort.Slice(private, func(i, j int) bool { return len(private[i]) > len(private[j]) })
	out := make([]Row, len(rows))
	for i, r := range rows {
		dom := r.Domain
		if !plainDomain.MatchString(dom) {
			dom = "something"
		}
		switch {
		case r.Kind == "request":
			verb := r.Verb
			if !plainVerb.MatchString(verb) {
				verb = "something"
			}
			r.Text = "request: Nina proposed " + dom + " " + verb + " (answered " + r.Status + ")" + r.safeTrace
		case r.Kind == "rule" && homeLines[r.Domain], r.Kind == "route", r.Kind == "director":
			for _, p := range private {
				r.Text = strings.ReplaceAll(r.Text, p, "[their words]")
			}
		case r.Kind == "rule" && r.Rule != "":
			head, _, _ := strings.Cut(r.Text, ": ")
			r.Text = head + ": (its words stay on the device)"
		case r.Kind == "rule":
			r.Text = dom + ": (its words stay on the device)"
		default:
			r.Text = r.Kind + " (" + dom + ")"
		}
		r.Domain, r.Device, r.Result, r.private = dom, "", "", nil
		out[i] = r
	}
	return out
}

// asked is the rows as the model reads them, a command sent written as one: "I turn the hall light on."
// becomes "I asked for this (sent, not yet confirmed): turn the hall light on." The model followed the line's
// "I turn…" over its [asked] mark (measured, 2026-12-01). The card keeps the line as the rule said it.
// A request a command answered is sent, not done: "(answered done)" was told as "which will start" (measured on
// the rig with a unit that ignores commands, 2026-12-01).
func asked(rows []Row) []Row {
	sent := map[string]bool{} // domains with a command sent in this chain
	for _, r := range rows {
		if strings.Contains(r.Text, "[asked]") {
			sent[r.Domain] = true
		}
	}
	out := make([]Row, len(rows))
	for i, r := range rows {
		if strings.Contains(r.Text, "[asked]") {
			if head, line, ok := strings.Cut(r.Text, "]: I "); ok {
				r.Text = head + "]: I asked for this (sent to the device, not yet confirmed): " + line
			} else if head, line, ok := strings.Cut(r.Text, "]: "); ok { // a line not in the first person ("Something you like now: jazz radio."): revisor's held-out set, 2026-12-15
				r.Text = head + "]: I asked for this (sent to the device, not yet confirmed): " + line
			}
		}
		if r.Kind == "request" && r.Status == "done" && sent[r.Domain] {
			r.Text = strings.Replace(r.Text, "(answered done)", "(answered: sent to the device, not confirmed that it did it)", 1)
		}
		out[i] = r
	}
	return out
}

// surpriseText is a surprise in words. The world's ({key, kind, why}) is an effect a command should have had and
// no reading showed (the conversation's has the same fields, what was heard against what she believed: not that): its kind ("probabilistic", the expectation's) was told as "I received a probabilistic
// reading that it was on" (measured, 2026-12-01), so it is left out, and what it means is said.
func surpriseText(src string, d map[string]any) string {
	key, _ := d["key"].(string)
	why, _ := d["why"].(string)
	if src == "world" && key != "" && why != "" {
		return fmt.Sprintf("surprise (%s): %s did not change as expected (%s). No reading confirms the device did it: it may not have.", src, key, why)
	}
	if key != "" && why != "" { // another's (the conversation's: what was heard against what she believed)
		return fmt.Sprintf("surprise (%s): about %s: %s", src, key, why)
	}
	m := map[string]any{}
	for k, v := range d {
		if k != "kind" {
			m[k] = v
		}
	}
	b, _ := json.Marshal(m)
	return fmt.Sprintf("surprise (%s): %.400s", src, b)
}
