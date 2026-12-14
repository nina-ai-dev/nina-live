package music

import (
	"context"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/nina-ai-dev/nina-live/taste"
)

// jazzFive: five jazz stations as the directory gives them, the one her taste would explore first (the smallest id)
// last, so the directory's first and the taste's pick differ (the office harness, 2026-12-08: Classic Vinyl HD first in
// the directory, Anon.FM the taste's least tried).
func jazzFive() []Station {
	var sts []Station
	for _, n := range []string{"Classic", "Smooth", "Anon", "Agent", "Adroit"} {
		sts = append(sts, Station{Name: n + " FM", URL: "http://jazz/" + strings.ToLower(n), Tags: []string{"jazz"}})
	}
	sort.Slice(sts, func(i, j int) bool { return sts[i].ID() > sts[j].ID() })
	return sts
}

func nowOn(h *Host) string {
	st, _, _, _ := h.Playing()
	return st.Name
}

// waitPlaying waits for the host's goroutine to tune (OnEvent tunes in the background).
func waitPlaying(t *testing.T, h *Host, be *recBackend, n int) {
	t.Helper()
	for i := 0; i < 200; i++ {
		be.mu.Lock()
		k := len(be.ops)
		be.mu.Unlock()
		h.mu.Lock()
		tuning := h.tuning
		h.mu.Unlock()
		if k >= n && !tuning {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("not tuned: the player saw %q", be.ops)
}

func plays(be *recBackend) int {
	be.mu.Lock()
	defer be.mu.Unlock()
	n := 0
	for _, op := range be.ops {
		if strings.HasPrefix(op, "play ") {
			n++
		}
	}
	return n
}

func fresh(t *testing.T, now *time.Time) (*Host, *recBackend, *taste.Memory) {
	be := &recBackend{}
	h := New(nil)
	h.Backend = be
	mem := taste.NewMemory()
	mem.Now = func() float64 { return float64(now.Unix()) }
	h.Taste = mem
	h.Now = func() time.Time { return *now }
	h.Search = func(context.Context, string, string) ([]Station, error) { return jazzFive(), nil }
	return h, be, mem
}

// The office harness, 2026-12-08: jazz playing (her choice), the person says "Put on some jazz.": her rules switch to
// jazz and she says so, naming the station that plays; that station goes on playing (the player is not sent another
// jazz station her taste would explore), and the person never left it, so it is no skip and its score is untouched.
func TestJazzAskedWhileJazzPlaysKeepsTheStationNamed(t *testing.T) {
	now := time.Date(2026, 12, 8, 19, 37, 0, 0, time.UTC)
	h, be, mem := fresh(t, &now)
	h.Tick(nil)
	h.OnConcluded("again[O=jazz]", []string{"engage(jazz,last_time)"}, nil) // her pick: the directory's first jazz station
	waitPlaying(t, h, be, 1)
	first := nowOn(h)
	if first == "" || plays(be) != 1 {
		t.Fatalf("CONTROL: nothing played: %q", be.ops)
	}
	now = now.Add(24 * time.Second)
	h.Tick(nil)
	h.OnConcluded("switch[O=jazz]", []string{"engage(jazz,asked)"}, map[string]any{"genre": "jazz"})
	if n, _ := h.Name("jazz"); n != "jazz ("+first+")" { // what her result line says
		t.Fatalf("she says %q, the station playing is %q", n, first)
	}
	time.Sleep(50 * time.Millisecond)
	if p := nowOn(h); p != first || plays(be) != 1 {
		t.Fatalf("she named %q, the player plays %q (it saw %q)", first, p, be.ops)
	}
	now = now.Add(time.Second)
	if out := h.Tick(nil); slices.ContainsFunc(out, func(l string) bool { return strings.HasPrefix(l, "+skipped(") }) {
		t.Fatalf("the person asked for jazz and jazz plays on: a skip %q", out)
	}
	h.OnEvent("unlearn[O=jazz]", nil, nil)
	for _, st := range jazzFive() {
		if _, n := mem.T.Score(st.ID(), h.context(), float64(now.Unix())); n != 0 {
			t.Fatalf("%s scored with no evidence of the person's", st.Name)
		}
	}
}

// A genre asked for that does not play now: she names the station her host will play, and the player plays that one.
func TestTheStationNamedIsTheStationPlayed(t *testing.T) {
	now := time.Date(2026, 12, 8, 19, 37, 0, 0, time.UTC)
	h, be, mem := fresh(t, &now)
	for _, st := range jazzFive() {
		mem.Register(sw.Item{ID: st.ID(), Kind: "station", Name: st.Name, Ref: st.URL, Tags: []string{"jazz"}})
	}
	rock := Station{Name: "Rock FM", URL: "http://rock", Tags: []string{"rock"}}
	h.tune("rock", "", rock)
	h.Tick(nil)
	now = now.Add(20 * time.Minute)
	h.Tick(nil)
	h.OnConcluded("switch[O=jazz]", []string{"engage(jazz,asked)"}, map[string]any{"genre": "jazz"})
	named, _ := h.Name("jazz")
	waitPlaying(t, h, be, 2)
	p := nowOn(h)
	if named != "jazz ("+p+")" {
		t.Fatalf("she said %q, the player plays %q", named, p)
	}
	// The rule that decides names only what is wanted (nina-narratives devices/taste_domain.llp, the enumeration
	// audit): what was on then gives way and the wanted one takes over, two rules of the taste that fire after it in
	// the same beat. They are the rules' own bookkeeping: the host has tuned already and does nothing more. (CONTROL:
	// give_way taken as a stop fails here; take_over taken as a play would find its station playing already.)
	be.mu.Lock()
	ops := len(be.ops)
	be.mu.Unlock()
	h.OnEvent("give_way[A=rock]", nil, nil)
	h.OnEvent("take_over[O=jazz]", nil, nil)
	time.Sleep(50 * time.Millisecond)
	be.mu.Lock()
	after := len(be.ops)
	be.mu.Unlock()
	if after != ops || nowOn(h) != p {
		t.Fatalf("the two halves of a change moved the player: %d operations after %d, %q on after %q", after, ops, nowOn(h), p)
	}
}

// Two stations left one after the other, and the second is left before the first one's unlearn has fired (her rules
// fire in any order within a beat: a stop and the skip of the station before it arrive together): each unlearn scores
// and names its own station. CONTROL: with one slot for "the station just left", the jazz's unlearn scored the rock
// and the rock's scored nothing.
func TestEachSkipScoresItsOwnStationWhicheverRuleFiresFirst(t *testing.T) {
	now := time.Date(2026, 12, 8, 19, 37, 0, 0, time.UTC)
	h, be, mem := fresh(t, &now)
	h.Tick(nil)
	h.OnConcluded("again[O=jazz]", []string{"engage(jazz,last_time)"}, nil)
	waitPlaying(t, h, be, 1)
	jazz := h.cur.station
	now = now.Add(20 * time.Second)
	rock := Station{Name: "Rock FM", URL: "http://rock", Tags: []string{"rock"}}
	h.Search = func(context.Context, string, string) ([]Station, error) { return []Station{rock}, nil }
	h.OnConcluded("switch[O=rock]", []string{"engage(rock,asked)"}, map[string]any{"genre": "rock"})
	waitPlaying(t, h, be, 2)
	now = now.Add(10 * time.Second)
	out := h.Tick(nil)                 // the beat: the jazz's skip is told her rules ...
	h.OnEvent("off[O=rock]", nil, nil) // ... and in it the stop fires before that skip's unlearn
	h.OnEvent("unlearn[O=jazz]", nil, nil)
	if !slices.Contains(out, "+skipped(jazz)") {
		t.Fatalf("CONTROL: the jazz was left within seconds: no skip in %q", out)
	}
	if n, _ := h.Name("jazz"); n != "jazz ("+jazz.Name+")" {
		t.Fatalf("the jazz's unlearn names %q, the station left was %q", n, jazz.Name)
	}
	score := func(st Station) (float64, int) { return mem.T.Score(st.ID(), h.context(), float64(now.Unix())) }
	if p, n := score(jazz); n != 1 || p >= 0.5 {
		t.Fatalf("the jazz left: p %v on %d evidence", p, n)
	}
	if _, n := score(rock); n != 0 {
		t.Fatalf("the rock was scored by the jazz's unlearn: %d evidence", n)
	}
	if out := h.Tick(nil); !slices.Contains(out, "+skipped(rock)") {
		t.Fatalf("the rock was stopped within seconds: no skip in %q", out)
	}
	h.OnEvent("unlearn[O=rock]", nil, nil)
	if n, _ := h.Name("rock"); n != "rock (Rock FM)" {
		t.Fatalf("the rock's unlearn names %q", n)
	}
	if p, n := score(rock); n != 1 || p >= 0.5 {
		t.Fatalf("the rock left: p %v on %d evidence", p, n)
	}
	if _, n := score(jazz); n != 1 {
		t.Fatalf("the jazz scored twice: %d evidence", n)
	}
}

// A skip is the person's quick move away from what she chose: it scores the station that was playing (not the one now
// on), and her line names that station. CONTROL for the cases that are no skip of the person's: a station the person
// picked themselves, and her own change (the place's mood).
func TestASkipScoresAndNamesTheStationLeft(t *testing.T) {
	now := time.Date(2026, 12, 8, 19, 37, 0, 0, time.UTC)
	h, be, mem := fresh(t, &now)
	h.Tick(nil)
	h.OnConcluded("again[O=jazz]", []string{"engage(jazz,last_time)"}, nil)
	waitPlaying(t, h, be, 1)
	left := h.cur.station
	now = now.Add(20 * time.Second)
	h.Search = func(context.Context, string, string) ([]Station, error) {
		return []Station{{Name: "Rock FM", URL: "http://rock", Tags: []string{"rock"}}}, nil
	}
	h.OnConcluded("switch[O=rock]", []string{"engage(rock,asked)"}, map[string]any{"genre": "rock"})
	waitPlaying(t, h, be, 2)
	if out := h.Tick(nil); !slices.Contains(out, "+skipped(jazz)") {
		t.Fatalf("the person left her jazz within seconds: no skip in %q", out)
	}
	h.OnEvent("unlearn[O=jazz]", nil, nil)
	if n, _ := h.Name("jazz"); n != "jazz ("+left.Name+")" {
		t.Fatalf("she says the person moved on from %q, they left %q", n, left.Name)
	}
	if p, n := mem.T.Score(left.ID(), h.context(), float64(now.Unix())); n != 1 || p >= 0.5 {
		t.Fatalf("the station left: p %v on %d evidence", p, n)
	}
	if _, n := mem.T.Score(Station{URL: "http://rock"}.ID(), h.context(), float64(now.Unix())); n != 0 {
		t.Fatal("the station now playing scored")
	}

	// the person's own pick (a station's name), left within seconds: no skip of hers to learn from
	h.Tick(nil)
	h.tune("gx", "Rock FM", Station{})
	if h.cur == nil || !h.cur.picked {
		t.Fatalf("CONTROL: not the person's pick: %+v", h.cur)
	}
	now = now.Add(10 * time.Second)
	h.OnConcluded("switch[O=jazz]", []string{"engage(jazz,asked)"}, map[string]any{"genre": "jazz"})
	waitPlaying(t, h, be, 3)
	if out := h.Tick(nil); slices.ContainsFunc(out, func(l string) bool { return strings.HasPrefix(l, "+skipped(") }) {
		t.Fatalf("the person's own pick left: a skip %q", out)
	}

	// her own change (the place's mood): the person moved nothing
	now = now.Add(10 * time.Second)
	h.Moods = map[string][]string{"calm": {"ambient"}}
	h.Tick(nil)
	h.OnConcluded("mood_switch[M=calm,X=none,O=ambient]", []string{"engage(ambient,of_mood)", "moody(calm)"}, nil)
	time.Sleep(50 * time.Millisecond)
	if out := h.Tick(nil); slices.ContainsFunc(out, func(l string) bool { return strings.HasPrefix(l, "+skipped(") }) {
		t.Fatalf("her mood's change: a skip %q", out)
	}
}

// The office harness, 2026-12-08: "Nina, play the radio." on a fresh place (no music in her log): AGAIN said "the jazz
// again, as last time at this hour". With nothing played at this time of day the host asserts no last_here: it
// asserts first_here (the place's pick), so no rule can claim a last time. CONTROL: once a station played at this time
// of day, last_here is that station's genre and first_here is gone.
func TestNoLastTimeWithNothingPlayed(t *testing.T) {
	now := time.Date(2026, 12, 8, 19, 37, 0, 0, time.UTC)
	h, be, _ := fresh(t, &now)
	out := h.Tick(nil)
	if slices.ContainsFunc(out, func(l string) bool { return strings.HasPrefix(l, "+last_here(") }) {
		t.Fatalf("nothing ever played, and a last time: %q", out)
	}
	if !slices.Contains(out, "+first_here(jazz)") {
		t.Fatalf("no place's pick: %q", out)
	}
	h.OnConcluded("again_first[O=jazz]", []string{"engage(jazz,to_begin)"}, nil)
	if n, ok := h.Name("jazz"); ok && n != "jazz" {
		t.Fatalf("a station named before any was found: %q", n)
	}
	waitPlaying(t, h, be, 1)
	if nowOn(h) == "" {
		t.Fatalf("again_first played nothing: %q", be.ops)
	}
	out = h.Tick(nil)
	if !slices.Contains(out, "+last_here(jazz)") || !slices.Contains(out, "-first_here(jazz)") {
		t.Fatalf("CONTROL: played at this hour, and %q", out)
	}
	// rebuilt from the log at another time of day: what played in the evening is no last time in the morning
	h2 := New([]Event{{Kind: "tuned", Genre: "jazz", Part: "evening", Station: jazzFive()[0]}})
	h2.Taste = taste.NewMemory()
	morning := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	h2.Now = func() time.Time { return morning }
	if out := h2.Tick(nil); slices.ContainsFunc(out, func(l string) bool { return strings.HasPrefix(l, "+last_here(") }) {
		t.Fatalf("the evening's station as this morning's last time: %q", out)
	}
}
