package kv

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T, path string) (*DB, *Space) {
	t.Helper()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.Space("module", Limits{Key: 16, Value: 100, Entries: 5, Bytes: 380})
	if err != nil {
		t.Fatal(err)
	}
	return d, s
}

// A space keeps bytes under keys: get, replace, delete; kept across a reopen (its usage counted again), the file mode
// 600. Spaces are apart. CONTROLS: a missing key is ErrNone; a too-small output says its size and writes nothing cut.
func TestASpaceKeepsItsEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plugin", "wire.db")
	d, s := open(t, path)
	out := make([]byte, 64)
	if _, err := s.Get([]byte("a"), out); !errors.Is(err, ErrNone) {
		t.Errorf("CONTROL: missing: %v", err)
	}
	s.Set([]byte("a"), []byte("one"))
	s.Set([]byte("a"), []byte("two"))
	s.Set([]byte("b"), nil)
	if n, err := s.Get([]byte("a"), out); err != nil || string(out[:n]) != "two" {
		t.Errorf("a: %q %v", out[:n], err)
	}
	if n, err := s.Get([]byte("b"), out); err != nil || n != 0 {
		t.Errorf("an empty value: %d %v", n, err)
	}
	var short *ShortError
	if _, err := s.Get([]byte("a"), out[:2]); !errors.As(err, &short) || short.Need != 3 {
		t.Errorf("CONTROL: short: %v", err)
	}
	nina, _ := d.Space("nina", Limits{})
	if _, err := nina.Get([]byte("a"), out); !errors.Is(err, ErrNone) {
		t.Errorf("CONTROL: another space sees it: %v", err)
	}
	s.Del([]byte("b"))
	s.Del([]byte("nothing"))
	if e, b := s.Usage(); e != 1 || b != 4 {
		t.Errorf("usage: %d %d", e, b)
	}
	d.Close()
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("its mode: %v %v", st, err)
	}
	d, s = open(t, path)
	defer d.Close()
	if n, err := s.Get([]byte("a"), out); err != nil || string(out[:n]) != "two" {
		t.Errorf("after a reopen: %q %v", out[:n], err)
	}
	if e, b := s.Usage(); e != 1 || b != 4 {
		t.Errorf("usage after a reopen: %d %d", e, b)
	}
}

// Its limits: a key, a value, its entries, its bytes in all. A refused write changes nothing (the old value stays).
// CONTROL: replacing a value within the limits is not a new entry.
func TestASpacesLimits(t *testing.T) {
	d, s := open(t, filepath.Join(t.TempDir(), "wire.db"))
	defer d.Close()
	if err := s.Set([]byte(strings.Repeat("k", 17)), nil); !errors.Is(err, ErrLimit) {
		t.Errorf("a long key: %v", err)
	}
	if err := s.Set([]byte("k"), make([]byte, 101)); !errors.Is(err, ErrLimit) {
		t.Errorf("a long value: %v", err)
	}
	for i := 0; i < 5; i++ {
		if err := s.Set([]byte{'k', byte('0' + i)}, make([]byte, 70)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Set([]byte("k0"), make([]byte, 72)); err != nil {
		t.Errorf("CONTROL: a replacement within the limits: %v", err)
	}
	if err := s.Set([]byte("k5"), nil); !errors.Is(err, ErrLimit) {
		t.Errorf("a sixth entry: %v", err)
	}
	if err := s.Set([]byte("k1"), make([]byte, 100)); !errors.Is(err, ErrLimit) { // 74 + 4×72 - 72 + 102 = 392 > 380
		t.Errorf("past its bytes: %v", err)
	}
	out := make([]byte, 100)
	if n, _ := s.Get([]byte("k1"), out); n != 70 {
		t.Errorf("a refused write changed it: %d bytes", n)
	}
}

// Scans: a prefix's entries in key order, ascending or descending, after a key (paging), at most max, until told to
// stop; byte order (0xff keys included). CONTROL: keys outside the prefix are never given.
func TestScanOrder(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "wire.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s, _ := d.Space("module", ModuleLimits)
	for _, k := range []string{"chat/b/003", "chat/a/002", "chat/a/001", "chat/a/010", "chat/a\xff", "chat/", "chats", "chat/a/\xff"} {
		s.Set([]byte(k), []byte("v"+k))
	}
	scan := func(prefix, from string, rev bool, max int) string {
		var got []string
		s.Scan([]byte(prefix), []byte(from), rev, max, func(k, v []byte) bool {
			if !bytes.Equal(v, append([]byte("v"), k...)) {
				t.Errorf("%q has %q", k, v)
			}
			got = append(got, fmt.Sprintf("%q", k))
			return true
		})
		return strings.Join(got, " ")
	}
	for _, c := range []struct {
		prefix, from string
		rev          bool
		max          int
		want         string
	}{
		{"chat/a/", "", false, 0, `"chat/a/001" "chat/a/002" "chat/a/010" "chat/a/\xff"`},
		{"chat/a/", "", true, 2, `"chat/a/\xff" "chat/a/010"`},
		{"chat/a/", "chat/a/010", true, 0, `"chat/a/002" "chat/a/001"`},
		{"chat/a/", "chat/a/001", false, 2, `"chat/a/002" "chat/a/010"`},
		{"chat/", "", false, 0, `"chat/" "chat/a/001" "chat/a/002" "chat/a/010" "chat/a/\xff" "chat/a\xff" "chat/b/003"`},
		{"", "chat/b/003", false, 0, `"chats"`},
		{"chat/c", "", false, 0, ``},
	} {
		if got := scan(c.prefix, c.from, c.rev, c.max); got != c.want {
			t.Errorf("scan %q from %q rev %v max %d: %s, want %s", c.prefix, c.from, c.rev, c.max, got, c.want)
		}
	}
	n := 0
	s.Scan([]byte("chat/"), nil, false, 0, func(k, v []byte) bool { n++; return n < 2 })
	if n != 2 {
		t.Errorf("not stopped: %d", n)
	}
}

// Writes are whole: a writer killed in the middle leaves the store as before or after it (SQLite's journal): a child
// process writes values of 60 KB in a loop and is killed; every value read after is one of the written, whole.
func TestWritesAreWhole(t *testing.T) {
	if os.Getenv("KV_CHILD") != "" {
		d, _ := Open(os.Getenv("KV_CHILD"))
		s, _ := d.Space("module", ModuleLimits)
		for i := 0; ; i++ {
			s.Set([]byte(fmt.Sprintf("k%d", i%7)), bytes.Repeat([]byte{byte(i)}, 60<<10))
		}
	}
	path := filepath.Join(t.TempDir(), "wire.db")
	exe, _ := os.Executable()
	for round := 0; round < 3; round++ {
		cmd := exec.Command(exe, "-test.run=TestWritesAreWhole")
		cmd.Env = append(os.Environ(), "KV_CHILD="+path)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		waitWrites(path)
		cmd.Process.Kill()
		cmd.Wait()
		d, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := d.Space("module", ModuleLimits)
		n := 0
		s.Scan(nil, nil, false, 0, func(k, v []byte) bool {
			n++
			if len(v) != 60<<10 || !bytes.Equal(v, bytes.Repeat(v[:1], len(v))) {
				t.Errorf("%s: a torn value (%d bytes)", k, len(v))
			}
			return true
		})
		d.Close()
		if n == 0 {
			t.Error("nothing written before the kill")
		}
	}
}

// waitWrites waits until the child has written for a while (its WAL past 2 MB).
func waitWrites(path string) {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if st, err := os.Stat(path + "-wal"); err == nil && st.Size() > 2<<20 {
			time.Sleep(50 * time.Millisecond)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Warm, its calls allocate nothing on Go's heap (statements made once, bytes through its C buffer): get, set (a
// replacement and a new key), delete, a scan. CONTROL: Value, which returns a copy, is counted.
func TestItsCallsAllocateNothing(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "wire.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s, _ := d.Space("module", ModuleLimits)
	key, other, val, out := []byte("chat/a/1"), []byte("chat/a/2"), bytes.Repeat([]byte("v"), 300), make([]byte, 1024)
	s.Set(key, val)
	n := 0
	count := func(k, v []byte) bool { n++; return true }
	prefix := []byte("chat/")
	for what, f := range map[string]func(){
		"get":  func() { s.Get(key, out) },
		"set":  func() { s.Set(key, val) },
		"new":  func() { s.Set(other, val); s.Del(other) },
		"scan": func() { s.Scan(prefix, nil, true, 10, count) },
	} {
		f()
		if a := testing.AllocsPerRun(50, f); a != 0 {
			t.Errorf("%s: %v allocations a call", what, a)
		}
	}
	if a := testing.AllocsPerRun(10, func() { s.Value(key) }); a == 0 {
		t.Error("CONTROL: a copy counted nothing")
	}
}
