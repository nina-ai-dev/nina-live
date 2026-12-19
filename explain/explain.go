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

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-live/internal/display"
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
	// Cone is the why-cone of one rule row inside its domain (metishome Service.Why); UseCone turns it on (off by
	// default: "why?" reads the time window, as before). ConeStop is where the walk stops (full, window, repeat).
	Cone     func(domain, run string, row int, rule string, stop metishome.WhyStopRule) metishome.WhyCone
	UseCone  bool
	ConeStop metishome.WhyStopRule
}

const System = `You explain what Nina's home did and why, from its rules and its trace.

The rules are Metis rules, grouped by domain: each has a name, its meaning (the comment, which is also the line the home says when it fires), and what it takes and leaves (before ⊸ after; a $ marks what it only reads). The director routes one domain's wish to another.

The trace lists what happened, oldest first: Nina's tool proposals and any source verdicts (call), each domain's lines (what a rule said when it fired), the director's routing (route), the world's surprises (surprise), the tasks (task). Attribute proposals to Nina. Only the original words show what the person asked.

Explain the chain in the order it happened: what started it (a request, a reading, the clock), which domain concluded what, how the director carried it to another domain, what was done in the end. Where domains disagreed, a rule refused, or something surprised the home, say so plainly, and say what is not understood. Never invent a step the trace does not show; if the trace is too thin to answer, say what is missing.
Only the recorded chain establishes what happened here. A question can mention devices or capabilities that the chain does not establish. Describe the recorded action and leave those capabilities unconfirmed.

Speak to the person: two to five short sentences, in the language of their question, in Nina's voice. No lists, no markup, no rule names with underscores (say what the rule does).`

// Line is one trace line.
type Line struct {
	At     float64
	Domain string
	Text   string
	Act    bool   // something the home did (a domain's result or event) or was asked (a call)
	Rule   string // the rule that fired, as the member named it (light_on[L=l1]); "" none or an older log
	Seq    int64  // the log's seq of the row
	Row    int    // the rule's row number in its domain's shell (the reply's ref.seq); 0 none. NOT the log's Seq
	Run    string // that shell's run (ref.run): a row number means something only in its run; "" an older log
	Beat   int    // the beat the rule fired in (the reply's ref.beat); 0 none
	Call   bool   // a request (the person's, or a task's)

	end      float64 // a request: when it was answered (At: when it was made)
	what     string  // a request: its tool and arguments, as JSON
	safeText string  // a proposal with its verdicts and its source words kept in the local record
	said     string  // in her record's own words, for an answer without the model (recordText): a rule's sentence, the person's words of a request
	subjects []string
}

func (l Line) modelText() string {
	return firstNonEmpty(l.safeText, l.Text)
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
// The dialog's home tool calls are Nina's proposals (every one, refused too, at the time it was made);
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
			line := firstNonEmpty(s("line"), s("text"))
			status := s("status")
			if e.Kind == "error" {
				line = display.Failure(s("text"))
			} else if display.AdapterFailure(status) {
				line = display.Failure(firstNonEmpty(s("text"), s("line")))
			}
			text := fmt.Sprintf("%s (%s): %s", dom, e.Kind, line)
			if r := s("rule"); r != "" { // in words, as its entry under the rules that fired says it ("move light on")
				base, _, _ := strings.Cut(r, "[")
				text = fmt.Sprintf("%s (%s, by move %s): %s", dom, e.Kind, strings.ReplaceAll(base, "_", " "), line)
			}
			row, _ := d["seq"].(float64)
			beat, _ := d["beat"].(float64)
			act, said := e.Kind == "result" || e.Kind == "event", ""
			if act {
				said = firstNonEmpty(s("text"), line)
			}
			out = append(out, Line{At: e.At, Domain: dom, Text: text, Act: act, Rule: s("rule"), Seq: e.Seq,
				Row: int(row), Run: s("run"), Beat: int(beat), subjects: ruleSubjectValues(s("rule")), said: said})
		case "dialog":
			name, a := nlog.ToolProposal(d)
			if name == "" {
				return nil
			}
			args, _ := json.Marshal(a)
			ms, _ := d["ms"].(float64)
			res, _ := d["result"].(map[string]any)
			st, _ := res["status"].(string)
			dom := strings.TrimPrefix(name, "home_")
			doms[dom] = true
			proposal := fmt.Sprintf("call: Nina proposed %s %s (answered %s)", name, args, st)
			tr, _ := d["trace"].(map[string]any)
			words, _ := tr["words"].(string)
			if words = strings.TrimSpace(words); words != "" {
				words = fmt.Sprintf("you said \"%s\"", words)
			}
			out = append(out, Line{At: e.At - ms/1000, Domain: dom, Text: proposal + nlog.ToolTraceText(d, true), Act: true, Seq: e.Seq, Call: true,
				end: e.At, what: callKey(name, a), safeText: proposal + nlog.ToolTraceText(d, false), subjects: callSubjectValues(a), said: words})
			if st == "pending" {
				out[len(out)-1].end = e.At + pendingFor
			}
		case "call":
			args, _ := json.Marshal(d["args"])
			calls = append(calls, Line{At: e.At, Domain: e.Kind, Text: fmt.Sprintf("call: Nina called %s %s", s("tool"), args), Act: true, Seq: e.Seq, Call: true,
				end: e.At, what: callKey(s("tool"), d["args"]), subjects: callSubjectValues(d["args"])})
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
		case "routines": // what she did by herself: the routine, the moment that started it, each step and what its card answered
			if text := routineLine(e.Kind, d); text != "" {
				doms["routines"] = true
				out = append(out, Line{At: e.At, Domain: "routines", Text: text, Act: e.Kind == "call", Seq: e.Seq, Call: e.Kind == "call", said: text})
			}
		}
		return nil
	}, "reasoning", "call", "tick", "surprise", "task", "habits", "dialog", "routines")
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

// RecordFailure keeps the underlying error on the explainer's log and clock.
func (x *Explainer) RecordFailure(err error) {
	x.Log.Diagnostic(x.now(), "explain", "narrate", err.Error())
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
	return x.narrate(withTraceTime(ctx, time.Since(t0)), question, lines, doms, "")
}

// AskedAct finds a matching subject in the last 15 minutes. A named subject
// prefers its latest request. An unqualified reference such as "why?" takes the latest act.
func (x *Explainer) AskedAct(ctx context.Context, question string) (Line, bool) {
	return x.askedActSince(ctx, question, 15)
}

// AskedRecentAct uses the same lookback as a recent narration.
func (x *Explainer) AskedRecentAct(ctx context.Context, question string, minutes float64) (Line, bool) {
	if minutes <= 0 {
		minutes = 10
	}
	return x.askedActSince(ctx, question, minutes)
}

func (x *Explainer) askedActSince(ctx context.Context, question string, minutes float64) (Line, bool) {
	words := searchWords(question)
	lines, _, err := x.Trace(ctx, x.now()-minutes*60)
	if err != nil {
		return Line{}, false
	}
	var latest, best Line
	bestScore := 0
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if !line.Act {
			continue
		}
		if latest.Seq == 0 {
			latest = line
		}
		score := subjectScore(words, line.Domain, line.subjects)
		if score > bestScore || score > 0 && score == bestScore && line.Call && !best.Call {
			best, bestScore = line, score
		}
	}
	if bestScore > 0 {
		return best, true
	}
	return latest, latest.Seq != 0 && bareReference(words)
}

// Why answers "why did you do that?": the closest act in the trace (the last thing the home did, in
// the last 15 minutes) and the chain that led to it: back to the request that started it, or two
// minutes before it.
func (x *Explainer) Why(ctx context.Context, question string) (string, error) {
	return x.WhyOf(ctx, question, 0)
}

// WhyOf is Why for the act with that log seq (0: the last act, as Why): the comparison of the cone with the window
// asks it of each labelled act. The voice asks Why.
func (x *Explainer) WhyOf(ctx context.Context, question string, seq int64) (string, error) {
	return x.whyOf(ctx, question, seq, x.now()-15*60)
}

// WhyForRecentAct explains one act selected from a custom recent window.
func (x *Explainer) WhyForRecentAct(ctx context.Context, question string, act Line) (string, error) {
	return x.whyOf(ctx, question, act.Seq, min(x.now()-15*60, act.At-120))
}

func (x *Explainer) whyOf(ctx context.Context, question string, seq int64, since float64) (string, error) {
	t0 := time.Now()
	lines, _, err := x.Trace(ctx, since)
	if err != nil {
		return "", err
	}
	ctx = withTraceTime(ctx, time.Since(t0))
	last := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i].Act && (seq == 0 || lines[i].Seq == seq) {
			last = i
			break
		}
	}
	if last < 0 {
		return "I haven't done anything in the last quarter of an hour that I could explain.", nil
	}
	// a request's own answer is part of it: what its domain did while it was answered (Pascal and the harness,
	// 2026-12-18: "why did you set that timer?" found the proposal, the chain ended there, and the timers rule's
	// "done" half a second later was cut off: "it doesn't show whether the timer was actually set")
	if req := lines[last]; req.Call {
		for i := last + 1; i < len(lines) && lines[i].At <= req.end+1; i++ {
			if lines[i].Act && !lines[i].Call && lines[i].Domain == req.Domain {
				last = i
			}
		}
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
	act := lines[last]
	if p, why := x.conePrompt(ctx, lines, chain, act); p != "" {
		x.way(act, "cone", why)
		return x.ask(ctx, question+"\n\nExplain only the last thing the home did (the last line of the cone) and what led to it inside its domain: what started it, which rules it relied on and what they mean. Nothing else.", p, []string{act.Domain}, chain)
	} else if x.UseCone { // off: nothing logged, as before
		x.way(act, "window", why)
	}
	return x.narrate(ctx, question+"\n\nExplain only the last line of the trace (the last thing the home did) and the chain that led to it: what started it, which rule concluded it and what that rule means. Nothing before it.", chain, ds, act.Domain)
}

// way logs which way "why?" read the act and why (stream explain, kind why).
func (x *Explainer) way(act Line, way, why string) {
	if x.Log == nil {
		return
	}
	x.Log.Append(x.now(), "explain", "why", act.Domain, "", map[string]any{"way": way, "why": why, "rule": act.Rule, "row": act.Row, "run": act.Run}, 1)
}

// conePrompt is the act's why-cone as the model reads it (the switch on, the act a rule row of a known run, the
// cone given): that domain's rules in the cone, the cone's rows in order (each with every log line of that row and
// rule, or "no line in the log"), which of its links are only one of several possible makers, where it stopped,
// grouped and counted, and the request before it when today's chain has one. "" and the reason when it is not used.
func (x *Explainer) conePrompt(ctx context.Context, lines, chain []Line, act Line) (string, string) {
	switch {
	case !x.UseCone || x.Cone == nil:
		return "", "the cone is off"
	case act.Call || act.Rule == "":
		return "", "the act is not a rule's row"
	case act.Run == "" || act.Row <= 0:
		return "", "the row names no run (an older log)"
	}
	stop := x.ConeStop
	if stop.Kind == "" {
		stop.Kind = metishome.WhyFull
	}
	if stop.Kind == metishome.WhyWindow { // the window: the first beat of the act's chain in its own domain and run
		stop.FromBeat = 0
		for _, l := range chain {
			if l.Domain == act.Domain && l.Run == act.Run && l.Beat > 0 {
				stop.FromBeat = l.Beat
				break
			}
		}
		if stop.FromBeat == 0 {
			return "", "the window stop: no beat in the act's chain"
		}
	}
	c := x.Cone(act.Domain, act.Run, act.Row, act.Rule, stop)
	if c.Status != "ok" {
		return "", c.Status + ": " + c.Why
	}
	byRow := map[int][]Line{} // a row's lines, in log order, only those of the entry's own rule (bindings included)
	for _, l := range lines {
		if l.Domain == act.Domain && l.Run == act.Run && l.Row > 0 {
			byRow[l.Row] = append(byRow[l.Row], l)
		}
	}
	var cone []Line
	var p strings.Builder
	var rows strings.Builder
	for _, e := range c.Entries {
		got := false
		for _, l := range byRow[e.Row] {
			if l.Rule == e.Rule {
				cone = append(cone, l)
				fmt.Fprintf(&rows, "%s %s\n", time.Unix(int64(l.At), 0).Format("15:04:05"), l.modelText())
				got = true
			}
		}
		if !got {
			base, _, _ := strings.Cut(e.Rule, "[")
			cone = append(cone, Line{Domain: act.Domain, Rule: e.Rule, Row: e.Row, Run: act.Run})
			fmt.Fprintf(&rows, "%s (by move %s, %s): no line in the log\n", act.Domain, strings.ReplaceAll(base, "_", " "), e.Rule)
		}
		for _, g := range e.Gave {
			if g.OneOf {
				fmt.Fprintf(&rows, "  it is only one of several rows that may have made %s, which the move %s took: which one did is not known\n",
					g.Atom, moveOf(ruleOfRow(c.Entries, g.To)))
			}
		}
	}
	p.WriteString("# The rules it relied on, in its domain (" + act.Domain + ")\n\n" + x.firedRules(cone, act.Domain) + "\n")
	p.WriteString("# What led to it, inside " + act.Domain + ", oldest first\n\n" + rows.String())
	p.WriteString("\n# Where it stops\n\nThese rows led to it or were relied on; nothing here shows that it would not have happened otherwise.\n")
	if s := stopsText(c.Stops); s != "" {
		p.WriteString(s)
	}
	if len(chain) > 0 && chain[0].Call {
		fmt.Fprintf(&p, "\n# The proposal before it\n\n%s %s\n", time.Unix(int64(chain[0].At), 0).Format("15:04:05"), chain[0].modelText())
	}
	return p.String(), fmt.Sprintf("%d rows, %d stops", len(c.Entries), len(c.Stops))
}

func ruleOfRow(es []metishome.WhyEntry, row int) string {
	for _, e := range es {
		if e.Row == row {
			return e.Rule
		}
	}
	return ""
}

func moveOf(rule string) string {
	base, _, _ := strings.Cut(rule, "[")
	return strings.ReplaceAll(base, "_", " ")
}

// stopsText groups the cone's stops by kind, rule and whether they are only one of several possible makers, each
// with its count, leaving none out. A count is of different rows where a stop has a row; repeat's count (the firings
// it stands for) and the makers let go are the cone's own.
func stopsText(ss []metishome.WhyStop) string {
	type key struct {
		kind, rule string
		oneOf      bool
	}
	var order []key
	rows := map[key]map[int]bool{}
	n := map[key]int{}
	for _, s := range ss {
		k := key{s.Kind, s.Rule, s.OneOf}
		if s.Kind == "start" || s.Kind == "earlier" || (s.Kind == "limit" && s.Rule == "") {
			k.rule = ""
		}
		if _, ok := n[k]; !ok && rows[k] == nil {
			order = append(order, k)
			rows[k] = map[int]bool{}
		}
		switch {
		case s.Kind == "already" && s.Count > 0: // repeat: the firings it stands for
			n[k] += s.Count
		case s.Kind == "limit" && s.Row == 0 && s.Count > 0: // the makers let go
			n[k] += s.Count
		case s.Row > 0:
			rows[k][s.Row] = true
		default:
			n[k]++
		}
	}
	var b strings.Builder
	for _, k := range order {
		var what string
		switch k.kind {
		case "input":
			what = "came from outside this domain: " + k.rule
		case "start":
			what = "already so when this run began"
		case "earlier":
			what = "made earlier than the rows kept (not shown)"
		case "already":
			what = "already so, made by the move " + moveOf(k.rule) + " (not followed further)"
		case "limit":
			what = "more than the walk follows (not shown)"
			if k.rule != "" {
				what += ", among them the move " + moveOf(k.rule)
			}
		default:
			what = k.kind + " " + k.rule
		}
		if k.oneOf {
			what += "; only one of several possible makers"
		}
		fmt.Fprintf(&b, "- %s (%d)\n", what, n[k]+len(rows[k]))
	}
	return b.String()
}

// Surprises answers "what surprised you?" from her Surprises page (page.go): the last week's surprises not dismissed,
// each in one plain sentence, the same one folded with how often; her workings (the loop, its statuses) are not told.
func (x *Explainer) Surprises(ctx context.Context, question string) (string, error) {
	if x.WS == nil {
		return "I keep no surprises: no workspace is set.", nil
	}
	// what she tells is her Surprises page (page.go): each surprise as one sentence in plain words, folded with how
	// often, the last week's and not dismissed. Never her records as they are: their status, the runtime's reading and
	// the loop's tally were retold as "four surprises waiting in the open queue, none taken, the rules holding steady"
	// (the user's Pixel, 2026-12-19: "Nina narrated part of the system prompt, which is not acceptable")
	now := time.Now()
	if x.Now != nil {
		now = time.Unix(0, int64(x.Now()*1e9))
	}
	es := x.WS.Page(now)
	if len(es) == 0 {
		return "Nothing has surprised me lately.", nil
	}
	var p strings.Builder
	p.WriteString("# What surprised her, newest first (each line is all that is known of it)\n\n")
	for i, e := range es {
		if i == 20 {
			break
		}
		times := ""
		if e.Count > 1 {
			times = fmt.Sprintf(" (%d times)", e.Count)
		}
		fmt.Fprintf(&p, "- %s%s\n", e.Words, times)
	}
	fmt.Fprintf(&p, "\n# The question\n\n%s\n", firstNonEmpty(question, "What surprised you?"))
	sys := "You tell the person what surprised Nina: things that happened that she did not expect. Say each line given, in plain words, the same thing repeated said once with how often. Say only what the lines say: invent no place, time, season or detail, and where a line says no detail was recorded, say so. A line \"Told: X; she believed Y\" is what she was asked and what she had expected: say it in the first person, in your own words (\"I was asked again for ..., and I had thought I'd answered it\"), never its wording, never \"the user\" or a rule's text. Never speak of her workings: no queue, loop, interaction loop, status, workspace, rules, runtime, records or counts of them. Two to five short sentences, in the language of the question, in Nina's voice. No lists, no markup."
	if x.Persona != "" {
		sys = x.Persona + "\n\n# Your surprises\n\n" + sys
	}
	out, err := x.Ask(ctx, sys, p.String())
	if err != nil {
		return "", err
	}
	return out, nil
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

// narrate: the window's prompt. act is the act's domain ("" when there is no one act: its director's rules are given
// only when the act is the director's).
func (x *Explainer) narrate(ctx context.Context, question string, lines []Line, doms []string, act string) (string, error) {
	if x.Ask == nil {
		return "", fmt.Errorf("no model to narrate with")
	}
	if len(lines) > 80 {
		lines = lines[len(lines)-80:]
	}
	var p strings.Builder
	if fired := x.firedRules(lines, act); fired != "" {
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
		fmt.Fprintf(&p, "%s %s\n", time.Unix(int64(l.At), 0).Format("15:04:05"), l.modelText())
	}
	return x.ask(ctx, question, p.String(), doms, lines)
}

// ask puts the question after the prompt and asks the model (both ways: the window's and the cone's). When the model
// fails, the answer is what her record holds of those lines (recordText), with the error: said, not nothing.
func (x *Explainer) ask(ctx context.Context, question, prompt string, doms []string, lines []Line) (string, error) {
	if x.Ask == nil {
		return recordText(lines), fmt.Errorf("no model to narrate with")
	}
	prompt += fmt.Sprintf("\n# The question\n\n%s\n", question)
	sys := System
	if x.Persona != "" {
		sys = x.Persona + "\n\n# Explaining yourself\n\n" + System
	}
	t0 := time.Now()
	out, err := x.Ask(ctx, sys, prompt)
	x.dump(ctx, question, sys, prompt, doms, len(lines), time.Since(t0), out, err)
	if err != nil {
		return recordText(lines), err
	}
	return out, err
}

// recordFrom: how many of the record's last sentences an answer without the model says.
const recordFrom = 4

// recordText is the explanation without the model (every model failed, Pascal 2026-12-18): the last few things in
// the lines, each in her record's own words (a request's words as the person said them, a rule's sentence as it
// said it), in order. "" when the lines hold none.
func recordText(lines []Line) string {
	var said []string
	for _, l := range lines {
		if t := strings.TrimRight(strings.TrimSpace(l.said), ". "); t != "" && (len(said) == 0 || said[len(said)-1] != t) {
			said = append(said, t)
		}
	}
	if len(said) == 0 {
		return ""
	}
	if len(said) > recordFrom {
		said = said[len(said)-recordFrom:]
	}
	return "My explanation didn't come together, so here is what my record holds: " + strings.Join(said, "; then ") + "."
}

// firedRules is the rules that fired in the lines, each once, in the order they fired: each one's entry in
// its domain's script (Script: the image's record), under its domain's first line. "" when no line names
// its rule (an older log). The director's routing is in the trace's route lines; its rules are given only when
// the act itself is the director's (act: the act's domain). No word of the question is read.
func (x *Explainer) firedRules(lines []Line, act string) string {
	type key struct{ dom, base string }
	var order []key
	seen := map[key]bool{}
	for _, l := range lines {
		if l.Rule == "" {
			continue
		}
		base, _, _ := strings.Cut(l.Rule, "[")
		k := key{l.Domain, base}
		if l.Domain == "director" && act != "director" {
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

// routineLine is one of the routines' log events as the trace tells it ("" for what the trace leaves out).
func routineLine(kind string, d map[string]any) string {
	s := func(k string) string { v, _ := d[k].(string); return v }
	n, _ := d["n"].(float64)
	switch kind {
	case "armed":
		if def, ok := d["def"].(map[string]any); ok {
			b, _ := json.Marshal(def)
			return fmt.Sprintf("routine kept (%s said yes): %.400s", firstNonEmpty(s("by"), "the person"), b)
		}
		return fmt.Sprintf("routine %s turned on (%s said yes)", s("id"), firstNonEmpty(s("by"), "the person"))
	case "disarmed":
		return "routine " + s("id") + " turned off"
	case "retired":
		return "routine " + s("id") + " forgotten"
	case "started":
		return fmt.Sprintf("routine %s started as run %s: %s", s("id"), s("run"), s("moment"))
	case "ignored":
		return fmt.Sprintf("routine %s: its moment came again while its run was under way (%s): let go", s("id"), s("moment"))
	case "missed":
		return fmt.Sprintf("routine %s did not start (%s): too many runs under way", s("id"), s("moment"))
	case "unmet":
		return fmt.Sprintf("routine %s (run %s) did not go on: %s", s("id"), s("run"), s("why"))
	case "call":
		o, _ := d["origin"].(map[string]any)
		args, _ := json.Marshal(d["args"])
		return fmt.Sprintf("call: routine %v (run %v, step %v; %v said yes to it) asked %s %s", o["name"], o["run"], o["step"], firstNonEmpty(fmt.Sprint(o["by"]), "the person"), s("tool"), args)
	case "step":
		return fmt.Sprintf("run %s step %d (%s): %s %s", s("run"), int(n), s("card"), s("status"), firstNonEmpty(s("why"), s("text")))
	case "wait":
		return fmt.Sprintf("run %s waits %s", s("run"), s("text"))
	case "resumed":
		return "run " + s("run") + " goes on"
	case "ended":
		return fmt.Sprintf("run %s %s", s("run"), s("status"))
	}
	return ""
}
