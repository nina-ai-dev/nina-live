package core

// Memory and recall as the voice's tools (the user, 2026-11-29: what the semantic world can answer, linked to her
// tools; "the last music playing and other preferences"). The world keeps the person's taste (semworld.Taste: the
// items the domains offer and the evidence about them, kept, skipped, said); the log keeps what played (stream
// music, kind tuned) and what was said (the episodes). Until now only the hosts read the taste, inside their rules
// (favourite(O), mood_pick), and recall was the task runner's alone: the voice could neither say what played last
// nor what the person likes, nor learn a "I love this station" said to her.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/nina-ai-dev/nina-live/dialoguegate"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/nina-ai-dev/nina-live/taste"
)

// Earlier is her memory for a task (its TransformContext, tasks.Mechanisms.Recall): the episodes its words find
// (what the person said, what she answered, what she was asked to keep, what played), none at or after before, the
// best matches first, each once, at most five, each at most a few lines (the memory subject s-556bc2b6, step 1).
func (k *Core) Earlier(ctx context.Context, words string, before float64) []string {
	if k.Log == nil {
		return nil
	}
	// a goal's "it" while something is before them is that thing (attention.go): her task's whom is her host's to
	// fill, and an earlier turn would give it a name instead (Pascal, 2026-12-13: "send it the message" after a touch on
	// a contact; her task looked up a name said to her minutes before, from these lines)
	if _, ok := k.Pointing(); ok && bareIt.MatchString(words) {
		return nil
	}
	q := ftsQuery(words)
	if q == "" {
		return nil
	}
	eps, err := k.Log.Recall(ctx, q, 20)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, e := range eps {
		// an address is never taken from her memory: whom is the task's own words, and the person's book (Pascal,
		// 2026-12-13: a goal with a contact's exact address was invited at a misheard one found in five earlier turns)
		t := anAddress.ReplaceAllString(strings.Join(strings.Fields(e.Text), " "), "<an address>")
		if e.At >= before || t == "" || seen[strings.ToLower(t)] {
			continue
		}
		seen[strings.ToLower(t)] = true
		if r := []rune(t); len(r) > 240 {
			t = string(r[:240]) + "…"
		}
		out = append(out, time.Unix(int64(e.At), 0).Format("Mon 2 Jan 15:04")+" · "+episodeKind(e.Kind)+" · "+t)
		if len(out) == 5 {
			break
		}
	}
	return out
}

var bareIt = regexp.MustCompile(`(?i)\bit\b`)

var anAddress = regexp.MustCompile(`[\p{L}\p{N}._%+-]+@[\p{L}\p{N}-]+(\.[\p{L}\p{N}-]+)+`)

// episodeKind: an episode's stream and kind in her words.
func episodeKind(k string) string {
	switch k {
	case "dialog.heard", "dialog.turn":
		return "the person said"
	case "dialog.typed":
		return "the person wrote"
	case "dialog.reply_done":
		return "I said"
	case "memory.fact":
		return "I was asked to keep"
	case "music.tuned":
		return "played"
	}
	return k
}

// played is one tuned event of the music's stream.
type played struct {
	At    float64
	Event music.Event
}

// lastPlayed: the stations the music's log tuned, the latest first, each once (at most N).
func lastPlayed(ctx context.Context, L *nlog.Log, n int) []played {
	var all []played
	_ = L.Read(ctx, 0, func(e nlog.Event) error {
		if e.Kind != "tuned" {
			return nil
		}
		var m music.Event
		if json.Unmarshal(e.Data, &m) == nil && m.Station.URL != "" {
			all = append(all, played{At: e.At, Event: m})
		}
		return nil
	}, "music")
	seen := map[string]bool{}
	var out []played
	for i := len(all) - 1; i >= 0 && len(out) < n; i-- {
		id := all[i].Event.Station.ID()
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, all[i])
	}
	return out
}

// stationLine: a station as she says it (its name, the genre, the person's words).
func stationLine(st music.Station, genre, words string) string {
	s := st.Name
	if s == "" {
		s = "a station"
	}
	var about []string
	if genre != "" {
		about = append(about, genre)
	}
	if words != "" && !strings.EqualFold(words, genre) {
		about = append(about, fmt.Sprintf("asked for as %q", words))
	}
	if len(about) > 0 {
		s += " (" + strings.Join(about, ", ") + ")"
	}
	return s
}

// when: a time as she says it, relative to NOW.
func when(at float64, now time.Time) string {
	t := time.Unix(int64(at), 0).In(now.Location())
	switch d := now.Sub(t); {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d minutes ago", int(d.Minutes()))
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
		return "today at " + t.Format("15:04")
	case now.Sub(t) < 7*24*time.Hour:
		return t.Format("Monday 15:04")
	}
	return t.Format("2 January 15:04")
}

// lastText is LAST's answer: what plays now, and what played before.
func lastText(ps []played, now time.Time, playing *played) string {
	var b strings.Builder
	if playing != nil {
		fmt.Fprintf(&b, "Playing now: %s.\n", stationLine(playing.Event.Station, playing.Event.Genre, playing.Event.Words))
	}
	n := 0
	for _, p := range ps {
		if playing != nil && p.Event.Station.ID() == playing.Event.Station.ID() {
			continue
		}
		if n == 0 {
			b.WriteString("Played before, the latest first:\n")
		}
		fmt.Fprintf(&b, "- %s: %s\n", when(p.At, now), stationLine(p.Event.Station, p.Event.Genre, p.Event.Words))
		n++
	}
	if b.Len() == 0 {
		return "Nothing has played yet: no music in my memory."
	}
	return strings.TrimSpace(b.String())
}

// likesText is LIKES's answer: the items the person likes (belief over a half) and dislikes, with the evidence.
func likesText(rs []taste.Ranked, noun string) string {
	var likes, dislikes, mixed []string
	for _, r := range rs {
		name := r.Item.Name
		if name == "" {
			name = r.Item.ID
		}
		if len(r.Item.Tags) > 0 {
			name += " (" + strings.Join(r.Item.Tags, ", ") + ")"
		}
		line := fmt.Sprintf("%s: %.0f%% sure, from %d %s", name, r.P*100, r.N, plural(r.N, "time", "times"))
		switch {
		case r.P >= 0.55:
			likes = append(likes, line)
		case r.P <= 0.45:
			dislikes = append(dislikes, line)
		default:
			mixed = append(mixed, line)
		}
	}
	if len(likes)+len(dislikes) == 0 && len(mixed) == 0 {
		return fmt.Sprintf("I have not learned which %s the person likes yet (I learn from what they keep on, skip, or tell me they love).", noun)
	}
	var b strings.Builder
	if len(likes) > 0 {
		fmt.Fprintf(&b, "Liked %s, the most first:\n- %s\n", noun, strings.Join(likes, "\n- "))
	}
	if len(dislikes) > 0 {
		fmt.Fprintf(&b, "Not liked (skipped, or said so):\n- %s\n", strings.Join(dislikes, "\n- "))
	}
	if len(mixed) > 0 {
		fmt.Fprintf(&b, "Unsure (kept and skipped as often):\n- %s\n", strings.Join(mixed, "\n- "))
	}
	return strings.TrimSpace(b.String())
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// MemoryTool reads music history and learned tastes and writes explicitly requested memories.
func (k *Core) MemoryTool() tasks.Tool { return k.memoryTool(false) }

// MemoryReadTool exposes the same reads to tasks without granting write access.
func (k *Core) MemoryReadTool() tasks.Tool { return k.memoryTool(true) }

func (k *Core) memoryTool(readOnly bool) tasks.Tool {
	tool := tasks.Tool{Name: "memory", Domain: "memory",
		Description: "What you remember of the person's taste and of the music (her semantic world's taste, kept across " +
			"restarts). LAST: what is playing and what played before, the latest first (\"what was I listening to?\", " +
			"\"what was that station?\"). LIKES: what the person likes and dislikes, learned from what they kept on, skipped " +
			"or told you (kind music: stations; kind light: the light colours). TELL: the person says they love (liked " +
			"true) or dislike (liked false) the music playing now (\"I love this station\"). To play the same again, the " +
			"music card's AGAIN. KEEP: a fact the person asks you to remember (\"remember that my sister's birthday is " +
			"on March 3rd\", \"remember that the spare key is under the blue pot\", \"keep in mind that Ana prefers tea\", a habit, of the person or of someone they know): kept in your memory for recall; " +
			"not who somebody is (home_told), nor a reminder at a time (timers) nor one for the next conversation (keep_in_mind). FORGET: find and remove a single saved fact when the person asks. " +
			"A question about what you were told to remember (\"what does Ana like to drink?\"): KEEP with act question gives " +
			"the notes kept about it. For what was said before, recall.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"ask":   map[string]any{"type": "string", "enum": []any{"LAST", "LIKES", "TELL", "KEEP", "FORGET"}},
			"fact":  map[string]any{"type": "string", "description": "KEEP: the fact supported by the person's words. FORGET: optional words identifying the saved fact."},
			"kind":  map[string]any{"type": "string", "enum": []any{"music", "light"}, "description": "LIKES: what of (default music)"},
			"liked": map[string]any{"type": "boolean", "description": "TELL: true, they love it; false, they dislike it"},
			"playing": map[string]any{"type": "boolean", "description": "TELL, required: true when what they love or dislike is " +
				"the music playing now (\"this\", \"it\", \"this station\", \"this song\"); false when they name something " +
				"else (an artist, a song, a genre or a station that is not the one playing: \"I love Nina Simone\" while " +
				"a classical station plays)"}},
			"required": []any{"ask"}},
		Call: func(ctx context.Context, a map[string]any) (string, string) {
			ask, _ := a["ask"].(string)
			now := time.Unix(0, int64(k.Cfg.Now()*1e9))
			switch strings.ToUpper(ask) {
			case "LAST":
				var cur *played
				if k.Music != nil {
					if st, g, w, ok := k.Music.Playing(); ok {
						cur = &played{Event: music.Event{Station: st, Genre: g, Words: w}}
					}
				}
				return "done", lastText(lastPlayed(ctx, k.Log, 5), now, cur)
			case "LIKES":
				if k.Taste == nil || k.Taste.Home == nil {
					return "error", "no world: no taste kept"
				}
				kind, noun := "station", "stations"
				if a["kind"] == "light" {
					kind, noun = "colour", "light colours"
				}
				c := sw.Context{Part: taste.Part(now)}
				if k.Music != nil {
					c = k.Music.Context()
				}
				return "done", likesText(k.Taste.Top(kind, c), noun)
			case "TELL":
				if readOnly || dialoguegate.PersonWords(ctx) == "" {
					return "refused", "Tell me your preference in this conversation."
				}
				if k.Music == nil || k.Taste == nil || k.Taste.Home == nil {
					return "refused", "no music here"
				}
				st, _, _, ok := k.Music.Playing()
				if !ok {
					return "refused", "nothing is playing now: tell me while it plays"
				}
				liked, stated := a["liked"].(bool)
				if !stated {
					return "refused", "Tell me whether you like what is playing before I record a preference."
				}
				// what they like must be what plays: a liking of something else ("I love Nina Simone" while a classical
				// station plays) would be noted of the station (voice-explore, book 1 ch. III, 2026-12-18)
				if this, said := a["playing"].(bool); !said || !this {
					return "refused", fmt.Sprintf("Nothing was noted: what they spoke of is not what is playing (%s), or you did "+
						"not say whether it is. Never say it was noted. If they want it, play it; they can tell you they like it while it plays.",
						stationLine(st, "", ""))
				}
				d := -2.0
				if liked {
					d = 2
				}
				noted, refusal := k.judgeNote(ctx, "memory_tell", "note") // her agency: does the turn ask her to note it
				if refusal != "" {
					return "refused", "Tell me your preference in this conversation."
				}
				k.Taste.Prefer(st.ID(), k.Music.Context(), d)
				k.Music.Told()
				noted(true)
				if liked {
					return "done", fmt.Sprintf("Noted: the person loves %s; I'll choose it more.", stationLine(st, "", ""))
				}
				return "done", fmt.Sprintf("Noted: the person does not like %s; I'll choose it less.", stationLine(st, "", ""))
			case "KEEP", "FORGET":
				if dialoguegate.Force(ctx) == dialoguegate.Question { // asked about, not asked to keep: what is kept
					return k.keptAbout(ctx)
				}
				if readOnly {
					return "refused", "Ask me directly to change a saved note."
				}
				source := dialoguegate.PersonWords(ctx)
				fact, _ := a["fact"].(string)
				fact = strings.TrimSpace(fact)
				if strings.EqualFold(ask, "KEEP") {
					if source == "" || !nlog.FactSupported(fact, source) {
						return "refused", "Tell me what you want me to remember."
					}
					noted, refusal := k.judgeNote(ctx, "memory_keep", "note")
					if refusal != "" {
						return "refused", "Tell me what you want me to remember."
					}
					if err := k.Log.RememberFact(k.Cfg.Now(), fact, source); err != nil {
						noted(false)
						return "error", "I couldn't save that note."
					}
					noted(true)
					return "done", fmt.Sprintf("Kept in my memory: %q (recall finds it).", fact)
				}
				if source == "" || fact != "" && !nlog.FactSupported(fact, source) {
					return "refused", "Tell me which saved note you want me to forget."
				}
				kept, err := k.Log.FactsLike(source, fact) // a note kept before, taken back: the request to forget it
				if err != nil {
					return "error", "I couldn't look through my saved notes."
				}
				ended, refusal := k.judgeNote(dialoguegate.TakenBack(ctx, len(kept) > 0), "memory_forget", "end")
				if refusal != "" {
					return "refused", "Tell me which saved note you want me to forget."
				}
				matches, err := k.Log.ForgetFact(source, fact)
				ended(err == nil && len(matches) == 1)
				if err != nil {
					return "error", "I couldn't remove that saved note."
				}
				switch len(matches) {
				case 0: // the notes near it, for her to ask which is meant: never one forgotten on a guess
					near, _ := k.Log.FactsAbout(fact + " " + source)
					if len(near) == 0 {
						return "refused", "I have no saved note like that."
					}
					return "refused", "No saved note says exactly that. These are near it:\n- " + strings.Join(near, "\n- ") +
						"\nAsk the person which one they mean, if any; on their answer call FORGET with that note's words."
				case 1:
					return "done", fmt.Sprintf("I forgot the saved note: %q.", matches[0])
				default:
					return "refused", "Which note should I forget?\n- " + strings.Join(matches, "\n- ")
				}
			}
			return "error", "Use LAST, LIKES, TELL, KEEP or FORGET."
		}}
	if readOnly {
		tool.Description = "Read Nina's learned tastes (LIKES) or what played (LAST). Use recall to find saved notes."
		props := tool.Parameters["properties"].(map[string]any)
		props["ask"] = map[string]any{"type": "string", "enum": []any{"LAST", "LIKES"}}
		delete(props, "liked")
		delete(props, "fact")
	}
	return tool
}

// judgeNote: whether her agency takes the turn as asking her to note what the person stated, or end a note of it
// (adhoc-to-rules A10): deed note (KEEP, TELL) or end (FORGET) on a statement (activity: applies(note, statement),
// applies(end, statement)), asked with the turn's force as a plugin's deed is: a request asks; a statement is heeded
// for note and leaves the rest; a question, a supposition, a withdrawal leave it. No director to ask: nothing is
// written. → done (what became of it), or the refusal.
func (k *Core) judgeNote(ctx context.Context, tool, deed string) (func(ok bool), string) {
	if k.gate == nil || k.Home == nil {
		return nil, "her rules cannot be asked now"
	}
	return k.judgeDeed(ctx, "memory", tool, deed, "statement", dialoguegate.SaidOf(ctx), false)
}

// stop words: what an FTS query of the person's question would match everywhere.
var stop = map[string]bool{"the": true, "and": true, "what": true, "did": true, "you": true, "was": true, "were": true,
	"tell": true, "told": true, "about": true, "that": true, "this": true, "with": true, "for": true, "have": true,
	"had": true, "said": true, "say": true, "ask": true, "asked": true, "nina": true, "when": true, "who": true, "how": true,
	"remember": true, "please": true, "can": true, "could": true, "from": true, "your": true, "are": true, "is": true}

// ftsQuery: the words of Q as an FTS5 query (each word quoted, any of them), without the punctuation FTS5 would read
// as its own syntax ("what's" was an error) and without the words every turn has. "" when no word is left.
func ftsQuery(q string) string {
	var ws []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) < 3 || stop[w] || seen[w] {
			continue
		}
		seen[w] = true
		ws = append(ws, `"`+w+`"`)
	}
	return strings.Join(ws, " OR ")
}

// playedEpisode: a tuned station as an episode's text (recall finds what played as it finds what was said).
func playedEpisode(e music.Event) string {
	return "played " + stationLine(e.Station, e.Genre, e.Words)
}

// keptAbout: a question to her memory's keeping answered from her kept notes that touch it, never a refusal with
// nothing to say (nina-controller, Pocket 191: "What does Ana766 like to drink?" came as KEEP, was refused, and she
// said "I remember Ana766 prefers tea", a name never kept, from other names' notes).
func (k *Core) keptAbout(ctx context.Context) (string, string) {
	if k.Log == nil {
		return "error", "no memory here"
	}
	notes, err := k.Log.FactsAbout(dialoguegate.PersonWords(ctx))
	if err != nil {
		return "error", "I couldn't look through my saved notes."
	}
	if len(notes) == 0 {
		return "done", "Nothing is kept in your memory about that. Say you do not know; never guess, and never say you remember it."
	}
	return "done", "Kept in your memory, the notes that touch the question:\n- " + strings.Join(notes, "\n- ") +
		"\nAnswer from these alone: a note about someone else is not about them. If none answers it, say you do not know."
}
