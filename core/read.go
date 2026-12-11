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

const homeReadDescription = "Read the home as it is now, from the home's own model of itself: each device, room " +
	"and reading as the home's systems believe it, with how sure and how old, and the levels the home's rules read " +
	"(temperature, humidity, presence, the outside). It changes nothing and asks no device. about: words to narrow it " +
	"(a room, a device, a quality); empty for everything."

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

// homeRead: the world's own lines (the producer of her HOME context's words too: WorldLines, one wording of a fact
// in both channels; the nina-controller's review, 2026-12-11), with their confidence and age, and her rules' levels;
// narrowed to the lines that name about (every word of it).
func (k *Core) homeRead(about string) string {
	if k.World == nil || k.World.Home == nil {
		return "The home's model is not running: nothing can be read."
	}
	var lines []string
	for key, l := range k.levels() {
		q, sphere, _ := strings.Cut(key, ",")
		lines = append(lines, fmt.Sprintf("the home's rules read the %s %s as %s", plainWord(q), sphere, l))
	}
	sort.Strings(lines)
	type line struct{ key, text string }
	var world []line
	for _, l := range k.World.Home.Lines(k.Cfg.Now()) {
		world = append(world, line{l.Key, ages.ReplaceAllString(l.Text, ageWord(l.Age))})
	}
	sort.Slice(world, func(i, j int) bool { return world[i].key < world[j].key })
	for _, l := range world {
		lines = append(lines, l.text)
	}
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
			return fmt.Sprintf("The home's model has nothing about %q. Read with no words to see all it has.", about)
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
