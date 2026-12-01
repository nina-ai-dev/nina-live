package log

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSeqAt(t *testing.T) {
	l, err := Open(filepath.Join(t.TempDir(), "n.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if n, err := l.SeqAt(context.Background(), 5); n != 0 || err != nil {
		t.Errorf("an empty log: %d %v", n, err)
	}
	for _, at := range []float64{10, 20, 30, 1, 2, 40} { // the clock went back after 30
		if _, err := l.Append(at, "world", "settle", "", "", map[string]any{}, 1); err != nil {
			t.Fatal(err)
		}
	}
	for at, want := range map[float64]int64{0: 0, 10: 0, 15: 1, 25: 2, 35: 5, 50: 6} {
		if n, err := l.SeqAt(context.Background(), at); n != want || err != nil {
			t.Errorf("at %v: %d %v, want %d", at, n, err, want)
		}
	}
	if os.Getenv("SEQAT_TIME") == "" {
		return
	}
	if _, err := l.db.Exec(`WITH RECURSIVE c(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM c WHERE i < 1000000)
		INSERT INTO events (at, stream, kind, key, cause, data, v) SELECT 100+i/10.0, 'world', 'settle', '', '', '{"a":"a row of about the usual size, with some text in it"}', 1 FROM c`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		n, err := l.SeqAt(context.Background(), 100000)
		t.Logf("a million rows: %d %v in %v", n, err, time.Since(t0))
	}
}
