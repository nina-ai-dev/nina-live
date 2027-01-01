package app

// Her plugins' reads (the user, 2026-12-19, T1 of the plugin baseline: "go ahead, in that order"): a question that needs
// a plugin's tool ("how warm is the machine?", "what Tuya devices do I have?", "what is in the pantry?", "when is the
// next train to Hamburg?") was handed to her tasks (home_escalate) and left by her agency as a question's ("Not done:
// nobody asked for it"). Her agency stays as it is (the user, 2026-12-13: such fixes go in the plugin, as feeds' news is
// her voice's own read); so a plugin marks a tool of its own that only reads:
//
//	module:
//	  tools:
//	    - name: host_temperature
//	      read: true          # her voice's own read: it changes nothing, answered with no task
//
// and each such tool of an installed plugin that is on is her voice's, by its own name, description and schema, called
// over its plugin's MCP. It is no deed: it is Bound, and her agency judges none (as news, mail's search). Her tasks keep
// the plugin's tools as they have them (it is given her voice only: a name of theirs already).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	nlog "github.com/nina-ai-dev/nina-core/log"
	"github.com/nina-ai-dev/nina-core/tasks"

	"github.com/nina-ai-dev/nina-live/wasmplug"
)

// A plugin may mark a deed of its own voice: true (the user, 2026-12-31: "please take my picture" was handed to her
// tasks, and she said she would ask, then told a note later; "do the synchronous tool call ... and keep Nina in the
// loop"): her voice calls it herself and says what became of it in the same turn. It is no read: her rules judge its
// deed first (its ontology.yaml's tie, the judge her tasks' calls have, a doubt held for the person's yes), and her
// gate takes it as a request (Asked, not Bound: the person's words back it).

// deedTier: a plugin's voice deed wrapped by its ontology.yaml's tie (tied, with her rules' judge): none when its tie
// is missing or it is no deed.
type deedTier func(plugin, dir string, t tasks.Tool) []tasks.Tool

// pluginReads: the reads of the listed plugins, those turned off too, in plugin then tool order; a name another tool of
// hers has already (taken) is not given again. Each is offered to her voice only while its plugin is on (pluginsOn):
// one turned on while she runs is hers from her next turn, with no start of hers again (the user, 2026-12-20: a
// plugin's tools go with the plugin on, not with it installed).
func pluginReads(listed []Plugin, procsOf func() *procs, taken func(string) bool, deed deedTier) []tasks.Tool {
	var out []tasks.Tool
	seen := map[string]bool{}
	for _, p := range listed {
		if p.Path == "" {
			continue
		}
		proc, _, ok, _ := pluginProcess(expand(p.Path))
		if !ok {
			continue
		}
		for _, t := range proc.Tools {
			if t.Name == "" || seen[t.Name] || (taken != nil && taken(t.Name)) {
				continue
			}
			if v := pluginVoiceTool(p.Name, expand(p.Path), t, procsOf, deed); v != nil {
				seen[t.Name] = true
				out = append(out, *v)
			}
		}
	}
	return out
}

// pluginVoiceTool: a plugin's tool as her voice's own, a read or a voice deed (tied by deed); nil: neither, or a deed with
// no tie.
func pluginVoiceTool(plugin, dir string, t wasmplug.Tool, procsOf func() *procs, deed deedTier) *tasks.Tool {
	if t.Read {
		r := pluginRead(plugin, t.Name, t.Description, t.Schema, procsOf)
		r.Once = t.Once
		return &r
	}
	if !t.Voice || deed == nil {
		return nil
	}
	r := pluginRead(plugin, t.Name, t.Description, t.Schema, procsOf)
	r.Once = t.Once
	r.Description = strings.TrimSpace(t.Description) + " (A deed of " + plugin + "'s, yours to make in your turn: " +
		"call it yourself, never hand it over, and say what became of it; your rules judge it first.)"
	ts := deed(plugin, dir, r)
	if len(ts) != 1 {
		return nil
	}
	v := ts[0]
	v.Bound, v.Asked = false, true // a deed: the person's words back it (her gate), never a read's free pass
	return &v
}

// onceOf: the tools of a plugin that one wish calls once (its manifest's once: true).
func onceOf(dir string) map[string]bool {
	out := map[string]bool{}
	if proc, _, ok, _ := pluginProcess(dir); ok {
		for _, t := range proc.Tools {
			if t.Once {
				out[t.Name] = true
			}
		}
	}
	return out
}

// pluginRead: one read of plugin name's, her voice's: its answer said as it comes.
func pluginRead(name, tool, description string, schema map[string]any, procsOf func() *procs) tasks.Tool {
	if schema == nil {
		schema = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	m := &procSkill{name: name, procs: procsOf}
	return tasks.Tool{Name: tool, Domain: name, Bound: true,
		Description: strings.TrimSpace(description) + " (A read of " + name + "'s: it changes nothing; call it for the person's question.)",
		Parameters:  schema,
		Call: func(ctx context.Context, args map[string]any) (string, string) {
			if args == nil {
				args = map[string]any{}
			}
			var text string
			err := m.call(ctx, tool, args, &text)
			var said *toolSaid
			switch {
			case errors.As(err, &said): // its own words for what it could not answer
				return "error", said.Error()
			case errors.Is(err, errNoProvider):
				return "error", fmt.Sprintf("%s is not running now.", name)
			case err != nil:
				nlog.ReportDiagnostic(ctx, name, tool, err.Error())
				return "error", fmt.Sprintf("%s couldn't be read just now.", name)
			}
			return "done", text
		}}
}

// pluginsOn: whether her voice is offered a tool as its plugin stands now: a plugin's read (reads, its Domain the
// plugin) or its own package's card (packageOn) only while that plugin is on; any other tool, yes. Her voice's session
// follows it at its next turn (fsttm-live Voice.Offer: another set offered replaces the session, its context kept).
func pluginsOn(reads []tasks.Tool, isOff func(plugin string) bool, packageOn func(tool string) (owned, on bool)) func(string) bool {
	return pluginsOnNow(func() []tasks.Tool { return reads }, isOff, packageOn)
}

// pluginsOnNow: pluginsOn over her plugins' reads as they are now (reads added while she runs: wireReads).
func pluginsOnNow(reads func() []tasks.Tool, isOff func(plugin string) bool, packageOn func(tool string) (owned, on bool)) func(string) bool {
	return func(name string) bool {
		for _, t := range reads() {
			if t.Name == name {
				return !isOff(t.Domain)
			}
		}
		if packageOn != nil {
			if owned, on := packageOn(name); owned {
				return on
			}
		}
		return true
	}
}

// bothOffer: offered by both.
func bothOffer(a, b func(string) bool) func(string) bool {
	return func(name string) bool { return a(name) && b(name) }
}

// toolNames: a lookup over tools' names.
func toolNames(ts []tasks.Tool) func(string) bool {
	names := make([]string, 0, len(ts))
	for _, t := range ts {
		names = append(names, t.Name)
	}
	return func(n string) bool { return slices.Contains(names, n) }
}

// contactsRead: her contacts facility (contacts.go) as her voice's own read: "who do I have in my WhatsApp contacts?",
// "what is Ana's number?" (T1: it went to her tasks and was left). Every book of a plugin that provides contacts; the
// numbers and mail masked as on her People card; offered only while one provides contacts (liveOffer).
func contactsRead(procsOf func() *procs) tasks.Tool {
	return tasks.Tool{Name: "contacts", Domain: "contacts", Bound: true,
		Description: "The person's contacts (their WhatsApp book, their Google contacts: whichever of her plugins provide " +
			"them): each entry's name, where it is from, a person or a group, the last four digits of a number. Words narrow " +
			"it to entries they name (none: every entry, a group's members not listed); from, to one book. A book's name " +
			"(WhatsApp, Google) is never an entry's: it goes in from. It only reads: call it for " +
			"\"who is in my contacts?\", \"do I have Ana's number?\".",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"words": map[string]any{"type": "string", "description": "a contact's name or part of one (none: all)"},
			"from":  map[string]any{"type": "string", "description": "one book only: whatsapp or google (none: every book)"}}},
		Call: func(ctx context.Context, args map[string]any) (string, string) {
			p := procsOf()
			if p == nil {
				return "error", "Her contacts are not ready yet."
			}
			words, _ := args["words"].(string)
			from, _ := args["from"].(string)
			cs, unread := p.Contacts(ctx, strings.TrimSpace(words))
			cs = fromBook(cs, from)
			var b strings.Builder
			// every entry: a book with no words gives a bounded few already (Google's favourites, the WhatsApp groups
			// the person chose: contacts.go)
			for _, c := range cs {
				fmt.Fprintf(&b, "- %s (%s, %s", c.Name, c.Class, c.Provider)
				if c.Number != "" {
					fmt.Fprintf(&b, ", number %s", c.Number)
				}
				if c.Members > 0 {
					fmt.Fprintf(&b, ", %d members", c.Members)
				}
				b.WriteString(")\n")
			}
			if len(unread) > 0 {
				fmt.Fprintf(&b, "Not read just now: %s.\n", strings.Join(unread, ", "))
			}
			if len(cs) == 0 {
				if words != "" {
					return "done", fmt.Sprintf("No contact named %q. %s", words, b.String())
				}
				if strings.TrimSpace(from) != "" {
					return "done", fmt.Sprintf("No contacts in her %s book. %s", strings.TrimSpace(from), b.String())
				}
				return "done", "No contacts in any book of hers. " + b.String()
			}
			return "done", b.String()
		}}
}

// fromBook: the entries of one book (from: a part they are reached by, whatsapp or mail, or their plugin's name or part
// of it, google; "": every book). A book's name was taken for a contact's (claudia, Pocket 193, 2026-12-20: "Who do I
// have in my WhatsApp contacts?" asked for a contact named WhatsApp, and found none).
func fromBook(cs []Contact, from string) []Contact {
	f := strings.ToLower(strings.TrimSpace(from))
	if f == "" {
		return cs
	}
	var out []Contact
	for _, c := range cs {
		if strings.Contains(strings.ToLower(c.Provider), f) || slices.Contains(c.Parts, f) {
			out = append(out, c)
		}
	}
	return out
}
