package app

import (
	"context"
	"fmt"
	stdlog "log"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"github.com/nina-ai-dev/nina-live/homedomain"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// WithHome is the deployment's backends with the home's integration (a plugin with registry.Home: Home Assistant's,
// nina-ha-plugin) before her start: the home's map discovered from its registries (HomeMap: home.discover), then its
// far ends over that map: its devices, its readings, its lists, its players. A part the deployment already gives
// stays the deployment's (the tablet's music is its own player). Without such a plugin installed (or listed), the map
// as before and the backends unchanged: no home (the user, 2026-11-29: the plugins are installed first).
func WithHome(ctx context.Context, c Config, b Backends) (Backends, error) {
	listed, _ := pluginList(c)
	off := disabledAtStart(c)
	bound, _ := activeBinding(listed, off, stdlog.Printf)
	before := c
	if err := bound.selectComposition(ctx, &c); err != nil {
		// the widest that can be taken in its place, as New takes it (fallbackBinding); none: New reports the disabled premises
		alt, set, _ := fallbackBinding(ctx, before, listed, off, bound.Plugin)
		if alt == nil {
			return b, nil
		}
		c = set
	}
	// a home in its own process (remotehome.go): started now, before her, and wired over its MCP
	if p, hw, ok, err := startRemoteHome(ctx, c, listed); ok {
		if Stopped(ctx, err) { // her start stopped (the service restarted): a stop, not a home to set
			stdlog.Printf("home: %v", err)
			b.homeProcs = p
			return b, err
		}
		if err != nil { // its process runs (its settings, Home Assistant away): she starts without a home, and says so
			stdlog.Printf("home: %v: no home until it is set (her Settings)", err)
			b.homeProcs = p
			_, err := HomeMap(ctx, c, nil)
			return b, err
		}
		b = homeOver(b, hw)
		b.homeProcs = p
		return b, nil
	}
	var ls []registry.Listed
	for _, p := range listed {
		ls = append(ls, registry.Listed{Name: p.Name, Dir: expand(p.Path), Config: p.Config})
	}
	for _, a := range registry.Activate(ls, expand, stdlog.Printf) {
		pluginEnv(&a.Env, c)
		h, ok := a.Plugin.(registry.Home)
		if !ok {
			continue
		}
		fetch := func(ctx context.Context, prev, ov []byte) (*registry.Discovery, error) {
			d, err := h.Discover(ctx, a.Env, prev, ov)
			if err == nil && d == nil {
				err = fmt.Errorf("%s discovers no home", a.Name())
			}
			return d, err
		}
		path, err := HomeMap(ctx, c, fetch)
		var m *semhome.Map
		if err == nil {
			m, err = semhome.LoadMap(path)
		}
		var hw registry.HomeWiring
		if err == nil {
			err = h.WireHome(ctx, a.Env, m, path, &hw)
		}
		if err != nil { // no home yet (its token not made, Home Assistant away at a first start): she starts, and says so
			stdlog.Printf("home: %s: %v: no home until it is set (her Settings: %s)", a.Name(), err, a.Name())
			break
		}
		stdlog.Printf("home: %s (%s)", a.Name(), path)
		return homeOver(b, hw), nil
	}
	_, err := HomeMap(ctx, c, nil) // no home: the map as written, or the last discovery's (its path for the rules' host)
	return b, err
}

// homeOver fills the deployment's empty parts with the home's.
func homeOver(b Backends, h registry.HomeWiring) Backends {
	if b.Device == nil || isNoDevice(b.Device) {
		if h.Device != nil {
			b.Device = h.Device
		}
	}
	if b.Carrier == nil {
		b.Carrier, b.Discovered, b.Rediscover = h.Carrier, h.Discovered, h.Rediscover
	}
	if b.Agenda == nil {
		b.Agenda, b.AgendaHandles = h.Agenda, h.AgendaHandles
	}
	if b.Music == nil {
		b.Music = h.Music
	}
	b.Hosts = append(b.Hosts, h.Hosts...)
	b.Hush = append(b.Hush, h.Hush...)
	if b.Publish == nil {
		b.Publish = h.Publish
	}
	if b.Reader == nil {
		b.Reader = h.Reader
	}
	if b.Observed == nil {
		b.Observed = h.Observed
	}
	if b.Watch == nil {
		if watch := h.Watch; watch != nil { // a home plugin's (plugin.HomeWiring) writes a home's events
			b.Watch = func(ctx context.Context, apply func(sw.Event) (sw.Out, error), line func(key, text string)) {
				watch(ctx, homedomain.HomeApply(apply), line)
			}
		}
	}
	if b.Presence == nil {
		b.Presence = h.Presence
	}
	if b.Albums == nil {
		b.Albums = h.Albums
	}
	b.Tools = append(b.Tools, h.Tools...)
	b.TaskTools = append(b.TaskTools, h.TaskTools...)
	b.Has = append(b.Has, h.Has...)
	return b
}

func isNoDevice(d any) bool { _, ok := d.(NoDevice); return ok }
