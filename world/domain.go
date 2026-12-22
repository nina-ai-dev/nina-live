package world

import sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

// Domain is what the world is about: a home, a cabin (nina-split step 2c, 2026-12-22). The product builds it
// (Config.New): the world keeps its events in the log, its snapshots and its checkpoints, and names no domain.
// It is a semworld domain (every event through Take, its checkpoint Hash) with its world of beliefs and its board,
// the world's lines for the minds, and what a snapshot keeps of it.
type Domain interface {
	sw.Domain
	World() *sw.World
	Board() *sw.Board
	Lines(now float64) []sw.Line
	Snapshot() ([]byte, error)
	Restore(b []byte) error
	// RestoreTaste takes back only the taste and the schedule of a snapshot the rest of which is not taken
	RestoreTaste(b []byte) error
	// Live: live time begins at NOW (after the log's replay); what changes from then on is new
	Live(now float64)
}

// Self is a domain's word on her own state, for a domain that keeps it: the person's quiet, her machine's heat, her
// services' and plugins' health, the people's devices seen near.
type Self interface {
	Quiet() (float64, bool)
	// NarrationIs: the person's narration setting is LEVEL, surely
	NarrationIs(level string) bool
	Overheating() (float64, bool)
	Machine() (c, limit float64, ok bool)
	Unwell(id string) (name, words string, down bool)
	Constellation(now, within float64) map[string][]sw.Sighting
}

// Places is a domain's parts a person names, for a domain that has them: a subject resolved to its parts, the
// families still going in a place, what a name calls, the places (a home's rooms) and the fixtures of its map.
type Places interface {
	Resolve(sel sw.Selection) []sw.Selected
	Going(sel sw.Selection, kept []string, signs func(sw.Selected) []sw.Sign) []sw.Going
	Calls(name string) ([]string, bool)
	Places() []Place
	// Fixtures: the fixtures of a family (a home's light, unit)
	Fixtures(family string) []Fixture
	// Lit: whether the fixture at SLOT is lit, and whether that is known (read)
	Lit(slot string) (lit, known bool)
}

// Place is one of a domain's places a person names: its id, its name and the words it is called by.
type Place struct {
	ID, Name string
	Words    []string
}

// Fixture is one device of the domain's own map: its slot, its place and its words.
type Fixture struct {
	Slot, Place string
	Words       []string
}

// Discovery is what the providers' findings changed when they were told to the world (a home's discovered homes:
// core.Config.Discovered).
type Discovery struct {
	Added, Removed []string
	Renamed        [][2]string
	Findings       []string
	N              int // the findings told
}

// Self is the domain's Self, when it keeps one.
func (w *World) Self() (Self, bool) {
	if w == nil || w.Dom == nil {
		return nil, false
	}
	s, ok := w.Dom.(Self)
	return s, ok
}

// Places is the domain's Places, when it has them.
func (w *World) Places() (Places, bool) {
	if w == nil || w.Dom == nil {
		return nil, false
	}
	p, ok := w.Dom.(Places)
	return p, ok
}
