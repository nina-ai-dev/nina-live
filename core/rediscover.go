package core

// Her home discovered again (nina-narratives methodology/HOME-MODEL.md §10 step 6; the user, 2026-12-12: "add to MCP
// and connect to the Nina voice that user can ask for a discovery", and on a provider's reconnect, "supposedly it's
// Home Assistant restart"). With a subject package served, the world holds the home as its providers found it: it is
// told again when the person asks her (home_find), when a provider asks (Home Assistant back after a loss) and when a
// provider's process started anew. The world names what is new, keeps the names of what stayed, and says what went.

import (
	"context"
	"fmt"
	stdlog "log"
	"strings"
	"sync"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// rediscoverMu: one discovery at a time (an ask while one runs waits for it).
var rediscoverMu sync.Mutex

// discovered tells the world each provider's home (fresh: each asked again now) and says what changed.
func (k *Core) discovered(ctx context.Context, fresh bool) (added, removed []string, renamed [][2]string, findings []string, n int) {
	rediscoverMu.Lock()
	defer rediscoverMu.Unlock()
	for _, d := range k.Cfg.Discovered(ctx, fresh) {
		out, err := k.World.Apply(semhome.Event{At: float64(time.Now().UnixNano()) / 1e9, Kind: "discovered", Home: d})
		if err != nil {
			stdlog.Printf("home: %s's discovery: %v", d.Source, err)
			continue
		}
		n++
		if f := out.Found; f != nil {
			added, removed, renamed = append(added, f.Added...), append(removed, f.Removed...), append(renamed, f.Renamed...)
			findings = append(findings, f.Findings...)
		}
	}
	return
}

// rediscoveries: each provider's ask, its home discovered again (asks that came while one ran are one).
func (k *Core) rediscoveries(ctx context.Context) {
	if k.Cfg.Rediscover == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case name := <-k.Cfg.Rediscover:
			for more := true; more; { // the asks already waiting: the same discovery
				select {
				case <-k.Cfg.Rediscover:
				default:
					more = false
				}
			}
			a, r, rn, _, n := k.discovered(ctx, true)
			stdlog.Printf("home: discovered again (%s asked): %d providers, %d new, %d gone, %d renamed", name, n, len(a), len(r), len(rn))
		}
	}
}

const homeFindDescription = "Look for the home's devices again: after the person added, removed, moved or renamed a " +
	"device or a room (in Home Assistant, Smart Life or a ventilation unit's settings), or when a device she should " +
	"know is missing. Says what is new, what went and what was renamed. Not for switching anything."

// homeFindTool: the person's ask, the home discovered again now.
func (k *Core) homeFindTool() tasks.Tool {
	return tasks.Tool{Name: "home_find", Description: homeFindDescription, Bound: true,
		Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
		Call: func(ctx context.Context, _ map[string]any) (string, string) {
			added, removed, renamed, findings, n := k.discovered(ctx, true)
			if n == 0 {
				return "failed", "None of the home's providers answered: nothing was found again."
			}
			return "done", foundWords(added, removed, renamed, findings)
		}}
}

// foundWords: what a discovery changed, in words (the world's names, their underscores as spaces).
func foundWords(added, removed []string, renamed [][2]string, findings []string) string {
	say := func(hs []string) string {
		var w []string
		for _, h := range hs {
			w = append(w, strings.ReplaceAll(h, "_", " "))
		}
		return strings.Join(w, ", ")
	}
	var parts []string
	if len(added) > 0 {
		parts = append(parts, "New: "+say(added)+".")
	}
	if len(removed) > 0 {
		parts = append(parts, "Gone: "+say(removed)+".")
	}
	for _, r := range renamed {
		parts = append(parts, fmt.Sprintf("Renamed: %s is now %s.", strings.ReplaceAll(r[0], "_", " "), strings.ReplaceAll(r[1], "_", " ")))
	}
	if len(parts) == 0 {
		parts = append(parts, "The home is as it was: nothing new, nothing gone.")
	}
	if len(findings) > 0 {
		parts = append(parts, "To tell apart: "+strings.Join(findings, "; ")+".")
	}
	return strings.Join(parts, " ")
}
