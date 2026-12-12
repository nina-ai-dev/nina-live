package dialoguegate

import (
	"context"
	"slices"
	"strings"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

type personWordsKey struct{}

// WithPersonWords keeps a tool call's original utterance separate from the model's arguments.
func WithPersonWords(ctx context.Context, words string) context.Context {
	return context.WithValue(ctx, personWordsKey{}, words)
}

// PersonWords returns the original turn carried by the dialogue transport.
func PersonWords(ctx context.Context) string {
	words, _ := ctx.Value(personWordsKey{}).(string)
	return words
}

const sceneScopeQuestion = "Which room or light should I leave as it is when I apply the scene?"

// CheckSceneSweep resolves the exception a sweeping scene's call names (its "except": a room or a light, in the
// interpreter's words) to its place in the home's map, or asks which is meant. It reads none of the person's words:
// whether the turn asked for the scene at all is its force's (the agency), and a step the words name that the call
// does not do is the call's "also" (the gate).
func CheckSceneSweep(_ context.Context, args map[string]any, home *semhome.Map) (role, refusal string) {
	switch str(args["intent"]) {
	case "HOME", "MOOD":
		return "", ""
	case "NIGHT", "AWAY":
	default:
		// The generic act "scene" can be mapped to the first sweep by the intent mapper.
		return "", "Which scene do you want to apply?"
	}
	exceptArg, validString := args["except"].(string)
	if args["except"] != nil && !validString {
		return "", sceneScopeQuestion
	}
	if strings.TrimSpace(exceptArg) == "" {
		return "", ""
	}
	if r := resolveLightingRole(home, exceptArg); r.id != "" {
		return r.id, ""
	}
	return "", sceneScopeQuestion
}

// CheckSceneSweepIn is CheckSceneSweep against the home the world found (nina-narratives HOME-MODEL.md §10 step 7: a
// dark mode's lights are the world's occurrence, less the exception): the exception stays the person's words, each
// part of it (comma-separated) calling one room or device by called (the world's Called); one that calls nothing here,
// or more than one thing, is asked, since the world would leave none of them out. except: the words to pass on.
func CheckSceneSweepIn(_ context.Context, args map[string]any, called func(string) []string) (except, refusal string) {
	switch str(args["intent"]) {
	case "HOME", "MOOD":
		return "", ""
	case "NIGHT", "AWAY":
	default:
		return "", "Which scene do you want to apply?"
	}
	exceptArg, validString := args["except"].(string)
	if args["except"] != nil && !validString {
		return "", sceneScopeQuestion
	}
	var parts []string
	for _, x := range strings.Split(exceptArg, ",") {
		if w := lightingName(x); w != "" {
			if len(called(w)) != 1 {
				return "", sceneScopeQuestion
			}
			parts = append(parts, w)
		}
	}
	return strings.Join(parts, ", "), ""
}

type lightingRole struct {
	id, room string
	light    bool
}

func lightingName(s string) string {
	return strings.TrimPrefix(strings.Join(tokens(s), " "), "the ")
}

func roleNamed(words, id, name string, aliases []string) bool {
	return lightingName(id) == words || lightingName(name) == words ||
		slices.ContainsFunc(aliases, func(alias string) bool { return lightingName(alias) == words })
}

func lightingRoom(home *semhome.Map, words string) (roomID string, ambiguous bool) {
	for id, room := range home.Rooms {
		if roleNamed(words, id, room.Name, room.Words) {
			if roomID != "" {
				return "", true
			}
			roomID = id
		}
	}
	return roomID, false
}

func resolveLightingRole(home *semhome.Map, label string) lightingRole {
	words := lightingName(label)
	if home == nil || words == "" {
		return lightingRole{}
	}
	room, ambiguous := lightingRoom(home, words)
	if ambiguous {
		return lightingRole{}
	}
	role := lightingRole{id: room, room: room}
	for id, light := range home.Lights {
		if roleNamed(words, id, "", light.Words) {
			if role.id != "" {
				return lightingRole{}
			}
			role = lightingRole{id: id, room: light.Room, light: true}
		}
	}
	if role.id != "" {
		return role
	}
	// A plural identifies the room. A singular needs one light in that room
	// unless a specific alias above already identified it.
	roomName, plural := strings.CutSuffix(words, " lights")
	if !plural {
		var singular bool
		roomName, singular = strings.CutSuffix(words, " light")
		if !singular {
			return lightingRole{}
		}
	}
	room, _ = lightingRoom(home, roomName)
	if room == "" || plural {
		return lightingRole{id: room, room: room}
	}
	for id, light := range home.Lights {
		if light.Room == room {
			if role.id != "" {
				return lightingRole{}
			}
			role = lightingRole{id: id, room: room, light: true}
		}
	}
	return role
}
