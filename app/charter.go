package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Her charter (design: nina-narratives methodology/PREMISES-AND-ROLES.md, "One Nina, many skills"): her core persona
// and voice (personas/nina/persona.md, prompts/voice.md) say who she is anywhere. Their slots, {{premises.<name>}},
// are filled by her own text (prompts/premises.md, the name kept): no place makes her someone, and a plugin that
// brings a skill brings no charter. Its cards slot names every card a skill may give her, and her start leaves out
// those she was not given (cardsHad). Only a plugin from before skill: (binds: charter:, e.g. an office's) still
// fills the slots for its place. {{premises}} is the place's own line: its rooms, from its map.
//
// {{skills}} is her installed plugins' skills (plugin.yaml skills: NAME: {charter: FILE}; the maintainer, 2026-12-05:
// a plugin teaches her skills, Home Assistant its automations; SKILLS-AND-PROVIDERS.md): each skill's lines, in
// any premises, a plugin's skills by name; none: the line left out.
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
func assembleCharter(persona, voice []byte, binding, defaults map[string]string, skills, place string) (string, error) {
	v := strings.ReplaceAll(string(voice), "{{premises}}", place)
	v = strings.ReplaceAll(v, "{{home}}", place) // prompts from before the split (a checkout's own): the same line
	text := string(persona) + "\n\n" + v
	if skills == "" {
		text = strings.ReplaceAll(text, "\n{{skills}}\n", "\n")
	}
	text = strings.ReplaceAll(text, "{{skills}}", skills)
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
// her defaults beside the voice's protocol (premises.md: her character is her persona plugin's, personas/nina).
// have is the tools her voice is given (nil: as written): the cards slot names only those (cardsHad).
func charterOf(personaPath, voicePath, bindingCharter, skills, place string, have map[string]bool) (string, error) {
	p, err := os.ReadFile(personaPath)
	if err != nil {
		return "", err
	}
	return charterWith(p, "Nina", filepath.Dir(voicePath), voicePath, bindingCharter, skills, place, have)
}

// charterWith is charterOf with the character block given (a persona's persona.md: persona-plugin s-76e348cd) and who
// is here (said: {{name}} in the voice's protocol and the slots, "Nina" for her; the user, 2026-12-14: the protocol is
// every persona's, her character only hers); the house's premises (premises.md in premisesDir), the voice's protocol
// and the binding stay Nina's.
func charterWith(p []byte, said, premisesDir, voicePath, bindingCharter, skills, place string, have map[string]bool) (string, error) {
	personaPath := filepath.Join(premisesDir, "persona")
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
	for _, slots := range []map[string]string{binding, defaults} {
		if c, ok := slots["cards"]; ok {
			slots["cards"] = cardsHad(c, have)
		}
	}
	text, err := assembleCharter(p, v, binding, defaults, skills, place)
	if said == "" {
		said = "Nina"
	}
	return strings.ReplaceAll(text, "{{name}}", said), err
}

var (
	cardName  = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*`)
	sentences = regexp.MustCompile(`[^.!?]*[.!?]+(?:\s+|$)|[^.!?]+$`)
)

// cardsHad is the cards slot naming only the tools her voice has (have; nil: the slot as written). The user,
// 2026-12-14: "There is no TV": the house's charter said home_media (the TV) where no home_media was given, and her
// voice called it, unasked, for months (TV off, on, louder, play). A bullet lists tools, NAME or NAME (its gloss),
// comma separated, then what they are (": read only."): those she does not have are left out, the bullet with them
// when none is left; a sentence of the slot's own text that names one is left out too.
func cardsHad(slot string, have map[string]bool) string {
	if have == nil {
		return slot
	}
	lines := strings.Split(slot, "\n")
	missing := map[string]bool{}
	var out []string
	for _, l := range lines {
		body, ok := strings.CutPrefix(l, "- ")
		if !ok {
			out = append(out, l)
			continue
		}
		items, rest := cardItems(body)
		if items == nil { // not a list of tools: as written
			out = append(out, l)
			continue
		}
		var kept []string
		for _, it := range items {
			if n := cardName.FindString(it); have[n] {
				kept = append(kept, it)
			} else {
				missing[n] = true
			}
		}
		if len(kept) > 0 {
			out = append(out, "- "+strings.Join(kept, ", ")+rest)
		}
	}
	for i, l := range out { // the slot's own sentences: one naming a tool she has not is not hers
		if strings.HasPrefix(l, "- ") || len(missing) == 0 {
			continue
		}
		var keep []string
		for _, s := range sentences.FindAllString(l, -1) {
			if !namesAny(s, missing) {
				keep = append(keep, s)
			}
		}
		out[i] = strings.TrimRight(strings.Join(keep, ""), " ")
	}
	return strings.Join(out, "\n")
}

// cardItems splits a bullet into its tools (each NAME, or NAME (its gloss)) and what follows them; nil items: the
// bullet does not begin with a tool's name.
func cardItems(b string) (items []string, rest string) {
	for {
		n := cardName.FindString(b)
		if n == "" {
			return nil, ""
		}
		end := len(n)
		if strings.HasPrefix(b[end:], " (") { // its gloss, to its closing parenthesis
			depth := 0
			for i := end + 1; i < len(b); i++ {
				if b[i] == '(' {
					depth++
				} else if b[i] == ')' {
					if depth--; depth == 0 {
						end = i + 1
						break
					}
				}
			}
			if depth != 0 {
				return nil, ""
			}
		}
		items = append(items, b[:end])
		b = b[end:]
		if next, ok := strings.CutPrefix(b, ", "); ok && cardName.MatchString(next) {
			b = next
			continue
		}
		if b != "" && !strings.ContainsAny(b[:1], ".:;") { // prose after a word: not a list of tools
			return nil, ""
		}
		return items, b
	}
}

// namesAny: the text names one of the tools as a word of its own.
func namesAny(s string, names map[string]bool) bool {
	for n := range names {
		if regexp.MustCompile(`(^|[^a-z0-9_])` + regexp.QuoteMeta(n) + `($|[^a-z0-9_])`).MatchString(s) {
			return true
		}
	}
	return false
}

// skillsCharter is her installed plugins' skills' lines for {{skills}}: each listed plugin not turned off, in the
// list's order, its skills by name, each skill's charter file (inside the plugin) as it is; "" none.
func skillsCharter(listed []Plugin, off map[string]bool) (string, error) {
	text, _, err := skillsOf(listed, off)
	return text, err
}

// skillsOf: skillsCharter's text, and each skill as "NAME (PLUGIN)" for her voice's line on them (skillsLine).
func skillsOf(listed []Plugin, off map[string]bool) (string, []string, error) {
	var out, named []string
	for _, p := range listed {
		if p.Path == "" || off[p.Name] {
			continue
		}
		dir := expand(p.Path)
		b, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
		if err != nil {
			continue // not installed here yet: its own start says so
		}
		var m struct {
			Skills map[string]struct {
				Charter string `yaml:"charter"`
			} `yaml:"skills"`
		}
		if err := yaml.Unmarshal(b, &m); err != nil {
			return "", nil, fmt.Errorf("%s's plugin.yaml: %w", p.Name, err)
		}
		names := make([]string, 0, len(m.Skills))
		for n := range m.Skills {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			f := m.Skills[n].Charter
			if f == "" {
				continue
			}
			if c := filepath.Clean(filepath.FromSlash(f)); filepath.IsAbs(c) || strings.HasPrefix(c, "..") {
				return "", nil, fmt.Errorf("%s's skill %s: charter %q leaves the plugin", p.Name, n, f)
			}
			t, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
			if err != nil {
				return "", nil, fmt.Errorf("%s's skill %s: %w", p.Name, n, err)
			}
			out = append(out, strings.TrimRight(string(t), "\n"))
			named = append(named, n+" ("+p.Name+")")
		}
	}
	return strings.Join(out, "\n"), named, nil
}

// The two minds' parts (the user, 2026-12-14: "flash should have skills trough (pi-core). and live should have tool
// calling and person character"). Her voice (Live) speaks: it is given the character, the voice's protocol, the
// cards of its own tools, and one line on what her tasks can do (skillsLine); her task model (Flash, pi-core) works
// with her plugins' tools: it is given the task runner's charter, the place, and the plugins' skills, which teach
// those tools (taskSystem), never the character (its answer is said by her voice, in her words). Measured on Pascal
// that day: the task model was given Nina's character as written, its slots unfilled ("{{premises.intro}}",
// "{{skills}}" read literally), and no skills; her voice was given the skills, and none of their tools.

// taskSystem is her task model's system prompt: who it works for, the place, the task runner's charter, the skills.
func taskSystem(charter, place, skills string) string {
	var b strings.Builder
	b.WriteString("You work for her voice: the person talks with her, and she says your answer in her own words.\n")
	if place = strings.TrimSpace(place); place != "" {
		b.WriteString(place + "\n")
	}
	b.WriteString("\n" + strings.TrimSpace(charter) + "\n")
	if skills = strings.TrimSpace(skills); skills != "" {
		b.WriteString("\n# Your skills\n\nWhat her plugins teach you about their tools.\n\n" + skills + "\n")
	}
	return b.String()
}

// skillsLine is her voice's line on her tasks' skills ("" none): their names, so that a goal for one is delegated.
func skillsLine(named []string) string {
	if len(named) == 0 {
		return ""
	}
	return "- **Your tasks can do more** (delegate the goal): " + strings.Join(named, ", ") + "."
}
