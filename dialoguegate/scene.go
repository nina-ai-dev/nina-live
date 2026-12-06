package dialoguegate

import (
	"context"
	"regexp"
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

// These expressions find qualifiers in otherwise unrestricted scene requests. The current
// scene model represents one lighting exception and has no slot for conditions or timing.
var (
	sceneCondition = regexp.MustCompile(`\b(?:if|unless|provided that|only when|as long as|once|until|after|when|dacă|până când|wenn|falls|sofern|à condition que|sauf si|si solo|a menos que)\b`)
	sceneException = regexp.MustCompile(`\b(?:except(?: for)?|apart from|other than|excluding|without|but|don't (?:turn|switch)|sauf|mais|außer|aber|excepto|salvo|pero|în afară de|cu excepția|dar)\b`)
	keepLight      = regexp.MustCompile(`\b(keep|leave)\b.+\b(?:on|lit|bright|alone|untouched|unchanged|as they are|as it is)\b`)
	lightingLead   = regexp.MustCompile(`^(?:(?:please|do not turn off|don't turn off|leave|keep|the|of|for) )+`)
	lightingTail   = regexp.MustCompile(`(?: (?:on|bright|lit|alone|untouched|as it is|as they are|for me|please))+$`)
)

const sceneScopeQuestion = "Which room or light should I leave as it is when I apply the scene?"

// CheckSceneSweep returns the scene exception role authorized by the original turn, or a
// clarification. This gate applies to model tool calls, including attended calls.
func CheckSceneSweep(ctx context.Context, args map[string]any, home *semhome.Map) (role, refusal string) {
	switch str(args["intent"]) {
	case "HOME", "MOOD":
		return "", ""
	case "NIGHT", "AWAY":
	default:
		// The generic act "scene" can be mapped to the first sweep by the intent mapper.
		return "", "Which scene do you want to apply?"
	}
	source, _ := ctx.Value(personWordsKey{}).(string)
	words := strings.Join(tokens(strings.ReplaceAll(source, "’", "'")), " ")
	if words == "" || strings.HasSuffix(strings.TrimSpace(source), "?") && strings.HasPrefix(words, "should i ") {
		return "", "Do you want me to apply this scene to the whole home?"
	}
	if sceneCondition.MatchString(words) {
		return "", "Which scene should I apply once the condition is confirmed?"
	}
	exceptArg, validString := args["except"].(string)
	if args["except"] != nil && !validString {
		return "", sceneScopeQuestion
	}
	hasExcept := strings.TrimSpace(exceptArg) != ""
	marker := sceneException.FindStringIndex(words)
	if marker == nil {
		if keep := keepLight.FindStringSubmatchIndex(words); keep != nil {
			marker = keep[2:4]
		}
	}
	if marker == nil && !hasExcept {
		return "", ""
	}
	if marker != nil && hasExcept {
		clause := strings.TrimSpace(words[marker[1]:])
		clause = lightingLead.ReplaceAllString(clause, "")
		clause = lightingTail.ReplaceAllString(clause, "")
		sourceRole := resolveLightingRole(home, clause)
		proposedRole := resolveLightingRole(home, exceptArg)
		if sourceRole.agreesWith(proposedRole) {
			// A room and one of its lights can refer to the same part of the home.
			// The original turn still decides whether one light or the room is preserved.
			return sourceRole.id, ""
		}
	}
	return "", sceneScopeQuestion
}

type lightingRole struct {
	id, room string
	light    bool
}

func (r lightingRole) agreesWith(other lightingRole) bool {
	if r.id == "" || other.id == "" {
		return false
	}
	if r.light == other.light {
		return r.id == other.id
	}
	return r.room != "" && r.room == other.room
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
