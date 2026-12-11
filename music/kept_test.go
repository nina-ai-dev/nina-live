package music

import (
	"slices"
	"testing"
	"time"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/nina-ai-dev/nina-live/taste"
)

// counted is a taste that counts its selections; revised says whether it tells its revision.
type counted struct {
	*taste.Memory
	n int
}

func (c *counted) Select(kind string, tags []string, cx sw.Context, ex []string) (sw.Choice, bool) {
	c.n++
	return c.Memory.Select(kind, tags, cx, ex)
}

// plain hides the Memory's revision: a taste that does not tell it.
type plain struct{ c *counted }

func (p plain) Register(it sw.Item)                        { p.c.Register(it) }
func (p plain) Prefer(id string, cx sw.Context, d float64) { p.c.Prefer(id, cx, d) }
func (p plain) Get(id string) (sw.Item, bool)              { return p.c.Get(id) }
func (p plain) Select(k string, t []string, cx sw.Context, ex []string) (sw.Choice, bool) {
	return p.c.Select(k, t, cx, ex)
}

// Her beats asked the taste again at every one, its every station for each, the same answers (the Fire 7's Go profile,
// 2026-12-11): the selections are kept while the taste is at their revision, a minute at most. Her world lines are
// those of a host asking at every beat (a taste that tells no revision), beat for beat: unchanged, after evidence,
// after a new station, after a minute.
func TestTheBeatKeepsItsSelectionsWhileTheTasteIsTheSame(t *testing.T) {
	now := time.Date(2026, 12, 11, 23, 52, 0, 0, time.UTC)
	mk := func() (*Host, *counted) {
		mem := taste.NewMemory()
		mem.Now = func() float64 { return float64(now.Unix()) }
		c := &counted{Memory: mem}
		h := New(nil)
		h.Now = func() time.Time { return now }
		h.Moods = map[string][]string{"calm": {"jazz", "ambient"}, "lively": {"rock", "pop"}}
		for _, st := range append(jazzFive(), Station{Name: "Rock One", URL: "http://rock1", Tags: []string{"rock"}}) {
			mem.Register(sw.Item{ID: st.ID(), Kind: "station", Name: st.Name, Ref: st.URL, Tags: st.Tags})
		}
		return h, c
	}
	kept, kc := mk()
	kept.Taste = kc
	each, ec := mk()
	each.Taste = plain{ec}
	beat := func(what string) {
		t.Helper()
		a, b := kept.Tick(nil), each.Tick(nil)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Fatalf("%s: kept %q, asked each beat %q", what, a, b)
		}
	}
	beat("the first beat")
	first := kc.n
	if first == 0 {
		t.Fatal("CONTROL: the first beat asked the taste nothing")
	}
	for i := 0; i < 5; i++ {
		now = now.Add(time.Second)
		beat("a beat, the taste the same")
	}
	if kc.n != first {
		t.Fatalf("five beats, the taste the same: asked %d times more", kc.n-first)
	}
	if ec.n != 6*first {
		t.Fatalf("CONTROL: the host asking each beat asked %d times in six beats, not %d", ec.n, 6*first)
	}
	id := jazzFive()[2].ID()
	kc.Prefer(id, kept.context(), 2)
	ec.Prefer(id, each.context(), 2)
	beat("after evidence")
	if kc.n == first {
		t.Fatal("the taste changed (evidence) and the beat asked it nothing")
	}
	n := kc.n
	st := Station{Name: "Jazz Six", URL: "http://jazz6", Tags: []string{"jazz"}}
	kc.Register(sw.Item{ID: st.ID(), Kind: "station", Name: st.Name, Ref: st.URL, Tags: st.Tags})
	ec.Register(sw.Item{ID: st.ID(), Kind: "station", Name: st.Name, Ref: st.URL, Tags: st.Tags})
	beat("after a new station")
	if kc.n == n {
		t.Fatal("the taste changed (a station) and the beat asked it nothing")
	}
	n = kc.n
	now = now.Add(61 * time.Second)
	beat("a minute later")
	if kc.n == n {
		t.Fatal("a minute passed and the beat asked the taste nothing")
	}
}
