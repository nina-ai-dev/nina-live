package app

import (
	"sort"
	"strings"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"gopkg.in/yaml.v3"
)

// What of her voice is hers, stated by her as fsttm-live's host (fsttm-live-generic, s-4d886427, phase B): fsttm-live
// is a generic voice and keeps no Nina noun, so her event kinds, the lines its engine tells her voice model, her name,
// her panel's title and cookie and her text mind's key file are given here. Each is applied only where her dialogue's
// config leaves it unset: a machine's own dialogue.yaml (written at her first start, never overwritten) keeps its say.
// The values are what fsttm-live gave by default before: nothing she does changes.

// herKinds: her events the panel's pages act on (the web plugin's flags: shown to the pages, kept for a page loading
// now, among the recent ones, with the conversation). Her emit sites are unchanged; only the panel learns them from her.
var herKinds = map[string]dialogue.Kind{
	"album_photos":   {Shown: true},                             // an album's photos for the slideshow (photos)
	"choices":        {Shown: true},                             // her which-one card (core/which.go)
	"confirm":        {Shown: true},                             // her yes-or-no card before a held call (core/confirm.go)
	"contact":        {Shown: true},                             // one People entry read again by its id
	"contacts":       {Shown: true},                             // a find's People entries
	"narration":      {Shown: true, Sticky: true},               // her narration's last chain, for its card
	"notes":          {Shown: true},                             // the Agenda card's Keep panel
	"persona":        {Shown: true, Sticky: true, Recent: true}, // who is here
	"personas":       {Shown: true, Sticky: true},               // who can be here, each one's voice and temperament
	"photos_pick":    {Shown: true},                             // the Photos Picker's QR
	"presence":       {Shown: true, Recent: true},               // the radar's reading (cmd/nina-radard)
	"settings":       {Shown: true, Sticky: true},               // her settings' tree
	"setup_say":      {Shown: true},                             // her guided setup's narration, said by the page's browser
	"stage":          {Shown: true},                             // her stage
	"surprises":      {Shown: true, Sticky: true, Recent: true}, // her surprises
	"tasks":          {Shown: true},                             // the Agenda card's Tasks panel
	"view":           {Shown: true, Sticky: true},               // her context lines: her screens' domain cards
	"wa_asked":       {Shown: true},                             // WhatsApp's events, read bare by her pages
	"wa_error":       {Shown: true},
	"wa_message":     {Shown: true},
	"wa_status":      {Shown: true},
	"wa_throttled":   {Shown: true},
	"weather_series": {Shown: true},               // the weather card's series
	"whatsapp":       {Shown: true, Sticky: true}, // the shown groups' recent messages (her card)
}

// herName: the name she answers to before her persona is applied (SetPersona then gives the one here).
const herName = "Nina"

// herCookie, herTitle: her panel's (a signed-in panel stays signed in: the cookie's name is the one it always had).
const herCookie, herTitle = "nina_panel", "Nina"

// herMindKey: her OpenRouter text mind's key file (KEY or OPENROUTER_API_KEY=…); a google: mind uses her AI Studio key.
const herMindKey = "~/.config/nina/openrouter.env"

// herVoice applies what is hers to her dialogue's config, where it leaves it unset.
func herVoice(dcfg *dialogue.Config) {
	if len(dcfg.Dialog.Names) == 0 {
		dcfg.Dialog.Names = []string{herName}
	}
	w := &dcfg.Dialog.Words
	for _, f := range []struct {
		at   *string
		said string
	}{
		{&w.Woken, "(You were asleep; the person has just called your name to wake you. Say in a word or two that you are listening.)\n"},
		{&w.Named, "(The person has just called your name. Say in a word or two that you are listening.)\n"},
		{&w.Unclear, "(The person spoke to you, but their words could not be made out. Ask them, in a few words, to say it again.)\n"},
		{&w.Continued, "(The person asked for what was playing to continue: it was resumed, if anything was playing, and you sleep.)"},
		{&w.ToolSilent, "(You did that with your tool but said nothing. Tell the person, in a few words, what you did.)\n"},
		{&w.ProgramOn, "(The radio or a video is playing with its sound: after each reply you sleep, and the person must say " +
			"your name to speak to you again. While it plays, do not end a reply with a question: say what you did, briefly.)"},
		{&w.ProgramOff, "(Nothing plays with its sound any more: the person can answer you without your name again.)"},
		{&w.StopTail, ", stop the radio."},
		{&w.ReadAloud, "You explained to the person, aloud, just now: "},
		{&w.ReadCut, "Your explanation was cut ({why}) and is on the person's screen, not spoken: "},
		{&w.ReadShown, "Your explanation, shown on the person's screen, not spoken: "},
		{&w.ReadShownSay, "(Your explanation is on the person's screen; it could not be spoken. Say only, in a few words: \"It's on the screen.\")\n"},
	} {
		if strings.TrimSpace(*f.at) == "" {
			*f.at = f.said
		}
	}
	if dcfg.Models.MindKey == "" && strings.HasPrefix(dcfg.Models.Mind, "openrouter:") { // google's: the AI Studio key
		dcfg.Models.MindKey = herMindKey
	}
	if n, ok := dcfg.Plugins["web"]; ok {
		dcfg.Plugins["web"] = withDefaults(n, map[string]string{"cookie": herCookie, "title": herTitle})
	}
}

// withDefaults: a plugin's block with each key it does not set given its value (a block that is not a mapping: as is).
func withDefaults(n yaml.Node, set map[string]string) yaml.Node {
	if n.Kind != yaml.MappingNode {
		return n
	}
	has := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		has[n.Content[i].Value] = true
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := set[k]; !has[k] {
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &yaml.Node{Kind: yaml.ScalarNode, Value: v})
		}
	}
	return n
}
