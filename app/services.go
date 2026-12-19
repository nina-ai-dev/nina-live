package app

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/agenda"
	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/services/weather"
)

// Services is the config's services: the far ends Nina reaches directly instead of through a home's
// integration layer (the redesign's Google services, s-b478fe59). Each part is a switch: left out, the
// deployment's backend stays (Home Assistant's at home).
type Services struct {
	// Agenda: "google" puts the agenda's writes and the read tools' lists and calendars on Google's APIs
	// (the agenda: map's values are then Google calendar ids and task list titles or ids)
	Agenda string `yaml:"agenda"`
	// Photos: "google" lists her albums on Google Photos directly (the albums she made: Google's rule since 2025,
	// as for Home Assistant's integration) instead of through the deployment's backend
	Photos string `yaml:"photos"`
	Google struct {
		Token     string            `yaml:"token"`     // the credential file (chmod 600): client id, secret, refresh token
		Calendars map[string]string `yaml:"calendars"` // the calendars the read tools show: id → name
		// Endpoint: one base URL for every Google API (the SITL's fake: /token, /calendar, /tasks, /photos, /picker)
		Endpoint string `yaml:"endpoint"`
	} `yaml:"google"`
	// Gemini: Endpoint, the base URL her setup checks a Gemini key against ("": Google's; a harness's fake: its
	// /v1beta/models, office.sh NOKEY=1). Her key check alone: her voice and tasks keep their own.
	Gemini struct {
		Endpoint string `yaml:"endpoint"`
	} `yaml:"gemini"`
	// Weather: Met.no for this place (lat, lon), instead of the integration's
	Weather *struct {
		Lat float64 `yaml:"lat"`
		Lon float64 `yaml:"lon"`
		URL string  `yaml:"url"` // default Met.no's (the SITL: its fake)
		// Name: the place's name in her lines ("weather (Timișoara): …"); default "here"
		Name string `yaml:"name"`
		// OpenMeteo: Open-Meteo's forecast API, for the chance of precipitation and snowfall Met.no leaves out
		// (the user, 2026-12-02). Default Open-Meteo's own where Met.no's is the default; with another Met.no (a fake)
		// none unless named; "off" none.
		OpenMeteo string `yaml:"open_meteo"`
	} `yaml:"weather"`
}

// Direct is her direct services over the deployment's backends: her plugins' (their lists and calendars, their
// lines, their agenda: w, the registry's) and the weather from Met.no (services.weather).
func Direct(c Config, b Backends, w registry.Wiring) (Backends, error) {
	s := c.Services
	r := &mixed{base: b.Reader, lists: w.Lists}
	var lines []func(ctx context.Context) []line
	for _, f := range w.Lines {
		f := f
		lines = append(lines, func(ctx context.Context) []line {
			var out []line
			for _, l := range f(ctx) {
				out = append(out, line{l.Key, l.Text, l.Items})
			}
			return out
		})
	}
	o := &observer{base: b.Observed, poke: make(chan struct{}, 1), ownWeather: s.Weather != nil || b.Weather != nil}
	if w.Agenda != nil { // a plugin's agenda: its writes read again at once
		b.Agenda = poked{w.Agenda, o}
	}
	if s.Weather != nil {
		om := s.Weather.OpenMeteo
		if om == "" && s.Weather.URL == "" {
			om = "https://api.open-meteo.com/v1/forecast"
		}
		if om == "off" {
			om = ""
		}
		r.weather = &weather.Source{Lat: s.Weather.Lat, Lon: s.Weather.Lon, URL: s.Weather.URL, OpenMeteo: om, Name: s.Weather.Name}
		b.Weather = r.weather // her weather card's meteogram (the weather_series action)
		lines = append(lines, r.weatherLines)
	} else if b.Weather != nil { // the deployment's own (the app's: its place typed in her setup, kept at once)
		r.weather = b.Weather
		lines = append(lines, r.weatherLines)
	}
	if len(lines) == 0 && w.Lists == nil { // no lines of its own: it still follows her agenda (its writes, any change
		// to it: procs.touched), for her Agenda's what's coming (coming.go)
		b.AgendaChanged, b.AgendaFollow = o.Poke, o.Follow
		watch := b.Watch
		b.Watch = func(ctx context.Context, apply func(semhome.Event) (semhome.Out, error), line func(key, text string)) {
			go o.Run(ctx, line)
			if watch != nil {
				watch(ctx, apply, line)
			}
		}
		return b, nil
	}
	b.Reader = r
	o.parts = lines
	b.Observed = o.Lines
	b.ViewItems = o.Items // her screens' lists, item by item
	b.AgendaChanged = o.Poke
	b.AgendaFollow = o.Follow
	watch := b.Watch
	b.Watch = func(ctx context.Context, apply func(semhome.Event) (semhome.Out, error), line func(key, text string)) {
		go o.Run(ctx, line)
		if watch != nil {
			theirs := line
			if o.ownWeather { // her own weather (Met.no direct) instead of the integration's: its weather entities' lines
				// are the same forecast again under another name (the user, 2026-12-02: "weather (here)" and
				// "weather (Timișoara)", one place)
				theirs = func(key, text string) {
					if !strings.HasPrefix(key, "weather.") {
						line(key, text)
					}
				}
			}
			watch(ctx, apply, theirs)
		}
	}
	return b, nil
}

// mixed reads the lists and calendars from a plugin's (Google's), the weather from Met.no, the rest from the base.
type mixed struct {
	base    Reader
	lists   registry.Lists
	weather *weather.Source
	home    Reader          // the deployment's reader, for the lists it keeps (kept)
	kept    map[string]bool // the deployment's lists read beside a plugin's (the household's shopping list)
}

// keep reads the deployment's list ID beside the plugin's (keepShopping).
func (m *mixed) keep(home Reader, id string) {
	if m.kept == nil {
		m.kept = map[string]bool{}
	}
	m.home, m.kept[id] = home, true
}

func (m *mixed) Lists() []Named {
	if m.lists == nil {
		return m.baseOr(func(r Reader) []Named { return r.Lists() })
	}
	out := m.lists.Lists()
	if m.home != nil {
		for _, l := range m.home.Lists() {
			if m.kept[l.ID] {
				out = append(out, l)
			}
		}
	}
	return out
}

func (m *mixed) Items(ctx context.Context, id, status string) ([]string, error) {
	if m.lists == nil {
		return m.base.Items(ctx, id, status)
	}
	if m.kept[id] {
		return m.home.Items(ctx, id, status)
	}
	return m.lists.Items(ctx, id, status)
}

// keepShopping: the household's shopping list stays the deployment's (its home's: homeEnts) when a
// plugin's agenda takes the rest by the person's choice (Google's tasks and calendar). Before (Pascal, 2026-11-29),
// the shopping list went to a Google Tasks list titled "Shopping list" that the account did not have: what she
// added was refused and the list could not be read. The writes go by id: one of the home's handles to the
// deployment's backend, the rest to the plugin's. A home with no shopping list: the plugin's.
func keepShopping(ents map[string]string, plugin, home agenda.Backend, homeEnts map[string]string) (map[string]string, agenda.Backend) {
	out := maps.Clone(ents)
	if s := homeEnts["shopping"]; s != "" {
		out["shopping"] = s
	}
	ids := map[string]bool{}
	for _, id := range homeEnts {
		ids[id] = true
	}
	return out, routed{plugin: plugin, home: home, ids: ids}
}

// routed is the agenda's writes by id (keepShopping): the home's ids to the home.
type routed struct {
	plugin, home agenda.Backend
	ids          map[string]bool
}

func (r routed) pick(id string) agenda.Backend {
	if r.ids[id] {
		return r.home
	}
	return r.plugin
}

func (r routed) CreateEvent(ctx context.Context, id, summary, start, end, note string) error {
	return r.pick(id).CreateEvent(ctx, id, summary, start, end, note)
}
func (r routed) AddItem(ctx context.Context, id, summary, due, note string) error {
	return r.pick(id).AddItem(ctx, id, summary, due, note)
}
func (r routed) RemoveItem(ctx context.Context, id, item string) error {
	return r.pick(id).RemoveItem(ctx, id, item)
}
func (r routed) Items(ctx context.Context, id string) ([]string, error) {
	return r.pick(id).Items(ctx, id)
}
func (r routed) RemoveHerEvent(ctx context.Context, id, words, day, scope, mark string) (agenda.Removal, error) {
	return removeHerEvent(ctx, r.pick(id), id, words, day, scope, mark)
}
func (r routed) CheckHerEvent(ctx context.Context, id, words, day, scope, mark string) (agenda.Removal, error) {
	return checkHerEvent(ctx, r.pick(id), id, words, day, scope, mark)
}

func (m *mixed) Calendars() []Named {
	if m.lists == nil {
		return m.baseOr(func(r Reader) []Named { return r.Calendars() })
	}
	return m.lists.Calendars()
}

func (m *mixed) Events(ctx context.Context, id string, window time.Duration, n int) ([]string, error) {
	if m.lists == nil {
		return m.base.Events(ctx, id, window, n)
	}
	return m.lists.Events(ctx, id, window, n)
}

func (m *mixed) Weathers() []Named {
	if m.weather == nil {
		return m.baseOr(func(r Reader) []Named { return r.Weathers() })
	}
	return []Named{{ID: "metno", Name: m.weather.Place()}}
}

func (m *mixed) Forecast(ctx context.Context, id, kind string, n int) (string, error) {
	if m.weather == nil {
		return m.base.Forecast(ctx, id, kind, n)
	}
	return m.weather.Forecast(ctx, kind, n)
}

func (m *mixed) baseOr(f func(Reader) []Named) []Named {
	if m.base == nil {
		return nil
	}
	return f(m.base)
}

// line is one keyed line of her silent context.
type line struct {
	key, text string
	items     []registry.Item
}

func (m *mixed) weatherLines(ctx context.Context) []line {
	l, err := m.weather.Line(ctx)
	if err != nil {
		return nil
	}
	if f, err := m.weather.Forecast(ctx, "daily", 3); err == nil && f != "" { // the next days too, as Home Assistant's line
		l += "; " + f
	}
	return []line{{key: "weather", text: l}}
}

// observer polls the direct services' lines (five minutes; the weather's own cache is half an hour) and
// gives the changed ones to her context, as Home Assistant's observer does for its entities.
type observer struct {
	parts []func(ctx context.Context) []line
	base  func() []string
	poke  chan struct{} // a write to the agenda: read again now (Home Assistant's line followed the list's state)
	// ownWeather: the weather is her own (Met.no direct): the integration's weather lines are left out (one place,
	// one line)
	ownWeather bool
	mu         sync.Mutex
	now        map[string]string
	items      map[string][]registry.Item
}

// Items is a line's items as last read (a list's, for her screens).
func (o *observer) Items(key string) []registry.Item {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.items[key]
}

// poked is the agenda's backend whose writes make the observer read again at once.
type poked struct {
	agenda.Backend
	o *observer
}

func (p poked) after(err error) error {
	if err == nil {
		p.o.Poke()
	}
	return err
}

// Poke: read the lines again now (a write may have changed them); pokes while a read is due are one.
func (o *observer) Poke() {
	select {
	case o.poke <- struct{}{}:
	default:
	}
}

// Follow: F at each of its rounds, as one of its parts (her Agenda's "what's coming" reads her agenda too): at its
// start, at its poll, at each Poke; in its own reading's context (its calls poke nobody).
func (o *observer) Follow(f func(ctx context.Context)) {
	o.mu.Lock()
	o.parts = append(o.parts, func(ctx context.Context) []line { f(ctx); return nil })
	o.mu.Unlock()
}

// ownRead marks a context as the observer's own reading: a call made in it changes nothing, and pokes nobody.
type ownRead struct{}

func isOwnRead(ctx context.Context) bool { v, _ := ctx.Value(ownRead{}).(bool); return v }

func (p poked) CreateEvent(ctx context.Context, id, summary, start, end, note string) error {
	return p.after(p.Backend.CreateEvent(ctx, id, summary, start, end, note))
}
func (p poked) AddItem(ctx context.Context, id, summary, due, note string) error {
	return p.after(p.Backend.AddItem(ctx, id, summary, due, note))
}
func (p poked) RemoveItem(ctx context.Context, id, item string) error {
	return p.after(p.Backend.RemoveItem(ctx, id, item))
}
func (p poked) RemoveHerEvent(ctx context.Context, id, words, day, scope, mark string) (agenda.Removal, error) {
	r, err := removeHerEvent(ctx, p.Backend, id, words, day, scope, mark)
	if r.Left != "" {
		return r, err
	}
	return r, p.after(err)
}

func (p poked) CheckHerEvent(ctx context.Context, id, words, day, scope, mark string) (agenda.Removal, error) {
	return checkHerEvent(ctx, p.Backend, id, words, day, scope, mark) // nothing changed: nothing to poke
}

// checkHerEvent: the backend's own check (agenda.EventChecker), or an error (her agenda then asks nothing before it
// tries): a wrapper keeps what it wraps can do.
func checkHerEvent(ctx context.Context, b agenda.Backend, id, words, day, scope, mark string) (agenda.Removal, error) {
	r, ok, err := agenda.CheckHerEvent(ctx, b, id, words, day, scope, mark)
	if !ok {
		return agenda.Removal{}, fmt.Errorf("its calendar service says nothing before it tries")
	}
	return r, err
}

// removeHerEvent: the backend's own (agenda.EventRemover), or an error: a wrapper keeps what it wraps can do.
func removeHerEvent(ctx context.Context, b agenda.Backend, id, words, day, scope, mark string) (agenda.Removal, error) {
	er, ok := b.(agenda.EventRemover)
	if !ok {
		return agenda.Removal{}, fmt.Errorf("its calendar service takes no event off")
	}
	return er.RemoveHerEvent(ctx, id, words, day, scope, mark)
}

func (o *observer) Lines() []string {
	var out []string
	if o.base != nil {
		for _, l := range o.base() {
			if o.ownWeather && strings.HasPrefix(l, "weather (") { // the integration's weather: hers is in o.now
				continue
			}
			out = append(out, l)
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, t := range o.now {
		out = append(out, t)
	}
	return out
}

func (o *observer) Run(ctx context.Context, changed func(key, text string)) {
	ctx = context.WithValue(ctx, ownRead{}, true) // its reads poke nobody (procs.touched)
	tk := time.NewTicker(5 * time.Minute)
	defer tk.Stop()
	for {
		o.mu.Lock()
		parts := o.parts
		o.mu.Unlock()
		for _, p := range parts {
			c, cancel := context.WithTimeout(ctx, 20*time.Second)
			ls := p(c)
			cancel()
			for _, l := range ls {
				o.mu.Lock()
				if o.now == nil {
					o.now = map[string]string{}
				}
				was := o.now[l.key]
				o.now[l.key] = l.text
				if l.items != nil {
					if o.items == nil {
						o.items = map[string][]registry.Item{}
					}
					o.items[l.key] = l.items
				}
				o.mu.Unlock()
				if was != l.text && changed != nil {
					changed(l.key, l.text)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		case <-o.poke:
		}
	}
}
