package app

import (
	"context"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-core/agenda"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// runs: a plugin of hers running at addr that provides pv (as her supervisor holds one started); gone takes it away.
func runs(p *procs, name, addr string, pv Provides) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sups == nil {
		p.sups = map[string]*plugSup{}
	}
	if p.running == nil {
		p.running = map[string]string{}
	}
	p.sups[name] = &plugSup{name: name, state: "ready", gen: 1, toolsGen: 1, proc: Process{Provides: pv}}
	p.running[name] = addr
}

func gone(p *procs, name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.sups, name)
	delete(p.running, name)
}

// Every skill a plugin provides is hers while it runs, found among her running plugins at each use, with no restart
// (the user, 2026-12-17: one registry): mail, news, videos, photos, her agenda (its handles with it). Her voice is
// offered mail, news and add_photos at a session opened while their plugin runs. CONTROLS: before it runs and once it
// is taken away, each says no plugin provides it (nothing reached) and her voice is not offered it.
func TestEachSkillIsHersWhileItsPluginRuns(t *testing.T) {
	srv, got := fakeMedia(t)
	addr := strings.TrimPrefix(srv.URL, "http://")
	p := &procs{logf: t.Logf}
	procsOf := func() *procs { return p }
	offer := liveOffer(procsOf, true)
	mail, news := withMail(procsOf)[0], withNews(procsOf)[0]
	videos, photos := &procMedia{liveSkill(procsOf, hasMedia("videos"))}, &procMedia{liveSkill(procsOf, hasMedia("photos"))}
	ag := liveAgenda(Config{}, registry.Wiring{}, nil, procsOf)
	host := &agenda.Host{Backend: ag, EntitiesOf: ag.handles}
	ctx := context.Background()
	none := func(when string) {
		t.Helper()
		for _, n := range []string{"mail", "news", "add_photos"} {
			if offer(n) {
				t.Errorf("%s: %s offered to her voice", when, n)
			}
		}
		if s, text := mail.Call(ctx, map[string]any{"action": "search", "query": "is:unread"}); s == "done" || !strings.Contains(text, "no plugin of hers provides it") {
			t.Errorf("%s: mail: %s %q", when, s, text)
		}
		if _, err := videos.Search(ctx, "rain", 3); err != errNoProvider {
			t.Errorf("%s: videos: %v", when, err)
		}
		if host.EntitiesOf() != nil || ag.Lists() != nil {
			t.Errorf("%s: agenda handles or lists: %v %v", when, host.EntitiesOf(), ag.Lists())
		}
	}
	none("before any plugin runs")
	if len(got()) != 0 {
		t.Fatalf("a provider asked with none running: %v", got())
	}
	runs(p, "google-services", addr, Provides{Mail: []string{"read"}, Media: []string{"videos", "photos"},
		Agenda: &AgendaProvides{Handles: map[string]string{"nina_cal": "primary"}}})
	runs(p, "feeds", addr, Provides{News: []string{"headlines"}})
	for _, n := range []string{"mail", "news", "add_photos"} {
		if !offer(n) {
			t.Errorf("installed: %s not offered to her next voice session", n)
		}
	}
	if s, _ := news.Call(ctx, map[string]any{}); s != "done" {
		t.Errorf("news, its plugin running: %s", s)
	}
	videos.Search(ctx, "rain", 3)
	photos.NewPicking(ctx)
	ag.Lists() // her agenda's lists and calendars named by the plugin that provides it now
	if host.EntitiesOf()["nina_cal"] != "primary" {
		t.Errorf("her agenda's handles: %v", host.EntitiesOf())
	}
	calls := strings.Join(got(), "\n")
	for _, want := range []string{"nina_news_headlines", "nina_videos_search", "nina_photos_new", "nina_agenda_names"} {
		if !strings.Contains(calls, want) {
			t.Errorf("%s not reached: %s", want, calls)
		}
	}
	gone(p, "google-services")
	gone(p, "feeds")
	n := len(got())
	none("taken away")
	if len(got()) != n {
		t.Errorf("a plugin taken away still asked: %v", got()[n:])
	}
}
