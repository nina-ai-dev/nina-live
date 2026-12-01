// Package explain is Nina explaining herself (the user, 2026-11-24): when the domains work together
// there will be inconsistencies, and the way to use them is to narrate the inference trace. The
// trace is what happened, from the log: each domain's lines (what a rule said when it fired), the
// director's routing between domains, the person's requests, the world's surprises, the tasks. The
// scripts are the Metis sources of the domains in the trace, each rule with its %% comment (its
// meaning) and what it takes and leaves. A model reads both and narrates the chain: what started
// it, which domain concluded what, how it was carried to the next, what was done; where the domains
// disagreed or something did not fit, what is not understood.
//
// Two intents, as Metis has them (the user, 2026-11-24): NARRATE, the trace told with the rules'
// comments (the REPL's and the loop's narrate): the last minutes, or, for "why did you do that?",
// the closest term in the trace and the chain that led to it; SURPRISES, the workspace's surprise
// channel (.metis/surprises/, workspace.go): what surprised the home and where the loop is with it.
package explain

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// Explainer narrates the trace.
type Explainer struct {
	Log  *nlog.Log
	Root string // the catalog (its domains' sources: read when Rules has none)
	// Rules is a domain's rules as the runtime reads them from its loaded image (metishome Service.Script: each
	// move's %% meaning, what it needs and leaves): a plugin shipped precompiled, or the tablet's image without
	// its sources, is explained as one built here (2026-11-28). nil, or "": the sources under Root.
	Rules   func(domain string) string
	Ask     func(ctx context.Context, system, prompt string) (string, error)
	Persona string     // Nina's character, before the narrator's instructions
	WS      *Workspace // the Metis loop's workspace (.metis): where surprises are dropped for the loop
	Now     func() float64
}

const System = `You explain what Nina's home did and why, from its rules and its trace.

The rules are Metis rules, grouped by domain: each has a name, its meaning (the comment, which is also the line the home says when it fires), and what it takes and leaves (before ⊸ after; a $ marks what it only reads). The director routes one domain's wish to another.

The trace lists what happened, oldest first: the person's requests (call), each domain's lines (what a rule said when it fired), the director's routing (route), the world's surprises (surprise), the tasks (task).

Explain the chain in the order it happened: what started it (a request, a reading, the clock), which domain concluded what, how the director carried it to another domain, what was done in the end. Where domains disagreed, a rule refused, or something surprised the home, say so plainly, and say what is not understood. Never invent a step the trace does not show; if the trace is too thin to answer, say what is missing.

Speak to the person: two to five short sentences, in the language of their question, in Nina's voice. No lists, no markup, no rule names with underscores (say what the rule does).`

// Line is one trace line.
type Line struct {
	At     float64
	Domain string
	Text   string
	Act    bool   // something the home did (a domain's result or event) or was asked (a call)
	Rule   string // the rule that fired, as the member named it (light_on[L=l1]); "" none or an older log
	Seq    int64  // the log's seq of the row
	Call   bool   // a request (the person's, or a task's)

	end  float64 // a request: when it was answered (At: when it was made)
	what string  // a request: its tool and arguments, as JSON
}

// pendingFor: how long after a request that was answered pending its outcome is still taken as its own.
const pendingFor = 120

// callKey is a request's tool and arguments: the same in the dialog's row and in the call stream's.
func callKey(tool string, args any) string {
	b, _ := json.Marshal(args)
	return tool + " " + string(b)
}

// Trace is what happened since `since` (world time) and up to now, as lines in the order they happened, and
// the domains it touched. The log is read from the window's first row (Log.SeqAt), not from its beginning.
// The person's requests are the dialog's home tool calls (every one, refused too, at the time it was made);
// the call stream (the habits' record: the calls that were done, written after them) only where the dialog
// has none (a task's call).
func (x *Explainer) Trace(ctx context.Context, since float64) ([]Line, []string, error) {
	var out, calls []Line
	doms := map[string]bool{}
	now := x.now()
	from, err := x.Log.SeqAt(ctx, since)
	if err != nil {
		return nil, nil, err
	}
	err = x.Log.Read(ctx, from, func(e nlog.Event) error {
		if e.At < since || e.At > now {
			return nil
		}
		if e.Stream == "dialog" && e.Kind != "tool" {
			return nil
		}
		var d map[string]any
		json.Unmarshal(e.Data, &d)
		s := func(k string) string { v, _ := d[k].(string); return v }
		switch e.Stream {
		case "reasoning":
			dom := e.Key
			if dom == "" {
				dom = "home"
			}
			doms[dom] = true
			text := fmt.Sprintf("%s (%s): %s", dom, e.Kind, firstNonEmpty(s("line"), s("text")))
			if r := s("rule"); r != "" { // in words, as its entry under the rules that fired says it ("move light on")
				base, _, _ := strings.Cut(r, "[")
				text = fmt.Sprintf("%s (%s, by move %s): %s", dom, e.Kind, strings.ReplaceAll(base, "_", " "), firstNonEmpty(s("line"), s("text")))
			}
			out = append(out, Line{At: e.At, Domain: dom, Text: text, Act: e.Kind == "result" || e.Kind == "event", Rule: s("rule"), Seq: e.Seq})
		case "dialog": // a tool the voice called: the person's request, when it is the home's
			name := s("name")
			if !strings.HasPrefix(name, "home_") {
				return nil
			}
			args, _ := json.Marshal(d["args"])
			ms, _ := d["ms"].(float64)
			res, _ := d["result"].(map[string]any)
			st, _ := res["status"].(string)
			dom := strings.TrimPrefix(name, "home_")
			doms[dom] = true
			out = append(out, Line{At: e.At - ms/1000, Domain: dom, Text: fmt.Sprintf("call: the person asked %s %s (answered %s)", name, args, st), Act: true, Seq: e.Seq, Call: true,
				end: e.At, what: callKey(name, d["args"])})
			if st == "pending" {
				out[len(out)-1].end = e.At + pendingFor
			}
		case "call":
			args, _ := json.Marshal(d["args"])
			calls = append(calls, Line{At: e.At, Domain: e.Kind, Text: fmt.Sprintf("call: the person asked %s %s", s("tool"), args), Act: true, Seq: e.Seq, Call: true,
				end: e.At, what: callKey(s("tool"), d["args"])})
		case "tick":
			if e.Kind == "tick-relay" && d["what"] == "goal" {
				doms["director"] = true
				out = append(out, Line{At: e.At, Domain: "director", Text: fmt.Sprintf("route: the director carried %v to %v", firstNonEmpty(fmt.Sprint(d["goal"]), fmt.Sprint(d["kind"]), fmt.Sprint(d["lines"])), d["domain"]), Seq: e.Seq})
			}
		case "surprise":
			doms[e.Key] = true
			b, _ := json.Marshal(d)
			out = append(out, Line{At: e.At, Domain: e.Key, Text: fmt.Sprintf("surprise (%s): %s", e.Key, b), Seq: e.Seq})
		case "task":
			switch e.Kind {
			case "created", "done", "steer", "followup":
				b, _ := json.Marshal(d)
				out = append(out, Line{At: e.At, Domain: "task", Text: fmt.Sprintf("task %s: %.300s", e.Kind, b), Act: e.Kind == "done", Seq: e.Seq})
			}
		case "habits":
			b, _ := json.Marshal(d)
			out = append(out, Line{At: e.At, Domain: "habits", Text: fmt.Sprintf("habits %s: %.300s", e.Kind, b), Seq: e.Seq})
		}
		return nil
	}, "reasoning", "call", "tick", "surprise", "task", "habits", "dialog")
	// a done call is in both streams when the voice made it: the same tool and arguments, logged by the rules while the
	// dialog waited. Each dialog row stands for one such call; any other call is a request of its own (a task's).
	used := map[int]bool{}
	voiced := len(out)
	for _, c := range calls {
		dup := false
		for i, l := range out[:voiced] {
			if !used[i] && l.Call && l.what == c.what && c.At >= l.At-1 && c.At <= l.end+1 {
				used[i], dup = true, true
				break
			}
		}
		if !dup {
			doms[c.Domain] = true
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	var ds []string
	for d := range doms {
		ds = append(ds, d)
	}
	sort.Strings(ds)
	return out, ds, err
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" && x != "<nil>" {
			return x
		}
	}
	return ""
}

var (
	ruleRe    = regexp.MustCompile(`^\s*([a-z_][a-z0-9_]*)\s*\[[^\]]*\]\s*:\s*(.+?)\s*\.\s*$`)
	includeRe = regexp.MustCompile(`^include\s+"([^"]+)"`)
)

// Script is a domain's rules: name, meaning, before ⊸ after; its included bases too (the taste's
// lifted rules, the director's base), each file once.
func (x *Explainer) Script(domain string) string {
	if x.Rules != nil { // the runtime's own reading of what runs: its image's record, as a binary's DWARF
		if s := x.Rules(domain); s != "" {
			return "## " + domain + "\n" + s + "\n"
		}
	}
	dir := filepath.Join(x.Root, "domains", domain)
	main := filepath.Join(dir, domain+".llp")
	if domain == "director" {
		main = filepath.Join(dir, "director.llp")
	}
	var b strings.Builder
	seen := map[string]bool{}
	var read func(path string)
	read = func(path string) {
		if seen[path] {
			return
		}
		seen[path] = true
		src, err := os.ReadFile(path)
		if err != nil {
			return
		}
		doc := ""
		for _, l := range strings.Split(string(src), "\n") {
			t := strings.TrimSpace(l)
			if m := includeRe.FindStringSubmatch(t); m != nil {
				inc := filepath.Join(filepath.Dir(path), m[1])
				if !strings.Contains(inc, "shared") && !strings.Contains(inc, "iface") && !strings.HasSuffix(inc, "_which.llp") {
					read(inc)
				}
				continue
			}
			if strings.HasPrefix(t, "%%") {
				doc = strings.TrimSpace(strings.TrimPrefix(t, "%%"))
				continue
			}
			if m := ruleRe.FindStringSubmatch(l); m != nil {
				body := strings.ReplaceAll(m[2], " -o ", " ⊸ ")
				fmt.Fprintf(&b, "- %s: %q — %s\n", m[1], doc, body)
				doc = ""
			}
		}
	}
	read(main)
	if b.Len() == 0 {
		return ""
	}
	return "## " + domain + "\n" + b.String()
}

func (x *Explainer) now() float64 {
	if x.Now != nil {
		return x.Now()
	}
	return float64(time.Now().UnixNano()) / 1e9
}

// Explain answers the person's question about the last minutes (default 10).
func (x *Explainer) Explain(ctx context.Context, question string, minutes float64) (string, error) {
	if minutes <= 0 {
		minutes = 10
	}
	t0 := time.Now()
	lines, doms, err := x.Trace(ctx, x.now()-minutes*60)
	if err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return "Nothing happened in the home in the last few minutes that I could explain.", nil
	}
	return x.narrate(withTraceTime(ctx, time.Since(t0)), question, lines, doms)
}

// Why answers "why did you do that?": the closest act in the trace (the last thing the home did, in
// the last 15 minutes) and the chain that led to it: back to the request that started it, or two
// minutes before it.
func (x *Explainer) Why(ctx context.Context, question string) (string, error) {
	t0 := time.Now()
	lines, _, err := x.Trace(ctx, x.now()-15*60)
	if err != nil {
		return "", err
	}
	ctx = withTraceTime(ctx, time.Since(t0))
	last := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i].Act {
			last = i
			break
		}
	}
	if last < 0 {
		return "I haven't done anything in the last quarter of an hour that I could explain.", nil
	}
	// the chain: back from the act through lines that follow each other closely (a pause of 5 s or more is
	// another matter, unless a request of the act's own domain was still being answered), to the request when there
	// is one, never more than two minutes back
	start := last
	for j := last; j >= 0 && lines[j].At >= lines[last].At-120; j-- {
		if j < last && lines[j+1].At-lines[j].At >= 5 {
			if r := waiting(lines[:j+1], lines[last]); r >= 0 {
				start = r
			}
			break
		}
		start = j
		if lines[j].Call {
			break
		}
	}
	chain := lines[start : last+1]
	doms := map[string]bool{}
	for _, l := range chain {
		doms[l.Domain] = true
	}
	var ds []string
	for d := range doms {
		ds = append(ds, d)
	}
	sort.Strings(ds)
	if strings.TrimSpace(question) == "" {
		question = "Why did you do that?"
	}
	return x.narrate(ctx, question+"\n\nExplain only the last line of the trace (the last thing the home did) and the chain that led to it: what started it, which rule concluded it and what that rule means. Nothing before it.", chain, ds)
}

// Surprises answers "what surprised you?" from the workspace's surprise channel: the surprises
// dropped there, the open ones (waiting for the loop), the taken ones (the loop is on them), the
// ruled ones with their verdict, told so the person knows where the rules need work.
func (x *Explainer) Surprises(ctx context.Context, question string) (string, error) {
	if x.WS == nil {
		return "I keep no surprises: no workspace is set.", nil
	}
	ss := x.WS.List()
	if len(ss) == 0 {
		return "Nothing has surprised me: every rule did what it expected.", nil
	}
	var p strings.Builder
	p.WriteString("# The surprises in the workspace (newest first)\n\n")
	for i, s := range ss {
		if i == 20 {
			break
		}
		rd, _ := json.Marshal(s.Reading)
		fmt.Fprintf(&p, "- %s, %s: status %s%s. What the runtime saw: %.300s. %s\n", s.TS, s.Member, s.Status,
			map[bool]string{true: " (verdict: " + s.Verdict + ")", false: ""}[s.Verdict != ""], rd, s.Words)
	}
	fmt.Fprintf(&p, "\nBy status: %v\n\n# The question\n\n%s\n", Counts(ss), firstNonEmpty(question, "What surprised you?"))
	sys := "You tell the person what surprised Nina's home: where a domain's rules did not expect what happened. For each, say the domain and what happened that the rules did not expect, in plain words; group the same surprise repeated. Then say how many wait for the loop (open), how many it is working on (taken) and what it ruled. Two to five short sentences, in the language of the question, in Nina's voice. No lists, no markup."
	if x.Persona != "" {
		sys = x.Persona + "\n\n# Your surprises\n\n" + sys
	}
	return x.Ask(ctx, sys, p.String())
}

// Surprise narrates a surprise with the trace that led to it (the last two minutes).
func (x *Explainer) Surprise(ctx context.Context, what string) (string, error) {
	lines, doms, err := x.Trace(ctx, x.now()-120)
	if err != nil {
		return "", err
	}
	return x.narrate(ctx, "Something surprised the home: "+what+". Say what was expected, what happened instead, and what is not understood.", lines, doms)
}

// waiting is the last request, of the act's domain, that was still being answered when the act came (-1: none).
func waiting(lines []Line, act Line) int {
	for i := len(lines) - 1; i >= 0 && lines[i].At >= act.At-120; i-- {
		if l := lines[i]; l.Call && l.Domain == act.Domain && act.At <= l.end+1 {
			return i
		}
	}
	return -1
}

func (x *Explainer) narrate(ctx context.Context, question string, lines []Line, doms []string) (string, error) {
	if x.Ask == nil {
		return "", fmt.Errorf("no model to narrate with")
	}
	if len(lines) > 80 {
		lines = lines[len(lines)-80:]
	}
	var p strings.Builder
	if fired := x.firedRules(lines, question); fired != "" {
		p.WriteString("# The rules that fired, in the order they fired\n\n" + fired + "\n")
	} else { // an older log, whose lines do not name their rules: every rule of the domains touched
		p.WriteString("# The rules\n\n")
		for _, d := range doms {
			if s := x.Script(d); s != "" {
				p.WriteString(s + "\n")
			}
		}
	}
	p.WriteString("# The trace\n\n")
	for _, l := range lines {
		fmt.Fprintf(&p, "%s %s\n", time.Unix(int64(l.At), 0).Format("15:04:05"), l.Text)
	}
	fmt.Fprintf(&p, "\n# The question\n\n%s\n", question)
	sys := System
	if x.Persona != "" {
		sys = x.Persona + "\n\n# Explaining yourself\n\n" + System
	}
	t0 := time.Now()
	out, err := x.Ask(ctx, sys, p.String())
	x.dump(ctx, question, sys, p.String(), doms, len(lines), time.Since(t0), out, err)
	return out, err
}

// firedRules is the rules that fired in the lines, each once, in the order they fired: each one's entry in
// its domain's script (Script: the image's record), under its domain's first line. "" when no line names
// its rule (an older log). The director's routing is in the trace's route lines; its rules are left out
// unless the question is about the director.
func (x *Explainer) firedRules(lines []Line, question string) string {
	type key struct{ dom, base string }
	var order []key
	seen := map[key]bool{}
	for _, l := range lines {
		if l.Rule == "" {
			continue
		}
		base, _, _ := strings.Cut(l.Rule, "[")
		k := key{l.Domain, base}
		if l.Domain == "director" && !strings.Contains(strings.ToLower(question), "director") {
			continue
		}
		if !seen[k] {
			seen[k] = true
			order = append(order, k)
		}
	}
	if len(order) == 0 {
		return ""
	}
	scripts := map[string][]string{}
	var b strings.Builder
	head := map[string]bool{}
	for _, k := range order {
		if scripts[k.dom] == nil {
			scripts[k.dom] = strings.Split(x.Script(k.dom), "\n")
		}
		sc := scripts[k.dom]
		entry := ""
		for _, l := range sc {
			t := strings.TrimSpace(l)
			if ruleEntry(t, k.base) {
				entry = t
				break
			}
		}
		if entry == "" {
			entry = "- " + k.base + ": (not in the domain's script)"
		}
		if !head[k.dom] {
			head[k.dom] = true
			first := "## " + k.dom
			for _, l := range sc {
				if strings.HasPrefix(l, "Script of ") { // the image's record: its first line says what the domain is
					first += "\n" + l
					break
				}
			}
			b.WriteString(first + "\n")
		}
		b.WriteString(entry + "\n")
	}
	return b.String()
}

// ruleEntry: whether a script line is the rule's entry (the image's "- move light on: …", or the sources'
// "- light_on: …").
func ruleEntry(t, base string) bool {
	w := strings.ReplaceAll(base, "_", " ")
	for _, p := range []string{"- move " + w + ":", "- move " + w + " (", "- move " + w + ",", "- " + base + ":"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// the measurement (narration Part A, 2026-12-01): with NINA_EXPLAIN_DUMP set to a directory, each narration's
// prompt, its sizes and its times go to a file there (the fixtures); nothing changes otherwise
type traceTimeKey struct{}

func withTraceTime(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, traceTimeKey{}, d)
}

func (x *Explainer) dump(ctx context.Context, question, sys, prompt string, doms []string, lines int, ask time.Duration, out string, err error) {
	dir := os.Getenv("NINA_EXPLAIN_DUMP")
	if dir == "" {
		return
	}
	tt, _ := ctx.Value(traceTimeKey{}).(time.Duration)
	e := ""
	if err != nil {
		e = err.Error()
	}
	b, _ := json.MarshalIndent(map[string]any{"at": time.Now().Format(time.RFC3339), "question": question, "domains": doms,
		"lines": lines, "trace_ms": tt.Seconds() * 1000, "ask_ms": ask.Seconds() * 1000, "system_chars": len(sys),
		"prompt_chars": len(prompt), "system": sys, "prompt": prompt, "answer": out, "error": e}, "", " ")
	os.MkdirAll(dir, 0o700) // what people asked is in it: the owner's only
	os.WriteFile(filepath.Join(dir, time.Now().Format("150405.000")+".json"), b, 0o600)
	// every domain's rules as the runtime gives them (its image's record): the fixtures' Rules
	if es, err := os.ReadDir(filepath.Join(x.Root, "domains")); err == nil {
		os.MkdirAll(filepath.Join(dir, "rules"), 0o755)
		for _, e := range append(es, fakeDir("home")) {
			if s := x.Script(e.Name()); e.IsDir() && s != "" {
				os.WriteFile(filepath.Join(dir, "rules", e.Name()+".txt"), []byte(s), 0o644)
			}
		}
	}
}

type fakeDir string

func (f fakeDir) Name() string               { return string(f) }
func (f fakeDir) IsDir() bool                { return true }
func (f fakeDir) Type() os.FileMode          { return os.ModeDir }
func (f fakeDir) Info() (os.FileInfo, error) { return nil, nil }
