package tasks

// Grounding by structure (nina-controller, 2026-12-18): when her task's answer reports what its calls returned, the
// names and clock times it says must come from that task's evidence (its tool results, the person's words, her
// context: HOME now, the ledger, EARLIER, her place). An answer with one that does not is held (kept in her log, not
// said), and a plain line built from the last result's own fields is said instead: no second round trip to the model.
//
// Why: on the local model she said "the next train from Bucharest Centru" when the travel plugin had answered Altstadt
// Hbf, and "2:52 p.m. local time" for a train at 14:52 UTC (16:52 hers). Generic, per claim, not per tool:
//   - a clock time (h:mm, with a.m./p.m. or not) must be one of the evidence's own clock times; an ISO time that
//     carries its zone counts as hers (the time her home's clock shows), not as its UTC digits;
//   - a name (a capitalized word not starting a sentence; not "I"; not a weekday's or a month's name, which are
//     dates, not names) must appear in the evidence, case aside.

import (
	"encoding/json"

	"github.com/sky-valley/pi/agent"
	"github.com/sky-valley/pi/ai"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type agentMessage = agent.AgentMessage

// grounding: the evidence of one task, as its words and its clock times.
type grounding struct {
	text  string          // lower-cased, every piece joined
	times map[string]bool // "15:04", hers
	utc   map[string]bool // "15:04", a zoned time's UTC clock (said as UTC, it is right)
}

func newGrounding(pieces []string, loc *time.Location) grounding {
	g := grounding{times: map[string]bool{}, utc: map[string]bool{}}
	var b strings.Builder
	for _, p := range pieces {
		b.WriteString(strings.ToLower(p))
		b.WriteByte('\n')
		for _, t := range isoTimes(p) { // a zoned time: hers; its UTC digits are not; one with its own offset, its own too
			g.times[t.In(loc).Format("15:04")] = true
			g.utc[t.UTC().Format("15:04")] = true
			if _, off := t.Zone(); off != 0 {
				g.times[t.Format("15:04")] = true
			}
			p = strings.ReplaceAll(p, t.Format(time.RFC3339), "")
			p = strings.ReplaceAll(p, t.UTC().Format(time.RFC3339), "")
		}
		for _, c := range clockTimes(p) {
			g.times[c.at] = true
		}
	}
	g.text = b.String()
	return g
}

// isoTimes: the RFC 3339 times in s (each starts with four digits and a dash).
func isoTimes(s string) []time.Time {
	var out []time.Time
	for i := 0; i+20 <= len(s); i++ {
		if !isDigit(s[i]) || i > 0 && isDigit(s[i-1]) {
			continue
		}
		for _, n := range []int{25, 20} { // with an offset, or with Z
			if i+n <= len(s) {
				if t, err := time.Parse(time.RFC3339, s[i:i+n]); err == nil {
					out = append(out, t)
					break
				}
			}
		}
	}
	return out
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// stamp: a clock time said, as "15:04", and whether it is said as UTC.
type stamp struct {
	at  string
	utc bool
}

// The layouts a clock time is read with (Go's own, which hold the hour's and the minute's bounds): with its half of
// the day after it or not, with minutes or a bare hour.
const (
	clock24   = "15:04"
	clock12   = "3:04PM"
	clockHour = "3PM"
	am, pm    = "AM", "PM"
)

// clockTimes: the clock times in s: h:mm or h.mm with a.m./p.m. after it or not, or an hour with a.m./p.m. ("9pm");
// in a range ("1:00–1:15 PM") the first shares the second's half of the day; Z or UTC after one says it is UTC.
func clockTimes(s string) []stamp {
	type clock struct {
		digits   string // "1:15", "9"
		half     string // am, pm or ""
		beg, end int
		utc      bool
	}
	var cs []clock
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) || i > 0 && (isDigit(s[i-1]) || s[i-1] == ':' || s[i-1] == '.') {
			continue
		}
		j := i
		for j < len(s) && (isDigit(s[j]) || (s[j] == ':' || s[j] == '.') && j+1 < len(s) && isDigit(s[j+1])) {
			j++
		}
		c := clock{digits: s[i:j], beg: i, end: j}
		rest := strings.TrimLeft(s[j:], spaces)
		c.half, rest = halfOfDay(rest)
		if c.half != "" { // h.mm is a clock only with its half of the day ("2.50" is not)
			c.digits = strings.ReplaceAll(c.digits, ".", ":")
		}
		if parts := strings.SplitN(c.digits, ":", 3); len(parts) == 3 { // 14:18:50: its hour and minute
			c.digits = parts[0] + ":" + parts[1]
		}
		c.utc = utcMark(rest)
		cs = append(cs, c)
		i = j - 1
	}
	var out []stamp
	for k, c := range cs {
		if c.half == "" && k+1 < len(cs) && cs[k+1].half != "" && strings.Trim(s[c.end:cs[k+1].beg], spaces+dashes) == "" {
			c.half = cs[k+1].half
		}
		var t time.Time
		var err error
		switch {
		case c.half == "":
			t, err = time.Parse(clock24, c.digits)
		case strings.Contains(c.digits, ":"):
			t, err = time.Parse(clock12, c.digits+c.half)
		default:
			t, err = time.Parse(clockHour, c.digits+c.half)
		}
		if err == nil {
			out = append(out, stamp{at: t.Format(clock24), utc: c.utc})
		}
	}
	return out
}

// halfOfDay: the a.m. or p.m. that rest begins with (am, pm or ""; "am", "a.m.", "PM" alike), and what follows it.
func halfOfDay(rest string) (string, string) {
	for _, h := range []string{am, pm} {
		r, ok := rest, true
		for _, letter := range h {
			if r == "" || unicode.ToUpper(rune(r[0])) != letter {
				ok = false
				break
			}
			r = strings.TrimPrefix(r[1:], ".")
		}
		if ok && (r == "" || !unicode.IsLetter(rune(r[0]))) {
			return h, strings.TrimLeft(r, spaces)
		}
	}
	return "", rest
}

// utcMark: rest begins with Z or UTC (Go's own name for it), as a word of its own.
func utcMark(rest string) bool {
	n := 0
	switch {
	case strings.HasPrefix(rest, time.UTC.String()):
		n = len(time.UTC.String())
	case rest != "" && rest[0] == 'Z':
		n = 1
	default:
		return false
	}
	return len(rest) == n || !unicode.IsLetter(rune(rest[n]))
}

// spaces and dashes between a range's times
const (
	spaces = " \u00a0\u202f\u2009"
	dashes = "-–—"
)

// calendarWord: a weekday's or a month's name, or its first three letters (Go's own names).
func calendarWord(w string) bool {
	for d := time.Sunday; d <= time.Saturday; d++ {
		if strings.EqualFold(w, d.String()) || strings.EqualFold(w, d.String()[:3]) {
			return true
		}
	}
	for m := time.January; m <= time.December; m++ {
		if strings.EqualFold(w, m.String()) || strings.EqualFold(w, m.String()[:3]) {
			return true
		}
	}
	return false
}

// abbreviation: a word of capitals (a plural s after them or not): vocabulary (AC, API, IDs), not a name. One capital
// alone is a word's start, not an abbreviation.
func abbreviation(w string) bool {
	caps := 0
	for k, r := range []rune(w) {
		switch {
		case unicode.IsUpper(r):
			caps++
		case unicode.IsDigit(r):
		case k == utf8.RuneCountInString(w)-1 && r == 's':
		default:
			return false
		}
	}
	return caps > 1
}

// names: the answer's capitalized words that do not start a sentence (a sentence starts the text, a line, or follows
// . ! ? : or a list's mark).
func names(s string) []string {
	var out []string
	start := true
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			switch r {
			case '.', '!', '?', ':', '\n', '•', '*', '-', '–', '—', '#':
				start = true
			}
			i += n
			continue
		}
		j := i
		for j < len(s) {
			r2, n2 := utf8.DecodeRuneInString(s[j:])
			if !unicode.IsLetter(r2) && !unicode.IsDigit(r2) && r2 != '\'' && r2 != '’' {
				break
			}
			j += n2
		}
		w := strings.TrimRight(s[i:j], "'’")
		if k := strings.IndexAny(w, "'’"); k >= 0 { // a contraction ("I’ll"): its word is before it
			w = w[:k]
		}
		if !start && unicode.IsUpper(r) && utf8.RuneCountInString(w) > 1 && !calendarWord(w) && !abbreviation(w) {
			out = append(out, w)
		}
		start = false
		i = j
	}
	return out
}

// missing: the answer's names and clock times that the evidence does not have (none: it is grounded).
func (g grounding) missing(answer string) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range clockTimes(answer) {
		if c.utc && g.utc[c.at] || !c.utc && g.times[c.at] || seen[c.at] {
			continue
		}
		seen[c.at] = true
		out = append(out, c.at)
	}
	for _, w := range names(answer) {
		lw := strings.ToLower(w) // a possessive's word was cut at its apostrophe (names)
		if !strings.Contains(g.text, lw) && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// statusDone: a tool result's status when its call did it (the result reads "done: …").
const statusDone = "done"

// heldNote: said for an answer held when no result of its task's calls can be said plainly instead.
const heldNote = "I couldn't give you a sure answer to that from what my tools returned."

// ground: the answer to say for a task's answer that reports its calls: the answer itself when every name and clock
// time in it is in the task's evidence, else (with what was missing) a plain line of each tool's last done result
// (the last few tools that did something). The lines are for the person: no tool's name in them (nina-controller,
// 2026-12-18: P5 travel's fallback said "travel_departures: …").
func ground(answer, system string, ms []agentMessage, loc *time.Location, began, now float64) (string, []string) {
	pieces := []string{system}
	var tools []string          // the tools whose calls did something, in the order they last did
	last := map[string]string{} // each one's last done result
	for _, m := range ms {
		switch m.MessageRole() {
		case ai.RoleUser:
			pieces = append(pieces, textOf(m))
		case ai.RoleToolResult:
			r := textOf(m)
			pieces = append(pieces, r)
			if st, _, _ := strings.Cut(r, ": "); st == statusDone {
				n := toolNameOf(m)
				tools = append(slices.DeleteFunc(tools, func(x string) bool { return x == n }), n)
				last[n] = r
			}
		}
	}
	g := newGrounding(pieces, loc)
	for at := began; at <= now+60 && now-began < 6*3600; at += 60 { // her clock while it ran ("the time is …")
		g.times[time.Unix(int64(at), 0).In(loc).Format("15:04")] = true
	}
	miss := g.missing(answer)
	if len(miss) == 0 {
		return answer, nil
	}
	var lines []string
	for _, n := range tools[max(0, len(tools)-plainItems):] {
		if line := plainLine(last[n], loc); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return heldNote, miss
	}
	return strings.Join(lines, "\n"), miss
}

func toolNameOf(m agentMessage) string {
	switch x := m.(type) {
	case ai.ToolResultMessage:
		return x.ToolName
	case *ai.ToolResultMessage:
		return x.ToolName
	}
	return ""
}

// A plain line says at most this many of a result's items, and of a result in words its first line up to this many
// characters.
const (
	plainItems = 3
	plainRunes = 240
)

// ownWords: the field in which a result (or an item of it) says itself in words; said in place of its fields.
const ownWords = "summary"

// plainLine: a done result's own fields, said plainly: its first items (or itself), each its own words if it has
// them, else each field that has a value as "label value" (the label the field's name in words), a zoned time as
// her clock's; the result's own fields beside its items first (where they are from: a departures' stop), but not
// a field naming a time zone (its times are said as hers). A result that is not a JSON object: its own first line.
// "" when it is not done.
func plainLine(result string, loc *time.Location) string {
	status, body, ok := strings.Cut(result, ": ")
	if !ok || status != statusDone {
		return ""
	}
	var v any
	obj, ok := v.(map[string]any)
	if json.Unmarshal([]byte(body), &v) == nil {
		obj, ok = v.(map[string]any)
	}
	if !ok { // not a JSON object: its own words, its first line
		line, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
		if utf8.RuneCountInString(line) > plainRunes {
			line = string([]rune(line)[:plainRunes])
		}
		return line
	}
	items, head := []map[string]any{obj}, ""
	for _, k := range sortedKeys(obj) {
		if arr, ok := obj[k].([]any); ok {
			var its []map[string]any
			for _, a := range arr {
				if m, ok := a.(map[string]any); ok && len(its) < plainItems {
					its = append(its, m)
				}
			}
			if len(its) > 0 {
				items = its
				head = plainFields(obj, loc, true)
				break
			}
			if len(arr) == 0 {
				return "none: " + k + " is empty"
			}
		}
	}
	var lines []string
	for _, it := range items {
		if line := plainFields(it, loc, false); line != "" {
			lines = append(lines, line)
		}
	}
	said := strings.Join(lines, "; ")
	if head != "" && said != "" {
		return head + ": " + said
	}
	return said
}

// plainFields: one object's fields as words (plainLine's), or its own words when it has them; beside, the fields
// said beside its items (a field naming a time zone left out).
func plainFields(it map[string]any, loc *time.Location, beside bool) string {
	if w, _ := it[ownWords].(string); strings.TrimSpace(w) != "" {
		return strings.TrimSpace(w)
	}
	var fs []string
	for _, k := range sortedKeys(it) {
		label := strings.ReplaceAll(k, "_", " ")
		switch x := it[k].(type) {
		case string:
			if x == "" {
				continue
			}
			if beside && zoneName(x) {
				continue
			}
			if t, err := time.Parse(time.RFC3339, x); err == nil {
				x = t.In(loc).Format("15:04")
			}
			fs = append(fs, label+" "+x)
		case float64:
			fs = append(fs, label+" "+strconv.FormatFloat(x, 'f', -1, 64))
		case bool:
			if x {
				fs = append(fs, label)
			}
		}
	}
	return strings.Join(fs, ", ")
}

// zoneName: s names a time zone (UTC, Europe/Bucharest): the zone a result's times were in, not something to say.
func zoneName(s string) bool {
	_, err := time.LoadLocation(s)
	return err == nil && s != "" && s != time.Local.String()
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
