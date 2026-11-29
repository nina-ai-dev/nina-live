package app

import (
	"context"
	"fmt"
	stdlog "log"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/discover"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// WithHome is the deployment's backends with the home's integration (a plugin with registry.Home: Home Assistant's,
// nina-ha-plugin) before her start: the home's map discovered from its registries (HomeMap: home.discover), then its
// far ends over that map: its devices, its readings, its lists, its players. A part the deployment already gives
// stays the deployment's (the tablet's music is its own player). Without such a plugin installed (or listed), the map
// as before and the backends unchanged: no home (the user, 2026-11-29: the plugins are installed first).
func WithHome(ctx context.Context, c Config, b Backends) (Backends, error) {
	listed, _ := pluginList(c)
	var ls []registry.Listed
	for _, p := range listed {
		ls = append(ls, registry.Listed{Name: p.Name, Dir: expand(p.Path), Config: p.Config})
	}
	for _, a := range registry.Activate(ls, expand, stdlog.Printf) {
		h, ok := a.Plugin.(registry.Home)
		if !ok {
			continue
		}
		fetch := func(ctx context.Context) (discover.Registries, error) {
			r, err := h.Registries(ctx, a.Env)
			if err != nil {
				return discover.Registries{}, err
			}
			if r == nil {
				return discover.Registries{}, fmt.Errorf("%s lists no registries", a.Name())
			}
			return *r, nil
		}
		path, err := HomeMap(ctx, c, fetch)
		if err != nil {
			return b, err
		}
		m, err := semhome.LoadMap(path)
		if err != nil {
			return b, fmt.Errorf("the home's map %s: %w", path, err)
		}
		var hw registry.HomeWiring
		if err := h.WireHome(ctx, a.Env, m, path, &hw); err != nil {
			return b, fmt.Errorf("plugin %s: %w", a.Name(), err)
		}
		stdlog.Printf("home: %s (%s)", a.Name(), path)
		return homeOver(b, hw), nil
	}
	_, err := HomeMap(ctx, c, nil) // no home's plugin: the map as written (its path for the rules' host)
	return b, err
}

// homeOver fills the deployment's empty parts with the home's.
func homeOver(b Backends, h registry.HomeWiring) Backends {
	if b.Device == nil || isNoDevice(b.Device) {
		if h.Device != nil {
			b.Device = h.Device
		}
	}
	if b.Agenda == nil {
		b.Agenda = h.Agenda
	}
	if b.Music == nil {
		b.Music = h.Music
	}
	if b.Glow == nil {
		b.Glow = h.Glow
	}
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
		b.Watch = h.Watch
	}
	if b.Presence == nil {
		b.Presence = h.Presence
	}
	if b.Albums == nil {
		b.Albums = h.Albums
	}
	b.Tools = append(b.Tools, h.Tools...)
	if b.HassURL == "" {
		b.HassURL, b.HassToken = h.URL, h.TokenFile
	}
	b.Has = append(b.Has, h.Has...)
	return b
}

func isNoDevice(d any) bool { _, ok := d.(NoDevice); return ok }
