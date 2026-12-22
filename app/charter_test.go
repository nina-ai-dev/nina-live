package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Her charter split (premises-binding work 3; Household, s-b951545e): bound to a house (the Household plugin's
// charter/house.md, its copy in testdata) with Home Assistant's automations skill in {{skills}} (testdata/skills), it
// is today's charter byte for byte (testdata/charter/today-*.md: prompts/nina.md and voice.md before the
// split, {{home}} filled the same way). With no binding, her defaults fill every slot and nothing of a house is left.
// CONTROLS: a slot neither fills is an error; a fragment naming a slot twice is refused.
func TestHerCharterIsTodaysInAHouseAndHasNoHouseWithout(t *testing.T) {
	const place = "The home's rooms: kitchen, bedroom."
	todayP, _ := os.ReadFile("testdata/charter/today-nina.md")
	todayV, _ := os.ReadFile("testdata/charter/today-voice.md")
	today := string(todayP) + "\n\n" + strings.ReplaceAll(string(todayV), "{{home}}", place)
	persona, voice := filepath.Join(coreDir(t), "personas", "nina", "persona.md"), filepath.Join(coreDir(t), "prompts", "voice.md")
	ha := Plugin{Name: "home-assistant", Path: "testdata/skills/home-assistant"}
	skills, err := skillsCharter([]Plugin{ha}, nil)
	if err != nil || !strings.Contains(skills, "ha_automation") {
		t.Fatalf("Home Assistant's skills: %q %v", skills, err)
	}
	house, err := charterOf(persona, voice, "testdata/charter/house.md", skills, place, nil)
	if err != nil {
		t.Fatal(err)
	}
	// since 2026-12-14 the skills' line is the voice's protocol's (after the cards), not her character's: every
	// persona's, and only their names in her running charter (skillsLine); the rest is today's, byte for byte
	if !strings.Contains(today, skills+"\n") {
		t.Fatal("the skills in today's charter")
	}
	before := today
	today = strings.Replace(strings.Replace(today, skills+"\n", "", 1), "\nActs: every call", skills+"\n\nActs: every call", 1)
	// and since that day the acts' shared arguments are told once, in the protocol, not on each tool (gate.go)
	v, _ := os.ReadFile(voice)
	vs := string(v)
	shared := vs[strings.Index(vs, "- step: they asked"):strings.Index(vs, "Name the act the turn was")]
	// and they are the outer call's, never a step's written inside it (claudia, Pocket 192, S9: home_routines PROPOSE
	// with act on its step only, refused "no act", and never called again)
	end := "each step is its tool's name and its own arguments only.\n"
	shared += vs[strings.Index(vs, "Name the act the turn was") : strings.Index(vs, end)+len(end)]
	// and a yes to her own offer asks for it (Pascal, 2026-12-18: "Yes, keep it." was named a statement, and KEEP refused);
	// and an ask for later is a request (claudia, Pocket 198, S8c, 2026-12-20: "Remind me next time to call the invented
	// plumber." was named a statement, refused, and never called again: "now" left out what is asked for later)
	today = strings.Replace(today, "- request: they want it, now.\n", "- request: they ask for it, for now or for later (\"remind me next time\", \"wake me at seven\"), or wish it (\"I would like\", \"I want\"), or they say yes to what you offered or asked them (\"yes, keep it\", \"sure, go ahead\"): their yes to your own question asks for it.\n", 1)
	today = strings.Replace(today, "Name the act the turn was, never the one that gets a thing done.\n", shared, 1)
	// and "go to sleep" said to her is about her (Pascal, 2026-12-14: it set the home's night scene)
	today = strings.Replace(today, "a request for the night scene where that card is available.", "a request for the night scene where that card is available; \"go to sleep\" or \"sleep now\" said to you is about you, never the home: it changes nothing.", 1)
	if house != today {
		a, b := []rune(house), []rune(today)
		i := 0
		for i < len(a) && i < len(b) && a[i] == b[i] {
			i++
		}
		t.Fatalf("a house's charter is not today's: differs at %d: %q vs %q", i, string(a[i:min(len(a), i+80)]), string(b[i:min(len(b), i+80)]))
	}
	if noHA, err := charterOf(persona, voice, "testdata/charter/house.md", "", place, nil); err != nil || strings.Contains(noHA, "ha_automation") ||
		strings.Contains(noHA, "{{") || len(noHA) >= len(house) {
		t.Errorf("a house without Home Assistant: its automations' lines left in (%v)", err)
	}
	if off, _ := skillsCharter([]Plugin{ha}, map[string]bool{"home-assistant": true}); off != "" {
		t.Errorf("a plugin turned off teaches her: %q", off)
	}
	if _, err := skillsCharter([]Plugin{{Name: "comedian", Path: "testdata/skills/comedian"}}, nil); err == nil {
		t.Error("CONTROL: a skill's charter outside its plugin")
	}
	// with no place, her own charter: given only her own cards, it names no home card (her start leaves out every card
	// she was not given, cardsHad); given a home's (a skill's image: the household's), it names them, with no plugin's
	// charter (nina-narratives methodology/PREMISES-AND-ROLES.md: a skill brings no charter)
	own := map[string]bool{"home_timers": true, "home_music": true, "home_habits": true, "delegate": true, "explain": true}
	none, err := charterOf(persona, voice, "", "", "", own)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"{{", "the house", "this home", "Home Assistant", "home_lights", "home_air", "home_devices", "ventilation", "lives here too"} {
		if strings.Contains(none, w) {
			t.Errorf("with no place and her own cards, her charter says %q", w)
		}
	}
	home := map[string]bool{"home_devices": true, "home_air": true, "home_scenes": true, "home_comfort": true}
	for k := range own {
		home[k] = true
	}
	skilled, err := charterOf(persona, voice, "", "", place, home)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"home_devices (the devices", "home_air (the ventilation units)", "home_scenes", "To switch or change a ventilation unit call home_air."} {
		if !strings.Contains(skilled, w) {
			t.Errorf("given a home's cards and no plugin's charter, her charter lacks %q", w)
		}
	}
	for _, w := range []string{"home_glow", "home_routines", "home_told", "home_agenda", "{{"} {
		if strings.Contains(skilled, w) {
			t.Errorf("CONTROL: a card she was not given: her charter says %q", w)
		}
	}
	if old, err := charterOf("testdata/charter/today-nina.md", "testdata/charter/today-voice.md", "", "", place, nil); err != nil || old != before {
		t.Errorf("prompts from before the split ({{home}}): %v", err)
	}
	if _, err := assembleCharter([]byte("{{premises.nowhere}}"), []byte(""), nil, nil, "", ""); err == nil {
		t.Error("CONTROL: a slot nobody fills")
	}
	if _, err := charterSlots([]byte("<!-- slot: a -->\nx\n<!-- slot: a -->\ny\n")); err == nil {
		t.Error("CONTROL: a slot twice")
	}
}

// The user, 2026-12-14: "There is no TV": the house's charter named home_media (the TV) where her voice was given no
// home_media, and her voice called it, unasked (TV: play). Her charter names only the tools she has.
func TestHerCharterNamesOnlyTheToolsSheHas(t *testing.T) {
	persona, voice := filepath.Join(coreDir(t), "personas", "nina", "persona.md"), filepath.Join(coreDir(t), "prompts", "voice.md")
	place := "The home: an office (the person's desk)."
	all := map[string]bool{}
	for _, n := range []string{"home_air", "home_lights", "home_media", "home_scenes", "home_comfort", "home_timers", "home_agenda",
		"home_music", "home_habits", "lists", "calendar", "weather", "delegate", "explain"} {
		all[n] = true
	}
	asWritten, err := charterOf(persona, voice, "testdata/charter/house.md", "", place, nil)
	if err != nil {
		t.Fatal(err)
	}
	if every, err := charterOf(persona, voice, "testdata/charter/house.md", "", place, all); err != nil || every != asWritten {
		t.Fatalf("with every tool it names, the house's charter is not as written (%v)", err)
	}
	if !strings.Contains(asWritten, "home_media (the TV)") || !strings.Contains(asWritten, "call home_air") {
		t.Fatal("CONTROL: the house's charter names the TV's tool and home_air")
	}
	some := map[string]bool{}
	for n := range all {
		some[n] = n != "home_media" && n != "home_air" && n != "lists" && n != "calendar" && n != "weather"
	}
	ch, err := charterOf(persona, voice, "testdata/charter/house.md", "", place, some)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"home_media", "the TV", "home_air", "ventilation units", "read only"} {
		if strings.Contains(ch, w) {
			t.Errorf("her charter names %q, a tool she was not given", w)
		}
	}
	for _, w := range []string{"- home_lights, home_scenes (home, night, away), home_comfort (a room's air).",
		"- home_timers (countdowns, alarms,", "- delegate: an open-ended goal", "- explain: when the person asks",
		"To know how a device is (on, off, its mode), read HOME", "Never claim something is done unless the tool said so."} {
		if !strings.Contains(ch, w) {
			t.Errorf("her charter lost %q", w)
		}
	}
}

// Her two minds are given their own parts (the user, 2026-12-14: "flash should have skills trough (pi-core). and live
// should have tool calling and person character"). Her task model: who it works for, the place, the task runner's
// charter and her plugins' skills, every slot filled, never the character. Her voice: of the skills only their names,
// so that a goal for one is delegated. CONTROL: the task model's prompt as it was (her character as written, then the
// task runner's charter) read "{{premises.intro}}" and "{{skills}}" literally and had no skill.
func TestHerTaskModelHasTheSkillsAndHerVoiceTheCharacter(t *testing.T) {
	ha := Plugin{Name: "home-assistant", Path: "testdata/skills/home-assistant"}
	skills, named, err := skillsOf([]Plugin{ha}, nil)
	if err != nil || len(named) != 1 || named[0] != "automations (home-assistant)" {
		t.Fatalf("its skills: %q %v", named, err)
	}
	place := "The home has these rooms: the kitchen, the hall."
	task := taskSystem(taskCharter, place, skills)
	for _, w := range []string{"You work for her voice", place, "You are the task runner of the voice", "# Your skills", "ha_automation"} {
		if !strings.Contains(task, w) {
			t.Errorf("her task model is not told %q", w)
		}
	}
	for _, w := range []string{"{{", "## Who you are", "dry sense of humour"} {
		if strings.Contains(task, w) {
			t.Errorf("her task model is told %q", w)
		}
	}
	if bare := taskSystem(taskCharter, "", ""); strings.Contains(bare, "# Your skills") || strings.Contains(bare, "{{") {
		t.Errorf("with no skills and no place: %q", bare[:200])
	}
	line := skillsLine(named)
	voice, err := charterOf(filepath.Join(coreDir(t), "personas", "nina", "persona.md"), filepath.Join(coreDir(t), "prompts", "voice.md"),
		"testdata/charter/house.md", line, place, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(voice, "automations (home-assistant)") || strings.Contains(voice, "ha_automation") ||
		!strings.Contains(voice, "## Who you are") {
		t.Errorf("her voice: the skills' names, not their text, and her character")
	}
	if skillsLine(nil) != "" {
		t.Error("no skills: a line")
	}
	persona, _ := os.ReadFile(filepath.Join(coreDir(t), "personas", "nina", "persona.md"))
	if old := string(persona) + "\n\n# The task runner\n\n" + taskCharter; !strings.Contains(old, "{{premises.intro}}") ||
		strings.Contains(old, "ha_automation") {
		t.Error("CONTROL: the task model's prompt as it was")
	}
}

// Nina herself is a persona plugin, as every persona is (personas/nina; the user, 2026-12-14: "Nina character and
// Nina voice should be only in Nina plugin"): read from its folder, from a character file (a phone's assets), and
// from a config from before that names prompts/nina.md (gone: her plugin beside it). The voice's protocol is every
// persona's: it names whoever is here ({{name}}). CONTROLS: no plugin beside a missing file is an error; a stand-in's
// charter does not call it Nina.
func TestNinaIsAPersonaPluginAndTheProtocolNamesWhoIsHere(t *testing.T) {
	dir := filepath.Join(coreDir(t), "personas", "nina")
	for _, path := range []string{dir, filepath.Join(dir, "persona.md"), filepath.Join(coreDir(t), "prompts", "nina.md")} {
		b, err := ninaOf(path)
		if err != nil || b.Name != "nina" || b.Said != "Nina" || b.StandsIn || b.Voice.Default != "Zephyr" ||
			!strings.Contains(b.CharacterMD, "## Who you are") {
			t.Fatalf("Nina from %s: %+v %v", path, b, err)
		}
	}
	if _, err := ninaOf(filepath.Join(t.TempDir(), "prompts", "nina.md")); err == nil {
		t.Error("CONTROL: no character and no plugin beside it")
	}
	voice := filepath.Join(coreDir(t), "prompts", "voice.md")
	nina, _ := ninaOf(dir)
	hers, err := charterWith([]byte(nina.CharacterMD), nina.Said, filepath.Dir(voice), voice, "", "", "", nil)
	if err != nil || !strings.Contains(hers, "You are Nina: one voice") || !strings.Contains(hers, `("Nina.", "Hey Nina.")`) {
		t.Errorf("Nina's charter: %v", err)
	}
	elio := "# Elio\n\n{{premises.intro}}\n\nYou're covering for Nina today.\n"
	his, err := charterWith([]byte(elio), "Elio", filepath.Dir(voice), voice, "", "", "", nil)
	if err != nil || !strings.Contains(his, "You are Elio: one voice") || !strings.Contains(his, `("Elio.", "Hey Elio.")`) ||
		!strings.Contains(his, "You are Elio.") || strings.Contains(his, "You are Nina: one voice") || strings.Contains(his, "{{") {
		t.Errorf("a stand-in's charter: %v\n%s", err, his)
	}
}

// The arguments every gated tool carries (act, evidence, also, for_minutes, it) are told once, in the voice's protocol
// and the task runner's charter, not on each of some twenty tools (about 9 000 of her voice's 18 500 tool tokens,
// Pascal 2026-12-14). CONTROL: what they said is not lost: each meaning is in the protocol.
func TestTheSharedArgumentsAreToldOnce(t *testing.T) {
	s := withEvidence(map[string]any{"type": "object", "properties": map[string]any{}}).(map[string]any)
	for name, arg := range s["properties"].(map[string]any) {
		if d, _ := arg.(map[string]any)["description"].(string); len(d) > 80 {
			t.Errorf("%s's description on each tool: %d characters", name, len(d))
		}
	}
	v, err := os.ReadFile(filepath.Join(coreDir(t), "prompts", "voice.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"- step: they asked for something else", "I would like", "`evidence`", "`also`",
		"`for_minutes`: only when they asked for it for a limited time", "Never the length a thing has by itself", "`it`: true only when their words name the deed", "`said_to`: on every call made on their words, any tool",
		"name it yourself (its number, as HOME lists it) and leave `it` out"} {
		if !strings.Contains(string(v), w) {
			t.Errorf("CONTROL: the protocol does not tell %q", w)
		}
	}
	if !strings.Contains(taskCharter, "`it`: true only when the person's words name the deed") {
		t.Error("the task runner is not told what `it` is")
	}
}

// coreDir: nina-core's source as go.mod pins it (her persona plugin and prompts/ live there since nina-split step 6).
func coreDir(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/nina-ai-dev/nina-core").Output()
	if d := strings.TrimSpace(string(out)); err == nil && d != "" {
		return d
	}
	t.Fatalf("nina-core's source: %v (go mod download github.com/nina-ai-dev/nina-core)", err)
	return ""
}
