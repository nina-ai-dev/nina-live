package app

// Nina's skills and the plugins that provide them (nina-narratives methodology/SKILLS-AND-PROVIDERS.md; the user,
// 2026-12-04): a skill is hers, its port, its rules and its card; a plugin's process provides it over MCP, with her
// own tools on its server (nina_<skill>_*, never her tasks'). A plugin says what it provides in its plugin.yaml:
//
//	provides:
//	  agenda:    {handles: {nina_cal: primary, my_tasks: "@default"}}   # agenda.Backend, her read tools' lists
//	  media:     [videos, photos]                                       # her screen's videos, her albums' picker
//	  mail:      [read, draft]                                          # her mail tool (no send: the person sends)
//	  news:      [headlines]                                            # her news tool: her voice's own read, no task
//
// The old process: media: list is read as provides: media.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nina-ai-dev/nina-core/agenda"
	"github.com/nina-ai-dev/nina-core/core"
	nlog "github.com/nina-ai-dev/nina-core/log"
	"github.com/nina-ai-dev/nina-core/tasks"
	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/websearch"
)

// Provides is what a plugin's process provides of her skills.
type Provides struct {
	Agenda *AgendaProvides `yaml:"agenda"`
	Media  []string        `yaml:"media"` // videos, photos
	Mail   []string        `yaml:"mail"`  // read, draft
	// Contacts: a book for her contacts facility (contacts.go): find, read (nina_contacts_*; a channel's: her book)
	Contacts []string `yaml:"contacts"`
	// News: her news tool (news): the headlines of the feeds the person follows, its tool nina_news_headlines {top}
	// answering in words (nina-feeds-plugin 0.2.0)
	News []string `yaml:"news"`
	// Search: her web search's own engine (nina-searxng): its tool nina_web_search {query, top} answers as
	// SearXNG's JSON does
	Search bool `yaml:"search"`
}

// AgendaProvides: the agenda domain's handles on the provider's own calendars and lists.
type AgendaProvides struct {
	Handles map[string]string `yaml:"handles"`
}

// provider: the first listed plugin whose process provides what has asks for ("" none), and what it provides.
func provider(listed []Plugin, has func(Provides) bool) (string, Provides) {
	for _, p := range listed {
		if p.Path == "" {
			continue
		}
		proc, _, ok, _ := pluginProcess(expand(p.Path)) // what it declares (its binary missing: its start says so)
		if ok && has(proc.Provides) {
			return p.Name, proc.Provides
		}
	}
	return "", Provides{}
}

// provider: the name of her running plugin that provides it ("" none; the first by name), from what each declared at
// its start, so that one installed while she runs is found at once.
func (p *procs) provider(has func(Provides) bool) string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	sups := make([]*plugSup, 0, len(p.sups))
	for _, s := range p.sups {
		sups = append(sups, s)
	}
	p.mu.Unlock()
	slices.SortFunc(sups, func(a, b *plugSup) int { return strings.Compare(a.name, b.name) })
	for _, s := range sups {
		if has(s.proc.Provides) && s.status().State != "stopped" {
			return s.name
		}
	}
	return ""
}

// providesOf: what a running plugin of hers declared it provides (zero: none such).
func (p *procs) providesOf(name string) Provides {
	if p == nil || name == "" {
		return Provides{}
	}
	if s := p.sup(name); s != nil {
		return s.proc.Provides
	}
	return Provides{}
}

// searchPlugin is her web search's own engine (websearch.Searcher.Engine): the plugin that provides search found at
// each call, so one installed, turned off or taken away while she runs counts at once, no restart (the user,
// 2026-12-09). Its tool nina_web_search answers in SearXNG's JSON.
type searchPlugin struct {
	procs func() *procs
	mu    sync.Mutex
	ps    *procSkill // the last one's (its MCP session kept while it is the same plugin)
}

func (s *searchPlugin) search(ctx context.Context, query string) ([]byte, error) {
	n := s.procs().provider(func(p Provides) bool { return p.Search })
	if n == "" {
		return nil, websearch.ErrNoEngine
	}
	s.mu.Lock()
	if s.ps == nil || s.ps.name != n {
		s.ps = &procSkill{name: n, procs: s.procs}
	}
	ps := s.ps
	s.mu.Unlock()
	var raw json.RawMessage
	err := ps.call(ctx, "nina_web_search", map[string]any{"query": query, "top": 10}, &raw)
	return raw, err
}

// procSkill calls one plugin's process for one of her skills: each call finds the process then (her tools are made
// before her processes start), and a process not up is an error of that call only.
type procSkill struct {
	name  string
	procs func() *procs // hers, once made
	// has: a skill of whichever running plugin provides it, found at each use (name ""), so that one installed, turned
	// off or taken away while she runs counts at once, no restart (the user, 2026-12-17: one registry, her running
	// plugins)
	has func(Provides) bool
	mu  sync.Mutex
	rh  *remoteHome // its MCP client (remoteHome's call: JSON answers, a lost session opened again)
	url string
}

// liveSkill: a skill of the running plugin that provides it, found at each use.
func liveSkill(procsOf func() *procs, has func(Provides) bool) procSkill {
	return procSkill{procs: procsOf, has: has}
}

// who: the plugin that answers for it now ("": none runs that provides it).
func (m *procSkill) who() string {
	if m.has == nil {
		return m.name
	}
	return m.procs().provider(m.has)
}

// errNoProvider: no plugin of hers that provides the skill runs now.
var errNoProvider = errors.New("no plugin of hers provides it now; one from her market brings it, no restart")

func (m *procSkill) call(ctx context.Context, tool string, args map[string]any, out any) error {
	name := m.who()
	if name == "" {
		return errNoProvider
	}
	var addr string
	if p := m.procs(); p != nil {
		addr = p.addr(name)
	}
	if addr == "" {
		return fmt.Errorf("%s is not running", name)
	}
	url := "http://" + addr + "/mcp"
	m.mu.Lock()
	if m.rh == nil || m.url != url { // started again elsewhere, or another plugin provides it now
		m.rh, m.url = &remoteHome{name: name, url: url}, url
	}
	rh := m.rh
	m.mu.Unlock()
	err := rh.call(ctx, tool, args, out)
	if err == nil {
		m.procs().touched(ctx, name)
	}
	return err
}

// touched: a call into plugin NAME went through (her skill's, a card's, a task's tool): when that plugin keeps her
// agenda, her calendars and lists are read again now, so every card showing them follows, whoever changed them (the
// user, 2026-12-19: "I removed the task by opening task list from agenda, but agenda did not update"). The observer's
// own reads (isOwnRead) poke nobody.
func (p *procs) touched(ctx context.Context, name string) {
	if p == nil || p.agendaChanged == nil || isOwnRead(ctx) || p.providesOf(name).Agenda == nil {
		return
	}
	p.agendaChanged()
}

// procAgenda: a provider's calendars and lists, as the agenda domain's backend (agenda.Backend) and her read tools'
// lists and calendars (registry.Lists).
type procAgenda struct {
	procSkill
	nmu   sync.Mutex
	named struct{ Lists, Calendars []registry.Named }
	at    time.Time
	from  string // the plugin the names are of
}

// handles: the agenda domain's handles on the lists and calendars of the plugin that provides her agenda now (its
// plugin.yaml's provides: agenda: handles; none: nil, every write refused by her agenda's host).
func (a *procAgenda) handles() map[string]string {
	p := a.procs()
	if a := p.providesOf(a.who()).Agenda; a != nil {
		return a.Handles
	}
	return nil
}

// write: one of the agenda host's writes, made only after her rules admitted it (agenda.Host.OnEvent): its deed rides
// on the call as admitted, so a provider's prompt to confirm it is answered by that admission (confirm.go).
func (a *procAgenda) write(ctx context.Context, tool, deed, class string, args map[string]any, out any) error {
	return a.call(a.admit(ctx, tool, deed, class, args), tool, args, out)
}

func (a *procAgenda) admit(ctx context.Context, tool, deed, class string, args map[string]any) context.Context {
	return withDeed(ctx, heldDeed{plugin: a.who(), tool: tool, deed: deed, class: class, args: args, admitted: true})
}

func (a *procAgenda) CreateEvent(ctx context.Context, id, summary, start, end, note string) error {
	return a.write(ctx, "nina_agenda_event", "add", "appointment", map[string]any{"id": id, "summary": summary, "start": start, "end": end, "note": note}, nil)
}

func (a *procAgenda) AddItem(ctx context.Context, id, summary, due, note string) error {
	return a.write(ctx, "nina_agenda_add", "add", "entry", map[string]any{"id": id, "summary": summary, "due": due, "note": note}, nil)
}

func (a *procAgenda) RemoveItem(ctx context.Context, id, item string) error {
	return a.write(ctx, "nina_agenda_remove", "remove", "entry", map[string]any{"id": id, "item": item}, nil)
}

// RemoveHerEvent: one of her own events off a calendar (agenda.EventRemover), the provider judging by her mark; a
// repeating event's scope as the provider's which (this: one occurrence; all: the series).
func (a *procAgenda) RemoveHerEvent(ctx context.Context, id, words, day, scope, mark string) (agenda.Removal, error) {
	var r agenda.Removal
	args := map[string]any{"id": id, "words": words, "day": day, "note": mark}
	switch scope {
	case agenda.ScopeOne:
		args["which"] = "this"
	case agenda.ScopeAll:
		args["which"] = "all"
	}
	err := a.write(ctx, "nina_agenda_unevent", "remove", "appointment", args, &r)
	return r, err
}

// CheckHerEvent: what RemoveHerEvent would do, doing nothing (agenda.EventChecker), by the provider's own check
// (nina_agenda_unevent_check, as nina_agenda_unevent's arguments); a provider without that tool answers an error, and
// her agenda then asks nothing before it tries. Never nina_agenda_unevent itself: an older provider would remove.
func (a *procAgenda) CheckHerEvent(ctx context.Context, id, words, day, scope, mark string) (agenda.Removal, error) {
	var r agenda.Removal
	args := map[string]any{"id": id, "words": words, "day": day, "note": mark}
	switch scope {
	case agenda.ScopeOne:
		args["which"] = "this"
	case agenda.ScopeAll:
		args["which"] = "all"
	}
	err := a.call(ctx, "nina_agenda_unevent_check", args, &r)
	return r, err
}

// Items: a list's open items (agenda.Backend; its status: needs_action only, the provider's open ones).
func (a *procAgenda) Items(ctx context.Context, id string) ([]string, error) {
	var r struct{ Items []string }
	err := a.call(ctx, "nina_agenda_items", map[string]any{"id": id}, &r)
	return r.Items, err
}

func (a *procAgenda) names() (l, c []registry.Named) {
	a.nmu.Lock()
	defer a.nmu.Unlock()
	if who := a.who(); who != a.from { // another plugin provides her agenda now, or none: its own names, at once
		a.named, a.at, a.from = struct{ Lists, Calendars []registry.Named }{}, time.Time{}, who
	}
	if a.from != "" && time.Since(a.at) > time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var n struct{ Lists, Calendars []registry.Named }
		if err := a.call(ctx, "nina_agenda_names", nil, &n); err == nil {
			a.named, a.at = n, time.Now()
		}
	}
	return a.named.Lists, a.named.Calendars
}

// Lists: registry.Lists (kept a minute; the provider not up: none).
func (a *procAgenda) Lists() []registry.Named { l, _ := a.names(); return l }

// Calendars: registry.Lists.
func (a *procAgenda) Calendars() []registry.Named { _, c := a.names(); return c }

// Events: registry.Lists.
func (a *procAgenda) Events(ctx context.Context, id string, window time.Duration, n int) ([]string, error) {
	var r struct{ Events []string }
	err := a.call(ctx, "nina_agenda_events", map[string]any{"id": id, "days": max(1, int(window.Hours()/24)), "n": n}, &r)
	return r.Events, err
}

// agendaLists is procAgenda as registry.Lists, whose Items takes a status (the provider gives its open items).
type agendaLists struct{ *procAgenda }

func (l agendaLists) Items(ctx context.Context, id, _ string) ([]string, error) {
	return l.procAgenda.Items(ctx, id)
}

// liveAgenda: her agenda when neither a linked plugin, nor the deployment (its agenda: section), nor her home has one:
// the running plugin that provides an agenda, found at each use, its handles with it (procAgenda.handles), so one
// installed, turned off or taken away while she runs counts at once, no restart (the user, 2026-12-17). nil: one of
// those has hers (withProvidedAgenda, at her start, keeps the household's shopping list the home's).
func liveAgenda(c Config, w registry.Wiring, home agenda.Backend, procsOf func() *procs) *procAgenda {
	if w.Agenda != nil || len(c.Agenda) > 0 || home != nil {
		return nil
	}
	return &procAgenda{procSkill: liveSkill(procsOf, func(p Provides) bool { return p.Agenda != nil })}
}

// withProvidedAgenda: a provider's agenda when no linked plugin brought one and the deployment names none (its
// agenda: section wins). The household's shopping list stays the home's (keepShopping, at the agenda's wiring).
func withProvidedAgenda(c Config, listed []Plugin, w registry.Wiring, procsOf func() *procs) registry.Wiring {
	if w.Agenda != nil || len(c.Agenda) > 0 {
		return w
	}
	n, p := provider(listed, func(p Provides) bool { return p.Agenda != nil })
	if n == "" {
		return w
	}
	a := &procAgenda{procSkill: procSkill{name: n, procs: procsOf}}
	w.Agenda, w.AgendaHandles = a, p.Agenda.Handles
	if w.Lists == nil {
		w.Lists = agendaLists{a}
	}
	return w
}

// providesMedia: the old process: media: list, read as provides: media.
func providesMedia(p Process) []string {
	return slices.Concat(p.Provides.Media, p.Media)
}

// mailTool is her mail skill (the voice's and the tasks'), whoever provides it: search, read a thread, draft. No
// sending: a draft waits in the person's mailbox, and the person sends it (a send would be a lasting deed for her
// rules, with consent: the proposal service's, not yet).
func mailTool(m *procSkill) tasks.Tool {
	str := func(a map[string]any, k string) string { v, _ := a[k].(string); return strings.TrimSpace(v) }
	return tasks.Tool{Name: "mail", Domain: "mail",
		Description: "The person's mail. search: the threads a search finds (default the inbox; who, subject, when, a line, " +
			"the thread's id); read: one thread's messages (by its id); draft: write a draft for the person to read and " +
			"send (never sent by you; a reply: reply_to is a message's id from read).",
		Parameters: map[string]any{"type": "object", "required": []any{"action"}, "properties": map[string]any{
			"action":   map[string]any{"type": "string", "enum": []any{"search", "read", "draft"}},
			"query":    map[string]any{"type": "string", "description": "search: the mail's own search words (e.g. is:unread, from:anna)"},
			"thread":   map[string]any{"type": "string", "description": "read: the thread's id"},
			"to":       map[string]any{"type": "string", "description": "draft: the recipients' addresses, comma separated (not for a reply); \"it\": what is before them (her host fills it)"},
			"subject":  map[string]any{"type": "string", "description": "draft: the subject (not for a reply)"},
			"body":     map[string]any{"type": "string", "description": "draft: the text, plain"},
			"reply_to": map[string]any{"type": "string", "description": "draft: a message's id, to reply to it"},
		}},
		Call: func(ctx context.Context, a map[string]any) (string, string) {
			var tool string
			args := map[string]any{}
			switch str(a, "action") {
			case "search":
				tool, args["query"] = "nina_mail_search", str(a, "query")
			case "read":
				if str(a, "thread") == "" {
					return "error", "read needs the thread's id (search gives it)"
				}
				tool, args["thread"] = "nina_mail_read", str(a, "thread")
			case "draft":
				// its text: a body, or a subject alone (Pascal, 2026-12-13: "a mail: case ten" came as the subject)
				if (str(a, "body") == "" && str(a, "subject") == "") || (str(a, "to") == "" && str(a, "reply_to") == "") {
					return "error", "a draft needs its text (a body or a subject) and a recipient (or the message it replies to)"
				}
				tool = "nina_mail_draft"
				for _, k := range []string{"to", "subject", "body", "reply_to"} {
					args[k] = str(a, k)
				}
				// "it": what is before them (a contact's mail touched on her People card), filled by her host for the
				// draft's deed, as her own ties say (app/ontology.yaml: mail draft, tell on a person: adhoc-to-rules
				// T12); the task never names it (Pascal, 2026-12-13: case 9)
				deed, class := ownDeed("mail", map[string]any{"action": "draft"})
				var it func(string) (core.Entry, string)
				if p := m.procs(); p != nil {
					it = p.it
				}
				filled, ask, meant, onYes := fillItMeant(it, deed, map[string]any{"to": args["to"]})
				// a part of what is before them a mail does not reach (a contact's WhatsApp entry touched): no draft to
				// its WhatsApp id; the refusal names the skill that does (app/ontology.yaml reaches; claudia, T12 + T13's
				// review)
				if (ask == "" || onYes != nil) && !own["mail"].reaches(meant.Reach) {
					return "refused", unreached("Not drafted", deed, meant.Reach)
				}
				if ask != "" && onYes != nil { // before them a while ago: held for the person's yes
					var confirm func(core.Held) string
					if p := m.procs(); p != nil {
						confirm = p.confirm
					}
					yes := maps.Clone(args)
					yes["to"] = onYes["to"]
					first := context.WithoutCancel(ctx)
					return holdMeant(confirm, m.who(), tool, deed, firstOf(meant.Class, class),
						fmt.Sprintf("draft a mail to %s saying %q", meant.Name, firstOf(str(a, "body"), str(a, "subject"))), ask, yes,
						func(a map[string]any) (string, string) {
							var res string
							if err := m.call(first, tool, a, &res); err != nil {
								return "error", err.Error()
							}
							return "done", res
						})
				}
				if ask != "" {
					return "refused", ask
				}
				args["to"] = filled["to"]
			default:
				return "error", "action: search, read or draft"
			}
			var text string
			err := m.call(ctx, tool, args, &text)
			if c, ok := chooseOf(text); err == nil && ok { // close to contacts: which one is the person's (askperson.go)
				var which func(core.Which) bool
				if p := m.procs(); p != nil {
					which = p.which
				}
				first := context.WithoutCancel(ctx)
				var again func(map[string]any) (string, error)
				again = func(a map[string]any) (string, error) {
					var res string
					if err := m.call(first, tool, a, &res); err != nil {
						return "", err
					}
					if c2, more := chooseOf(res); more {
						st, words := offerChoose(which, tool, c2, a, again)
						if st == "refused" {
							return "", fmt.Errorf("%s", words)
						}
						return words, nil
					}
					return res, nil
				}
				return offerChoose(which, tool, c, args, again)
			}
			if ask, ok := askOf(text); err == nil && ok { // an address its book does not know: the person's yes first (askperson.go)
				var confirm func(core.Held) string
				if p := m.procs(); p != nil {
					confirm = p.confirm
				}
				return holdAsk(confirm, m.who(), tool, "add", "record", ask, func(confirmed string) (string, error) {
					again := map[string]any{confirmedArg: confirmed}
					for k, v := range args {
						again[k] = v
					}
					var res string
					if err := m.call(context.WithoutCancel(ctx), tool, again, &res); err != nil {
						return "", err
					}
					if _, still := askOf(res); still {
						return "", fmt.Errorf("%s asked again after the person's yes", tool)
					}
					return res, nil
				})
			}
			if errors.Is(err, errNoProvider) { // its plugin taken away or turned off while she runs
				return "error", "No plugin of hers provides mail now: " + errNoProvider.Error()
			}
			if err != nil {
				nlog.ReportDiagnostic(ctx, "mail", tool, err.Error())
				return "error", "The mail service couldn't complete that request."
			}
			return "done", text
		}}
}

// newsTool is her news skill, whoever provides it: the headlines of the news sites and blogs the person follows, a
// read her voice makes itself (the user and nina-controller, 2026-12-13: "what is the news today?" is a question; her
// rules leave a deed a question names, and handing it to a task is one, so she had no headlines and searched the web).
// A read passes her gate as it is (gate.go): no task, no rule asked.
func newsTool(m *procSkill) tasks.Tool {
	return tasks.Tool{Name: "news", Domain: "news", Bound: true,
		Description: "The news: the latest headlines of the news sites and blogs the person follows (their feeds, not the " +
			"web), each with its publisher. For \"what's the news\", \"what is in the news today\", \"any news?\": call this " +
			"first, and say the headlines as it says, each as its publisher's. When it says no feed is followed, say so; do " +
			"not search the web for the news instead.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"top": map[string]any{"type": "integer", "description": "how many headlines (default 5, at most 10)"}}},
		Call: func(ctx context.Context, a map[string]any) (string, string) {
			args := map[string]any{}
			if n, ok := a["top"].(float64); ok && n > 0 {
				args["top"] = int(n)
			}
			var text string
			if err := m.call(ctx, "nina_news_headlines", args, &text); errors.Is(err, errNoProvider) {
				return "error", "No plugin of hers provides news now: " + errNoProvider.Error()
			} else if err != nil {
				nlog.ReportDiagnostic(ctx, "news", "nina_news_headlines", err.Error())
				return "error", "The news feeds couldn't be read just now."
			}
			return "done", text
		}}
}

// hasNewsNow, hasMailNow: a running plugin of hers provides it (her voice's news and mail tools are declared to a
// session only then: liveOffer).
func hasNewsNow(p Provides) bool { return len(p.News) > 0 }
func hasMailNow(p Provides) bool { return len(p.Mail) > 0 }

// withNews: her news tool, over whichever running plugin provides news at each use (none: it says so; her voice is
// offered it only while one runs: liveOffer).
func withNews(procsOf func() *procs) []tasks.Tool {
	ps := liveSkill(procsOf, hasNewsNow)
	return []tasks.Tool{newsTool(&ps)}
}

// hasNews: her news tool is among the tools.
func hasNews(ts []tasks.Tool) bool {
	for _, t := range ts {
		if t.Name == "news" {
			return true
		}
	}
	return false
}

// withMail: her mail tool, over whichever running plugin provides mail at each use (as withNews).
func withMail(procsOf func() *procs) []tasks.Tool {
	ps := liveSkill(procsOf, hasMailNow)
	return []tasks.Tool{mailTool(&ps)}
}

// liveOffer: her voice's tools that are there only while a running plugin provides them, declared to a session only
// then (fsttm-live Tools.Offer): mail, news; add_photos when her photos are a plugin's (photosLive). The rest always.
func liveOffer(procsOf func() *procs, photosLive bool) func(string) bool {
	return func(name string) bool {
		p := procsOf()
		switch name {
		case "mail":
			return p.provider(hasMailNow) != ""
		case "news":
			return p.provider(hasNewsNow) != ""
		case "contacts": // her contacts read (pluginreads.go): while a running plugin provides contacts
			return p != nil && (&contacts{procs: procsOf}).Provided()
		case "add_photos":
			return !photosLive || p.provider(hasMedia("photos")) != ""
		}
		return true
	}
}
