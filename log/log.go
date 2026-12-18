// Package log is Nina's memory: one SQLite file, with saved facts removable on request. Every event that happens to her
// is a row: what she heard and said, what the home's sensors read, what the rules concluded,
// what a task did. The world, the episodes, the tasks and the preferences are projections of
// it, rebuilt by reading it again (ARCHITECTURE.md §2).
//
// The seq orders the log; At is world time, the `now` the world's calls take; Stream groups
// the events (world, dialog, agent, task, prefs, sys); Data is the event's JSON.
package log

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type Event struct {
	Seq    int64           `json:"seq"`
	At     float64         `json:"at"`
	Stream string          `json:"stream"`
	Kind   string          `json:"kind"`
	Key    string          `json:"key,omitempty"`
	Cause  string          `json:"cause,omitempty"`
	Data   json.RawMessage `json:"data"`
	V      int             `json:"v"`
}

const schema = `
PRAGMA journal_mode = WAL;
CREATE TABLE IF NOT EXISTS events (
  seq    INTEGER PRIMARY KEY,
  at     REAL    NOT NULL,
  stream TEXT    NOT NULL,
  kind   TEXT    NOT NULL,
  key    TEXT,
  cause  TEXT,
  data   TEXT    NOT NULL,
  v      INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS events_stream ON events (stream, seq);
CREATE VIRTUAL TABLE IF NOT EXISTS episodes USING fts5(text, kind, at UNINDEXED, seq UNINDEXED);
`

// Log is the open file. Append is safe from any goroutine; the subscribers see the events in
// seq order.
type Log struct {
	db   *sql.DB
	mu   sync.Mutex
	last int64
	subs []chan Event
}

// IdleClose: her database's connection is closed this long after its last use, and opened again by the next (the
// maintainer, 2026-12-10: pero's power is cut every evening; an idle Nina holds no open database then). Its last
// close folds the write-ahead log into the file and removes it. Not per write: opening again from a microSD is slow.
// 0: never closed while she runs.
var IdleClose = 30 * time.Second

// Open opens (or creates) the log at path.
func Open(path string) (*Log, error) {
	// each connection's own settings in its name: a connection opened again after an idle close has them too
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; SQLite serialises anyway, and the seq is ours
	if IdleClose > 0 {
		db.SetConnMaxIdleTime(IdleClose)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("log %s: %w", path, err)
	}
	l := &Log{db: db}
	if err := db.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM events`).Scan(&l.last); err != nil {
		db.Close()
		return nil, err
	}
	return l, nil
}

func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.subs {
		close(c)
	}
	l.subs = nil
	return l.db.Close()
}

// Last is the last seq written (0: empty).
func (l *Log) Last() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last
}

// Append writes one event; data is marshalled to JSON. → the event as written (its seq).
func (l *Log) Append(at float64, stream, kind, key, cause string, data any, v int) (Event, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return Event{}, fmt.Errorf("log: %s %s: %w", stream, kind, err)
	}
	if v == 0 {
		v = 1
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	ev := Event{Seq: l.last + 1, At: at, Stream: stream, Kind: kind, Key: key, Cause: cause, Data: b, V: v}
	if err := insertEvent(l.db, ev); err != nil {
		return Event{}, fmt.Errorf("log: %w", err)
	}
	l.publish(ev)
	return ev, nil
}

// Entry is one event for AppendAll.
type Entry struct {
	At                       float64
	Stream, Kind, Key, Cause string
	Data                     any
	V                        int
}

// AppendAll appends the entries in one transaction (one write to the disk), in their order: all of them, or none.
func (l *Log) AppendAll(es []Entry) ([]Event, error) {
	if len(es) == 0 {
		return nil, nil
	}
	evs := make([]Event, len(es))
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, e := range es {
		b, err := json.Marshal(e.Data)
		if err != nil {
			return nil, fmt.Errorf("log: %s %s: %w", e.Stream, e.Kind, err)
		}
		v := e.V
		if v == 0 {
			v = 1
		}
		evs[i] = Event{Seq: l.last + 1 + int64(i), At: e.At, Stream: e.Stream, Kind: e.Kind, Key: e.Key, Cause: e.Cause, Data: b, V: v}
	}
	tx, err := l.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	for _, ev := range evs {
		if err := insertEvent(tx, ev); err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("log: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	for _, ev := range evs {
		l.publish(ev)
	}
	return evs, nil
}

type executor interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func insertEvent(db executor, ev Event) error {
	_, err := db.Exec(`INSERT INTO events (seq, at, stream, kind, key, cause, data, v) VALUES (?,?,?,?,?,?,?,?)`,
		ev.Seq, ev.At, ev.Stream, ev.Kind, nullable(ev.Key), nullable(ev.Cause), string(ev.Data), ev.V)
	return err
}

// publish requires mu and a committed event.
func (l *Log) publish(ev Event) {
	l.last = ev.Seq
	if ev.Stream == DiagnosticStream {
		return
	}
	for _, c := range l.subs {
		select {
		case c <- ev:
		default: // a subscriber that cannot keep up misses live events; it reads them back with Read
		}
	}
}

// Episode indexes a text for recall (what was said, heard, done), pointing at its event.
func (l *Log) Episode(ev Event, text string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return indexEpisode(l.db, ev, text)
}

func indexEpisode(db executor, ev Event, text string) error {
	_, err := db.Exec(`INSERT INTO episodes (text, kind, at, seq) VALUES (?,?,?,?)`, text, ev.Stream+"."+ev.Kind, ev.At, ev.Seq)
	return err
}

// Recall finds episodes matching an FTS5 query, the most recent first.
func (l *Log) Recall(ctx context.Context, query string, limit int) ([]Episode, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT seq, at, kind, text FROM episodes WHERE episodes MATCH ? ORDER BY seq DESC LIMIT ?`, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Episode
	for rows.Next() {
		var e Episode
		if err := rows.Scan(&e.Seq, &e.At, &e.Kind, &e.Text); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

type Episode struct {
	Seq  int64
	At   float64
	Kind string
	Text string
}

// Whose: whose words an episode holds, as words to put before them in a recall's line (F5, revisor 2026-12-18: the
// log's kind, "(dialog.turn): Where is the spare key?", was shown instead). A kept note and a station that played
// say it in their own text: "".
func (e Episode) Whose() string {
	switch {
	case e.Kind == "dialog.reply_done":
		return "I said: "
	case strings.HasPrefix(e.Kind, "dialog."):
		return "the person said: "
	}
	return ""
}

// Read calls f for every event after seq `from` in the streams named (none: all), in seq order.
// f returning an error stops the read with it.
func (l *Log) Read(ctx context.Context, from int64, f func(Event) error, streams ...string) error {
	q := `SELECT seq, at, stream, kind, COALESCE(key,''), COALESCE(cause,''), data, v FROM events WHERE seq > ?`
	args := []any{from}
	if len(streams) > 0 {
		q += ` AND stream IN (?` + repeat(",?", len(streams)-1) + `)`
		for _, s := range streams {
			args = append(args, s)
		}
	}
	rows, err := l.db.QueryContext(ctx, q+` ORDER BY seq`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var evs []Event // read all first: f may Append, and the one connection is ours
	for rows.Next() {
		var e Event
		var data string
		if err := rows.Scan(&e.Seq, &e.At, &e.Stream, &e.Kind, &e.Key, &e.Cause, &data, &e.V); err != nil {
			return err
		}
		e.Data = json.RawMessage(data)
		evs = append(evs, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, e := range evs {
		if err := f(e); err != nil {
			return err
		}
	}
	return nil
}

// SeqAt is the seq to read from (Read's from) for the events at or after world time `at`: the one before the first
// such event, so a trace of the last minutes does not decode the whole log. It looks at every event's time, in SQL:
// times need not grow with seq (a Pi starts with an old clock), and a search that assumes it loses the events before
// the clock went back. Later events may be older than `at`: the reader filters by time. No such event: the last seq.
func (l *Log) SeqAt(ctx context.Context, at float64) (int64, error) {
	var first int64
	err := l.db.QueryRowContext(ctx, `SELECT COALESCE(MIN(seq)-1, (SELECT COALESCE(MAX(seq),0) FROM events)) FROM events WHERE at >= ?`, at).Scan(&first)
	return first, err
}

// Subscribe is a channel of the events appended from now on (buffered; a slow reader misses
// events and reads them back with Read from the last seq it saw).
func (l *Log) Subscribe(buf int) <-chan Event {
	c := make(chan Event, buf)
	l.mu.Lock()
	l.subs = append(l.subs, c)
	l.mu.Unlock()
	return c
}

// ErrStop is returned by a Read callback to stop reading without an error.
var ErrStop = errors.New("stop")

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

// Latest is the stream's last event of the kind (ok false: none).
func (l *Log) Latest(ctx context.Context, stream, kind string) (Event, bool, error) {
	var e Event
	var data string
	err := l.db.QueryRowContext(ctx, `SELECT seq, at, stream, kind, COALESCE(key,''), COALESCE(cause,''), data, v
		FROM events WHERE stream = ? AND kind = ? ORDER BY seq DESC LIMIT 1`, stream, kind).
		Scan(&e.Seq, &e.At, &e.Stream, &e.Kind, &e.Key, &e.Cause, &data, &e.V)
	if err == sql.ErrNoRows {
		return e, false, nil
	}
	if err != nil {
		return e, false, err
	}
	e.Data = json.RawMessage(data)
	return e, true, nil
}

// LastAt is the time of the stream's last event, of any kind (ok false: none).
func (l *Log) LastAt(ctx context.Context, stream string) (float64, bool, error) {
	var at sql.NullFloat64
	if err := l.db.QueryRowContext(ctx, `SELECT MAX(at) FROM events WHERE stream = ?`, stream).Scan(&at); err != nil {
		return 0, false, err
	}
	return at.Float64, at.Valid, nil
}

// FirstAt is the time of the log's oldest event, of any stream (ok false: an empty log).
func (l *Log) FirstAt(ctx context.Context) (float64, bool, error) {
	var at sql.NullFloat64
	if err := l.db.QueryRowContext(ctx, `SELECT MIN(at) FROM events`).Scan(&at); err != nil {
		return 0, false, err
	}
	return at.Float64, at.Valid, nil
}

// Prune deletes the stream's events before seq (a snapshot has made them unneeded), but for the
// kinds kept → how many. The other streams are kept whole: the conversations are kept for mining.
func (l *Log) Prune(stream string, before int64, keep ...string) (int64, error) {
	q := `DELETE FROM events WHERE stream = ? AND seq < ?`
	args := []any{stream, before}
	if len(keep) > 0 {
		q += ` AND kind NOT IN (?` + repeat(",?", len(keep)-1) + `)`
		for _, k := range keep {
			args = append(args, k)
		}
	}
	r, err := l.db.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// Vacuum gives the pruned space back to the file system.
func (l *Log) Vacuum() error {
	_, err := l.db.Exec(`VACUUM`)
	return err
}
