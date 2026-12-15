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
	"sync"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"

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
	return slices.ContainsFunc(atoms, func(a string) bool { t, ok := dagent.ParseTerm(a); return ok && t.Pred == "became" })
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

// The member's multi-step run (rules-run-on step 3, nina-controller): her rules conclude step_wanted when something
// is left for after this quiescence (a first look whose way is pooled only by it); her host then gives the edge
// next_step at once, a question of its own (written and seeded as any, so a replay gives it again), and what it
// concludes is the first question's too. At most stepCap steps after one question: a rule that asks for steps for
// ever is a bug, logged when the cap is hit.
const (
	stepWanted = "step_wanted"
	nextStep   = "next_step"
	stepCap    = 4
)

func (d keptDirector) QuestionFired(atoms ...string) ([]string, []ontolink.Fired, error) {
	out, fired, err := d.asked(atoms...)
	for n := 0; err == nil && slices.Contains(out, stepWanted); n++ {
		out = slices.DeleteFunc(out, func(a string) bool { return a == stepWanted })
		if n == stepCap {
			d.k.Log.Append(d.k.Cfg.Now(), "ontology", "steps_capped", "", "", map[string]any{"asked": atoms, "steps": n}, 1)
			break
		}
		more, mf, e := d.asked(nextStep)
		out, fired, err = append(out, more...), append(fired, mf...), e
	}
	return slices.DeleteFunc(out, func(a string) bool { return a == stepWanted }), fired, err
}

// asked: one question to her director, written before her host acts on it.
func (d keptDirector) asked(atoms ...string) ([]string, []ontolink.Fired, error) {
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
	// written before her host acts on what it concluded (it returns to the link only after this); what it keeps now
	// is its part in the same step, the stream held (a snapshot sees both or neither: claudia's review of step 1)
	kept, key, kerr := k.Home.HeldDirectorKept(k.gate.Owns, ontolink.Keeps)
	var werr error
	var broken string
	k.World.Asked(world.Asked{At: k.Cfg.Now(), Atoms: slices.Clone(atoms), Seed: seed}, fromReading(atoms), func(err error) {
		werr = err
		k.keep.mu.Lock()
		switch {
		case werr != nil:
			k.keep.broken = "a question not written: " + werr.Error()
		case kerr != nil:
			k.keep.broken = "what it keeps not read: " + kerr.Error()
		default:
			k.keep.part = &world.DirectorPart{Kept: kept, Key: key}
		}
		broken = k.keep.broken
		k.keep.mu.Unlock()
	})
	if broken != "" && (werr != nil || kerr != nil) {
		k.Log.Append(k.Cfg.Now(), "sys", "kept_broken", "", "", map[string]any{"error": broken}, 1)
	}
	return out, fired, err
}

// startKeeping: her director's memory back from her log, before she asks it anything; then each question written.
// A memory of another image or declaration is not restored (her director starts empty, as without it). A memory that
// cannot be put back, or a question that fails when it is asked again, does not keep her from starting (nina-
// controller, 2026-12-14): her director is built again from its image and starts empty, as for a refused key; the
// failure is a diagnostic and the start's own row says it (outcome "started anew", why, the questions dropped);
// nothing goes into her world and nobody is told. The kept part is then written anew from there.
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
		why, dropped := "its record: "+pend.Unread, len(pend.Asked)
		if pend.Unread == "" {
			why, dropped = k.restoreKept(pend, inner, rep)
		}
		if why != "" {
			if err := k.Home.DirectorAnew(); err != nil {
				return fmt.Errorf("her director's kept memory: %s; built anew: %w (rules.keep: false starts without it)", why, err)
			}
			rep["outcome"], rep["why"], rep["dropped"] = "started anew", why, dropped
			k.Log.Diagnostic(k.Cfg.Now(), "ontology", "kept", "her director started anew, its kept memory not put back: "+why)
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

// restoreKept puts the kept memory back and asks the questions since it again; why it could not ("": done, or
// refused as another's), and how many of the questions were not asked again then.
func (k *Core) restoreKept(pend *world.DirectorPart, inner ontolink.Director, rep map[string]any) (why string, dropped int) {
	err := k.Home.DirectorRestore(pend.Kept, pend.Key, k.gate.Owns, ontolink.Keeps)
	switch {
	case errors.Is(err, metishome.ErrKeptRefused):
		rep["refused"] = err.Error()
		return "", 0
	case err != nil:
		return "its memory: " + err.Error(), len(pend.Asked)
	}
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
		return fmt.Sprintf("its questions since, asked again (%d of %d): %v", n, len(pend.Asked), err), len(pend.Asked) - n
	}
	return "", 0
}
