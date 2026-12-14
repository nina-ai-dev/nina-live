package world

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// Review of rules-run-on step 1 (claudia): a question her director answers while a snapshot is being written (questions
// run under her home's lock, a snapshot under the world's) must be either in the snapshot's part or asked again after
// it. Here the snapshot reads the part, then the question is written, then the snapshot: the window in snapshot().
func TestAQuestionInTheSnapshotsWindowIsNotLost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nina.db")
	ctx := context.Background()
	l, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := cfg("test-1")
	w, _, err := Open(ctx, l, c)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	cur := DirectorPart{Kept: map[string]int{"going(a)": 1}, Key: "k"}
	part := func() *DirectorPart { mu.Lock(); defer mu.Unlock(); p := cur; return &p }
	first, done := true, make(chan struct{})
	keeper := func() *DirectorPart {
		p := part() // the part as of her last question
		if first {
			first = false
			// meanwhile, under her home's lock and not the world's, a question is answered: written, then its part
			go func() {
				defer close(done)
				if err := w.Asked(Asked{At: 1, Atoms: []string{"wish(x)"}, Seed: 7}, false, nil); err != nil {
					t.Error(err)
				}
				mu.Lock()
				cur = DirectorPart{Kept: map[string]int{"going(a)": 1, "going(b)": 1}, Key: "k"}
				mu.Unlock()
			}()
			time.Sleep(50 * time.Millisecond) // it writes now, unless the snapshot holds the stream
		}
		return p
	}
	if err := w.Kept(0, cur, keeper); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Snapshot(2); err != nil {
		t.Fatal(err)
	}
	<-done
	l.Close()
	l, _ = nlog.Open(path)
	defer l.Close()
	w2, _, err := Open(ctx, l, c)
	if err != nil {
		t.Fatal(err)
	}
	p := w2.DirectorPending()
	if p == nil || (p.Kept["going(b)"] == 0 && len(p.Asked) == 0) {
		t.Fatalf("the question answered in the snapshot's window is lost: %+v", p)
	}
}

// The second half (claudia's review): her host writes a question and updates its part as one step, the stream held.
// A snapshot taken between the write and the part's update waits for both: the snapshot carries the new part, or the
// question comes after it and is asked again. CONTROL: with the part updated after the stream is let go, the
// snapshot in between carries the old part after the question, and the question is lost.
func TestAQuestionAndItsPartAreOneStep(t *testing.T) {
	for _, inside := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "nina.db")
		ctx := context.Background()
		l, err := nlog.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		c := cfg("test-1")
		w, _, err := Open(ctx, l, c)
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		cur := DirectorPart{Kept: map[string]int{"going(a)": 1}, Key: "k"}
		keeper := func() *DirectorPart { mu.Lock(); defer mu.Unlock(); p := cur; return &p }
		if err := w.Kept(0, cur, keeper); err != nil {
			t.Fatal(err)
		}
		update := func() {
			mu.Lock()
			cur = DirectorPart{Kept: map[string]int{"going(a)": 1, "going(b)": 1}, Key: "k"}
			mu.Unlock()
		}
		snapped := make(chan struct{})
		between := func(error) { // a snapshot is asked for between the write and the part's update
			go func() { w.Snapshot(2); close(snapped) }()
			time.Sleep(50 * time.Millisecond)
		}
		if inside {
			w.Asked(Asked{At: 1, Atoms: []string{"wish(x)"}, Seed: 7}, false, func(err error) { between(err); update() })
		} else {
			w.Asked(Asked{At: 1, Atoms: []string{"wish(x)"}, Seed: 7}, false, between)
			<-snapped
			update()
		}
		<-snapped
		l.Close()
		l, _ = nlog.Open(path)
		w2, _, err := Open(ctx, l, c)
		if err != nil {
			t.Fatal(err)
		}
		p := w2.DirectorPending()
		lost := p == nil || (p.Kept["going(b)"] == 0 && len(p.Asked) == 0)
		if inside && lost {
			t.Errorf("one step: the question is lost: %+v", p)
		}
		if !inside && !lost {
			t.Errorf("CONTROL: the part updated after the stream was let go, and yet the question is kept: %+v", p)
		}
		l.Close()
	}
}
