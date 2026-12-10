package log

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// An idle log holds no open connection: past IdleClose its write-ahead file is folded in and gone, and the next
// write opens it again and is read back (the maintainer, 2026-12-10: a power cut while she is idle finds a closed
// database). CONTROL: writes closer together than IdleClose keep the one connection (no reopen per write).
func TestAnIdleLogIsClosedAndOpensAgain(t *testing.T) {
	was := IdleClose
	IdleClose = 150 * time.Millisecond
	defer func() { IdleClose = was }()
	p := filepath.Join(t.TempDir(), "nina.db")
	l, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for i := 0; i < 5; i++ { // closer together than IdleClose
		if _, err := l.Append(1, "s", "k", "", "", map[string]int{"i": i}, 1); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st := l.db.Stats(); st.MaxIdleTimeClosed != 0 || st.OpenConnections != 1 {
		t.Fatalf("CONTROL: busy, yet closed: %+v", st)
	}
	if _, err := os.Stat(p + "-wal"); err != nil {
		t.Fatalf("CONTROL: busy, no write-ahead file: %v", err)
	}
	time.Sleep(IdleClose + time.Second) // the pool's cleaner runs at most once a second
	if st := l.db.Stats(); st.OpenConnections != 0 {
		t.Fatalf("idle past IdleClose, still open: %+v", st)
	}
	if _, err := os.Stat(p + "-wal"); !os.IsNotExist(err) {
		t.Fatalf("idle and closed, a write-ahead file left: %v", err)
	}
	if _, err := l.Append(2, "s", "k", "", "", map[string]int{"i": 9}, 1); err != nil {
		t.Fatalf("a write after the idle close: %v", err)
	}
	n := 0
	if err := l.Read(context.Background(), 0, func(Event) error { n++; return nil }); err != nil || n != 6 {
		t.Fatalf("read back %d (want 6): %v", n, err)
	}
	var sync string
	l.db.QueryRow(`PRAGMA synchronous`).Scan(&sync)
	if sync != "1" { // NORMAL, on the connection opened again
		t.Fatalf("the reopened connection's synchronous: %q (want 1, NORMAL)", sync)
	}
}
