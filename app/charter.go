package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Her charter, premise-free (subject premises-binding, work 3; design PREMISES-AND-ROLES.md): her core persona and
// voice (prompts/nina.md, voice.md) say who she is anywhere; where a place makes her someone (a house's housekeeper,
// an office's community organizer) they hold a slot, {{premises.<name>}}, which the active binding's charter fills
// (binds: charter:, the plugin's file, e.g. Home Assistant's charter/house.md), and with no binding her own defaults
// (prompts/premises.md). {{premises}} is the place's own line: its rooms, from its map.
//
// A charter fragment is markdown with slots: each runs from its marker, a line "<!-- slot: NAME -->", to the next
// marker or the end (the newline before the next marker is the marker's). An empty slot leaves its line out.

var slotRef = regexp.MustCompile(`\{\{premises\.([a-z_]+)\}\}`)

// charterSlots reads a fragment's slots.
func charterSlots(b []byte) (map[string]string, error) {
	const open, close = "<!-- slot: ", " -->\n"
	s := string(b)
	out := map[string]string{}
	parts := strings.Split(s, "\n"+open)
	if strings.HasPrefix(s, open) {
		parts[0] = strings.TrimPrefix(parts[0], open)
	} else {
		parts = parts[1:] // what comes before the first slot: the fragment's own comment
	}
	for _, p := range parts {
		name, body, ok := strings.Cut(p, close)
		if !ok {
			if n, ok := strings.CutSuffix(strings.TrimRight(p, "\n"), " -->"); ok { // an empty slot at the end
				name, body = n, ""
			} else {
				return nil, fmt.Errorf("a slot marker without its end: %.40q", p)
			}
		}
		name = strings.TrimSpace(name)
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("slot %s twice", name)
		}
		out[name] = strings.TrimSuffix(body, "\n")
	}
	return out, nil
}

// assembleCharter is her charter: persona, a blank line, voice; each {{premises.NAME}} from the binding's slots, else
// the defaults; {{premises}} the place's line. A slot neither has is an error (a charter with a hole says nothing).
func assembleCharter(persona, voice []byte, binding, defaults map[string]string, place string) (string, error) {
	v := strings.ReplaceAll(string(voice), "{{premises}}", place)
	v = strings.ReplaceAll(v, "{{home}}", place) // prompts from before the split (a checkout's own): the same line
	text := string(persona) + "\n\n" + v
	value := func(name string) (string, bool) {
		if v, ok := binding[name]; ok {
			return v, true
		}
		v, ok := defaults[name]
		return v, ok
	}
	for _, m := range slotRef.FindAllStringSubmatch(text, -1) { // an empty slot on a line of its own: the line left out
		if v, ok := value(m[1]); ok && v == "" {
			text = strings.ReplaceAll(text, "\n"+m[0]+"\n", "\n")
		}
	}
	var missing []string
	text = slotRef.ReplaceAllStringFunc(text, func(ref string) string {
		name := slotRef.FindStringSubmatch(ref)[1]
		if v, ok := value(name); ok {
			return v
		}
		missing = append(missing, name)
		return ref
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("charter: no text for %s", strings.Join(missing, ", "))
	}
	return text, nil
}

// charterOf builds her charter from the config's persona and voice, the active binding's charter (path "" none) and
// her defaults beside the persona (premises.md).
func charterOf(personaPath, voicePath, bindingCharter, place string) (string, error) {
	p, err := os.ReadFile(personaPath)
	if err != nil {
		return "", err
	}
	v, err := os.ReadFile(voicePath)
	if err != nil {
		return "", err
	}
	defaults := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(personaPath), "premises.md")); err == nil {
		if defaults, err = charterSlots(b); err != nil {
			return "", fmt.Errorf("premises.md: %w", err)
		}
	}
	binding := map[string]string{}
	if bindingCharter != "" {
		b, err := os.ReadFile(bindingCharter)
		if err != nil {
			return "", err
		}
		if binding, err = charterSlots(b); err != nil {
			return "", fmt.Errorf("%s: %w", bindingCharter, err)
		}
	}
	return assembleCharter(p, v, binding, defaults, place)
}
