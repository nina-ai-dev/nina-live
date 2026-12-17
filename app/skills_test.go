package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/agenda"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// plugins writes each plugin.yaml in a folder of its own and lists them in that order.
func plugins(t *testing.T, ys ...string) []Plugin {
	dir := t.TempDir()
	var out []Plugin
	for _, y := range ys {
		name := strings.TrimSpace(strings.TrimPrefix(strings.SplitN(y, "\n", 2)[0], "name:"))
		os.MkdirAll(filepath.Join(dir, name), 0o755)
		os.WriteFile(filepath.Join(dir, name, "plugin.yaml"), []byte(y), 0o644)
		out = append(out, Plugin{Name: name, Path: filepath.Join(dir, name)})
	}
	return out
}

// A plugin's provides: names it the provider of her skills; the old module: media: list still says media.
// CONTROL: a plugin providing nothing is no one's provider.
func TestAPluginProvidesHerSkills(t *testing.T) {
	listed := plugins(t,
		"name: tuya\nmodule: {wasm: nina-tuya.wasm, mcp: true}\n",
		"name: old-google\nmodule: {wasm: nina-google.wasm, mcp: true, media: [videos]}\n",
		"name: google-services\nmodule: {wasm: nina-google.wasm, mcp: true}\nprovides:\n  agenda: {handles: {my_tasks: \"@default\"}}\n  media: [photos]\n  mail: [read, draft]\n")
	if n, p := provider(listed, func(p Provides) bool { return p.Agenda != nil }); n != "google-services" || p.Agenda.Handles["my_tasks"] != "@default" {
		t.Errorf("agenda from %q %+v", n, p)
	}
	if n := mediaPlugin(listed, "videos"); n != "old-google" {
		t.Errorf("videos (the old media: list) from %q", n)
	}
	if n := mediaPlugin(listed, "photos"); n != "google-services" {
		t.Errorf("photos (provides: media) from %q", n)
	}
	if n, _ := provider(listed[:1], func(p Provides) bool { return len(p.Mail) > 0 }); n != "" {
		t.Errorf("CONTROL: mail from a plugin that provides none: %q", n)
	}
}

// Her agenda from a provider's module: its handles become the agenda domain's, its lists and calendars her read
// tools', and each write reaches its nina_agenda_ tools. CONTROLS: the deployment's agenda: section, and a linked
// plugin's agenda, stay hers.
func TestHerAgendaFromAProvidersProcess(t *testing.T) {
	listed := plugins(t, "name: google-services\nmodule: {wasm: nina-google.wasm, mcp: true}\nprovides:\n  agenda: {handles: {nina_cal: primary, my_tasks: \"@default\"}}\n")
	srv, got := fakeMedia(t)
	p := &procs{logf: t.Logf, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")}}
	w := withProvidedAgenda(Config{}, listed, registry.Wiring{}, func() *procs { return p })
	if w.Agenda == nil || w.AgendaHandles["nina_cal"] != "primary" || w.Lists == nil {
		t.Fatalf("no agenda from the provider: %+v", w)
	}
	if kept := withProvidedAgenda(Config{Agenda: map[string]string{"my_tasks": "todo.x"}}, listed, registry.Wiring{}, func() *procs { return p }); kept.Agenda != nil {
		t.Error("CONTROL: the deployment's agenda: section overridden")
	}
	linked := registry.Wiring{Agenda: &procAgenda{}}
	if kept := withProvidedAgenda(Config{}, listed, linked, func() *procs { return p }); kept.Agenda != linked.Agenda {
		t.Error("CONTROL: a linked plugin's agenda overridden")
	}
	ctx := context.Background()
	if err := w.Agenda.AddItem(ctx, "@default", "milk", "", ""); err != nil {
		t.Fatal(err)
	}
	w.Agenda.RemoveItem(ctx, "@default", "milk")
	w.Agenda.CreateEvent(ctx, "primary", "dentist", "2026-12-07 10:00:00", "2026-12-07 11:00:00", "")
	if er, ok := w.Agenda.(agenda.EventRemover); !ok {
		t.Error("her agenda from a provider takes no event off a calendar")
	} else if r, err := er.RemoveHerEvent(ctx, "primary", "dentist", "", "", agenda.Mark); err != nil || r.Left != agenda.LeftTheirs || r.Event != "Dentist (2026-12-07 10:00)" {
		t.Errorf("an event off: %+v %v", r, err)
	} else {
		er.RemoveHerEvent(ctx, "primary", "yoga", "", agenda.ScopeAll, agenda.Mark) // the person's "all of them"
		er.RemoveHerEvent(ctx, "primary", "yoga", "2026-12-08", agenda.ScopeOne, agenda.Mark)
	}
	if items, err := w.Agenda.Items(ctx, "@default"); err != nil || strings.Join(items, ",") != "milk,bread" {
		t.Errorf("items %v %v", items, err)
	}
	if l, c := w.Lists.Lists(), w.Lists.Calendars(); len(l) != 1 || l[0].Name != "My Tasks" || len(c) != 1 || c[0].ID != "primary" {
		t.Errorf("names %+v %+v", l, c)
	}
	if ev, err := w.Lists.Events(ctx, "primary", 72*3600e9, 5); err != nil || len(ev) != 1 {
		t.Errorf("events %v %v", ev, err)
	}
	calls := strings.Join(got(), "\n")
	for _, want := range []string{`nina_agenda_add {"due":"","id":"@default","note":"","summary":"milk"}`, `nina_agenda_remove {"id":"@default","item":"milk"}`,
		`nina_agenda_event {"end":"2026-12-07 11:00:00","id":"primary","note":"","start":"2026-12-07 10:00:00","summary":"dentist"}`,
		`nina_agenda_events {"days":3,"id":"primary","n":5}`, `nina_agenda_unevent {"day":"","id":"primary","note":"(set by Nina)","words":"dentist"}`,
		`nina_agenda_unevent {"day":"","id":"primary","note":"(set by Nina)","which":"all","words":"yoga"}`,
		`nina_agenda_unevent {"day":"2026-12-08","id":"primary","note":"(set by Nina)","which":"this","words":"yoga"}`} {
		if !strings.Contains(calls, want) {
			t.Errorf("not called: %s\n%s", want, calls)
		}
	}
}

// Her mail tool: search, read and draft through the provider's nina_mail_ tools, its answer in words. CONTROLS: a draft
// with no recipient, a read with no thread, and an unknown action ask nothing of the provider; no provider, no tool.
func TestHerMailFromAProvider(t *testing.T) {
	listed := plugins(t, "name: google-services\nmodule: {wasm: nina-google.wasm, mcp: true}\nprovides: {mail: [read, draft]}\n")
	srv, got := fakeMedia(t)
	p := &procs{logf: t.Logf, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")}}
	_ = listed
	tools := withMail(func() *procs { return p })
	if len(tools) != 1 || tools[0].Name != "mail" {
		t.Fatalf("tools %+v", tools)
	}
	if liveOffer(func() *procs { return p }, false)("mail") {
		t.Error("CONTROL: her mail tool offered to her voice with no provider running")
	}
	runs(p, "google-services", strings.TrimPrefix(srv.URL, "http://"), Provides{Mail: []string{"read", "draft"}})
	ctx := context.Background()
	call := tools[0].Call
	for _, c := range []struct {
		args         map[string]any
		status, text string
	}{
		{map[string]any{"action": "search", "query": "is:unread"}, "done", "nina_mail_search answered"},
		{map[string]any{"action": "read", "thread": "t1"}, "done", "nina_mail_read answered"},
		{map[string]any{"action": "draft", "reply_to": "m1", "body": "Thank you"}, "done", "nina_mail_draft answered"},
		{map[string]any{"action": "draft", "body": "to whom?"}, "error", "recipient"},
		{map[string]any{"action": "read"}, "error", "thread"},
		{map[string]any{"action": "send", "to": "a@b", "body": "x"}, "error", "action"},
	} {
		if s, text := call(ctx, c.args); s != c.status || !strings.Contains(text, c.text) {
			t.Errorf("%v: %s %q", c.args, s, text)
		}
	}
	if n := len(got()); n != 3 {
		t.Errorf("the provider was asked %d times, want 3: %v", n, got())
	}
}

// Her screens are told what each plugin provides, so her own card for a skill shows whoever provides it; a plugin with
// no cards of its own is told too when it provides something. Contacts: her People card's button shows with a book. CONTROL: one providing nothing and bringing no cards is not.
func TestHerScreensAreToldWhatEachPluginProvides(t *testing.T) {
	listed := plugins(t,
		"name: google-services\nweb: web/cards.json\nmodule: {wasm: nina-google.wasm, media: [videos]}\nprovides: {agenda: {handles: {my_tasks: x}}, media: [photos], mail: [read, draft], contacts: [find, read]}\n",
		"name: communication\nmodule: {wasm: nina-communication.wasm, channel: whatsapp}\nprovides: {contacts: [find, read]}\n",
		"name: tuya\nmodule: {wasm: nina-tuya.wasm}\n")
	os.MkdirAll(filepath.Join(listed[0].Path, "web"), 0o755)
	os.WriteFile(filepath.Join(listed[0].Path, "web", "cards.json"), []byte(`{"title": "Google"}`), 0o644)
	got := map[string]any{}
	for _, v := range pluginsView(loadPlugins(listed, t.Logf)) {
		got[v["name"].(string)] = v["provides"]
	}
	if g, _ := got["google-services"].(map[string]any); g["agenda"] != true || strings.Join(g["media"].([]string), ",") != "photos,videos" || len(g["mail"].([]string)) != 2 {
		t.Errorf("google %+v", got["google-services"])
	} else if len(must[[]string](g["contacts"])) != 2 {
		t.Errorf("google's contacts %+v", got["google-services"])
	}
	if c, _ := got["communication"].(map[string]any); c == nil || c["messaging"].([]string)[0] != "whatsapp" || len(must[[]string](c["contacts"])) != 2 {
		t.Errorf("communication %+v", got["communication"])
	}
	if _, ok := got["tuya"]; ok {
		t.Error("CONTROL: a plugin providing nothing, with no cards, told")
	}
}

// must: v as a T, or T's zero value (a missing key reads as empty, not a panic)
func must[T any](v any) T { t, _ := v.(T); return t }
