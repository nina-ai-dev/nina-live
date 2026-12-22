package homedomain

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/world"
)

// pre2c opens a copy of testdata/pre2c/NAME.db (written by her world before nina-split 2c: its README) with her
// home as the world's domain; edit, when given, changes the copy first.
func pre2c(t *testing.T, name, mapPath string, edit func(db *sql.DB)) (*world.World, world.Report, string) {
	t.Helper()
	src, err := os.Open(filepath.Join("testdata", "pre2c", name+".db"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	path := filepath.Join(t.TempDir(), name+".db")
	dst, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	dst.Close()
	if edit != nil {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		edit(db)
		db.Close()
	}
	want, err := os.ReadFile(filepath.Join("testdata", "pre2c", name+".hash"))
	if err != nil {
		t.Fatal(err)
	}
	l, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	w, rep, err := world.Open(context.Background(), l, world.Config{Map: mapPath, Params: Params(), New: Of(mapPath),
		Code: "pre2c", Every: 2, Members: []world.Member{{Name: "comfort", Manifest: "../world/testdata/comfort.domain.yaml"}}})
	if err != nil {
		t.Fatalf("%s: her start refused: %v", name, err)
	}
	return w, rep, strings.TrimSpace(string(want))
}

// A log her world wrote before nina-split 2c opens under the product's domain to the home it had then: its snapshot
// restored, the events after it replayed, every checkpoint agreeing (nina-controller's ask on 2c). The home is the
// product's (its place ports, its further thermometers): world's own tests read a bare home, whose hash is another.
func TestALogWrittenBeforeTheDomainWasTheProductsRestoresToItsHash(t *testing.T) {
	for _, c := range []struct {
		name, mapPath string
		events        int // replayed: every event of a log with no snapshot, those after it of one with
	}{
		{"day-log", wired, 27},
		{"day-snap", wired, 14},
		{"pocket-snap", "../mobile/home.map.json", 15},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, rep, want := pre2c(t, c.name, c.mapPath, nil)
			if rep.Genesis || rep.Refused != "" || len(rep.Mismatch) != 0 || rep.Checked == 0 || rep.Events != c.events {
				t.Fatalf("the replay: %+v", rep)
			}
			if got := w.Dom.Hash(); got != want {
				t.Fatalf("the home: %s, before 2c %s (%+v)", got, want, rep)
			}
		})
	}
	// CONTROL: a line edited after it was written: a checkpoint disagrees
	_, rep, _ := pre2c(t, "day-snap", wired, func(db *sql.DB) {
		res, err := db.Exec(`UPDATE events SET data = replace(data, '"state":"off"', '"state":"on"') WHERE seq = (SELECT MAX(seq) FROM events WHERE kind = 'ha_state' AND data LIKE '%"state":"off"%')`)
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Fatalf("the edit changed %d lines", n)
		}
	})
	if len(rep.Mismatch) == 0 {
		t.Fatalf("an edited line went unseen: %+v", rep)
	}
}
