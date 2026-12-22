// Package world is the semantic world as a projection of the log: the log's one writer for the
// world stream, and its rebuild at start.
//
// Apply writes the event to the log first, then folds it into the world (write-ahead: what the
// world saw, the log has). Every Every settles it writes a checkpoint: the world's hash, under
// the code that computed it. Open rebuilds the world by replaying the world stream from the
// start and checks every checkpoint written by the same code; a mismatch is reported with its seq
// (a bug in the world's determinism, or a log edited by hand).
//
// The genesis (the map, the parameters, the members' manifests) is the configuration of the
// process that starts. It is written to the log when it changes, for the record, but a rebuild
// always applies the whole stream with the current one: an old reading is still a reading.
//
// The settles and the readings (ha_state) are held in memory and written together, in one transaction, before any
// other event of the world, at each checkpoint and snapshot, and when the oldest held is HoldMost old (the maintainer,
// 2026-12-10: the database idle between writes, so it can be closed; a house Nina settled five times a second, each
// a write to her SD card). A power cut loses at most those: the providers give their readings again at the start,
// and no checkpoint was written after them, so the rebuild is consistent. Her decisions (a schedule, a conclusion, a
// taste) are written at once, as before.
//
// A snapshot (kind "snapshot") is the world's state at its seq; every SnapshotEvery checkpoints,
// at the start and at a clean stop the world writes one and prunes the world stream before it (the
// user's choice, 2026-11-24: the snapshot, and the older state thrown away; the other streams, the
// conversations among them, are kept whole). A rebuild restores the latest snapshot and applies
// the events after it. A snapshot of another map or other members is not restored (another map
// gives another world): the world then starts empty and its readings come back from the feed; the
// taste and the schedule, which depend on no map, are kept.
package world

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

const Stream = "world"

// Member is a Metis package reading the world's ports: its name and its manifest (domain.yaml).
type Member struct {
	Name, Manifest string
}

// Config is the world's genesis.
type Config struct {
	// Map is the domain's configuration file (a home's map), Params its parameters as it keeps them (a home's):
	// both are the genesis's, hashed; New builds the domain fresh on them (and again when a snapshot is refused).
	Map     string
	Params  any
	New     func() (Domain, error)
	Members []Member
	Code    string // what computed the checkpoints (a build's id); a checkpoint of other code is not checked
	Every   int    // a checkpoint every this many settles (0: 60)
	// SnapshotEvery: a snapshot (and the prune) every this many checkpoints (0: 60, an hour of
	// beats at the defaults); negative: none, the stream kept whole
	SnapshotEvery int
	Now           func() float64
	// HoldMost: the longest a settle or a reading is held before it is written (0: 60 s; negative: none held)
	HoldMost float64
}

// World is the domain's world, kept by the log.
type World struct {
	Dom     Domain
	Log     *nlog.Log
	cfg     Config
	mu      sync.Mutex
	n       int // settles since the last checkpoint
	cps     int // checkpoints since the last snapshot
	gen     genesis
	genesis string
	// hmu orders the world stream's writes: held, written at once and flushed. Taken alone or under mu, never the
	// other way: a question to her director writes under the home's lock (Asked), where mu may be waited on.
	hmu     sync.Mutex
	held    []nlog.Entry  // settles and readings applied, and the questions they asked: not yet written (flush)
	pending *DirectorPart // what her director kept, as the log has it, until her host takes it (DirectorPending)
	keeper  func() *DirectorPart
	taste   atomic.Uint64 // the taste events applied (TasteKinds), live and in a rebuild: TasteRev
	// OnOut sees every applied event and its outputs (the members' lines, the projection, the
	// surprises), live and never during the rebuild.
	OnOut func(ev sw.Event, out sw.Out)
}

// Report is what the rebuild found.
type Report struct {
	Events   int     // world events applied
	Failed   int     // events the world refused (as it did live: they replay the same)
	Checked  int     // checkpoints checked
	Mismatch []int64 // the seqs of checkpoints the replay did not reach
	Genesis  bool    // a new genesis was written (the configuration changed)
	Snapshot int64   // the seq of the snapshot restored (0: none, the stream from its start)
	Asked    int     // her director's questions to ask again on what it kept (DirectorPending)
	Refused  string  // why the latest snapshot was not restored ("" restored, or none)
	Pruned   int64   // world events pruned at this start
}

// snap is a snapshot event's data.
type snap struct {
	Code     string        `json:"code"`
	MapHash  string        `json:"map_hash"`
	Members  []memberRec   `json:"members"`
	Hash     string        `json:"hash"`
	State    []byte        `json:"state"`              // the domain's Snapshot (base64 in the JSON)
	Director *DirectorPart `json:"director,omitempty"` // what her director keeps (rules.keep: off, none)
}

// Asked is a question her director answered (kind "asked"), as its host asked it: its atoms, the readings among them,
// and its seed. What a question keeps is a function of these alone (her director's ticks touch none of it: the
// rules-run-on step 1 note): a rebuild asks them again, in order, on what was kept before them.
type Asked struct {
	At    float64  `json:"at"`
	Atoms []string `json:"atoms"`
	Seed  uint64   `json:"seed"`
}

// DirectorPart is what her director keeps at a point of the log (kind "kept", and in a snapshot), under the key its
// home gave it (metishome DirectorKept: the image and the declaration), and the questions asked since, not yet asked
// again (only in a snapshot written before her host took them up: DirectorPending).
type DirectorPart struct {
	Kept  map[string]int `json:"kept"`
	Key   string         `json:"key"`
	Asked []Asked        `json:"asked,omitempty"`
	// Unread: a row of it in the log that did not parse (a kept row, or a question asked after it): what it kept is not
	// known, so her host starts her director anew as for a memory it cannot take (core startKeeping). Never written.
	Unread string `json:"-"`
}

type genesis struct {
	MapHash  string      `json:"map_hash"`
	Map      string      `json:"map"`
	Params   any         `json:"params"`
	Members  []memberRec `json:"members"`
	Code     string      `json:"code"`
	GenesisH string      `json:"genesis"`
}

type memberRec struct {
	Name, Hash string
}

// checkpoint: the world's hash under the code and the genesis that computed it; a rebuild checks
// only the checkpoints of its own code and genesis (another map or other manifests give another
// world from the same events, rightly)
type checkpoint struct {
	Code    string `json:"code"`
	Genesis string `json:"genesis"`
	Hash    string `json:"hash"`
}

// Open builds the world from its configuration and the log's world stream.
func Open(ctx context.Context, l *nlog.Log, c Config) (*World, Report, error) {
	var rep Report
	if c.New == nil {
		return nil, rep, fmt.Errorf("world: no domain to build (Config.New)")
	}
	if c.Every <= 0 {
		c.Every = 60
	}
	if c.HoldMost == 0 {
		c.HoldMost = 60
	}
	if c.SnapshotEvery == 0 {
		c.SnapshotEvery = 60
	}
	mb, err := os.ReadFile(c.Map)
	if err != nil {
		return nil, rep, err
	}
	h, err := c.New()
	if err != nil {
		return nil, rep, err
	}
	g := genesis{MapHash: digest(mb), Map: c.Map, Params: c.Params, Code: c.Code}
	for _, mem := range c.Members {
		mf, err := os.ReadFile(mem.Manifest)
		if err != nil {
			return nil, rep, err
		}
		man, err := sw.ReadManifest(mem.Manifest, mem.Name)
		if err != nil {
			return nil, rep, err
		}
		g.Members = append(g.Members, memberRec{mem.Name, digest(mf)})
		if len(man.Beliefs) == 0 && len(man.Levels) == 0 {
			continue
		}
		if err := h.Board().Join(man); err != nil {
			return nil, rep, err
		}
	}
	gb, _ := json.Marshal(struct {
		M, C string
		P    any
		Mem  []memberRec
	}{g.MapHash, g.Code, g.Params, g.Members})
	g.GenesisH = digest(gb)
	w := &World{Dom: h, Log: l, cfg: c, genesis: g.GenesisH, gen: g}

	last := "" // the latest genesis recorded (it may precede the snapshot)
	if ge, ok, err := l.Latest(ctx, Stream, "genesis"); err != nil {
		return nil, rep, err
	} else if ok {
		var x genesis
		if json.Unmarshal(ge.Data, &x) == nil {
			last = x.GenesisH
		}
	}
	var from int64
	if se, ok, err := l.Latest(ctx, Stream, "snapshot"); err != nil {
		return nil, rep, err
	} else if ok {
		from = se.Seq
		var x snap
		switch {
		case json.Unmarshal(se.Data, &x) != nil:
			rep.Refused = "unreadable"
		case x.MapHash != g.MapHash || !sameMembers(x.Members, g.Members):
			rep.Refused = "another map or other members"
		default:
			if err := h.Restore(x.State); err != nil {
				rep.Refused = err.Error()
			} else {
				rep.Snapshot = se.Seq
				w.pending = x.Director
			}
		}
		if rep.Refused != "" { // the events before it are gone: the world starts empty, but for the taste
			if h, err = c.New(); err != nil {
				return nil, rep, err
			}
			for _, mem := range c.Members {
				if man, err := sw.ReadManifest(mem.Manifest, mem.Name); err == nil && (len(man.Beliefs) > 0 || len(man.Levels) > 0) {
					h.Board().Join(man)
				}
			}
			if x.State != nil && h.RestoreTaste(x.State) == nil {
				rep.Refused += " (the taste and the schedule kept)"
			}
			w.Dom = h
		}
	}
	err = l.Read(ctx, from, func(e nlog.Event) error {
		switch e.Kind {
		case "genesis":
			var x genesis
			if json.Unmarshal(e.Data, &x) == nil {
				last = x.GenesisH
			}
		case "snapshot":
		case "kept": // her director's kept memory at a start: the questions after it are asked again on it
			var x DirectorPart
			if err := json.Unmarshal(e.Data, &x); err != nil { // not skipped: the questions after it would be asked on an older one
				x = DirectorPart{Unread: fmt.Sprintf("its kept row %d does not parse: %v", e.Seq, err)}
			}
			w.pending = &x
		case "asked":
			var x Asked
			err := json.Unmarshal(e.Data, &x)
			switch {
			case w.pending == nil: // none: what it was asked on is gone
			case err != nil:
				if w.pending.Unread == "" {
					w.pending.Unread = fmt.Sprintf("a question asked of it, row %d, does not parse: %v", e.Seq, err)
				}
			default:
				w.pending.Asked = append(w.pending.Asked, x)
			}
		case "checkpoint":
			var x checkpoint
			if json.Unmarshal(e.Data, &x) == nil && x.Code == c.Code && x.Genesis == g.GenesisH {
				rep.Checked++
				if h.Hash() != x.Hash {
					rep.Mismatch = append(rep.Mismatch, e.Seq)
				}
			}
		default:
			ev, err := sw.Decode(e.Data)
			if err != nil {
				return fmt.Errorf("world event %d: %w", e.Seq, err)
			}
			rep.Events++
			if _, err := h.Take(ev); err != nil {
				rep.Failed++
			}
			w.tasted(ev)
		}
		return nil
	}, Stream)
	if err != nil {
		return nil, rep, err
	}
	if last != g.GenesisH {
		if _, err := l.Append(w.now(), Stream, "genesis", "", "", g, 1); err != nil {
			return nil, rep, err
		}
		rep.Genesis = true
	}
	if w.pending != nil {
		rep.Asked = len(w.pending.Asked)
	}
	w.Dom.Live(w.now()) // live time begins: a mood set from now on is new (mood_new), the replayed one is not
	if c.SnapshotEvery > 0 {
		n, err := w.snapshot(w.now())
		if err != nil {
			return nil, rep, err
		}
		rep.Pruned = n
		if n > 10000 {
			l.Vacuum()
		}
	}
	return w, rep, nil
}

func sameMembers(a, b []memberRec) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// snapshot writes the world's state and prunes the world stream before it → the events pruned.
// The caller holds w.mu, or is Open.
func (w *World) snapshot(at float64) (int64, error) {
	st, err := w.Dom.Snapshot()
	if err != nil {
		return 0, err
	}
	// the stream is held before her director's part is read: a question answered meanwhile is written either before
	// it and in the part (Asked updates the part under hmu), or after the snapshot and asked again (claudia's review
	// of step 1). Lock order: mu, hmu, then the keeper's own.
	w.hmu.Lock()
	defer w.hmu.Unlock()
	d := w.pending // not yet taken up: carried as the log has it, its questions with it
	if w.keeper != nil {
		d = w.keeper()
	}
	if err := w.flushHeld(); err != nil { // before the snapshot's seq: else the prune keeps them, and a rebuild applies them twice
		return 0, err
	}
	e, err := w.Log.Append(at, Stream, "snapshot", "", "", snap{Code: w.cfg.Code, MapHash: w.gen.MapHash,
		Members: w.gen.Members, Hash: w.Dom.Hash(), State: st, Director: d}, 1)
	if err != nil {
		return 0, err
	}
	w.cps = 0
	return w.Log.Prune(Stream, e.Seq, "genesis") // the genesis records stay: the configurations' history
}

// Snapshot writes a snapshot now and prunes the world stream before it (at a clean stop).
func (w *World) Snapshot(at float64) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cfg.SnapshotEvery < 0 {
		return 0, nil
	}
	return w.snapshot(at)
}

func (w *World) now() float64 {
	if w.cfg.Now != nil {
		return w.cfg.Now()
	}
	return 0
}

// Apply is the world's one writer: the event to the log, then into the world. A settle counts
// toward the next checkpoint.
func (w *World) Apply(ev sw.Event) (sw.Out, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// held as given: a rebuild applies it as Apply did (the domain's reading of it, a refusal too)
	line, err := sw.Encode(ev)
	if err != nil {
		return sw.Out{}, err
	}
	if err := w.write(nlog.Entry{At: ev.At, Stream: Stream, Kind: ev.Kind, Key: key(ev), Data: json.RawMessage(line), V: 1}, w.holds(ev)); err != nil {
		return sw.Out{}, err
	}
	out, err := w.Dom.Take(ev)
	w.tasted(ev) // a refused one too: it may have changed the taste before it failed
	if err != nil {
		return out, err
	}
	if ev.Kind == "settle" {
		if w.n++; w.n >= w.cfg.Every {
			w.n = 0
			if err := w.write(nlog.Entry{At: ev.At, Stream: Stream, Kind: "checkpoint", Data: checkpoint{w.cfg.Code, w.genesis, w.Dom.Hash()}, V: 1}, false); err != nil {
				return out, err
			}
			if w.cps++; w.cfg.SnapshotEvery > 0 && w.cps >= w.cfg.SnapshotEvery {
				if _, err := w.snapshot(ev.At); err != nil {
					return out, err
				}
			}
		}
	}
	if w.OnOut != nil {
		w.OnOut(ev, out)
	}
	return out, nil
}

// Checkpoint writes a checkpoint now (at a clean stop: the next start checks it).
func (w *World) Checkpoint(at float64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.write(nlog.Entry{At: at, Stream: Stream, Kind: "checkpoint", Data: checkpoint{w.cfg.Code, w.genesis, w.Dom.Hash()}, V: 1}, false)
}

// Flush writes what is held (at a stop that writes no checkpoint).
func (w *World) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.flush()
}

// holds: a settle or a reading, held to be written with the next write (unless HoldMost is negative).
// TasteKinds are the events that change the taste (semworld's ApplyNeutral: an item, the curiosity, evidence, a prior).
var TasteKinds = map[string]bool{"item": true, "curious": true, "prefer": true, "prior": true}

func (w *World) tasted(ev sw.Event) {
	if TasteKinds[ev.Kind] {
		w.taste.Add(1)
	}
}

// TasteRev counts the taste events the world has applied: a selection made at one count holds until the next
// (taste.World.Revision; a restored snapshot is another taste, told by its own identity).
func (w *World) TasteRev() uint64 { return w.taste.Load() }

func (w *World) holds(ev sw.Event) bool {
	return w.cfg.HoldMost >= 0 && (ev.Kind == "settle" || ev.Kind == "ha_state")
}

// flush: the held events to the log, in one transaction.
func (w *World) flush() error {
	w.hmu.Lock()
	defer w.hmu.Unlock()
	return w.flushHeld()
}

// flushHeld requires hmu.
func (w *World) flushHeld() error {
	if len(w.held) == 0 {
		return nil
	}
	if _, err := w.Log.AppendAll(w.held); err != nil {
		return err
	}
	w.held = w.held[:0]
	return nil
}

// write: one event of the world stream, held (with the next write, or when the oldest held is HoldMost old) or
// written at once, after what is held.
func (w *World) write(e nlog.Entry, hold bool) error {
	w.hmu.Lock()
	defer w.hmu.Unlock()
	return w.writeHeld(e, hold)
}

// writeHeld: write, with hmu held.
func (w *World) writeHeld(e nlog.Entry, hold bool) error {
	if hold && w.cfg.HoldMost >= 0 {
		w.held = append(w.held, e)
		if e.At-w.held[0].At >= w.cfg.HoldMost {
			return w.flushHeld()
		}
		return nil
	}
	if err := w.flushHeld(); err != nil {
		return err
	}
	_, err := w.Log.Append(e.At, e.Stream, e.Kind, e.Key, "", e.Data, e.V)
	return err
}

// Asked writes a question her director answered (rules.keep), before her host acts on what it concluded: held with
// the readings it came from when one asked it (a power cut loses both, and the providers' readings at the next start
// ask it again), else at once, as her decisions are. Called under her home's lock: it takes no lock of the world's
// but the stream's own. then (nil: none) runs with the stream still held, after the write: her host's part is
// updated there, so a snapshot never sees the question written and the part from before it.
func (w *World) Asked(a Asked, reading bool, then func(err error)) error {
	w.hmu.Lock()
	defer w.hmu.Unlock()
	err := w.writeHeld(nlog.Entry{At: a.At, Stream: Stream, Kind: "asked", Data: a, V: 1}, reading)
	if then != nil {
		then(err)
	}
	return err
}

// DirectorPending is what her director kept, and the questions asked of it since, as the log has them (nil: none):
// her host restores it and asks them again, then writes what it keeps (Kept).
func (w *World) DirectorPending() *DirectorPart {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pending
}

// Kept writes what her director keeps now, as the base of the questions after it (kind "kept", at every start with
// rules.keep), and from then on each snapshot carries keeper's.
func (w *World) Kept(at float64, d DirectorPart, keeper func() *DirectorPart) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.write(nlog.Entry{At: at, Stream: Stream, Kind: "kept", Data: d, V: 1}, false); err != nil {
		return err
	}
	w.pending, w.keeper = nil, keeper
	return nil
}

func key(ev sw.Event) string {
	switch ev.Kind {
	case "ha_state": // its entity (a home's: semworld keeps its ha in Ext)
		var st struct {
			EntityID string `json:"entity_id"`
		}
		if json.Unmarshal(ev.Ext["ha"], &st) == nil {
			return st.EntityID
		}
	case "command", "report", "state":
		return ev.ID + "." + ev.Var
	case "forget":
		return ev.ID
	case "conclude":
		return ev.Member
	case "schedule":
		if ev.Sched != nil {
			return ev.Sched.Owner + "/" + ev.Sched.Slot
		}
	case "unschedule":
		return ev.Member + "/" + ev.ID
	case "watch":
		if ev.Watch != nil {
			return ev.Watch.Owner + "/" + ev.Watch.Slot
		}
	case "unwatch":
		return ev.Member + "/" + ev.ID
	}
	return ""
}

func digest(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:8])
}

// Schedule is the world's schedule as OWNER writes it (its own entries; an owner is a member or a
// part of Nina's that sets what is due when): every change an event, through Apply.
func (w *World) Schedule(owner string) *Schedule { return &Schedule{w: w, owner: owner} }

// Schedule is one owner's part of the world's schedule.
type Schedule struct {
	w     *World
	owner string
}

// Set enters the owner's entry for its slot (its Owner is the owner's).
func (s *Schedule) Set(e sw.Sched) error {
	e.Owner = s.owner
	_, err := s.w.Apply(sw.Event{At: s.w.now(), Kind: "schedule", Sched: &e})
	return err
}

// Cancel takes the owner's entry for the slot off.
func (s *Schedule) Cancel(slot string) error {
	_, err := s.w.Apply(sw.Event{At: s.w.now(), Kind: "unschedule", Member: s.owner, ID: slot})
	return err
}

// Entries are the owner's entries now.
func (s *Schedule) Entries() []sw.Sched {
	s.w.Dom.World().Lock()
	defer s.w.Dom.World().Unlock()
	return s.w.Dom.World().Sched.Of(s.owner)
}

// Watches are the world's watches as OWNER writes them (its own; an owner is a member or a part of Nina's that
// is told when a variable changes): every change an event, through Apply. The schedule's twin.
func (w *World) Watches(owner string) *Watches { return &Watches{w: w, owner: owner} }

// Watches is one owner's part of the world's watches.
type Watches struct {
	w     *World
	owner string
}

// Set enters the owner's watch for its slot (its Owner is the owner's).
func (s *Watches) Set(e sw.Watch) error {
	e.Owner = s.owner
	_, err := s.w.Apply(sw.Event{At: s.w.now(), Kind: "watch", Watch: &e})
	return err
}

// Cancel takes the owner's watch for the slot off.
func (s *Watches) Cancel(slot string) error {
	_, err := s.w.Apply(sw.Event{At: s.w.now(), Kind: "unwatch", Member: s.owner, ID: slot})
	return err
}

// Entries are the owner's watches now.
func (s *Watches) Entries() []sw.Watch {
	s.w.Dom.World().Lock()
	defer s.w.Dom.World().Unlock()
	return s.w.Dom.World().Watches.Of(s.owner)
}

// Watchable are the world's variables as a routine can name them, each with the readings it can have: "entry.variable
// (a|b|c)", "(yes|no)" or "(a number)"; at most max of them (0: all), and how many were left out. Never an alphabetical
// cut (revisor's Pascal check, 2026-12-18: sorted by name and cut at 80, her map's units fell past it and a routine
// was written on another name of the unit): what a person names comes first, devices, then places, then the rest
// (people, things, quantities, the members' conclusions); an entry's variables stay together, and only whole entries
// are left out.
func (w *World) Watchable(max int) (keys []string, left int) {
	w.Dom.World().Lock()
	defer w.Dom.World().Unlock()
	rank := map[sw.Kind]int{sw.KDevice: 0, sw.KPlace: 1, sw.KAgent: 2, sw.KThing: 3, sw.KQuantity: 4, sw.KInferred: 5}
	ids := make([]string, 0, len(w.Dom.World().Entries))
	for id, e := range w.Dom.World().Entries {
		if len(e.Vars) > 0 {
			ids = append(ids, id)
		}
	}
	order := func(id string) int {
		if r, ok := rank[w.Dom.World().Entries[id].Kind]; ok {
			return r
		}
		return len(rank)
	}
	sort.Slice(ids, func(a, b int) bool {
		if ra, rb := order(ids[a]), order(ids[b]); ra != rb {
			return ra < rb
		}
		return ids[a] < ids[b]
	})
	for _, id := range ids {
		e := w.Dom.World().Entries[id]
		var one []string
		for name, v := range e.Vars {
			what := "yes|no"
			switch {
			case len(v.Values) > 0:
				what = strings.Join(v.Values, "|")
			case v.Kind == sw.VGauss:
				what = "a number"
			}
			one = append(one, id+"."+name+" ("+what+")")
		}
		sort.Strings(one)
		if max > 0 && (left > 0 || len(keys)+len(one) > max) {
			left += len(one)
			continue
		}
		keys = append(keys, one...)
	}
	return keys, left
}

// Var is a copy of the world's variable for a key (entry.variable) as it is believed now; false when the world
// has none.
func (w *World) Var(key string) (sw.Var, bool) {
	w.Dom.World().Lock()
	defer w.Dom.World().Unlock()
	v := w.Dom.World().VarOf(key)
	if v == nil {
		return sw.Var{}, false
	}
	return *v, true
}
