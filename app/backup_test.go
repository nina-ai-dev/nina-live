package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// her memory's backups: a whole copy, the newest kept, and a restore at her next start that keeps the replaced log
func TestBackupKeepAndRestore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nina.db")
	L, err := nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	L.Append(1, "test", "first", "", "", map[string]any{"n": 1}, 1)
	t0 := time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		if _, err := backupNow(L, path, 3, t0.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond) // their times, for the order
	}
	bs := listBackups(path)
	if len(bs) != 3 || bs[0].Name != "nina-20261130-2303.db" {
		t.Fatalf("kept: %+v", bs)
	}
	L.Append(2, "test", "after", "", "", map[string]any{"n": 2}, 1)
	if err := askRestore(path, "nope.db"); err == nil {
		t.Fatal("a backup that is not there asked for")
	}
	if err := askRestore(path, bs[0].Name); err != nil {
		t.Fatal(err)
	}
	L.Close()
	name, err := restoreAsked(path, t0)
	if err != nil || name != bs[0].Name {
		t.Fatalf("restored %q: %v", name, err)
	}
	if _, err := os.Stat(path + ".before-restore-20261130-230000"); err != nil {
		t.Fatalf("the replaced log not kept: %v", err)
	}
	L, err = nlog.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	kinds := map[string]bool{}
	L.Read(context.Background(), 0, func(e nlog.Event) error { kinds[e.Kind] = true; return nil }, "test")
	if !kinds["first"] || kinds["after"] {
		t.Fatalf("the restored log: %v", kinds)
	}
	if name, _ := restoreAsked(path, t0); name != "" {
		t.Fatal("restored twice")
	}
}
