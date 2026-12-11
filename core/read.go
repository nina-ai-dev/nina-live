package core

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// home_read: the query channel (design/ontology/sensing-and-query.md, step 1). A read is no deed: it is answered from
// her semantic world, as the world last settled it, and never reaches a device, the agency gate or her rules. What
// the world does not know it says it does not know; a device out of reach is said to be (its last reading is not
// passed off as now). Her tasks, her voice and a search that only reads get it; the domains' QUERY verbs, which
// went through the gate as deeds, are for steps 2's cut.

const homeReadDescription = "Read the home as it is now, from the home's own model of itself: the levels of its " +
	"qualities (temperature, humidity, presence, the outside), each light, ventilation unit and TV and whether it " +
	"answers, each room's climate and presence. It changes nothing and asks no device. about: a word to narrow it (a " +
	"room, a device, a quality); empty for everything."

// homeReadTool: home_read as one of her tools (Bound: it only reads).
func (k *Core) homeReadTool() tasks.Tool {
	return tasks.Tool{Name: "home_read", Description: homeReadDescription, Bound: true,
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"about": map[string]any{"type": "string", "description": "a room, a device or a quality; empty for everything"}}},
		Call: func(_ context.Context, args map[string]any) (string, string) {
			about, _ := args["about"].(string)
			return "done", k.homeRead(about)
		}}
}

// homeRead: the world's reading, one line a thing, narrowed to the lines that name about (every word of it).
func (k *Core) homeRead(about string) string {
	if k.World == nil || k.World.Home == nil {
		return "The home's model is not running: nothing can be read."
	}
	var lines []string
	for key, l := range k.levels() {
		q, sphere, _ := strings.Cut(key, ",")
		lines = append(lines, fmt.Sprintf("level: %s %s: %s", plainWord(q), sphere, l))
	}
	h := k.World.Home
	st := h.State()
	m := h.M
	room := func(id string) string {
		if m == nil {
			return id
		}
		if r, ok := m.Rooms[id]; ok && r.Name != "" {
			return r.Name
		}
		return id
	}
	answers := func(ok bool) string {
		if ok {
			return ""
		}
		return " (does not answer: its last reading may be old)"
	}
	onOff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	for id, l := range st.Lights {
		name, where := id, ""
		if m != nil {
			if d, ok := m.Lights[id]; ok {
				name, where = first(d.Words, id), room(d.Room)
			}
		}
		lines = append(lines, fmt.Sprintf("light: %s (%s): %s%s", name, where, onOff(l.Lit), answers(l.OK)))
	}
	for id, u := range st.Units {
		name, where := id, ""
		if m != nil {
			if d, ok := m.Units[id]; ok {
				name, where = first(d.Words, id), room(d.Room)
			}
		}
		run := "stopped"
		if u.Running {
			run = "running, " + firstNonEmpty(u.Preset, "speed not known")
		}
		out := ""
		if u.Outside != nil {
			out = fmt.Sprintf(", outside %.1f °C", *u.Outside)
		}
		lines = append(lines, fmt.Sprintf("ventilation unit: %s (%s): %s, heater %s, winter mode %s%s%s", name, where, run,
			onOff(u.Heater), onOff(u.Winter), out, answers(u.OK)))
	}
	for id, t := range st.TVs {
		name, where := id, ""
		if m != nil {
			if d, ok := m.TVs[id]; ok {
				name, where = first(d.Words, id), room(d.Room)
			}
		}
		lines = append(lines, fmt.Sprintf("tv: %s (%s): %s%s", name, where, onOff(t.On), answers(t.OK)))
	}
	for id, c := range st.Climate {
		if c == nil {
			continue
		}
		rh := ""
		if c.RH != nil {
			rh = fmt.Sprintf(", humidity %.0f %%", *c.RH)
		}
		lines = append(lines, fmt.Sprintf("climate: %s: %.1f °C%s", room(id), c.C, rh))
	}
	for id, p := range st.Presence {
		lines = append(lines, fmt.Sprintf("presence: %s: %s", room(id), firstNonEmpty(p, "not sensed")))
	}
	sort.Strings(lines)
	if about = strings.ToLower(strings.TrimSpace(about)); about != "" {
		var kept []string
		for _, l := range lines {
			low := strings.ToLower(l)
			all := true
			for _, w := range strings.Fields(about) {
				all = all && strings.Contains(low, w)
			}
			if all {
				kept = append(kept, l)
			}
		}
		if len(kept) == 0 {
			return fmt.Sprintf("The home's model knows nothing about %q. What it knows: %s.", about, strings.Join(kinds(lines), ", "))
		}
		lines = kept
	}
	if len(lines) == 0 {
		return "The home's model knows nothing yet: no reading has come in."
	}
	return "The home now, from its own model (no device asked):\n" + strings.Join(lines, "\n")
}

func first(words []string, def string) string {
	if len(words) > 0 && words[0] != "" {
		return words[0]
	}
	return def
}

// kinds: the things a reading has lines of ("light", "level"…), for an answer that found none.
func kinds(lines []string) (out []string) {
	seen := map[string]bool{}
	for _, l := range lines {
		k, _, _ := strings.Cut(l, ":")
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return
}
