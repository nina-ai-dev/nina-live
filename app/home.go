package app

import (
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"
)

// homeLine is the charter's sentence on the home (prompts/voice.md's {{home}}): its rooms, from its map, in the
// slots' order, each with its other words (her state lines name a room by its name: "the lab ventilation" was
// unknown to her once the charter's hand-written "a lab" went, Pascal 2026-11-29) (one charter for every home: the user, 2026-11-29, discover the apartment). No map: "".
// A map with no room (no home provider found any: an office with none, 2026-12-09) says so, so she does not guess
// one ("the lounge, or maybe the workspace?") nor a light.
func homeLine(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var m struct {
		Rooms map[string]json.RawMessage `json:"rooms"`
	}
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	type room struct {
		n     int
		name  string
		other []string // its other words: the lab is the living room (her state lines name it by its name)
	}
	var rs []room
	for id, raw := range m.Rooms {
		var r struct {
			Name  string   `json:"name"`
			Words []string `json:"words"`
		}
		if strings.HasPrefix(id, "_") || json.Unmarshal(raw, &r) != nil {
			continue
		}
		if r.Name == "" && len(r.Words) > 0 {
			r.Name = r.Words[0]
		}
		if r.Name == "" {
			continue
		}
		n, _ := strconv.Atoi(strings.TrimLeft(id, "abcdefghijklmnopqrstuvwxyz"))
		var other []string
		for _, w := range r.Words {
			if !strings.EqualFold(w, r.Name) {
				other = append(other, w)
			}
		}
		rs = append(rs, room{n, r.Name, other})
	}
	if len(rs) == 0 {
		return noRooms
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].n < rs[j].n })
	said := make([]string, len(rs))
	for i, r := range rs {
		a := "a "
		if strings.ContainsRune("aeiou", rune(strings.ToLower(r.name)[0])) {
			a = "an "
		}
		said[i] = a + r.name
		if len(r.other) > 0 {
			said[i] += " (also called " + strings.Join(r.other, ", ") + ")"
		}
	}
	if len(said) == 1 {
		return "The home has " + said[0] + "."
	}
	return "The home has " + strings.Join(said[:len(said)-1], ", ") + " and " + said[len(said)-1] + "."
}

// noRooms is the charter's sentence on a place whose map has no room.
const noRooms = "No room, light or sensor of this place is known to you: no home provider has given you any. Asked " +
	"about a room's temperature or a light, say plainly that you have none here; never name or guess one."
