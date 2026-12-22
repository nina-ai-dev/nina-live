package core

import (
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"sync"

	nlog "github.com/nina-ai-dev/nina-live/log"
)

// Plugin health (docs/design/plugin-health.md; the user, 2026-12-11: "if Tuya is not logged in, or a source is not
// present, this should be relayed: the person, the director, everybody knows the state of the plugin"). A plugin's
// state is her world's (metis-worlds home/plugins.go): its module (running, starting, failed, stopped: the host's
// word, from its supervisor) and its link (well, unset, unsigned, unreachable, refused: its own self-check). From the world:
// - the model reads it in the world's lines (HOME now, home_read): the plugin's line, and its devices' lines naming it;
// - her rules get the port plugin(P, K) on their board;
// - the person is told here, once on the change to a state that takes its devices away, and once on the way back;
// - everybody else reads her log (stream "plugin", kind "health") and the world's own events.

type pluginHealth struct {
	mu   sync.Mutex
	last map[string]string // "plugin,variable" → "value\x00ref" as last applied (the same word again changes nothing)
	down map[string]string // plugin → the words it was told down with (its way back is said once)
}

// pluginDownWords: the states the person is told of, in words of theirs. A start (starting), a stop the person
// asked for (stopped) and a plugin never set up (link unset: no account or key given yet; nothing failed, its
// Settings card says so) are no news.
var pluginDownWords = map[string]string{
	"module,failed":    "has stopped working",
	"link,unsigned":    "is no longer signed in",
	"link,unreachable": "cannot reach its service",
	"link,refused":     "is refused by its service",
}

// PluginHealth: plugin name's variable (module or link) is value, ref the words that said so (the plugin's own, or
// the host's). Into her world, her log, and to the person on a change that takes its devices away or gives them back.
func (k *Core) PluginHealth(name, variable, value, ref string) {
	if k == nil || name == "" {
		return
	}
	ref = strings.TrimSpace(ref)
	key := name + "," + variable
	k.health.mu.Lock()
	if k.health.last == nil {
		k.health.last, k.health.down = map[string]string{}, map[string]string{}
	}
	if k.health.last[key] == value+"\x00"+ref {
		k.health.mu.Unlock()
		return
	}
	k.health.last[key] = value + "\x00" + ref
	k.health.mu.Unlock()
	if k.Log != nil {
		k.Log.Append(k.Cfg.Now(), "plugin", "health", name, "", map[string]any{"plugin": name, "var": variable, "value": value, "ref": ref}, 1)
	}
	if k.World != nil {
		if _, err := k.World.Apply(sw.Event{At: k.Cfg.Now(), Kind: "plugin", ID: name, Var: variable, Value: value, Ref: ref}); err != nil && k.Log != nil {
			k.Log.Diagnostic(k.Cfg.Now(), "plugin", "health", err.Error())
		}
	}
	k.pluginNews(name, variable, value, ref)
}

// unwellWords: for a refusal or failure of her rules since log seq from, the words of each device it bound whose
// plugin is down (the world's Unwell: the plugin's state, its own words and fix), by the device's key: her rules
// refuse a deed on a device that is not ok (light_missing, unit_missing), and "it does not answer" alone would send
// the person to the device when its plugin needs them (plugin-health.md step 4). "" when none.
func (k *Core) unwellWords(ctx context.Context, from int64) string {
	self, ok := k.World.Self()
	if !ok || k.Log == nil {
		return ""
	}
	seen := map[string]bool{}
	var out []string
	k.Log.Read(ctx, from, func(e nlog.Event) error { // the events after from (Read takes seq > from)
		var r struct{ Rule string }
		if e.Kind != "result" || json.Unmarshal(e.Data, &r) != nil {
			return nil
		}
		_, binds, ok := strings.Cut(strings.TrimSuffix(r.Rule, "]"), "[")
		if !ok {
			return nil
		}
		for _, b := range strings.Split(binds, ",") {
			_, id, _ := strings.Cut(strings.TrimSpace(b), "=")
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			if _, words, down := self.Unwell(id); down {
				out = append(out, "("+words+".)")
			}
		}
		return nil
	}, "reasoning")
	return strings.Join(out, " ")
}

// subjectUnwell: a subject package's refusal, the plugin words of its subject's devices whose plugin is down (its
// rules bind no device: the subject is the world's, the last one framed for it). "": none, or no subject package.
func (k *Core) subjectUnwell(pkg string) string {
	self, ok := k.World.Self()
	if _, takes := k.subjectTakes[pkg]; !takes || !ok {
		return ""
	}
	k.framedMu.Lock()
	members := k.framed[pkg]
	k.framedMu.Unlock()
	if len(members) == 0 {
		return ""
	}
	h := k.World.Dom
	var ids []string
	h.World().Lock()
	for id, e := range h.World().Entries {
		if slices.Contains(members, e.Attrs["handle"]) {
			ids = append(ids, id)
		}
	}
	h.World().Unlock()
	sort.Strings(ids)
	var out []string
	for _, id := range ids {
		if _, words, down := self.Unwell(id); down {
			out = append(out, "("+words+".)")
		}
	}
	return strings.Join(out, " ")
}

// pluginNews: the person told once when a plugin's devices are taken away (its words, and what fixes it), and once
// when they are back. Kept for later as her rules' news is, when nobody is there or quiet is asked.
func (k *Core) pluginNews(name, variable, value, ref string) {
	words, down := pluginDownWords[variable+","+value]
	up := variable == "module" && value == "running" || variable == "link" && value == "well"
	k.health.mu.Lock()
	was, wasDown := k.health.down[name]
	switch {
	case variable == "link" && value == "unset":
		// the account was taken away (by the person, on its Settings): what was told down is over, and the first
		// set-up after it is no "works again"
		delete(k.health.down, name)
		k.health.mu.Unlock()
		return
	case down && was == words:
		k.health.mu.Unlock()
		return // told already
	case down:
		k.health.down[name] = words
	case up && wasDown:
		delete(k.health.down, name)
	default:
		k.health.mu.Unlock()
		return
	}
	k.health.mu.Unlock()
	var note string
	if down {
		note = "Her " + name + " plugin " + words
		if ref != "" {
			note += " (" + ref + ")"
		}
		note += ": what comes through it (its devices, its readings) cannot be used until it is fixed. Tell the person " +
			"in one or two sentences what no longer works and what they can do about it; do nothing else for it."
	} else {
		note = "Her " + name + " plugin works again: what comes through it can be used. Tell the person in one sentence."
	}
	k.mu.Lock()
	nobody := k.presenceSeen && !k.presence.Present
	k.mu.Unlock()
	if nobody || k.quietNow() || k.View == nil {
		// kept, and a newer word of the same plugin replaces the older (the person never hears a stale alarm:
		// claudia, s-b3a8011a); logged, so "told once" can be seen while it is kept
		k.keepNote("plugin "+name, note)
		if k.Log != nil {
			k.Log.Append(k.Cfg.Now(), "plugin", "news", name, "", map[string]any{"plugin": name, "said": "kept", "note": note}, 1)
		}
		return
	}
	if k.Log != nil {
		k.Log.Append(k.Cfg.Now(), "plugin", "news", name, "", map[string]any{"plugin": name, "said": "said", "note": note}, 1)
	}
	k.View.Say("plugin", "info", note)
}
