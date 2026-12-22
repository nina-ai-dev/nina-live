package stage

import (
	"context"
	"fmt"
	"strings"

	nlog "github.com/nina-ai-dev/nina-core/log"
	"github.com/nina-ai-dev/nina-core/tasks"
	registry "github.com/nina-ai-dev/nina-live/plugin"
)

// Tool: her screen's stage (nina-kiosk ha-ui: the Videos and Photos cards fly out large): the videos
// (her playlist; a search's videos, from any channel; one of her playlists by name; a public one),
// the photos (an album by name), or close. What it found goes to her screens as a "stage" event
// (videos: the ids, in order, ⏮ ⏭ between them; playlist: an id; album: a name).
//
// albums lists the Google Photos albums there are (nil: not checked): an album asked for by name is
// looked up first, so she knows when it is not there (the screen alone had said "no album").
// Steps: a stage event's field, whether what it puts on the stage is gone through with next and previous (videos,
// photos: true; the forecast graph, a close: false). A step on what is shown (next, pause, full…) has none: what is
// shown stays.
const Steps = "steps"

func Tool(yt registry.Videos, albums func(context.Context) ([]string, error), stage func(map[string]any)) tasks.Tool {
	return tasks.Tool{Name: "screen", Domain: "screen", Shows: true,
		Description: "Show something large on Nina's screen, over its right side, until it is closed: videos (her own playlist; " +
			"or a YouTube search, from any channel: query; or a playlist by its name: playlist), photos (the gallery, or an album " +
			"by its name: album), the weather forecast as a graph (weather: whenever the person asks about the weather or the " +
			"forecast, show it while you answer), or close what is shown; while something is shown: next, previous, pause or play " +
			"on it (the next video or photo: next), full to fill the whole screen with it, window to put it back " +
			"in its card. Videos and photos only when the person asks to see them.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"show": map[string]any{"type": "string", "enum": []any{"videos", "photos", "weather", "close", "next", "previous", "pause", "play", "full", "window"},
				"description": "videos, photos, weather, close; or next, previous, pause, play on what is shown; full: what is shown over the whole screen, window: back to its card"},
			"query":    map[string]any{"type": "string", "description": "videos: what to search YouTube for (a topic, a channel, a song)"},
			"playlist": map[string]any{"type": "string", "description": "videos: a playlist's name (hers, or a public one)"},
			"album":    map[string]any{"type": "string", "description": "photos: an album's name"},
		}, "required": []any{"show"}},
		Call: func(ctx context.Context, a map[string]any) (string, string) {
			str := func(k string) string { s, _ := a[k].(string); return strings.TrimSpace(s) }
			switch str("show") {
			case "close":
				stage(map[string]any{"show": "close", Steps: false})
				return "done", "closed"
			case "weather": // her forecast graph on her screens (the user, 2026-11-29: asking is the only way to see it)
				stage(map[string]any{"show": "weather", Steps: false})
				return "done", "the forecast graph is on the screen; say the weather in a few words"
			case "next", "previous", "pause", "play", "full", "window": // on what the stage shows (its ⏭ ⏮ ⏸ ▶ ⤢)
				stage(map[string]any{"show": str("show")})
				return "done", map[string]string{"next": "the next one is on the screen", "previous": "the previous one is on the screen",
					"pause": "paused", "play": "playing", "full": "it fills the screen now", "window": "back in its card"}[str("show")]
			case "photos":
				ev := map[string]any{"show": "photos", Steps: true}
				al := str("album")
				if al != "" && albums != nil {
					have, err := albums(ctx)
					switch {
					case err != nil: // not known: the screen looks for it, and says when it is not there
					case FindAlbum(have, al) == "":
						if len(have) == 0 {
							return "done", "there is no album " + al + ": Google Photos has none you can show (you see only the albums you made yourself); nothing was opened"
						}
						return "done", "there is no album " + al + "; the albums there are: " + strings.Join(have, ", ") + "; nothing was opened"
					default:
						al = FindAlbum(have, al)
					}
				}
				if al != "" {
					ev["album"] = al
				}
				stage(ev)
				return "done", "the photos are on the screen" + map[bool]string{true: " (the album " + al + ")", false: ""}[al != ""] +
					"; the person can close them with ✕"
			case "videos":
				ev := map[string]any{"show": "videos", Steps: true}
				what := "her playlist"
				if yt == nil && (str("query") != "" || str("playlist") != "") {
					return "error", "no videos here: the Google plugin (its YouTube) is not on this machine"
				}
				switch {
				case str("query") != "":
					vs, err := yt.Search(ctx, str("query"), 10)
					if err != nil {
						nlog.ReportDiagnostic(ctx, "media", "search videos", err.Error())
						return "error", "I couldn't search for videos."
					}
					if len(vs) == 0 {
						return "done", "no video found for " + str("query")
					}
					var ids []string
					for _, v := range vs {
						ids = append(ids, v.ID)
					}
					ev["videos"], ev["title"] = ids, str("query")
					what = fmt.Sprintf("%q by %s (%d found for %q; next and previous go through them)", vs[0].Title, vs[0].Channel, len(vs), str("query"))
				case str("playlist") != "":
					id, title, err := yt.Playlist(ctx, str("playlist"))
					if err != nil {
						nlog.ReportDiagnostic(ctx, "media", "open playlist", err.Error())
						return "error", "I couldn't open that playlist."
					}
					ev["playlist"], ev["title"] = id, title
					what = "the playlist " + title
				}
				stage(ev)
				return "done", "on the screen: " + what + "; the person can close it with ✕"
			}
			return "error", "show: videos, photos, weather or close"
		}}
}

// albumKey: an album's name as said ("Nina's Gallery", "ninas gallery") and as titled match.
func albumKey(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch r {
		case '\'', '’', '‘', '`':
			return -1
		}
		return r
	}, strings.ToLower(s))), " ")
}

// FindAlbum: the album's own title for a name said, or "".
func FindAlbum(albums []string, said string) string {
	k := albumKey(said)
	for _, a := range albums {
		if albumKey(a) == k {
			return a
		}
	}
	for _, a := range albums { // "the gallery" for "Nina's gallery": one album containing what was said
		if k != "" && strings.Contains(albumKey(a), k) {
			return a
		}
	}
	return ""
}
