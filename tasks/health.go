package tasks

// Her models' health (the maintainer, 2026-12-09): the person's order of models stays as they set it; a model that
// fails (overloaded, timed out, its quota) rests, and her tasks stay on the next one that answers; when its rest is
// over, the next task tries it again (a probe), and a failed probe rests it longer. Its strikes are a leaky bucket:
// each failure adds one, a success empties it, and an hour without a failure lets one leak out, so a model failing
// again and again rests 5, 10, 20, then 30 minutes at most, and an old trouble is forgotten. A daily quota spent
// (the free tier's per-day limit) rests it until Google's day turns (midnight, Pacific time). Kept in a file beside
// her log, so a restart does not send her back to a model that keeps failing.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Rests: a first failure's rest, and the most any rest is.
const (
	restFirst = 5 * time.Minute
	restMost  = 30 * time.Minute
	leakEvery = time.Hour // one strike forgotten each hour without a failure
)

// Health is one model's state as her screens read it.
type Health struct {
	Strikes int       `json:"strikes,omitempty"`
	Failed  time.Time `json:"failed,omitzero"` // its last failure
	Until   time.Time `json:"until,omitzero"`  // resting until then (zero: not resting)
	Why     string    `json:"why,omitempty"`   // its last failure's first line
}

type health struct {
	mu    sync.Mutex
	file  string // "" : in memory only
	m     map[string]Health
	found []string // the models her keys' providers list (Refresh: provider/id), kept with their health
	now   func() time.Time
}

type healthFile struct {
	Models map[string]Health `json:"models"`
	Found  []string          `json:"found,omitempty"`
}

func newHealth(file string, now func() time.Time) *health {
	h := &health{file: file, m: map[string]Health{}, now: now}
	if file != "" {
		if b, err := os.ReadFile(file); err == nil {
			var f healthFile
			if json.Unmarshal(b, &f) == nil && f.Models != nil {
				h.m, h.found = f.Models, f.Found
			}
		}
	}
	return h
}

// setFound keeps the models found (Refresh).
func (h *health) setFound(models []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.found = append([]string(nil), models...)
	h.save()
}

func (h *health) foundNow() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.found...)
}

// leaked: its strikes less one for each hour since its last failure.
func (h *health) leaked(s Health) Health {
	if s.Strikes > 0 && !s.Failed.IsZero() {
		if n := int(h.now().Sub(s.Failed) / leakEvery); n > 0 {
			s.Strikes = max(0, s.Strikes-n)
		}
	}
	return s
}

// fail: a model's failure (overloaded, timed out, its quota): it rests.
func (h *health) fail(model string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	s := h.leaked(h.m[model])
	s.Strikes++
	s.Failed = now
	s.Why = firstLine(err.Error())
	if len(s.Why) > 160 {
		s.Why = s.Why[:160]
	}
	rest := min(restFirst<<min(s.Strikes-1, 4), restMost)
	s.Until = now.Add(rest)
	if dailyQuota(err) {
		s.Until = nextPacificMidnight(now)
	}
	h.m[model] = s
	h.save()
}

// ok: a model answered: its strikes gone.
func (h *health) ok(model string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s, had := h.m[model]; !had || s.Strikes == 0 && s.Until.IsZero() {
		return
	}
	delete(h.m, model)
	h.save()
}

// resting: a model not to start a task on now.
func (h *health) resting(model string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.now().Before(h.m[model].Until)
}

// view: the models resting now, or with strikes not yet leaked, by name.
func (h *health) view() map[string]Health {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]Health{}
	for k, s := range h.m {
		if s = h.leaked(s); s.Strikes > 0 || h.now().Before(s.Until) {
			if !h.now().Before(s.Until) {
				s.Until = time.Time{}
			}
			out[k] = s
		}
	}
	return out
}

// until: when a model's rest ends (zero: not resting).
func (h *health) until(model string) time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.m[model].Until
}

func (h *health) save() {
	if h.file == "" {
		return
	}
	b, _ := json.MarshalIndent(healthFile{Models: h.m, Found: h.found}, "", "  ")
	tmp := h.file + ".tmp"
	if os.MkdirAll(filepath.Dir(h.file), 0o700) == nil && os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, h.file)
	}
}

// dailyQuota: a refusal for a per-day limit (Google's "…PerDay…" quota), not a minute's.
func dailyQuota(err error) bool {
	e := strings.ToLower(err.Error())
	return (strings.Contains(e, "quota") || strings.Contains(e, "resource_exhausted") || strings.Contains(e, "429")) &&
		(strings.Contains(e, "perday") || strings.Contains(e, "per day") || strings.Contains(e, "per_day"))
}

// nextPacificMidnight: when Google's free tier's day turns.
func nextPacificMidnight(now time.Time) time.Time {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		loc = time.FixedZone("PT", -8*3600)
	}
	t := now.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
}
