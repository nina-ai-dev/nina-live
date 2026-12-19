// Package view is the one view port (the redesign's dataflow streamlining, channel B: docs/design/
// channel-streamlining.md): what the home's rules say, the world's changed lines, the services'
// observations and what she is to say on her own reach both LLMs through it, each delivered by its
// consumer's state:
//
//   - the voice: silent context (keyed: a later line of the same key replaces it), or a NOTE by level
//     (info, important, urgent), the voice deciding by its floor and whether she is awake;
//   - the tasks: a rules line to the tasks that used its package (Steer mid-run, FollowUp at its end),
//     a world or service line to the tasks that named what it is about.
//
// One place decides, and logs what each consumer got (stream "view"), so the lines that reached
// the voice and the tasks can be compared from the log.
package view

import (
	"regexp"
	"strings"
)

// Sources of a line.
const (
	Rules   = "rules"   // a package's reply (Domain, Kind)
	World   = "world"   // the world's projection (Key; Env: an environment line)
	Service = "service" // an integration's observation (Key)
	Note    = "note"    // something she is to say on her own (Domain: who asks; Level)
)

// Line is one line through the port.
type Line struct {
	Source string
	Domain string // rules: the package; note: who asks (timers, tasks, surprise, cognition, photos)
	Kind   string // rules: result | event | surprise | error
	Key    string // world, service: the voice's context key; a note: its key (SayKey, Withdraw)
	Env    bool   // world: an environment line (the tasks' too, keyed in the voice's words)
	Level  string // note: info | important | urgent
	Text   string
}

// Voice is the dialogue as the port reaches it.
type Voice interface {
	Context(key, line string)
	Note(level, text string) error
}

// KeyedVoice: a voice whose notes have keys (fsttm-live Dialogue.NoteKey, Withdraw): one said under a key can be taken
// back while it waits, would be retried, or was filtered to a silent line.
type KeyedVoice interface {
	NoteKey(key, level, text string) error
	Withdraw(key string)
}

// Tasks is the task runner as the port reaches it.
type Tasks interface {
	Reasoning(domain, kind, line string)
	World(line string)
}

// Port is the one view port.
type Port struct {
	Voice func() Voice // nil, or a nil result: no voice yet
	Tasks func() Tasks // nil, or a nil result: no task runner
	// Levels: a rules line's kind → drop | context (or "") | info | important | urgent
	Levels map[string]string
	// Skip: rules lines of these packages reach neither LLM (the cognition's bookkeeping: what it
	// has to say comes as a note)
	Skip func(domain string) bool
	// Log: each line and what the voice and the tasks got (nil: not logged)
	Log func(l Line, voice, tasks string)
}

// Deliver puts L through to the consumers. It holds no lock of its own: a voice's note may wait on
// its engine, which may be in a tool call that delivers a line.
func (p *Port) Deliver(l Line) {
	var v Voice
	if p.Voice != nil {
		v = p.Voice()
	}
	var t Tasks
	if p.Tasks != nil {
		t = p.Tasks()
	}
	vd, td := "", ""
	switch l.Source {
	case Rules:
		if p.Skip != nil && p.Skip(l.Domain) {
			vd, td = "skip", "skip"
			break
		}
		if t != nil {
			t.Reasoning(l.Domain, l.Kind, l.Text)
			td = "reasoning"
		}
		vd = deliverVoice(v, "", l.Text, p.Levels[l.Kind], nil)
	case World:
		text := l.Text
		if l.Env && l.Key != "" {
			if t != nil {
				t.World(text)
				td = "world"
			}
			text = l.Key + ": " + text
		}
		vd = deliverVoice(v, l.Key, text, "context", nil)
	case Service:
		if t != nil {
			t.World(l.Text)
			td = "world"
		}
		vd = deliverVoice(v, l.Key, l.Text, "context", nil)
	case Note:
		text := l.Text
		if l.Domain == "tasks" { // her task's answer: for her voice, framed (her log and screens keep it as it is)
			text = TaskAnswer(text)
		}
		var note func(level, text string) error
		if kv, ok := v.(KeyedVoice); ok && l.Key != "" { // under its key: Withdraw takes it back
			note = func(level, text string) error { return kv.NoteKey(l.Key, level, text) }
		}
		vd = deliverVoice(v, l.Key, text, l.Level, note)
	}
	if p.Log != nil {
		p.Log(l, vd, td)
	}
}

// Say is something she is to say on her own (a ring, a late outcome, a surprise, what she keeps).
func (p *Port) Say(domain, level, text string) {
	p.Deliver(Line{Source: Note, Domain: domain, Level: level, Text: text})
}

// SayKey is Say under a key: Withdraw(key) takes it back (a question the person answered another way, or that lapsed:
// never said or known after; claudia's addendum 2: a held step's question reached her voice after it was answered).
func (p *Port) SayKey(domain, level, key, text string) {
	p.Deliver(Line{Source: Note, Domain: domain, Level: level, Key: key, Text: text})
}

// Withdraw takes back what was said under key: the voice's note (KeyedVoice), and its silent line.
func (p *Port) Withdraw(key string) {
	if p == nil || p.Voice == nil || key == "" {
		return
	}
	v := p.Voice()
	if v == nil {
		return
	}
	if kv, ok := v.(KeyedVoice); ok {
		kv.Withdraw(key)
	}
	v.Context(key, "") // a note the voice took as context instead
}

// TaskAnswer: her task's answer as her voice is given it, to say in her own words: each statement in it keeps whose
// it is, as the answer names it (the ontology tells a statement with its source: a story with its publisher, a mail
// with its sender, a document with its author; nina-controller, 2026-12-13: the task's "From BBC News: …" was said
// with no publisher). The same for every class.
func TaskAnswer(text string) string {
	return "Your task's answer: " + unmarked(text) + " (" + KeepSources + ")"
}

// unmarked: a task's answer without its markdown, for her voice (a reasoning model writes **names**, `addresses` and
// headings for a screen; her voice reads the marks as words or says them oddly): emphasis and code marks, heading
// hashes and list bullets at a line's start, and a link as its words. What is written stays: an address with an
// underscore or a star inside a word is not a mark (only a mark that opens and closes around text is taken).
func unmarked(s string) string {
	s = mdCode.ReplaceAllString(s, "$1")
	s = mdStrong.ReplaceAllString(s, "$2")
	s = mdEm.ReplaceAllString(s, "$1$2$3")
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdLead.ReplaceAllString(s, "")
	return s
}

var (
	mdCode   = regexp.MustCompile("`+([^`\n]+?)`+")
	mdStrong = regexp.MustCompile(`(\*\*|__)([^*_\n]+?)(\*\*|__)`)
	mdEm     = regexp.MustCompile(`(^|[\s(])\*([^*\s][^*\n]*?)\*([\s.,;:!?)]|$)`)
	mdLink   = regexp.MustCompile(`\[([^\]\n]+)\]\([^)\s]+\)`)
	mdLead   = regexp.MustCompile(`(?m)^[ \t]*(#{1,6}[ \t]+|[-*+][ \t]+)`)
)

// KeepSources is the framing's instruction to her voice.
const KeepSources = "Tell the person in your own words, and keep whose each thing is as the answer names it: " +
	"who published, sent, wrote or said it. Never drop a source the answer gives."

// deliverVoice: context, a note (context when the voice refuses it), or nothing; what was done. note: how the note is
// given (nil: the voice's Note).
func deliverVoice(v Voice, key, text, level string, note func(level, text string) error) string {
	if v == nil {
		return ""
	}
	if note == nil {
		note = v.Note
	}
	switch strings.TrimSpace(level) {
	case "drop":
		return "drop"
	case "", "context":
		v.Context(key, text)
		return "context"
	}
	if note(level, text) != nil {
		v.Context(key, text)
		return "context"
	}
	return "note:" + level
}
