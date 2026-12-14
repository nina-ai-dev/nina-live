package core

// What her director keeps across a restart (rules-run-on step 1, rules.keep): what a question to her director keeps
// is a projection of her log. Each question it answered is written (world.Asked: its atoms and its seed), held with the
// readings it came from when a reading asked it; what it keeps is written at every start (kind "kept") and in each
// snapshot, so an ordinary restart (a clean stop's snapshot) asks nothing again, and a start after a crash asks the
// questions since the last of them again, in order and with their seeds, on what was kept before them. Asked again,
// nothing is carried out and nothing is said: only her director's memory is rebuilt. Its ticks touch none of it.
//
// Which atoms are kept is her director's declaration (metishome keeps.yaml; none: going, as before). Off (the
// default), nothing is written, nothing restored, nothing seeded: as before.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"github.com/nina-ai-dev/nina-live/world"
)

type keeping struct {
	mu     sync.Mutex
	part   *world.DirectorPart // what her director keeps, as of her last question
	broken string              // a question answered and not written: what it keeps is no longer the log's
	seed   uint64              // the question being asked now (under her home's lock: QuestionSeed)
	n      uint64
}

// keptNow: the part a snapshot carries (nil: none, when a question could not be written).
func (k *Core) keptNow() *world.DirectorPart {
	k.keep.mu.Lock()
	defer k.keep.mu.Unlock()
	if k.keep.broken != "" || k.keep.part == nil {
		return nil
	}
	return &world.DirectorPart{Kept: k.keep.part.Kept, Key: k.keep.part.Key}
}

// questionSeed: metishome's QuestionSeed (under her home's lock).
func (k *Core) questionSeed() uint64 { return k.keep.seed }

// fromReading: the question tells a reading (an edge her levels saw: core/levels.go tellEdges).
func fromReading(atoms []string) bool {
	return slices.ContainsFunc(atoms, func(a string) bool { return strings.HasPrefix(a, "became(") })
}

// keptDirector is her link's director, each question it answers written first to her log.
type keptDirector struct {
	k     *Core
	inner ontolink.Director
}

func (d keptDirector) Question(atoms ...string) ([]string, error) {
	out, _, err := d.QuestionFired(atoms...)
	return out, err
}

func (d keptDirector) QuestionFired(atoms ...string) ([]string, []ontolink.Fired, error) {
	k := d.k
	k.keep.n++
	seed := (uint64(time.Now().UnixNano()) ^ k.keep.n<<32) | 1
	k.keep.seed = seed
	var out []string
	var fired []ontolink.Fired
	var err error
	if fd, ok := d.inner.(ontolink.FiredDirector); ok {
		out, fired, err = fd.QuestionFired(atoms...)
	} else {
		out, err = d.inner.Question(atoms...)
	}
	k.keep.seed = 0
	if err != nil { // busy or failed: it kept nothing
		return out, fired, err
	}
	// written before her host acts on what it concluded (it returns to the link only after this)
	werr := k.World.Asked(world.Asked{At: k.Cfg.Now(), Atoms: slices.Clone(atoms), Seed: seed}, fromReading(atoms))
	kept, key, kerr := k.Home.HeldDirectorKept(k.gate.Owns, ontolink.Keeps)
	k.keep.mu.Lock()
	switch {
	case werr != nil:
		k.keep.broken = "a question not written: " + werr.Error()
	case kerr != nil:
		k.keep.broken = "what it keeps not read: " + kerr.Error()
	default:
		k.keep.part = &world.DirectorPart{Kept: kept, Key: key}
	}
	broken := k.keep.broken
	k.keep.mu.Unlock()
	if broken != "" && (werr != nil || kerr != nil) {
		k.Log.Append(k.Cfg.Now(), "sys", "kept_broken", "", "", map[string]any{"error": broken}, 1)
	}
	return out, fired, err
}

// startKeeping: her director's memory back from her log, before she asks it anything; then each question written.
// A memory of another image or declaration is not restored (her director starts empty, as without it). A question
// that fails when it is asked again is her start's error: it answered once on the same memory with the same seed.
func (k *Core) startKeeping() error {
	g := k.gate
	if g == nil || k.Home == nil || k.World == nil {
		return fmt.Errorf("rules.keep needs her ontology's gate and her world")
	}
	inner := g.L.D
	pend := k.World.DirectorPending()
	rep := map[string]any{}
	if pend != nil {
		rep["kept"], rep["pending"] = len(pend.Kept), len(pend.Asked)
		err := k.Home.DirectorRestore(pend.Kept, pend.Key, g.Owns, ontolink.Keeps)
		switch {
		case errors.Is(err, metishome.ErrKeptRefused):
			rep["refused"] = err.Error()
		case err != nil:
			return fmt.Errorf("her director's kept memory: %w (rules.keep: false starts without it)", err)
		default:
			t0, n := time.Now(), 0
			k.Home.Hold(func() {
				for _, a := range pend.Asked {
					k.keep.seed = a.Seed
					if _, err = inner.Question(a.Atoms...); err != nil {
						break
					}
					n++
				}
				k.keep.seed = 0
			})
			rep["asked"], rep["ms"] = n, time.Since(t0).Milliseconds()
			if err != nil {
				return fmt.Errorf("her director's questions since its kept memory, asked again (%d of %d): %w (rules.keep: false starts without it)",
					n, len(pend.Asked), err)
			}
		}
	}
	kept, key, err := k.Home.DirectorKept(g.Owns, ontolink.Keeps)
	if err != nil {
		return err
	}
	k.keep.mu.Lock()
	k.keep.part = &world.DirectorPart{Kept: kept, Key: key}
	k.keep.mu.Unlock()
	if err := k.World.Kept(k.Cfg.Now(), world.DirectorPart{Kept: kept, Key: key}, k.keptNow); err != nil {
		return err
	}
	k.Home.Hold(func() { g.L.D = keptDirector{k: k, inner: inner} })
	rep["holds"] = len(kept)
	k.Log.Append(k.Cfg.Now(), "ontology", "kept", "", "", rep, 1)
	return nil
}
