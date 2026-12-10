package app

import (
	"fmt"
	"strings"

	"github.com/nina-ai-dev/nina-live/setup"
)

// Her Gemini keys (PROTOTYPE, s-5621d2ba "gemini-without-paste"): two files, made by her setup in two of the person's
// own Google Cloud projects so her voice and her tasks have separate quotas: the voice's (the dialogue's key:, e.g.
// ~/.config/fsttm/gemini.key) and her tasks' (tasks.key where her tasks use Google, and search.key, the narration's
// google_key, a Google fallback's: e.g. ~/.config/fsttm/gemini-tasks.key). A desktop has one key, named by all of
// them: nothing changes for it. Where one of the two files is missing, what names it takes the other (as before: one
// key for everything). Where neither has a key, she starts in her setup mode: her panel and her guided setup only.
// Her voice is optional: her tasks' key alone (the person did not want her voice, so her setup made no voice project)
// starts her whole with her microphone off (voiceOff); typed words still reach her on that key.

// geminiRefs are the places of her config that name a Gemini key's file (pointers: a missing one is replaced).
func geminiRefs(c *Config) []*string {
	var out []*string
	if c.Tasks.Provider == "google" && c.Tasks.Key != "" {
		out = append(out, &c.Tasks.Key)
	}
	for i := range c.Tasks.Fallback {
		if c.Tasks.Fallback[i].Provider == "google" && c.Tasks.Fallback[i].Key != "" {
			out = append(out, &c.Tasks.Fallback[i].Key)
		}
	}
	if c.Search.Key != "" {
		out = append(out, &c.Search.Key)
	}
	if c.Narration.GoogleKey != "" {
		out = append(out, &c.Narration.GoogleKey)
	}
	return out
}

// hasKey: the file holds a key
func hasKey(path string) bool { return path != "" && setup.ReadKey(path) != "" }

// tasksKeyFile is her tasks' Gemini key's file as her config names it ("": her config names none apart from the
// voice's, or the same file: one key for both).
func tasksKeyFile(c Config, voiceKey string) string {
	for _, p := range geminiRefs(&c) {
		if *p != voiceKey && expand(*p) != expand(voiceKey) {
			return *p
		}
	}
	return ""
}

// resolveGeminiKeys puts, wherever her config names a Gemini key file that has no key, the file of the other key
// that has one (the voice's for her tasks, her tasks' for her voice): voiceKey is the dialogue's key: (changed when
// the voice's file has none). live: her voice is a Gemini Live model (not a text mind's provider:model). setupOnly:
// she has no Gemini key at all, and her voice needs one: her setup mode. voiceOff: her voice's own file has no key and
// her tasks' has (her voice not wanted): she starts whole, her microphone off.
func resolveGeminiKeys(c *Config, voiceKey *string, live bool) (setupOnly, voiceOff bool) {
	refs := geminiRefs(c)
	other := ""
	if hasKey(*voiceKey) {
		other = *voiceKey
	}
	for _, p := range refs {
		if other == "" && hasKey(*p) {
			other = *p
		}
	}
	if other == "" {
		return live, false
	}
	if *voiceKey != "" && !hasKey(*voiceKey) {
		*voiceKey, voiceOff = other, live
	}
	voice := *voiceKey
	for _, p := range refs {
		if !hasKey(*p) {
			if voice != "" && hasKey(voice) {
				*p = voice
			} else {
				*p = other
			}
		}
	}
	return false, voiceOff
}

// setupOnlyConfig is her config in her setup mode: no tasks, no web search, no narration (each would need the key she
// has not got yet); her panel and her guided setup stay, so the person sees her narrated setup at once.
func setupOnlyConfig(c *Config) {
	c.Tasks.Enabled = false
	c.Search.Enabled = false
	c.Narration.Enabled = false
}

// liveVoice: the dialogue's mind is a Gemini Live model (a text mind is PROVIDER:MODEL)
func liveVoice(mind string) bool { return !strings.Contains(mind, ":") }

// unreachableWords: her words when her mind cannot be reached (dialogue.Unreachable), from what she knows at that
// moment: her voice's key file has no key (her setup mode), and where her setup asks for it (its guide open on her
// screens: that integration and step; else her settings' setup). A key there: "" (the network's, her own sentence).
// (nina-controller, 2026-12-10: a line typed to her in setup mode got an empty reply.)
func unreachableWords(voiceKey string, setupOf func() *setup.Setup) func(error) string {
	return func(error) string {
		if hasKey(voiceKey) {
			return ""
		}
		where := "My setup, in my settings on this screen, asks for it."
		if st := setupOf(); st != nil {
			if in, n, ok := st.Current(); ok && n >= 0 && n < len(in.Steps) {
				where = fmt.Sprintf("My setup is open on this screen, at %s: %s.", in.Title, in.Steps[n].Title)
			}
		}
		return "I can't answer yet: there is no Gemini key here, and I need one to think and to speak. " + where
	}
}
