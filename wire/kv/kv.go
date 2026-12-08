// Package kv is the messaging layer's store (docs/design/messaging-layer.md): one SQLite file per plugin (modernc,
// pure Go: the same on a Pi, a PC and Android), in spaces. A space is an ordered map of bytes to bytes: the module's
// own (its messages, its chats, its state, under hard limits) and Nina's (the keys she holds for it, its Signal
// sessions), which the module can neither read nor write. Each write is atomic (SQLite's transaction).
//
// It speaks to SQLite through modernc's library itself, not database/sql: statements prepared once, keys and values
// passed through a C buffer made once, results copied straight out of SQLite's memory. So a call allocates nothing
// on Go's heap (the plugin contract's rule), where database/sql cost 18 to 28 allocations a call.
package kv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"unsafe"

	"modernc.org/libc"
	sqlite "modernc.org/sqlite/lib"
)

// Limits bound a space (0: no bound).
type Limits struct {
	Key     int   // a key's bytes
	Value   int   // a value's bytes
	Entries int   // entries in all
	Bytes   int64 // keys and values in all
}

// ModuleLimits are a module's own space's (the plugin contract: its state bounded; the maintainer, 2026-12-08).
var ModuleLimits = Limits{Key: 512, Value: 64 << 10, Entries: 100_000, Bytes: 64 << 20}

// MaxKey and MaxValue bound every space (Nina's own included): the C buffer a call's bytes pass through.
const (
	MaxKey   = 1 << 10
	MaxValue = 1 << 20
)

var (
	ErrNone   = errors.New("none")
	ErrLimit  = errors.New("past its limits")
	ErrClosed = errors.New("kv: the store is closed")
)

// ShortError: an output too small for a value (its size), never a cut.
type ShortError struct{ Need int }

func (e *ShortError) Error() string { return "needs " + strconv.Itoa(e.Need) + " bytes" }

// the C buffer's parts: two keys (a key or a prefix, and from or a prefix's end) and a value
const (
	offA   = 0
	offB   = MaxKey
	offEnd = 2 * MaxKey
	offV   = 3 * MaxKey
	bufLen = offV + MaxValue
)

// DB is one plugin's store file. Its calls take turns (one connection, one C thread state).
type DB struct {
	mu  sync.Mutex
	tls *libc.TLS
	db  uintptr
	buf uintptr // C memory, bufLen bytes, made once
	sp  map[string]*Space
}

// Open opens (or makes, mode 600) the store at path.
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	d := &DB{tls: libc.NewTLS(), sp: map[string]*Space{}}
	name, err := libc.CString(path)
	if err != nil {
		d.tls.Close()
		return nil, err
	}
	defer libc.Xfree(d.tls, name)
	pdb := d.tls.Alloc(8)
	rc := sqlite.Xsqlite3_open_v2(d.tls, name, pdb, sqlite.SQLITE_OPEN_READWRITE|sqlite.SQLITE_OPEN_CREATE|sqlite.SQLITE_OPEN_NOMUTEX, 0)
	d.db = *(*uintptr)(cmem(pdb))
	d.tls.Free(8)
	if rc != sqlite.SQLITE_OK {
		err := d.err(rc)
		d.close()
		return nil, err
	}
	if d.buf = libc.Xmalloc(d.tls, bufLen); d.buf == 0 {
		d.close()
		return nil, errors.New("kv: no memory for its buffer")
	}
	for _, p := range []string{"PRAGMA journal_mode=WAL", "PRAGMA synchronous=NORMAL", "PRAGMA busy_timeout=5000"} {
		if err := d.exec(p); err != nil {
			d.close()
			return nil, fmt.Errorf("%s: %w", p, err)
		}
	}
	return d, nil
}

// err is SQLite's message for rc (allocates: only on failure).
func (d *DB) err(rc int32) error {
	msg := ""
	if d.db != 0 {
		msg = libc.GoString(sqlite.Xsqlite3_errmsg(d.tls, d.db))
	} else {
		msg = libc.GoString(sqlite.Xsqlite3_errstr(d.tls, rc))
	}
	return fmt.Errorf("kv: sqlite %d: %s", rc, msg)
}

func (d *DB) exec(q string) error {
	c, err := libc.CString(q)
	if err != nil {
		return err
	}
	defer libc.Xfree(d.tls, c)
	if rc := sqlite.Xsqlite3_exec(d.tls, d.db, c, 0, 0, 0); rc != sqlite.SQLITE_OK {
		return d.err(rc)
	}
	return nil
}

func (d *DB) prepare(q string) (uintptr, error) {
	c, err := libc.CString(q)
	if err != nil {
		return 0, err
	}
	defer libc.Xfree(d.tls, c)
	p := d.tls.Alloc(8)
	defer d.tls.Free(8)
	if rc := sqlite.Xsqlite3_prepare_v2(d.tls, d.db, c, -1, p, 0); rc != sqlite.SQLITE_OK {
		return 0, d.err(rc)
	}
	return *(*uintptr)(cmem(p)), nil
}

// Close closes the file (its statements finalized).
func (d *DB) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tls == nil {
		return nil
	}
	for _, s := range d.sp {
		for _, st := range []uintptr{s.get, s.length, s.set, s.del, s.up, s.down} {
			sqlite.Xsqlite3_finalize(d.tls, st)
		}
	}
	d.close()
	return nil
}

func (d *DB) close() {
	if d.db != 0 {
		sqlite.Xsqlite3_close_v2(d.tls, d.db)
		d.db = 0
	}
	if d.buf != 0 {
		libc.Xfree(d.tls, d.buf)
		d.buf = 0
	}
	d.tls.Close()
	d.tls = nil
}

// cmem is C memory's address (SQLite's, libc's: never Go's heap) as a pointer.
func cmem(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// at is the C buffer from off, as Go bytes (n of them).
func (d *DB) at(off, n int) []byte { return unsafe.Slice((*byte)(cmem(d.buf+uintptr(off))), n) }

// bind binds b (copied into the C buffer at off) as statement st's parameter i.
func (d *DB) bind(st uintptr, i int32, off int, b []byte) {
	copy(d.at(off, len(b)), b)
	sqlite.Xsqlite3_bind_blob(d.tls, st, i, d.buf+uintptr(off), int32(len(b)), sqlite.SQLITE_STATIC)
}

func (d *DB) bindInt(st uintptr, i int32, v int64) { sqlite.Xsqlite3_bind_int64(d.tls, st, i, v) }

// column is a result's blob column i, in SQLite's memory (valid until the statement steps or resets).
func (d *DB) column(st uintptr, i int32) []byte {
	p := sqlite.Xsqlite3_column_blob(d.tls, st, i)
	n := sqlite.Xsqlite3_column_bytes(d.tls, st, i)
	if p == 0 || n == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(cmem(p)), n)
}

// Space is one ordered map in the file.
type Space struct {
	d                                *DB
	lim                              Limits
	get, length, set, del, up, down uintptr // its statements
	entries                          int
	bytes                            int64
}

// Space opens (or makes) the space name (letters, digits, _) with its limits; the same space again is the same.
func (d *DB) Space(name string, lim Limits) (*Space, error) {
	for _, c := range name {
		if !('a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '_') {
			return nil, errors.New("kv: a space's name is a-z, 0-9, _")
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tls == nil {
		return nil, ErrClosed
	}
	if s := d.sp[name]; s != nil {
		return s, nil
	}
	t := `"space_` + name + `"`
	if err := d.exec(`CREATE TABLE IF NOT EXISTS ` + t + ` (k BLOB PRIMARY KEY, v BLOB NOT NULL) WITHOUT ROWID`); err != nil {
		return nil, err
	}
	s := &Space{d: d, lim: lim}
	count, err := d.prepare(`SELECT count(*), coalesce(sum(length(k) + length(v)), 0) FROM ` + t)
	if err != nil {
		return nil, err
	}
	if sqlite.Xsqlite3_step(d.tls, count) == sqlite.SQLITE_ROW {
		s.entries = int(sqlite.Xsqlite3_column_int64(d.tls, count, 0))
		s.bytes = sqlite.Xsqlite3_column_int64(d.tls, count, 1)
	}
	sqlite.Xsqlite3_finalize(d.tls, count)
	for _, q := range []struct {
		st  *uintptr
		sql string
	}{
		{&s.get, `SELECT v FROM ` + t + ` WHERE k = ?1`},
		{&s.length, `SELECT length(k) + length(v) FROM ` + t + ` WHERE k = ?1`},
		{&s.set, `INSERT INTO ` + t + ` (k, v) VALUES (?1, ?2) ON CONFLICT (k) DO UPDATE SET v = excluded.v`},
		{&s.del, `DELETE FROM ` + t + ` WHERE k = ?1`},
		// ?1 the prefix, ?2 its end (?3: there is none), ?4 from (?5: none), ?6 at most
		{&s.up, `SELECT k, v FROM ` + t + ` WHERE k >= ?1 AND (?3 OR k < ?2) AND (?5 OR k > ?4) ORDER BY k LIMIT ?6`},
		{&s.down, `SELECT k, v FROM ` + t + ` WHERE k >= ?1 AND (?3 OR k < ?2) AND (?5 OR k < ?4) ORDER BY k DESC LIMIT ?6`},
	} {
		if *q.st, err = d.prepare(q.sql); err != nil {
			return nil, err
		}
	}
	d.sp[name] = s
	return s, nil
}

// done resets a statement after its use (its bindings cleared by the next binds).
func (s *Space) done(st uintptr) { sqlite.Xsqlite3_reset(s.d.tls, st) }

func (s *Space) keyOK(key []byte) error {
	if len(key) == 0 {
		return errors.New("kv: an empty key")
	}
	if len(key) > MaxKey {
		return fmt.Errorf("%w: a key of %d bytes (at most %d)", ErrLimit, len(key), MaxKey)
	}
	return nil
}

// Get writes key's value into out: its length; ErrNone when there is none, a *ShortError when out is too small.
func (s *Space) Get(key, out []byte) (int, error) {
	d := s.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tls == nil {
		return 0, ErrClosed
	}
	if err := s.keyOK(key); err != nil {
		return 0, err
	}
	d.bind(s.get, 1, offA, key)
	defer s.done(s.get)
	switch rc := sqlite.Xsqlite3_step(d.tls, s.get); rc {
	case sqlite.SQLITE_ROW:
	case sqlite.SQLITE_DONE:
		return 0, ErrNone
	default:
		return 0, d.err(rc)
	}
	v := d.column(s.get, 0)
	if len(v) > len(out) {
		return 0, &ShortError{len(v)}
	}
	return copy(out, v), nil
}

// Value is key's value (a copy); ErrNone when there is none.
func (s *Space) Value(key []byte) ([]byte, error) {
	var small [256]byte
	n, err := s.Get(key, small[:])
	var short *ShortError
	if errors.As(err, &short) {
		big := make([]byte, short.Need)
		n, err = s.Get(key, big)
		return big[:n], err
	}
	if err != nil {
		return nil, err
	}
	return append([]byte{}, small[:n]...), nil
}

// size is key's entry's bytes now (had: it is there). Under d.mu.
func (s *Space) size(key []byte) (int64, bool, error) {
	d := s.d
	d.bind(s.length, 1, offA, key)
	defer s.done(s.length)
	switch rc := sqlite.Xsqlite3_step(d.tls, s.length); rc {
	case sqlite.SQLITE_ROW:
		return sqlite.Xsqlite3_column_int64(d.tls, s.length, 0), true, nil
	case sqlite.SQLITE_DONE:
		return 0, false, nil
	default:
		return 0, false, d.err(rc)
	}
}

// Set keeps val under key (replacing); ErrLimit (with what) when it would pass the space's limits.
func (s *Space) Set(key, val []byte) error {
	d := s.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tls == nil {
		return ErrClosed
	}
	if err := s.keyOK(key); err != nil {
		return err
	}
	if s.lim.Key > 0 && len(key) > s.lim.Key {
		return fmt.Errorf("%w: a key of %d bytes (at most %d)", ErrLimit, len(key), s.lim.Key)
	}
	if s.lim.Value > 0 && len(val) > s.lim.Value || len(val) > MaxValue {
		return fmt.Errorf("%w: a value of %d bytes (at most %d)", ErrLimit, len(val), min(s.lim.Value, MaxValue))
	}
	old, had, err := s.size(key)
	if err != nil {
		return err
	}
	entries, bytes := s.entries, s.bytes-old+int64(len(key)+len(val))
	if !had {
		entries++
	}
	if s.lim.Entries > 0 && entries > s.lim.Entries {
		return fmt.Errorf("%w: %d entries", ErrLimit, s.lim.Entries)
	}
	if s.lim.Bytes > 0 && bytes > s.lim.Bytes {
		return fmt.Errorf("%w: %d bytes in all", ErrLimit, s.lim.Bytes)
	}
	d.bind(s.set, 1, offA, key)
	d.bind(s.set, 2, offV, val)
	defer s.done(s.set)
	if rc := sqlite.Xsqlite3_step(d.tls, s.set); rc != sqlite.SQLITE_DONE {
		return d.err(rc)
	}
	s.entries, s.bytes = entries, bytes
	return nil
}

// Del removes key (none: nothing to do).
func (s *Space) Del(key []byte) error {
	d := s.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tls == nil {
		return ErrClosed
	}
	if err := s.keyOK(key); err != nil {
		return err
	}
	old, had, err := s.size(key)
	if err != nil || !had {
		return err
	}
	d.bind(s.del, 1, offA, key)
	defer s.done(s.del)
	if rc := sqlite.Xsqlite3_step(d.tls, s.del); rc != sqlite.SQLITE_DONE {
		return d.err(rc)
	}
	s.entries--
	s.bytes -= old
	return nil
}

// Usage: its entries and bytes now.
func (s *Space) Usage() (int, int64) {
	s.d.mu.Lock()
	defer s.d.mu.Unlock()
	return s.entries, s.bytes
}

// Scan calls fn with the entries whose keys start with prefix, in key order (reverse: descending), after the key
// from (exclusive; none: from the first or the last), at most max (0: all), until fn says false. k and v are in
// SQLite's memory, valid during the call only; fn must not call the store.
func (s *Space) Scan(prefix, from []byte, reverse bool, max int, fn func(k, v []byte) bool) error {
	d := s.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tls == nil {
		return ErrClosed
	}
	if len(prefix) > MaxKey || len(from) > MaxKey {
		return fmt.Errorf("%w: a key of more than %d bytes", ErrLimit, MaxKey)
	}
	st := s.up
	if reverse {
		st = s.down
	}
	d.bind(st, 1, offA, prefix)
	end := d.at(offEnd, len(prefix))
	copy(end, prefix)
	open := 1
	for i := len(end) - 1; i >= 0; i-- { // the first key after every key starting with prefix
		if end[i] < 0xff {
			end[i]++
			end, open = end[:i+1], 0
			break
		}
	}
	if open == 1 {
		end = end[:0]
	}
	sqlite.Xsqlite3_bind_blob(d.tls, st, 2, d.buf+offEnd, int32(len(end)), sqlite.SQLITE_STATIC)
	d.bindInt(st, 3, int64(open))
	d.bind(st, 4, offB, from)
	none := int64(0)
	if len(from) == 0 {
		none = 1
	}
	d.bindInt(st, 5, none)
	limit := int64(max)
	if max <= 0 {
		limit = -1
	}
	d.bindInt(st, 6, limit)
	defer s.done(st)
	for {
		switch rc := sqlite.Xsqlite3_step(d.tls, st); rc {
		case sqlite.SQLITE_ROW:
			if !fn(d.column(st, 0), d.column(st, 1)) {
				return nil
			}
		case sqlite.SQLITE_DONE:
			return nil
		default:
			return d.err(rc)
		}
	}
}
