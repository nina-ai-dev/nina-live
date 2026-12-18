// Package music is the music package's host (catalog/domains/music, an instance of the taste's
// lifted rules over genres): internet radio on MPD through Home Assistant.
//
// The person's taste is the semantic world's (taste.Client): every station played is an item of
// kind "station" with free tags (its genre, the directory's tags, the person's own words once they
// kept what the words found); kept (on for KeepAfter) and skipped (left within SkipWithin) are
// evidence for that very station at this time of day. The host reads the taste each beat and
// asserts what the lifted rules need: favourite(O) or untasted, runner_up(O) or explore(O),
// last_here(O) or (nothing played at this time of day yet) first_here(O); it binds each to its
// station, and when the rules engage an offer it plays that station (or, for a genre asked by name,
// the world's select for the genre, the directory when the world knows no station yet). What her
// line names is what plays: the station is chosen when the rule fires, before its line is said.
//
// What is the host's alone (the stations played last at each time of day, the volume) is its log
// (stream "music"); the taste outlives restarts in the world's snapshots.
package music

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/nina-ai-dev/nina-live/taste"
)

// Genres are music.llp's offers (gx: the person's own words).
var (
	Genres   = []string{"jazz", "classical", "ambient", "lofi", "rock", "pop", "electronic", "news", "world"}
	Outcomes = []string{"ok", "no"}
)

// Station is a radio station.
type Station struct {
	Name     string   `json:"name"`
	URL      string   `json:"url"`
	Tags     []string `json:"tags,omitempty"`
	Language string   `json:"language,omitempty"` // Radio Browser's (e.g. "english", "french,english")
	Codec    string   `json:"codec,omitempty"`    // Radio Browser's (MP3, AAC, AAC+, OGG, OPUS, FLAC; "" unknown)
	HLS      bool     `json:"hls,omitempty"`
}

// codecRank: how surely a player opens the stream (lower first). Android's MediaPlayer opens MP3 and AAC over HTTP;
// an Opus or Ogg stream over HTTP failed after 34 s ("GenericSource: cannot create extractor", the Pixel, 2026-12-05).
func codecRank(s Station) int {
	switch c := strings.ToUpper(strings.TrimSpace(s.Codec)); {
	case c == "MP3" || c == "AAC" || c == "AAC+":
		if s.HLS {
			return 1
		}
		return 0
	case c == "" || c == "UNKNOWN":
		return 1
	default: // OGG, OPUS, FLAC, …
		return 2
	}
}

// preferPlayable orders stations by codecRank, keeping the directory's order within a rank.
func preferPlayable(sts []Station) {
	sort.SliceStable(sts, func(i, j int) bool { return codecRank(sts[i]) < codecRank(sts[j]) })
}

// ID is a station's item id in the taste.
func (s Station) ID() string {
	h := sha256.Sum256([]byte(s.URL))
	return "station:" + hex.EncodeToString(h[:6])
}

// Event is one of the host's log events.
type Event struct {
	Kind    string  `json:"kind"` // tuned; fav, unfav (a favourite added, taken away); volume: the person's own, kept
	Genre   string  `json:"genre,omitempty"`
	Part    string  `json:"part,omitempty"`
	Words   string  `json:"words,omitempty"`
	Station Station `json:"station,omitempty"`
	Volume  float64 `json:"volume,omitempty"` // volume: the person's radio volume (0..1), kept
	At      float64 `json:"at"`
}

// Host is the music's host.
type Host struct {
	// Backend plays the stations (Home Assistant's media player: HA; the tablet's own player; nil: nothing plays)
	Backend Backend
	// Languages: the stations' languages this place listens to (music.languages; empty: any). The
	// search asks in them first, and a remembered station in another (or none known) is not chosen
	// (2026-11-26, pero: "news" was Radio Browser's most played news station, a French one).
	Languages []string
	// Search finds stations for a genre's tag or the person's words (default: Radio Browser)
	Search func(ctx context.Context, tag, words string) ([]Station, error)
	// Directory: Radio Browser's address (music.directory; "": RadioBrowser's), a harness's stand-in where the web
	// is not asked (nina-live scripts/harness/fakeweb)
	Directory  string
	Taste      taste.Client // the semantic world's taste (nil: a memory of its own)
	Save       func(Event)
	Now        func() time.Time
	KeepAfter  time.Duration       // a station on this long is kept (default 10 min)
	SkipWithin time.Duration       // a station left within this is skipped (default 90 s)
	Mood       string              // the mood now (the director's mood wish sets it)
	Moods      map[string][]string // mood → the tags a station of that mood carries (catalog/character.yaml)
	// Link ties the music's loudness to her voice's (nil: a volume of its own).
	Link *Link
	// OnVideoOver: a station chosen while a video plays with its sound (the person's latest choice): the video is
	// closed (one sound at a time; its end then finds the station playing). OnAudible: the radio is heard or not
	// (playing and not paused for a video), for her voice's program audio. Either may be nil.
	OnVideoOver func()
	OnAudible   func(on bool)
	// OnGone: no station would play (each one tried failed at the player): url, the last tried, is what her rules
	// believe plays; they are to be told it stopped (the app's RadioStopped). Nil: nobody told.
	OnGone func(url string)
	// OnWarn: a station the person asked for gives no sound (or the player is not reachable): why, in plain words, for
	// her screens and her voice (the user, 2026-12-06: "the user or Nina should get a warning to switch to another
	// station"). OnSilent: a station she chose herself went quiet while playing: the app's RadioStopped (the next of its
	// kind, silently, as the maintainer asked on 2026-12-05). Either may be nil.
	OnWarn   func(st Station, why string)
	OnSilent func(url string)
	// OnStopped: the person's station that gave no sound: her rules are to be told it stopped, nothing put on in its
	// place (the app's RadioQuiet; nil: OnGone).
	OnStopped func(url string)
	// ResumeAfter: the quiet between a video's end and the radio again (default 2 s, the user, 2026-11-30: "music
	// restored after video closed, put pause 2 sec"); a video again or the radio off within it: no radio then.
	ResumeAfter time.Duration

	mu        sync.Mutex
	last      map[string]Station // part → the station played last at that time of day
	asserted  map[string]bool
	bindFav   Station // what favourite(O) stands for
	bindAlt   Station // what runner_up(O) / explore(O) stands for
	bindFirst Station // what first_here(O) stands for (none: the directory's first for O)
	favID     string  // their items' ids
	altID     string
	talking   bool
	vol       float64
	off       float64 // linked: the music's dB over her voice (the mood's; 0 lively)
	sent      float64 // linked: the volume last set
	cur       *current
	pend      []string   // lines for the next beat (skipped)
	left      []*current // the stations left within SkipWithin, each until its own unlearn (takeLeft)
	forgot    *current   // the station a skip scored (unlearn), for its line's {O}, until the next beat
	choice    *current   // the station a fired rule chose, for its line's {O}, until it is tuned
	stations  map[string]Station
	recent    []Station            // the stations played, the latest first, each once (12 kept): her Radio card's list
	moodBind  map[string]Station   // mood → the station mood_pick(M, O) stands for
	videoOn   bool                 // a video with its sound plays on one of her screens (Video)
	hushed    bool                 // the radio paused for it (the rules' yield, until resume and its pause)
	hushGen   int                  // each yield and resume: a pending resume's play is the latest's only
	audible   bool                 // what OnAudible was last told
	dead      map[string]time.Time // a station's id → when the player failed to open it: not chosen again for a day
	holding   bool                 // between the dialogue's Hush and Continue (hush.go): the radio stopped for the person and her
	held      *held                // what Hush stopped, for Continue
	changed   int                  // each station chosen, the radio off, a video over it: what Hush stopped is not resumed
	prev      Station              // the station played before the one now (her Radio card's ⏮)
	favs      []Station            // the person's favourites (⭐), in the order they were kept
	muted     bool                 // her Radio card's 🔇: the player at 0, its volume kept
	warn      *Warning             // the last station that gave no sound, until another is chosen
	tuning    bool                 // a station being opened now
	grace     time.Time            // the watch leaves the player alone until then (a station opening, a pause ending)
	outside   bool                 // the player plays with nothing of hers on (its own state, read by the watch: Goer)
	misses    int                  // the watch's readings in a row with no sound
	pref      float64              // the person's own radio volume (0..1; 0: none set, the mood's)
	named     string               // the words the panel said are a station's name (Named), for the next tune
	namedAt   time.Time
	namedID   string    // the very station those words stand for (Picked: a search's result, a tile by its id); "" by name
	query     string    // her Radio card's search (Find), until cleared
	found     []Station // its stations, shown in place of her list until then
	// the beat's selections, kept while the taste is at the revision they were made at, and a minute at most (its
	// evidence decays): every beat asked the taste again, its every station for each, the same answers (the Fire 7's
	// Go profile, 2026-12-11: 1.4 s of the 3.6 s her beats took in a minute)
	picks   map[string]kept
	picksAt taste.Rev
	picksOn time.Time
}

// Warning is a station that gave no sound: its name, why, when.
type Warning struct {
	Station string    `json:"station"`
	Why     string    `json:"why"`
	At      time.Time `json:"at"`
}

type current struct {
	genre, words string
	station      Station
	at           time.Time
	counted      bool
	picked       bool // the person asked for this very station (its name, a tile, a favourite): not swapped silently
}

// New is the host rebuilt from its log events.
func New(past []Event) *Host {
	h := &Host{last: map[string]Station{}, asserted: map[string]bool{}, vol: 0.3, stations: map[string]Station{}}
	for _, e := range past {
		if e.Kind == "tuned" && e.Station.URL != "" {
			h.last[e.Part] = e.Station
			h.stations[e.Station.ID()] = e.Station
			h.played(e.Station)
		}
		if e.Kind == "volume" && e.Volume > 0 {
			h.pref = e.Volume
		}
		if (e.Kind == "fav" || e.Kind == "unfav") && e.Station.URL != "" {
			h.stations[e.Station.ID()] = e.Station
			h.setFav(e.Station, e.Kind == "fav")
		}
	}
	return h
}

func (h *Host) record(e Event) {
	e.At = float64(h.now().UnixNano()) / 1e9
	if e.Kind == "tuned" {
		h.last[e.Part] = e.Station
		h.played(e.Station)
	}
	if h.Save != nil {
		h.Save(e)
	}
}

// played: a station to the front of the recent ones (once, 12 kept)
func (h *Host) played(st Station) {
	if st.URL == "" {
		return
	}
	out := []Station{st}
	for _, x := range h.recent {
		if x.URL != st.URL && len(out) < 12 {
			out = append(out, x)
		}
	}
	h.recent = out
}

// Listed is a station as her Radio card shows it: its name and genre, whether it was played lately, how much the
// person likes it now (the taste's belief, with how much evidence), whether it plays now.
type Listed struct {
	ID      string  `json:"id"`
	Name    string  `json:"text"` // her screens' item text
	Genre   string  `json:"genre,omitempty"`
	Recent  bool    `json:"recent,omitempty"`
	P       float64 `json:"p,omitempty"`
	N       int     `json:"n,omitempty"`
	Playing bool    `json:"playing,omitempty"`
	Fav     bool    `json:"fav,omitempty"`
}

// Stations are her stations for her Radio card (the user, 2026-12-03: the most recent, then by preference): the four
// played last, then the others the taste knows, the likeliest wanted now first (this time of day, this mood), then
// those played with no evidence yet; n at most.
func (h *Host) Stations(n int) []Listed {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Listed
	seen := map[string]bool{}
	playing := ""
	if h.cur != nil {
		playing = h.cur.station.URL
	}
	add := func(st Station, recent bool, p float64, ev int) {
		id := st.ID()
		if seen[id] || st.URL == "" || len(out) >= n || len(h.alive([]Station{st})) == 0 { // a dead station: no tile
			return
		}
		seen[id] = true
		out = append(out, Listed{ID: id, Name: st.Name, Genre: h.genreOf(id), Recent: recent, P: math.Round(p*100) / 100, N: ev, Playing: st.URL == playing, Fav: h.isFav(st)})
	}
	for _, st := range h.favs { // the person's favourites first, in the order kept (the user, 2026-12-06)
		add(st, false, 0, 0)
	}
	for i, st := range h.recent {
		if i >= 4 {
			break
		}
		add(st, true, 0, 0)
	}
	if tp, ok := h.taste().(interface {
		Top(string, sw.Context) []taste.Ranked
	}); ok {
		for _, r := range tp.Top("station", h.context()) {
			if st, ok := h.station(r.Item.ID); ok {
				add(st, false, r.P, r.N)
			}
		}
	}
	for _, st := range h.recent {
		add(st, true, 0, 0)
	}
	return out
}

func (h *Host) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Host) taste() taste.Client {
	if h.Taste == nil {
		h.Taste = taste.NewMemory()
	}
	return h.Taste
}

// Talking is the voice's floor: someone holds it (the person or Nina), for her temperament (Busy). The music no
// longer goes down under it: the dialogue's Hush stops it (hush.go).
func (h *Host) Talking(on bool) {
	h.mu.Lock()
	h.talking = on
	h.mu.Unlock()
}

func (h *Host) context() sw.Context {
	return sw.Context{Part: taste.Part(h.now()), Mood: h.Mood}
}

// genreOf is a station item's genre: the first of its tags that is a genre ("gx" when none).
func (h *Host) genreOf(id string) string {
	it, ok := h.taste().Get(id)
	if !ok {
		return "gx"
	}
	for _, t := range it.Tags {
		for _, g := range Genres {
			if t == g {
				return g
			}
		}
	}
	return "gx"
}

// station is a station item: the host's own, or the world's (its Ref the URL). Holds h.mu.
func (h *Host) station(id string) (Station, bool) {
	if s, ok := h.stations[id]; ok {
		return s, true
	}
	if it, ok := h.taste().Get(id); ok && it.Ref != "" {
		s := Station{Name: it.Name, URL: it.Ref, Tags: it.Tags}
		h.stations[id] = s
		return s, true
	}
	return Station{}, false
}

// kept is a selection kept (selectKept).
type kept struct {
	c  sw.Choice
	ok bool
}

// pickFresh forgets the kept selections when the taste changed or a minute passed (or its revision is unknown).
// Holds h.mu.
func (h *Host) pickFresh() {
	rv, known := taste.Rev{}, false
	if r, ok := h.taste().(taste.Revised); ok {
		rv, known = r.Revision()
	}
	if !known || rv != h.picksAt || h.picks == nil || h.now().Sub(h.picksOn) >= time.Minute || h.now().Before(h.picksOn) {
		h.picks, h.picksAt, h.picksOn = map[string]kept{}, rv, h.now()
	}
}

// selectKept is the taste's Select, kept for the beats the taste does not change (pickFresh). Holds h.mu.
func (h *Host) selectKept(kind string, tags []string, c sw.Context, exclude []string) (sw.Choice, bool) {
	ex := append([]string(nil), exclude...)
	sort.Strings(ex)
	k := kind + "\x00" + strings.Join(tags, "\x01") + "\x00" + c.Part + "\x00" + c.Mood + "\x00" + strings.Join(ex, "\x01")
	if p, ok := h.picks[k]; ok {
		return p.c, p.ok
	}
	ch, ok := h.taste().Select(kind, tags, c, exclude)
	h.picks[k] = kept{ch, ok}
	return ch, ok
}

// Tick is one beat's world lines: the taste now, as the lifted rules need it.
func (h *Host) Tick(counts map[string]int) []string {
	go h.follow()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.forgot = nil // its line was said in the beat it fired
	h.pickFresh()
	c := h.context()
	// no floor for the rules (their duck, talking and floor_free, is gone from the catalog): while the person and she
	// talk the dialogue's Hush stops the radio (hush.go)
	want := map[string]bool{}
	playing := ""
	if h.cur != nil {
		playing = h.cur.station.ID()
	}
	dead := h.deadIDs() // stations the player failed to open: no favourite, runner-up nor mood's pick (pero, 2026-12-04:
	// "something else you like" named the dead one)
	if fav, ok := h.selectKept("station", nil, c, dead); ok && !fav.Explored {
		if s, ok := h.station(fav.ID); ok {
			h.bindFav, h.favID = s, fav.ID
			want["favourite("+h.genreOf(fav.ID)+")"] = true
		}
	}
	if !anyPrefix(want, "favourite(") {
		want["untasted"] = true
	}
	ex := append([]string{}, dead...)
	if playing != "" {
		ex = append(ex, playing)
	}
	if alt, ok := h.selectKept("station", nil, c, ex); ok {
		if s, ok := h.station(alt.ID); ok {
			h.bindAlt, h.altID = s, alt.ID
			if alt.Explored {
				want["explore("+h.genreOf(alt.ID)+")"] = true
			} else {
				want["runner_up("+h.genreOf(alt.ID)+")"] = true
			}
		}
	}
	if !anyPrefix(want, "runner_up(") && !anyPrefix(want, "explore(") {
		// the world knows no other station: a genre none of its stations carries, turning with the clock
		known := map[string]bool{}
		for id := range h.stations {
			known[h.genreOf(id)] = true
		}
		now := h.now()
		for i := range Genres {
			g := Genres[(now.YearDay()+now.Hour()+i)%len(Genres)]
			if !known[g] {
				h.bindAlt, h.altID = Station{Tags: []string{g}}, ""
				want["explore("+g+")"] = true
				break
			}
		}
	}
	// what each mood would play now: the best of its tags in that mood (the taste, the character)
	if h.moodBind == nil {
		h.moodBind = map[string]Station{}
	}
	for m, tags := range h.Moods {
		mc := sw.Context{Part: c.Part, Mood: m}
		best, bestP := sw.Choice{}, -1.0
		for _, tag := range tags {
			if ch, ok := h.selectKept("station", []string{tag}, mc, dead); ok && ch.P > bestP {
				best, bestP = ch, ch.P
			}
		}
		o := ""
		if bestP >= 0 {
			if s, ok := h.station(best.ID); ok {
				h.moodBind[m], o = s, h.genreOf(best.ID)
			}
		}
		if o == "" || o == "gx" { // no station of the mood yet: its first tag that is a genre, found in the directory
			for _, tag := range tags {
				for _, g := range Genres {
					if tag == g {
						o = g
					}
				}
				if o != "" && o != "gx" {
					break
				}
			}
			if o == "" || o == "gx" {
				o = "ambient"
			}
			h.moodBind[m] = Station{Tags: []string{o}}
		}
		want["mood_pick("+m+","+o+")"] = true
	}
	// the output's own state (taste_domain.llp's closed pair): going while a station of hers is on (opening, paused for
	// a video: hers all the same) or the player plays by itself; else still
	if h.cur != nil || h.outside {
		want[going] = true
	} else {
		want[still] = true
	}
	if s, ok := h.last[c.Part]; ok {
		want["last_here("+h.genreOf(s.ID())+")"] = true
	} else {
		// nothing played at this time of day yet: no last time to claim (the office harness, 2026-12-08: "play the radio"
		// on a fresh place answered "the jazz again, as last time at this hour"); the place's pick instead: its favourite,
		// else the mood's pick, else jazz (the default last_here had stood for)
		g, st := "", Station{}
		if anyPrefix(want, "favourite(") {
			g, st = h.genreOf(h.favID), h.bindFav
		} else if m, ok := h.moodBind[h.Mood]; ok && h.Mood != "" {
			st = m
			if m.URL != "" {
				g = h.genreOf(m.ID())
			} else if len(m.Tags) > 0 {
				g = m.Tags[0]
			}
		}
		if g == "" || g == "gx" {
			g, st = "jazz", Station{}
		}
		h.bindFirst = st
		want["first_here("+g+")"] = true
	}

	var out []string
	for a := range h.asserted {
		if !want[a] {
			out = append(out, "-"+a)
			delete(h.asserted, a)
		}
	}
	for a := range want {
		if !h.asserted[a] {
			out = append(out, "+"+a)
			h.asserted[a] = true
		}
	}
	sort.Strings(out)
	if h.cur != nil && !h.cur.counted && !h.hushed && h.now().Sub(h.cur.at) >= h.keepAfter() { // paused: not kept
		h.cur.counted = true
		out = append(out, "+kept("+h.cur.genre+")")
	}
	// no player: the card stands silent in place of idle, and refuses in its own words (music.llp); no rule fires for
	// it, so that nothing is said of it unasked
	switch {
	case h.Backend == nil && counts["idle"] > 0:
		out = append(out, "-idle", "+silent")
	case h.Backend != nil && counts["silent"] > 0:
		out = append(out, "-silent", "+idle")
	}
	out = append(out, h.pend...)
	h.pend = nil
	return out
}

func anyPrefix(m map[string]bool, p string) bool {
	for k := range m {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}

func (h *Host) keepAfter() time.Duration {
	if h.KeepAfter > 0 {
		return h.KeepAfter
	}
	return 10 * time.Minute
}

func (h *Host) skipWithin() time.Duration {
	if h.SkipWithin > 0 {
		return h.SkipWithin
	}
	return 90 * time.Second
}

// bindings reads an event's name: rule[K=V,...] → the rule and its bindings.
func bindings(name string) (string, map[string]string) {
	rule, rest, _ := strings.Cut(name, "[")
	b := map[string]string{}
	for _, kv := range strings.Split(strings.TrimSuffix(rest, "]"), ",") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			b[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return rule, b
}

// conclusion: the first atom of pred among what a rule concluded, its arguments.
func conclusion(effects []string, pred string) ([]string, bool) {
	for _, e := range effects {
		if name, rest, ok := strings.Cut(e, "("); ok && name == pred {
			args := strings.Split(strings.TrimSuffix(rest, ")"), ",")
			for i := range args {
				args[i] = strings.TrimSpace(args[i])
			}
			return args, true
		}
	}
	return nil, false
}

// OnConcluded takes what her rules concluded (metishome.Concluder): engage(O, W) says which offer begins and why it
// is this one, and that picks the station; the other events are read by their rule.
func (h *Host) OnConcluded(name string, effects []string, payload map[string]any) {
	e, ok := conclusion(effects, "engage")
	if !ok || len(e) != 2 {
		h.OnEvent(name, nil, payload)
		return
	}
	mood := ""
	if m, ok := conclusion(effects, "moody"); ok {
		mood = m[0]
	}
	h.engage(e[0], e[1], mood, payload)
}

// engage: the offer O begins, the one asked for, the favourite, another, the last one's at this time of day, the
// place's pick to begin with, or the mood's (taste_domain.llp, engaged_as).
func (h *Host) engage(o, why, mood string, payload map[string]any) {
	if why == "of_mood" {
		h.mu.Lock()
		h.leaving(false) // her own change (the place's mood): no move of the person's
		h.Mood = mood
		st := h.moodBind[mood]
		switch mood { // the home's character: how loud a mood is
		case "sleep":
			h.vol, h.off = 0.12, -12
		case "calm":
			h.vol, h.off = 0.25, -6
		case "lively":
			h.vol, h.off = 0.45, 0
		}
		c := h.choose(o, "", st)
		h.choice = c.me
		h.mu.Unlock()
		go h.tuneChosen(c)
		return
	}
	words, _ := payload["words"].(string)
	if words == "" {
		words, _ = payload["genre"].(string)
	}
	h.mu.Lock()
	var st Station
	switch why {
	case "favoured":
		st = h.bindFav
	case "another":
		st = h.bindAlt
	case "last_time":
		st = h.last[taste.Part(h.now())]
	case "to_begin":
		st = h.bindFirst
	}
	// the station is chosen now, as the rule fires: its line names it ({O}, Name), and that one is played (the office
	// harness, 2026-12-08: "I switch to jazz (Classic Vinyl HD)." said, Anon.FM tuned a moment later)
	c := h.choose(o, strings.TrimSpace(words), st)
	if h.already(c, why == "asked") {
		// what was asked for plays already: it goes on (no other station of its kind, no skip; the person left nothing)
		h.mu.Unlock()
		return
	}
	h.leaving(true)
	h.choice = c.me
	h.mu.Unlock()
	go h.tuneChosen(c)
}

// OnEvent takes the rules' fired rules that begin nothing.
func (h *Host) OnEvent(name string, args []string, payload map[string]any) {
	rule, b := bindings(name)
	switch rule {
	case "off_outside", "off_none": // her rules had nothing on, and the player plays (off_outside: its own state, going;
		// off_none: still as last read, the watch's reading may be a beat old) or may still play (a station from before her restart, 2026-11-29:
		// "the ■ is there, but it doesn't stop the music"): it stops all the same
		h.mu.Lock()
		h.outside = false // stopped now: still until the watch reads it again
		h.changed++       // stopped while the dialogue held it: not resumed
		h.mu.Unlock()
		go h.call("stop", 0, "")
	case "off", "away":
		h.mu.Lock()
		h.leaving(rule == "off") // away: the place emptied, no move of the person's
		h.cur = nil
		h.changed++
		h.mu.Unlock()
		h.tellAudible()
		go h.call("stop", 0, "")
	case "yield": // a video with its sound: the radio waits, paused (one sound at a time)
		h.mu.Lock()
		h.hushed = true
		h.hushGen++ // a resume still in its pause: not played
		h.changed++ // the video's end brings it back, not the dialogue's Continue
		h.mu.Unlock()
		h.tellAudible()
		go h.call("stop", 0, "") // a live stream: stopped, and played again live at resume
	case "resume": // the video is over: the station again (the stream live, where the radio is now), after a pause
		h.mu.Lock()
		if !h.hushed {
			h.mu.Unlock()
			return
		}
		h.hushGen++
		gen, wait := h.hushGen, h.ResumeAfter
		h.mu.Unlock()
		if wait == 0 {
			wait = 2 * time.Second
		}
		time.AfterFunc(wait, func() { h.unhush(gen) })
	case "up", "down":
		h.Step(rule == "up")
	case "night":
		h.mu.Lock()
		h.off = -18
		v := 0.08
		if h.Link != nil {
			v = h.volume()
		}
		h.mu.Unlock()
		go h.call("volume", v, "")
	case "learn":
		h.mu.Lock()
		if h.cur != nil {
			id := h.cur.station.ID()
			if h.cur.words != "" { // the person's words: from now on tags of this station
				h.taste().Register(sw.Item{ID: id, Kind: "station", Tags: []string{h.cur.words}})
			}
			h.taste().Prefer(id, h.context(), 1)
		}
		h.mu.Unlock()
	case "unlearn":
		h.mu.Lock()
		if x := h.takeLeft(b["O"]); x != nil {
			h.taste().Prefer(x.station.ID(), h.context(), -1)
			h.forgot = x // its line names the station scored, not the one now playing
		}
		h.mu.Unlock()
	}
}

// leaving: the station playing is left; by the person (person), within SkipWithin, a station she chose was skipped.
// Holds h.mu.
func (h *Host) leaving(person bool) {
	// a station kept (on for KeepAfter) or that the person said they love or dislike (Told) is no skip when left:
	// its evidence is in (2026-11-29, the SITL: lofi kept, then left for rock within 90 s of its start, came out 50 %)
	// nor one paused for a video: what the person left then was the video's silence, not the station.
	// A skip is the person's quick move away from what SHE chose (the office harness, 2026-12-08: her own change of
	// station counted against the station the person never left): not her own change (the place's mood, everyone out),
	// not a station the person picked themselves (its name, a tile, a favourite).
	if person && h.cur != nil && !h.cur.counted && !h.cur.picked && !h.hushed && h.now().Sub(h.cur.at) < h.skipWithin() {
		if h.left = append(h.left, h.cur); len(h.left) > 8 { // each goes with its unlearn; a host with no rules running keeps few
			h.left = h.left[1:]
		}
		h.pend = append(h.pend, "+skipped("+h.cur.genre+")")
	}
}

// takeLeft: the station left that this unlearn is about, the oldest of its genre. Not simply the last one left: her
// rules fire in any order within a beat, so the next station may be left (a stop, a switch) before the unlearn of
// the one before has fired, and that unlearn would have scored the wrong station and left the other unscored (the
// enumeration audit, 2026-12-12: a change of the image moved the order, and TestTheRadioStoppedWithoutHer found
// it). Holds h.mu.
func (h *Host) takeLeft(genre string) *current {
	for i, x := range h.left {
		if genre == "" || x.genre == genre {
			h.left = append(h.left[:i:i], h.left[i+1:]...)
			return x
		}
	}
	return nil
}

// Gone: the player stopped by itself (url: the station it played). True when that is the station her rules have
// playing: they must be told (STOP); a newer station, or none, is left alone. One that failed is no skip of the
// person's: it says nothing of their taste.
func (h *Host) Gone(url string, person bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cur == nil || url == "" || h.cur.station.URL != url {
		return false
	}
	if !person {
		h.cur.counted = true
	}
	return true
}

// speaks: the station is in one of the place's languages (any, when none is set).
func (h *Host) speaks(s Station) bool {
	if len(h.Languages) == 0 {
		return true
	}
	for _, l := range h.Languages {
		if l != "" && strings.Contains(strings.ToLower(s.Language), strings.ToLower(l)) {
			return true
		}
	}
	return false
}

// register puts stations into the taste as items (their genre, their tags). Holds h.mu.
func (h *Host) register(sts []Station, genre string) {
	for _, s := range sts {
		h.stations[s.ID()] = s
		tags := append([]string{}, s.Tags...)
		if genre != "" && genre != "gx" {
			tags = append(tags, genre)
		}
		h.taste().Register(sw.Item{ID: s.ID(), Kind: "station", Name: s.Name, Ref: s.URL, Tags: tags})
	}
}

func (h *Host) tune(g, words string, st Station) {
	h.mu.Lock()
	c := h.choose(g, words, st)
	h.mu.Unlock()
	h.tuneChosen(c)
}

// pick is what a request plays: the station chosen (none known yet: the directory's first for g or the words), whether
// it is the person's own pick (picked) and was named by the panel (named); me is what her line names meanwhile.
type pick struct {
	g, words string
	st       Station
	picked   bool
	named    bool
	me       *current
}

// choose is the station a request plays, from what the host knows now (no search: tuneChosen searches when none is
// known). Holds h.mu.
func (h *Host) choose(g, words string, st Station) pick {
	handle := g
	// a station's own name (her Radio card's tile or its box, a favourite, or said): that station, the person's pick: it
	// is not swapped for another of its kind when it gives no sound; she says so (the user, 2026-12-06)
	// named: the panel said these words are a station's name (its tile, its name box: Named), looked up by that name;
	// other words (said: "something calm for reading") are her taste's to match, as before
	named := g == "gx" && words != "" && h.named == norm(words) && h.now().Sub(h.namedAt) < time.Minute
	if named {
		if x, ok := h.pickable(h.namedID); ok && h.namedID != "" && st.URL == "" { // the very station picked
			st = x
		}
		h.named, h.namedID = "", ""
	}
	picked := named
	if st.URL == "" && g == "gx" && words != "" {
		for _, x := range h.stations {
			if k := nameKey(words); k != "" && nameKey(x.Name) == k { // its name, but for its generic words
				st, picked = x, true
				break
			}
		}
	}
	if st.URL == "" { // asked by name, or a genre the world has no station for yet
		if len(st.Tags) > 0 {
			g = st.Tags[0]
		}
		var tags []string
		switch {
		case g == "gx":
			tags = []string{words}
		case g != "":
			tags = []string{g}
		}
		var foreign []string // remembered stations not in the place's languages, or that would not play
		for id, x := range h.stations {
			if !h.speaks(x) || len(h.alive([]Station{x})) == 0 {
				foreign = append(foreign, id)
			}
		}
		// a name asked for is looked up by its name (the station search), never answered by her taste with any station
		// of hers (the user, 2026-12-06: "Radio Swiss Jazz" typed played BBC Radio 6 Music)
		if !named {
			if c, ok := h.taste().Select("station", tags, h.context(), foreign); ok {
				if x, ok := h.station(c.ID); ok {
					st = x
				}
			}
		}
	}
	return pick{g: g, words: words, st: st, picked: picked, named: named,
		me: &current{genre: handle, words: words, station: st, picked: picked}}
}

// already: what c asks for plays now, and goes on: the very station, or (sameKind: the person asked for a kind, PLAY)
// a station of that kind or of those words. Not while paused for a video, opening, or after a station gave no sound.
// Holds h.mu.
func (h *Host) already(c pick, sameKind bool) bool {
	if h.cur == nil || h.hushed || h.tuning || h.warn != nil {
		return false
	}
	if c.st.URL != "" && c.st.URL == h.cur.station.URL {
		return true
	}
	if !sameKind || c.picked {
		return false
	}
	if c.g == "gx" {
		return c.words != "" && norm(c.words) == norm(h.cur.words)
	}
	return c.g != "" && c.g == h.cur.genre
}

// tuneChosen plays what choose chose (none known: the directory's stations for its genre or words).
func (h *Host) tuneChosen(c pick) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second) // each station tried takes up to MPD's Settle
	defer cancel()
	g, words, st, picked, named := c.g, c.words, c.st, c.picked, c.named
	var alts []Station // the others found with st: tried in turn when the player cannot open it
	if st.URL == "" {
		tag, q := g, ""
		if g == "gx" || g == "" {
			tag, q = "", words
		}
		search := h.Search
		if search == nil {
			search = RadioBrowserAt(h.Directory, h.Languages...)
		}
		sts, err := search(ctx, tag, q)
		h.mu.Lock()
		if err == nil {
			sts = h.alive(sts)
			if named { // a name: the stations called so, first (the search also returns near ones)
				sts = byName(sts, words)
			}
			if len(sts) > 5 {
				sts = sts[:5]
			}
			h.register(sts, g)
		}
		if err != nil || len(sts) == 0 {
			if h.choice == c.me {
				h.choice = nil
			}
			h.mu.Unlock()
			if named {
				h.warned(Station{Name: words}, "was not found")
			}
			return
		}
		h.mu.Unlock()
		st, alts = sts[0], sts[1:]
	}
	h.tuneTo(g, words, st, alts, picked)
}

// tuneTo plays st (alts: the next to try when it will not play; none: the genre's next in her list, then a search).
func (h *Host) tuneTo(g, words string, st Station, alts []Station, picked bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h.mu.Lock()
	if g == "" {
		g = h.genreOf(st.ID())
	}
	var left string // the station left for this one: not its next (the person skipped it)
	if h.cur != nil {
		left = h.cur.station.URL
		if h.cur.station.URL != st.URL {
			h.prev = h.cur.station
		}
	}
	if len(alts) == 0 && !picked {
		for _, x := range h.known(st, g, words) {
			if x.URL != left {
				alts = append(alts, x)
			}
		}
	}
	h.cur = &current{genre: g, words: words, station: st, at: h.now(), picked: picked}
	h.choice = nil // what was chosen is what plays now
	h.warn, h.tuning, h.misses = nil, true, 0
	h.changed++ // chosen now: what the dialogue's Hush stopped is not resumed over it
	me := h.cur
	v := h.volume()
	over := h.videoOn && h.OnVideoOver != nil
	h.hushed = false // chosen now: heard now (a video over it is closed)
	h.mu.Unlock()
	if over {
		h.OnVideoOver()
	}
	h.tellAudible()
	played, ok, why := h.playOne(ctx, st, alts, g, words, left, picked)
	h.mu.Lock()
	mine := h.cur == me // not overtaken by a newer choice meanwhile
	if mine {
		h.cur.station = played
		h.tuning = false
		h.grace = time.Now().Add(watchGrace)
	}
	if ok {
		h.record(Event{Kind: "tuned", Genre: g, Part: taste.Part(h.now()), Words: words, Station: played})
	}
	h.mu.Unlock()
	if !ok {
		if mine {
			h.warned(played, why)
			h.stopped(played.URL, picked)
		}
		return
	}
	h.call("volume", v, "")
}

// warned keeps the warning (her Radio card shows it until another station is chosen) and tells OnWarn.
func (h *Host) warned(st Station, why string) {
	if why == "" {
		why = "gave no sound"
	}
	h.mu.Lock()
	h.warn = &Warning{Station: st.Name, Why: why, At: h.now()}
	f := h.OnWarn
	h.mu.Unlock()
	if f != nil {
		f(st, why)
	}
}

// NoPlayer is what she is told, and says, when this machine has no music player: her rules would choose a station and
// her line name it, and nothing play (nina-home, 2026-12-09: "I switch to jazz (Anon.FM)", silence, its volume at
// 100% under the person's presses).
const NoPlayer = "There is no music player on this machine, so no music can play here. (A player is named in her settings: music.mpd.)"

// HasPlayer: is there a player for the stations (false: her music's rules run, nothing plays)?
func (h *Host) HasPlayer() bool { return h != nil && h.Backend != nil }

// playOne plays st on the player, else the next that will (alts; then, when those are spent, a search for the genre
// or the words): a station the player cannot open is set aside for a day (dead), so her taste does not choose it
// again (pero, 2026-12-04: a station gone 404 chosen for "ambient" each time, and silence). It returns the station
// playing, or the last tried and false.
func (h *Host) playOne(ctx context.Context, st Station, alts []Station, g, words, left string, picked bool) (Station, bool, string) {
	if h.Backend == nil {
		return st, true, ""
	}
	searched := picked // the person's own pick: no search for others of its kind
	for tries := 1; ; tries++ {
		err := h.Backend.Play(ctx, st.URL)
		if err == nil {
			return st, true, ""
		}
		log.Printf("music: %q did not play: %v", st.Name, err)
		var se *StationError
		if _, typed := h.Backend.(StationErrors); typed && !errors.As(err, &se) {
			// the player itself (not reachable, not answering): nothing said of the station, none set aside, no other
			// tried. A player whose errors are not typed: each is the station's, as before.
			return st, false, "the player is not reachable"
		}
		why := "gave no sound"
		if se != nil {
			why = se.Why
		}
		h.mu.Lock()
		if h.dead == nil {
			h.dead = map[string]time.Time{}
		}
		h.dead[st.ID()] = h.now()
		alts = h.alive(alts)
		h.mu.Unlock()
		if len(alts) == 0 && !searched {
			searched = true
			tag, q := g, ""
			if g == "gx" || g == "" {
				tag, q = "", words
			}
			if tag == "" && q == "" && len(st.Tags) > 0 {
				tag = st.Tags[0]
			}
			search := h.Search
			if search == nil {
				search = RadioBrowserAt(h.Directory, h.Languages...)
			}
			if sts, err := search(ctx, tag, q); err == nil {
				h.mu.Lock()
				alts = nil
				for _, x := range h.alive(sts) {
					if x.URL != left { // the station the person left for this one: not brought back
						alts = append(alts, x)
					}
				}
				if len(alts) > 5 {
					alts = alts[:5]
				}
				h.register(alts, g)
				h.mu.Unlock()
			}
		}
		if len(alts) == 0 || ctx.Err() != nil || tries >= 6 {
			return st, false, why // the last tried (marked): her rules are told it stopped, once
		}
		prev := st
		st, alts = alts[0], alts[1:]
		h.mu.Lock() // the station tried now is the one playing, for Next and Replace (not when a newer choice overtook it)
		if h.cur != nil && h.cur.station.URL == prev.URL {
			h.cur.station = st
		}
		h.mu.Unlock()
	}
}

// Next: another station of the genre playing now (her Radio card's "another station", the maintainer, 2026-12-05:
// "it should control the radio directly", not through her voice): the genre's next in her list, else a search, by the
// same path as a station that will not play (tune: the next, silently, when one fails). The one left is a skip of
// the person's (her taste learns it); her rules see the station change as for a station she chose. Error: nothing plays.
func (h *Host) Next() error { return h.next("", false) }

// next: Next, or (expect: the station that failed while playing) Replace's: the check that it is still the station
// playing, its mark and the choice of the next are one step (a newer station chosen meanwhile is left alone).
func (h *Host) next(expect string, failed bool) error {
	h.mu.Lock()
	if h.cur == nil || h.cur.station.URL == "" {
		h.mu.Unlock()
		return errors.New("music: nothing is playing")
	}
	if expect != "" && h.cur.station.URL != expect {
		h.mu.Unlock()
		return errors.New("music: another station plays now")
	}
	if failed {
		if _, dead := h.dead[h.cur.station.ID()]; dead {
			// marked already: her tune tried it and every next one it knew (playOne) and gave up; no second round
			h.mu.Unlock()
			return errors.New("music: no station would play")
		}
		h.cur.counted = true // a failure says nothing of the person's taste: no skip
		if h.dead == nil {
			h.dead = map[string]time.Time{}
		}
		h.dead[h.cur.station.ID()] = h.now()
	}
	cur, g, words := h.cur.station, h.cur.genre, h.cur.words
	alts := h.known(cur, g, words)
	h.leaving(true)
	h.mu.Unlock()
	if len(alts) == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		tag, q := g, ""
		if g == "gx" || g == "" {
			tag, q = "", words
		}
		if tag == "" && q == "" && len(cur.Tags) > 0 {
			tag = cur.Tags[0]
		}
		search := h.Search
		if search == nil {
			search = RadioBrowserAt(h.Directory, h.Languages...)
		}
		sts, err := search(ctx, tag, q)
		if err != nil {
			return fmt.Errorf("music: no other station: %v", err)
		}
		h.mu.Lock()
		for _, x := range h.alive(sts) {
			if x.URL != cur.URL && len(alts) < 5 {
				alts = append(alts, x)
			}
		}
		h.register(alts, g)
		h.mu.Unlock()
		if len(alts) == 0 {
			return errors.New("music: no other station of this kind")
		}
	}
	go h.tuneTo(g, words, alts[0], alts[1:], false)
	return nil
}

// Prev: the station played before this one (her Radio card's ⏮, as in a car), the person's pick. Error: none before.
func (h *Host) Prev() error {
	h.mu.Lock()
	st := h.prev
	if st.URL == "" {
		h.mu.Unlock()
		return errors.New("music: no station before this one")
	}
	g := h.genreOf(st.ID())
	h.leaving(true)
	h.mu.Unlock()
	go h.tuneTo(g, "", st, nil, true)
	return nil
}

// Fav keeps the station called name as a favourite (on), or takes it away: kept for good (an event of the log), shown
// first on her Radio card (the user, 2026-12-06: "bookmark on the card and it's entering favourite station
// permanently"). name "": the station playing. Error: no station of that name.
func (h *Host) Fav(name string, on bool) error {
	h.mu.Lock()
	var st Station
	if strings.TrimSpace(name) == "" {
		if h.cur != nil {
			st = h.cur.station
		}
	} else {
		for _, x := range h.stations {
			if norm(x.Name) == norm(name) {
				st = x
				break
			}
		}
	}
	if st.URL == "" {
		h.mu.Unlock()
		return fmt.Errorf("music: no station called %q", name)
	}
	h.setFav(st, on)
	kind := "unfav"
	if on {
		kind = "fav"
	}
	h.record(Event{Kind: kind, Station: st})
	h.mu.Unlock()
	return nil
}

// setFav adds st to the favourites (once) or takes it out. Holds h.mu.
func (h *Host) setFav(st Station, on bool) {
	out := h.favs[:0:0]
	for _, x := range h.favs {
		if x.URL != st.URL {
			out = append(out, x)
		}
	}
	if on {
		out = append(out, st)
	}
	h.favs = out
}

// isFav: st is a favourite. Holds h.mu.
func (h *Host) isFav(st Station) bool {
	for _, x := range h.favs {
		if x.URL == st.URL {
			return true
		}
	}
	return false
}

// Step: the person's own radio volume a step (0.1) up or down, kept as theirs from then on: "louder" through her music
// rules (up, down), and her Radio card's + and - straight here, as its other buttons are. Her rules only step it
// while they hold the music as theirs (active); a station picked on the card (a tile, the search: PlayID) plays without
// them, and + and - then did nothing (the maintainer, 2026-12-06, on the tablet).
func (h *Host) Step(up bool) float64 {
	h.mu.Lock()
	v := h.vol
	if h.pref > 0 {
		v = h.pref
	}
	if up {
		v = min(1, v+0.1)
	} else {
		v = max(0.05, v-0.1)
	}
	h.pref = math.Round(v*100) / 100
	v = h.pref
	h.record(Event{Kind: "volume", Volume: v})
	h.mu.Unlock()
	go h.call("volume", v, "")
	return v
}

// Mute: the player at 0 (on) or back at its volume; the music's volume is kept meanwhile.
func (h *Host) Mute(on bool) {
	h.mu.Lock()
	h.muted = on
	v := h.sent
	h.mu.Unlock()
	h.call("volume", v, "")
}

// NowPlaying is her Radio card's line: what plays (or is being opened), whether it is a favourite, muted, a station
// before it to go back to, the last warning.
type NowPlaying struct {
	Station string   `json:"station,omitempty"`
	Genre   string   `json:"genre,omitempty"`
	State   string   `json:"state"` // off, opening, playing, paused
	Fav     bool     `json:"fav,omitempty"`
	Muted   bool     `json:"muted,omitempty"`
	Prev    string   `json:"prev,omitempty"`
	Warn    *Warning `json:"warn,omitempty"`
	Query   string   `json:"query,omitempty"` // her Radio card's search, while it stands
	Found   []Listed `json:"found,omitempty"` // its stations (several): her card lists them until the search is cleared
}

// Radio is what her Radio card shows of the radio now.
func (h *Host) Radio() NowPlaying {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := NowPlaying{State: "off", Muted: h.muted, Prev: h.prev.Name, Warn: h.warn, Query: h.query}
	playing := ""
	if h.cur != nil {
		playing = h.cur.station.URL
	}
	for _, st := range h.found {
		g := ""
		if len(st.Tags) > 0 {
			g = st.Tags[0]
		}
		n.Found = append(n.Found, Listed{ID: st.ID(), Name: st.Name, Genre: g, Playing: st.URL == playing, Fav: h.isFav(st)})
	}
	if h.cur != nil {
		n.Station, n.Genre, n.Fav = h.cur.station.Name, h.genreOf(h.cur.station.ID()), h.isFav(h.cur.station)
		switch {
		case h.tuning:
			n.State = "opening"
		case h.hushed || h.holding:
			n.State = "paused"
		default:
			n.State = "playing"
		}
	}
	return n
}

// watchGrace: the watch leaves a station this long after it opened or came back from a pause.
const watchGrace = 8 * time.Second

// Watch asks the player every few seconds whether the station is still heard, while one should be (not opening, not
// paused for a video or the person and her): two readings in a row without sound and it is gone quiet. The person's
// pick: she warns (OnWarn) and her rules are told it stopped (OnGone); a station she chose herself: OnSilent (the next
// of its kind). Until ctx ends; nothing to do with a player that cannot say (no Sounder).
func (h *Host) Watch(ctx context.Context, every time.Duration) {
	snd, ok := h.Backend.(Sounder)
	if !ok {
		return
	}
	if every <= 0 {
		every = 4 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		c, cancel := context.WithTimeout(ctx, every) // a reading done before the next one
		h.watchOnce(c, snd)
		cancel()
	}
}

func (h *Host) watchOnce(ctx context.Context, snd Sounder) {
	h.mu.Lock()
	cur := h.cur
	if cur == nil { // nothing of hers on: the player's own state, for her rules' going or still
		h.misses = 0
		h.mu.Unlock()
		h.readOutside(ctx)
		return
	}
	h.outside = false
	idle := h.tuning || h.hushed || h.holding || time.Now().Before(h.grace)
	if idle {
		h.misses = 0
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	ok, why, err := snd.Sounding(c)
	cancel()
	if err != nil {
		why = "the player is not reachable"
	}
	h.mu.Lock()
	if h.cur != cur || h.tuning || h.hushed || h.holding { // changed meanwhile
		h.mu.Unlock()
		return
	}
	if ok {
		h.misses = 0
		h.mu.Unlock()
		return
	}
	if h.misses++; h.misses < 2 {
		h.mu.Unlock()
		return
	}
	h.misses = 0
	url, picked := cur.station.URL, cur.picked
	onSilent, onGone := h.OnSilent, h.OnGone
	h.mu.Unlock()
	log.Printf("music: %q went quiet: %s", cur.station.Name, why)
	if picked || onSilent == nil {
		h.warned(cur.station, why)
		h.stopped(url, picked)
		return
	}
	_ = onGone
	onSilent(url)
}

// readOutside: whether the player plays with nothing of hers on (Goer; a player that cannot say: never).
func (h *Host) readOutside(ctx context.Context) {
	g, ok := h.Backend.(Goer)
	if !ok {
		return
	}
	on, err := g.Going(ctx) // within the watch's own reading (Watch: before the next one)
	h.mu.Lock()
	h.outside = err == nil && on && h.cur == nil
	h.mu.Unlock()
}

// stopped tells her rules the station stopped: the person's pick through OnStopped (nothing in its place), else
// OnGone.
func (h *Host) stopped(url string, picked bool) {
	h.mu.Lock()
	f := h.OnGone
	if picked && h.OnStopped != nil {
		f = h.OnStopped
	}
	h.mu.Unlock()
	if f != nil {
		f(url)
	}
}

// Replace: the station playing (url) stopped by itself after it had opened (the player's error, the stream ended):
// marked for a day and the genre's next started at once, silently (the maintainer, 2026-12-05: "Just start next
// station"). False: it is not the station playing, or no other would play: her rules are told it stopped (Gone).
func (h *Host) Replace(url string) bool {
	if url == "" {
		return false
	}
	return h.next(url, true) == nil
}

// known: the genre's next stations in her list after st, in her taste's order (at most 4; none dead, none outside the
// place's languages): started at once, silently, when st will not play (the maintainer, 2026-12-05: "Just start next
// station"); a search only once they are used up. Holds h.mu.
func (h *Host) known(st Station, g, words string) []Station {
	var tags []string
	switch {
	case g == "gx" && words != "":
		tags = []string{words}
	case g != "" && g != "gx":
		tags = []string{g}
	default:
		return nil
	}
	ex := []string{st.ID()}
	for id, x := range h.stations {
		if !h.speaks(x) || len(h.alive([]Station{x})) == 0 {
			ex = append(ex, id)
		}
	}
	var out []Station
	for len(out) < 4 {
		c, ok := h.taste().Select("station", tags, h.context(), ex)
		if !ok {
			break
		}
		ex = append(ex, c.ID)
		if x, ok := h.station(c.ID); ok && x.URL != "" && x.URL != st.URL {
			out = append(out, x)
		}
	}
	if len(out) == 0 && g != "gx" { // no taste to rank them (none yet): her stations of the genre, playable kinds first
		skip := map[string]bool{}
		for _, id := range ex {
			skip[id] = true
		}
		for id, x := range h.stations {
			if !skip[id] && x.URL != st.URL && (slices.Contains(x.Tags, g) || h.genreOf(id) == g) {
				out = append(out, x)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		preferPlayable(out)
		if len(out) > 4 {
			out = out[:4]
		}
	}
	return out
}

// deadIDs: the ids of the stations the player failed to open within a day. Holds h.mu.
func (h *Host) deadIDs() []string {
	var out []string
	for id, at := range h.dead {
		if h.now().Sub(at) < 24*time.Hour {
			out = append(out, id)
		}
	}
	return out
}

// alive: the stations the player has not failed to open within a day. Holds h.mu.
func (h *Host) alive(sts []Station) []Station {
	var out []Station
	for _, s := range sts {
		if at, ok := h.dead[s.ID()]; ok && h.now().Sub(at) < 24*time.Hour {
			continue
		}
		out = append(out, s)
	}
	return out
}

// Video: a video with its sound plays on one of her screens (on), or none does any more. Its edges go to the rules
// (video_started, video_ended): they pause the radio and bring it back (yield, resume).
func (h *Host) Video(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.videoOn == on {
		return
	}
	h.videoOn = on
	if on {
		h.pend = append(h.pend, "+video_started")
	} else {
		h.pend = append(h.pend, "+video_ended")
	}
}

// unhush ends a video's pause after its quiet: the station again, unless a video came back (a newer yield) or the
// radio was turned off meanwhile.
func (h *Host) unhush(gen int) {
	h.mu.Lock()
	if gen != h.hushGen || !h.hushed {
		h.mu.Unlock()
		return
	}
	h.hushed = false
	cur := h.cur
	if cur != nil && h.holding { // the video ended while the person and she talk: the radio again at Continue, not now
		h.held = &held{url: cur.station.URL, gen: h.changed}
		h.mu.Unlock()
		h.tellAudible()
		return
	}
	h.mu.Unlock()
	h.tellAudible()
	if cur != nil {
		h.call("play", 0, cur.station.URL)
	}
}

// Audible: the radio is heard (a station playing, not paused for a video).
func (h *Host) Audible() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur != nil && !h.hushed
}

// tellAudible tells OnAudible when the radio's being heard changed. Not with h.mu held.
func (h *Host) tellAudible() {
	h.mu.Lock()
	on := h.cur != nil && !h.hushed
	f := h.OnAudible
	changed := on != h.audible
	h.audible = on
	h.mu.Unlock()
	if changed && f != nil {
		f(on)
	}
}

// nameKey: a station's name as words that name it: normalised, without the words every station's name may carry or
// leave out ("Swiss Jazz" is "Radio Swiss Jazz": revisor's Pascal check, 2026-12-18, where her taste answered the
// shorter with BBC Radio 6 Music).
func nameKey(s string) string {
	var out []string
	for _, w := range strings.Fields(norm(s)) {
		if !slices.Contains(genericNameWords, w) {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// genericNameWords: the words a station's name carries that name no station by themselves.
var genericNameWords = []string{"radio", "the", "fm", "station"}

func norm(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.Trim(s, " .,!?"))), " ")
}

func (h *Host) call(op string, v float64, url string) {
	if op == "volume" {
		h.mu.Lock()
		h.sent = v
		h.mu.Unlock()
	}
	if h.Backend == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	switch op {
	case "play":
		h.mu.Lock()
		h.grace = time.Now().Add(watchGrace)
		h.mu.Unlock()
		h.Backend.Play(ctx, url)
	case "stop":
		h.Backend.Stop(ctx)
	case "volume":
		h.mu.Lock()
		if h.muted {
			v = 0
		}
		h.mu.Unlock()
		h.Backend.Volume(ctx, v)
	}
}

// Name names an offer in the rules' lines: its station (the one playing, or the one it stands for
// now), the person's own words for gx.
func (h *Host) Name(handle string) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// the station a skip just scored (unlearn's line), else the one a fired rule chose and is opening: the line names
	// that one, not the station playing or bound before
	for _, x := range []*current{h.forgot, h.choice} {
		if x == nil || x.genre != handle {
			continue
		}
		switch {
		case x.station.Name == "" && handle == "gx" && x.words != "":
			return fmt.Sprintf("%q", x.words), true
		case x.station.Name == "": // none known yet (the directory's, found as it opens): the kind only
			return "", false
		case handle == "gx" && x.words != "":
			return fmt.Sprintf("%q (%s)", x.words, x.station.Name), true
		case handle == "gx":
			return x.station.Name, true
		}
		return fmt.Sprintf("%s (%s)", handle, x.station.Name), true
	}
	if h.cur != nil && h.cur.genre == handle {
		if handle == "gx" && h.cur.words != "" {
			return fmt.Sprintf("%q (%s)", h.cur.words, h.cur.station.Name), true
		}
		if h.cur.station.Name != "" {
			return fmt.Sprintf("%s (%s)", handle, h.cur.station.Name), true
		}
	}
	for i, s := range []Station{h.bindFav, h.bindAlt} {
		id := []string{h.favID, h.altID}[i]
		if s.Name != "" && h.genreOf(id) == handle {
			if handle == "gx" {
				return s.Name, true
			}
			return fmt.Sprintf("%s (%s)", handle, s.Name), true
		}
	}
	if handle == "gx" {
		return "what you asked for", true
	}
	return "", false
}

// RadioBrowser: Radio Browser's own address, the directory searched when no other is named.
const RadioBrowser = "https://de1.api.radio-browser.info"

// RadioBrowserIn searches Radio Browser itself (RadioBrowserAt).
func RadioBrowserIn(languages ...string) func(ctx context.Context, tag, words string) ([]Station, error) {
	return RadioBrowserAt("", languages...)
}

// RadioBrowserAt searches the directory at base ("": RadioBrowser) in each language in turn (the first that has
// stations), then in any.
func RadioBrowserAt(base string, languages ...string) func(ctx context.Context, tag, words string) ([]Station, error) {
	if base == "" {
		base = RadioBrowser
	}
	ask := func(ctx context.Context, tag, words, language string) ([]Station, error) {
		return radioBrowser(ctx, base, tag, words, language)
	}
	return func(ctx context.Context, tag, words string) ([]Station, error) {
		var found []Station
		for _, l := range languages {
			if out, err := ask(ctx, tag, words, l); err == nil && len(out) > 0 {
				if words == "" {
					return out, nil
				}
				found = out
				break
			}
		}
		if words == "" {
			return ask(ctx, tag, words, "")
		}
		// a name: the place's languages first, then any (the user, 2026-12-06: "Radio Swiss Jazz" has no language in the
		// directory, and the English answers held only other stations)
		all, err := ask(ctx, tag, words, "")
		if err != nil && len(found) == 0 {
			return nil, err
		}
		seen := map[string]bool{}
		var out []Station
		for _, x := range append(found, all...) {
			if !seen[x.URL] {
				seen[x.URL] = true
				out = append(out, x)
			}
		}
		return out, nil
	}
}

func radioBrowser(ctx context.Context, base, tag, words, language string) ([]Station, error) {
	q := url.Values{"order": {"clickcount"}, "reverse": {"true"}, "hidebroken": {"true"}, "limit": {"10"}}
	if language != "" {
		q.Set("language", language)
	}
	if tag != "" {
		q.Set("tag", tag)
	} else {
		q.Set("name", words)
	}
	get := func(q url.Values) ([]Station, error) {
		req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/json/stations/search?"+q.Encode(), nil)
		req.Header.Set("User-Agent", "nina-live/0")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		var xs []struct {
			Name     string `json:"name"`
			URL      string `json:"url_resolved"`
			Tags     string `json:"tags"`
			Language string `json:"language"`
			Codec    string `json:"codec"`
			HLS      int    `json:"hls"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&xs); err != nil {
			return nil, err
		}
		var out []Station
		for _, x := range xs {
			if x.URL == "" {
				continue
			}
			var tags []string
			for i, t := range strings.Split(x.Tags, ",") {
				if t = norm(t); t != "" && i < 6 {
					tags = append(tags, t)
				}
			}
			out = append(out, Station{Name: strings.TrimSpace(x.Name), URL: x.URL, Tags: tags, Language: x.Language,
				Codec: strings.TrimSpace(x.Codec), HLS: x.HLS == 1})
		}
		preferPlayable(out)
		return out, nil
	}
	out, err := get(q)
	if err == nil && len(out) == 0 && words != "" { // the words as a tag, word by word
		for _, w := range strings.Fields(norm(words)) {
			if len(w) < 4 {
				continue
			}
			q.Del("name")
			q.Set("tag", w)
			if out, err = get(q); err == nil && len(out) > 0 {
				break
			}
		}
	}
	return out, err
}

// Busy says whether music is playing and whether someone is talking (the floor's), for Nina's
// temperament (persona: what the home is doing).
func (h *Host) Busy() (playing, talking bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur != nil, h.talking
}

// Playing is the station playing now, its genre and the person's words for it (ok false: nothing plays).
func (h *Host) Playing() (st Station, genre, words string, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cur == nil {
		return Station{}, "", "", false
	}
	return h.cur.station, h.cur.genre, h.cur.words, true
}

// Told: the person said what they think of the station playing (memory's TELL): its evidence is theirs, so it is
// neither kept nor skipped by the clock afterwards.
func (h *Host) Told() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cur != nil {
		h.cur.counted = true
	}
}

// Context is the taste's context now (the time of day, the mood).
func (h *Host) Context() sw.Context {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.context()
}

// Link is the one knob (the user, 2026-11-25: as on an Echo, one sound knob for the music and
// her voice; apart, the music can drown what she hears and says). The music is set in dB from her
// voice's level: the mood's offset over it (lively 0, calm -6, sleep -12, night -18). So the knob
// that sets how far her voice carries (fsttm-live prefs.bubble, the acoustic calibration's 1 to 4 m)
// sets the music too, and the music is never louder than what her echo canceller was calibrated for.
// While the person and she talk the music is not under her: it is stopped (hush.go).
//
// MPD's software volume is exponential, (e^(4v) - 1) / (e^4 - 1) of full scale (measured on the
// speakers' feed, scripts/calib): "0.3 of the volume" took 76 % to 23 %, 22 dB, the music gone.
type Link struct {
	Top   float64              // the stream's level at 100 %, dBFS RMS on the speakers' feed
	Voice func() float64       // her voice's level at the knob, dBFS RMS (the bubble's edge)
	Knob  func(step int) error // the knob a step up or down (+-3 dB); nil: the music's own steps
	// Curve is the player's volume law: "mpd" (MPD's software mixer, exponential; applied before
	// its output buffer: heard ~1 s late) or "pulse" (PulseAudio's stream volume, cubic, applied at
	// the mix: heard at once; live, 2026-11-25: the radio lagged a volume change by a second on "mpd")
	Curve string
}

func (l *Link) volume(db float64) float64 {
	if l.Curve == "pulse" {
		return math.Max(0, math.Min(1, math.Pow(10, db/60)))
	}
	return MPDVolume(db)
}

// volume is the MPD volume (0..1) to set now. Holds h.mu.
func (h *Host) volume() float64 {
	if h.Link == nil {
		if h.pref > 0 { // the person's own volume, once set, over the mood's
			return h.pref
		}
		return h.vol
	}
	l := h.Link
	db := l.Voice() + h.off
	return math.Max(0.02, l.volume(db-l.Top))
}

// follow sets the music's volume again when the knob moved (linked, playing).
func (h *Host) follow() {
	h.mu.Lock()
	if h.Link == nil || h.cur == nil {
		h.mu.Unlock()
		return
	}
	v := h.volume()
	if math.Abs(v-h.sent) < 0.01 {
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	h.call("volume", v, "")
}

// MPDVolume is the software volume (0..1) for db relative to 100 %.
func MPDVolume(db float64) float64 {
	return math.Max(0, math.Min(1, math.Log(1+(math.Exp(4)-1)*math.Pow(10, db/20))/4))
}

// byName: the stations whose name holds every telling word of name (not "radio", "fm" and the like: the user,
// 2026-12-06: "Radio Swiss Jazz" was answered with "TOP 100 DJ CHARTS … RADIO"), in the search's order; none: none.
func byName(sts []Station, name string) []Station {
	filler := map[string]bool{"radio": true, "fm": true, "am": true, "the": true, "station": true, "live": true, "online": true, "stream": true, "web": true}
	var want []string
	for _, w := range strings.Fields(norm(name)) {
		if !filler[w] {
			want = append(want, w)
		}
	}
	if len(want) == 0 {
		want = strings.Fields(norm(name))
	}
	var out []Station
	for _, x := range sts {
		have, all := norm(x.Name), true
		for _, w := range want {
			if !strings.Contains(have, w) {
				all = false
				break
			}
		}
		if all {
			out = append(out, x)
		}
	}
	return out
}

// Named: the next play with these words is a station's name (her Radio card's tile or its name box): looked up by its
// name, the person's pick (the user, 2026-12-06).
func (h *Host) Named(name string) {
	h.mu.Lock()
	h.named, h.namedAt, h.namedID = norm(name), h.now(), ""
	h.mu.Unlock()
}

// Picked: the station with that id (a search's result, a tile), the person's own pick, for her rules' next tune: the
// panel's music_play_id and a single Find go through her rules as a play said does (home_music PLAY with the name it
// returns), so her world knows it plays and ⏸ stops it (one path for deeds; R3's finding 2, 2026-12-18: played
// straight to the radio, her rules said "Nothing is on." to ⏸). Error: no such station.
func (h *Host) Picked(id string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.pickable(id)
	if !ok {
		return "", fmt.Errorf("music: no station %q", id)
	}
	h.named, h.namedAt, h.namedID = norm(st.Name), h.now(), id
	return st.Name, nil
}

// pickable: the station with that id, known or among the search's results. Holds h.mu.
func (h *Host) pickable(id string) (Station, bool) {
	if st, ok := h.station(id); ok && st.URL != "" {
		return st, true
	}
	for _, x := range h.found {
		if x.ID() == id && x.URL != "" {
			return x, true
		}
	}
	return Station{}, false
}

// PlainWhy: why a station gave no sound, in a few plain words for her voice and her screens (the player's raw error,
// a decoder's URL and code, stays in her log: the user, 2026-12-06: "absolutely impossible to read").
func PlainWhy(why string) string {
	switch w := strings.ToLower(why); {
	case strings.Contains(w, "not found"):
		return "was not found"
	case strings.Contains(w, "not reachable"):
		return "could not play: the player is not answering"
	case strings.Contains(w, "stalled"), strings.Contains(w, "player stopped"), strings.Contains(w, "no sound from the stream"):
		return "went silent"
	case strings.Contains(w, "404"), strings.Contains(w, "decode"), strings.Contains(w, "did not play"), strings.Contains(w, "stopped at once"):
		return "is off the air"
	default:
		return "gave no sound"
	}
}

// Find searches the station directory for a name (her Radio card's box, the user, 2026-12-06): the stations called so
// (every telling word, any language, none set aside as dead), at most 12, kept as the card's search until it is cleared
// (Find("")). It returns them; one: the caller plays it; none: an error.
func (h *Host) Find(ctx context.Context, name string) ([]Station, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		h.mu.Lock()
		h.query, h.found = "", nil
		h.mu.Unlock()
		return nil, nil
	}
	search := h.Search
	if search == nil {
		search = RadioBrowserAt(h.Directory, h.Languages...)
	}
	sts, err := search(ctx, "", name)
	if err != nil {
		return nil, fmt.Errorf("music: the station search: %v", err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := map[string]bool{}
	var out []Station
	for _, x := range byName(h.alive(sts), name) {
		if !seen[x.URL] && len(out) < 12 {
			seen[x.URL] = true
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		h.query, h.found = "", nil // the list before is not left standing for another search
		return nil, fmt.Errorf("music: no station called %q", name)
	}
	h.register(out, "gx")
	h.query, h.found = name, out
	return out, nil
}

// PlayID plays the station with that id (a search's result, a tile): the person's pick, that very stream (the same name
// may stand for several). Error: no such station.
func (h *Host) PlayID(id string) error {
	h.mu.Lock()
	st, ok := h.pickable(id)
	if !ok {
		h.mu.Unlock()
		return fmt.Errorf("music: no station %q", id)
	}
	g := h.genreOf(id)
	h.leaving(true)
	h.mu.Unlock()
	go h.tuneTo(g, "", st, nil, true)
	return nil
}

// FailedPick: the player stopped by itself playing url, and it is the person's own pick: she warns (the phone's player
// reports a station gone mid-play this way, not through the watch); true then, for the app to tell her rules it stopped
// without another in its place (RadioQuiet). False: not the station playing, or not the person's pick.
func (h *Host) FailedPick(url string) bool {
	h.mu.Lock()
	cur := h.cur
	ok := cur != nil && url != "" && cur.station.URL == url && cur.picked
	h.mu.Unlock()
	if ok {
		h.warned(cur.station, "went silent")
	}
	return ok
}

// the output's own state, as her rules read it (taste_domain.llp): exactly one asserted at every beat
const (
	going = "going"
	still = "still"
)
