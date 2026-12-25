package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	nlog "github.com/nina-ai-dev/nina-core/log"
	"github.com/nina-ai-dev/nina-core/personas"
)

type fakePersonaDialogue struct {
	system, voice, wake string
	names               []string
	others              []string
	events              []string
	personas            map[string]any // the last personas event
}

func (f *fakePersonaDialogue) SetOthers(o []string) { f.others = o }

func (f *fakePersonaDialogue) SetPersona(system string, names []string, voice string) error {
	f.system, f.names = system, names
	if voice != "" {
		f.voice = voice
	}
	return nil
}
func (f *fakePersonaDialogue) SetVoiceName(v string) error { f.voice = v; return nil }
func (f *fakePersonaDialogue) SetWakeWord(model, label string, th float64) error {
	f.wake = label + " " + filepath.Base(model)
	return nil
}
func (f *fakePersonaDialogue) Log(kind string, m map[string]any) {
	f.events = append(f.events, kind)
	if kind == "personas" {
		f.personas = m
	}
}

func standIn(t *testing.T, root, name string) string {
	d := filepath.Join(root, "persona-"+name)
	for p, c := range map[string]string{
		"plugin.yaml":            "name: persona-" + name + "\nkind: persona\n",
		"persona.yaml":           "name: " + name + "\nstands_in: true\nvoice: {default: Achernar, alternative: Vindemiatrix}\ncharacter: persona.md\ntemperament: t.yaml\nface: face\nwake: wake/wake.yaml\n",
		"wake/wake.yaml":         "model: " + name + ".onnx\nthreshold: 0.45\n",
		"wake/" + name + ".onnx": "x",
		"persona.md":             "# " + name + "\nYou are " + name + ", standing in.\n",
		"t.yaml":                 "moods:\n  hush: {kind: calm}\n  still: {kind: sleep}\n",
		"face/neutral.webp":      "x",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(d, p)), 0o755)
		os.WriteFile(filepath.Join(d, p), []byte(c), 0o644)
	}
	return d
}

// The switch (persona-plugin s-76e348cd): who is here changes her charter's character, the names that wake her and her
// voice, and is an event in her log; a voice picked for one persona does not follow to another; her start finds who
// was here and each one's choices (a held mood across a restart); Nina again is the same call. CONTROLS: a persona not
// installed, a voice that is not a Live voice, a mood that is not hers are refused.
func TestWhoIsHere(t *testing.T) {
	root := t.TempDir()
	L, err := nlog.Open(filepath.Join(root, "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	nina := &personas.Bundle{CharacterMD: "# Nina\nYou are Nina.\n"}
	nina.Name, nina.Said, nina.Names, nina.Voice.Default = "nina", "Nina", []string{"Nina"}, "Zephyr"
	reg := personas.NewRegistry(nina, []string{standIn(t, root, "solenne"), standIn(t, root, "teodor")})
	mk := func() (*personaHost, *fakePersonaDialogue) {
		h := newPersonaHost(reg, L, filepath.Join(root, "personas-web"), "")
		f := &fakePersonaDialogue{}
		h.d, h.charter = f, func(c, _ string) (string, error) { return "CHARTER\n" + c, nil }
		return h, f
	}
	h, f := mk()
	if st, err := os.Lstat(filepath.Join(root, "personas-web", "solenne", "face", "neutral.webp")); err != nil || !st.Mode().IsRegular() {
		t.Error("her face not where her panel serves it")
	}
	if ok, err := h.Action("persona", "Solenne"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if !strings.Contains(f.system, "You are solenne, standing in.") || strings.Contains(f.system, "You are Nina") || f.names[0] != "Solenne" || f.voice != "Achernar" {
		t.Fatalf("the switch: %q %v %q", f.system, f.names, f.voice)
	}
	if f.wake != "SOLENNE solenne.onnx" {
		t.Errorf("her own wake word: %q", f.wake)
	}
	if _, err := h.Action("persona_voice", "solenne Kore"); err != nil || f.voice != "Kore" {
		t.Fatalf("her own voice: %v %q", err, f.voice)
	}
	if _, err := h.Action("persona_hold", "solenne still"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Action("persona", "teodor"); err != nil || f.voice != "Achernar" {
		t.Fatalf("Solenne's voice followed to Teodor: %v %q", err, f.voice)
	}
	if _, err := h.Action("persona", "solenne"); err != nil || f.voice != "Kore" {
		t.Fatalf("back to Solenne: her voice: %q", f.voice)
	}
	for _, bad := range [][2]string{{"persona", "silas"}, {"persona_voice", "solenne Bogus"}, {"persona_hold", "solenne lively"}} {
		if _, err := h.Action(bad[0], bad[1]); err == nil {
			t.Errorf("CONTROL: %s %s taken", bad[0], bad[1])
		}
	}
	// her start again: who was here and the choices, from her log
	h2, _ := mk()
	if b := h2.Active(); b == nil || b.Name != "solenne" {
		t.Fatalf("who was here: %+v", b)
	}
	if p := h2.prefs["solenne"]; p.Voice != "Kore" || p.Hold != "still" {
		t.Fatalf("her choices across the restart: %+v", p)
	}
	if _, err := h.Action("persona", "nina"); err != nil || !strings.Contains(f.system, "You are Nina.") || f.voice != "Zephyr" || f.names[0] != "Nina" {
		t.Fatalf("Nina again: %q %q %v", f.system, f.voice, f.names)
	}
	if f.wake != "NINA ." {
		t.Errorf("Nina's own wake word again (the config's): %q", f.wake)
	}
	n := 0
	L.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == "active" {
			n++
		}
		return nil
	}, "persona")
	if n != 4 {
		t.Errorf("the switches in her log: %d", n)
	}
}

// A persona installed while she runs can be chosen at once, and one taken away while it is here gives Nina back (the
// maintainer, 2026-12-06: the tablet's selector showed the new personas only after her restart).
func TestWhoCanBeHereIsReadAgain(t *testing.T) {
	root := t.TempDir()
	L, err := nlog.Open(filepath.Join(root, "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	nina := &personas.Bundle{CharacterMD: "# Nina\nYou are Nina.\n"}
	nina.Name, nina.Said, nina.Names, nina.Voice.Default = "nina", "Nina", []string{"Nina"}, "Zephyr"
	solenne := standIn(t, root, "solenne")
	h := newPersonaHost(personas.NewRegistry(nina, []string{solenne}), L, filepath.Join(root, "personas-web"), "")
	// her panel serves the faces through the folder it opened at her start (fsttm-live web.go staticFiles: an
	// os.Root): a face installed while she runs is served from that same folder (the NUC, 2026-12-14: Solenne and
	// Juliette installed at 19:00 showed no face until her restart; the folder was taken away and made anew)
	panel, err := os.OpenRoot(filepath.Join(root, "personas-web"))
	if err != nil {
		t.Fatal(err)
	}
	defer panel.Close()
	f := &fakePersonaDialogue{}
	h.d, h.charter = f, func(c, _ string) (string, error) { return "CHARTER\n" + c, nil }
	if _, err := h.Action("persona", "teodor"); err == nil {
		t.Fatal("teodor chosen before he was installed")
	}
	teodor := standIn(t, root, "teodor")
	h.reload([]string{solenne, teodor})
	if _, err := h.Action("persona", "teodor"); err != nil || f.voice != "Achernar" || h.Active().Name != "teodor" {
		t.Fatalf("teodor after his install: %v, voice %q", err, f.voice)
	}
	if w := h.wakeWord(); !strings.EqualFold(w, "teodor") { // her core's lines and addresses name who is here
		t.Errorf("who is here, by the name that wakes him: %q", w)
	}
	if _, err := os.Stat(filepath.Join(root, "personas-web", "teodor", "face", "neutral.webp")); err != nil {
		t.Error("his face not where her panel serves it")
	}
	if _, err := panel.Stat(filepath.Join("teodor", "face", "neutral.webp")); err != nil {
		t.Errorf("his face not served by her panel, installed while she runs: %v", err)
	}
	h.reload([]string{solenne}) // teodor taken away while he is here
	if b := h.Active(); b.Name != "nina" || f.voice != "Zephyr" || !strings.Contains(f.system, "You are Nina") {
		t.Fatalf("after he was taken away: %s here, voice %q", b.Name, f.voice)
	}
	if _, err := panel.Stat(filepath.Join("teodor", "face", "neutral.webp")); err == nil {
		t.Error("his face still served after he was taken away")
	}
	if _, err := panel.Stat(filepath.Join("solenne", "face", "neutral.webp")); err != nil {
		t.Errorf("CONTROL: her face not served: %v", err)
	}
}

// Each switch tells her the other personas' names she knows here, so a call to one of them is not hers (the Pixel,
// 2026-12-10). CONTROL: her own names are never among them.
func TestEachPersonaKnowsTheOthersNames(t *testing.T) {
	root := t.TempDir()
	L, err := nlog.Open(filepath.Join(root, "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	nina := &personas.Bundle{CharacterMD: "# Nina\nYou are Nina.\n"}
	nina.Name, nina.Said, nina.Names, nina.Voice.Default = "nina", "Nina", []string{"Nina"}, "Zephyr"
	reg := personas.NewRegistry(nina, []string{standIn(t, root, "solenne"), standIn(t, root, "teodor")})
	h := newPersonaHost(reg, L, filepath.Join(root, "personas-web"), "")
	f := &fakePersonaDialogue{}
	h.d, h.charter = f, func(c, _ string) (string, error) { return "CHARTER\n" + c, nil }
	if ok, err := h.Action("persona", "Teodor"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	got := strings.Join(f.others, ",")
	if !strings.Contains(got, "Nina") || !strings.Contains(got, "Solenne") || strings.Contains(got, "Teodor") {
		t.Fatalf("Teodor's others: %q", got)
	}
	if ok, err := h.Action("persona", "Nina"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := strings.Join(f.others, ","); strings.Contains(got, "Nina") || !strings.Contains(got, "Teodor") {
		t.Fatalf("CONTROL: Nina's others: %q", got)
	}
}

// elio: a stand-in with two attires, its weekend head (face) and its work head (face-work), each neutral saying which.
func elio(t *testing.T, root string) string {
	d := standIn(t, root, "elio")
	man := filepath.Join(d, "persona.yaml")
	m, _ := os.ReadFile(man)
	os.WriteFile(man, append(m, "attires: {weekend: face, work: face-work}\n"...), 0o644)
	os.WriteFile(filepath.Join(d, "face", "neutral.webp"), []byte("weekend"), 0o644)
	os.MkdirAll(filepath.Join(d, "face-work"), 0o755)
	os.WriteFile(filepath.Join(d, "face-work", "neutral.webp"), []byte("work"), 0o644)
	return d
}

// published: a persona's entry of the last personas event.
func published(t *testing.T, f *fakePersonaDialogue, name string) map[string]any {
	t.Helper()
	for _, e := range f.personas["list"].([]map[string]any) {
		if e["name"] == name {
			return e
		}
	}
	t.Fatalf("%s not published", name)
	return nil
}

// A persona's attire (the user, 2026-12-16: Elio in formal clothes at the office): her panel serves the chosen
// attire's head as its face, work by default in an office and weekend at home; a choice on her Settings is kept across
// her restart and changes the face's version (her card's ?v=), so an open card loads it again. CONTROL: with the
// setting work, the served neutral is face-work's (and weekend's again when set back). An attire it does not have is
// refused; a persona with one face publishes no attires.
func TestTheAttireAPersonaWears(t *testing.T) {
	root := t.TempDir()
	L, err := nlog.Open(filepath.Join(root, "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	nina := &personas.Bundle{CharacterMD: "# Nina\nYou are Nina.\n"}
	nina.Name, nina.Said, nina.Names, nina.Voice.Default = "nina", "Nina", []string{"Nina"}, "Zephyr"
	reg := personas.NewRegistry(nina, []string{elio(t, root), standIn(t, root, "solenne")})
	web := filepath.Join(root, "personas-web")
	served := func() string {
		b, _ := os.ReadFile(filepath.Join(web, "elio", "face", "neutral.webp"))
		return string(b)
	}
	mk := func(premises string) (*personaHost, *fakePersonaDialogue) {
		h := newPersonaHost(reg, L, web, premises)
		f := &fakePersonaDialogue{}
		h.d, h.charter = f, func(c, _ string) (string, error) { return "CHARTER\n" + c, nil }
		h.publish()
		return h, f
	}
	for premises, want := range map[string]string{"office": "work", "house": "weekend", "": "weekend"} {
		if _, f := mk(premises); served() != want || published(t, f, "elio")["attire"] != want {
			t.Fatalf("on %q premises: served %q, published %v; want %s", premises, served(), published(t, f, "elio")["attire"], want)
		}
	}
	h, f := mk("house")
	before := published(t, f, "elio")["face_v"]
	if ok, err := h.Action("persona_attire", "Elio work"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	e := published(t, f, "elio")
	if served() != "work" || e["attire"] != "work" || e["face_v"] == before || e["face_v"] == nil {
		t.Fatalf("set to work: served %q, published %v, version %v then %v", served(), e["attire"], before, e["face_v"])
	}
	if as := e["attires"].([]string); strings.Join(as, ",") != "weekend,work" {
		t.Fatalf("its attires: %v", as)
	}
	if _, f2 := mk("house"); served() != "work" || published(t, f2, "elio")["attire"] != "work" {
		t.Fatal("the choice not kept across her restart")
	}
	if ok, err := h.Action("persona_attire", "elio formal"); !ok || err == nil {
		t.Fatal("an attire it does not have was taken")
	}
	if ok, err := h.Action("persona_attire", "elio"); !ok || err != nil || served() != "weekend" {
		t.Fatalf("its default again: served %q (%v)", served(), err)
	}
	if s := published(t, f, "solenne"); s["attires"] != nil || s["attire"] != nil {
		t.Fatalf("a persona with one face publishes attires: %v", s)
	}
}

// Each persona's names are published with it: her screens take a noise heard as one of the names of whoever is here as
// no words (nina-kiosk nina-who.js isHerName; nina-controller, 2026-12-18). CONTROL: Nina's are Nina's.
func TestEachPersonasNamesArePublished(t *testing.T) {
	root := t.TempDir()
	L, err := nlog.Open(filepath.Join(root, "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	nina := &personas.Bundle{CharacterMD: "# Nina\nYou are Nina.\n"}
	nina.Name, nina.Said, nina.Names, nina.Voice.Default = "nina", "Nina", []string{"Nina"}, "Zephyr"
	reg := personas.NewRegistry(nina, []string{standIn(t, root, "solenne")})
	h := newPersonaHost(reg, L, filepath.Join(root, "personas-web"), "")
	f := &fakePersonaDialogue{}
	h.d, h.charter = f, func(c, _ string) (string, error) { return "CHARTER\n" + c, nil }
	if _, err := h.Action("persona", "solenne"); err != nil {
		t.Fatal(err)
	}
	if got, _ := published(t, f, "solenne")["names"].([]string); len(got) == 0 || got[0] != "Solenne" {
		t.Errorf("solenne's names: %v", published(t, f, "solenne")["names"])
	}
	if got, _ := published(t, f, "nina")["names"].([]string); len(got) != 1 || got[0] != "Nina" {
		t.Errorf("CONTROL: Nina's names: %v", published(t, f, "nina")["names"])
	}
}

// fakeMoods is her core's temperaments, as Live calls them (nina-core core/standin.go).
type fakeMoods struct {
	calls    []string
	ninaHold string
}

func (m *fakeMoods) StandIn(name, path string) error {
	m.calls = append(m.calls, "stand-in "+name+" "+filepath.Base(path))
	return nil
}
func (m *fakeMoods) HoldMood(name, mood string) error {
	m.calls = append(m.calls, "hold "+name+" "+mood)
	if name == "" {
		m.ninaHold = mood
	}
	return nil
}
func (m *fakeMoods) HeldMood(name string) string {
	if name == "" {
		return m.ninaHold
	}
	return ""
}

// A stand-in's temperament runs in her core while it stands in, held as kept for it, and Nina's own hold is her look,
// her core's setting, hers whoever is here (nina-controller's finding 2026-12-25: the hold was kept and shown, never
// applied; its fence: a stand-in never changes what Nina's settings do when she is back). CONTROL: a stand-in's hold
// chosen while Nina is here is only kept, and Nina's coming back never sets her look from this host's copy.
func TestAStandInsHeldMoodRunsInHerCoreAndNinasIsHerLook(t *testing.T) {
	root := t.TempDir()
	L, err := nlog.Open(filepath.Join(root, "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	nt := filepath.Join(root, "nina-t.yaml")
	if err := os.WriteFile(nt, []byte("moods:\n  calm: {artwork: graphite}\n  focus: {artwork: inkblue}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nina := &personas.Bundle{CharacterMD: "# Nina\nYou are Nina.\n", TempPath: nt}
	nina.Name, nina.Said, nina.Names, nina.Voice.Default = "nina", "Nina", []string{"Nina"}, "Zephyr"
	h := newPersonaHost(personas.NewRegistry(nina, []string{standIn(t, root, "solenne")}), L, filepath.Join(root, "personas-web"), "")
	f, m := &fakePersonaDialogue{}, &fakeMoods{}
	h.d, h.charter, h.moods = f, func(c, _ string) (string, error) { return "CHARTER\n" + c, nil }, m
	last := func() string { return strings.Join(m.calls, "; ") }

	if _, err := h.Action("persona_hold", "solenne hush"); err != nil {
		t.Fatal(err)
	}
	if len(m.calls) != 0 {
		t.Fatalf("CONTROL: Solenne's hold acted while Nina is here: %s", last())
	}
	if _, err := h.Action("persona", "solenne"); err != nil {
		t.Fatal(err)
	}
	if got := last(); got != "stand-in solenne t.yaml; hold solenne hush" {
		t.Fatalf("Solenne here: %s", got)
	}
	m.calls = nil
	if _, err := h.Action("persona_hold", "solenne still"); err != nil {
		t.Fatal(err)
	}
	if got := last(); got != "hold solenne still" {
		t.Fatalf("Solenne's hold while she is here: %s", got)
	}
	m.calls = nil
	if _, err := h.Action("persona_hold", "nina focus"); err != nil { // Nina's look, while Solenne is here
		t.Fatal(err)
	}
	if got := last(); got != "hold  focus" {
		t.Fatalf("Nina's hold: %s", got)
	}
	m.ninaHold = "calm" // her look changed on her own Settings meanwhile
	m.calls = nil
	if _, err := h.Action("persona", "nina"); err != nil {
		t.Fatal(err)
	}
	if got := last(); got != "stand-in  ." {
		t.Fatalf("CONTROL: Nina back: %s (her core's own temperament, her look never set from Live's copy)", got)
	}
	for _, e := range f.personas["list"].([]map[string]any) {
		if e["name"] == "nina" && e["hold"] != "calm" {
			t.Errorf("Nina's hold shown %v: her look is calm", e["hold"])
		}
	}
}

// Nina's look set on her Settings' Nina card (her core's own action) shows on Who is here today at once: the card's event
// carries her look's mood. CONTROL: an action of her core's that moves no look publishes nothing.
func TestNinasLookSetOnHerSettingsIsOnWhoIsHereTodayAtOnce(t *testing.T) {
	root := t.TempDir()
	L, err := nlog.Open(filepath.Join(root, "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	nina := &personas.Bundle{CharacterMD: "# Nina\nYou are Nina.\n"}
	nina.Name, nina.Said, nina.Names, nina.Voice.Default = "nina", "Nina", []string{"Nina"}, "Zephyr"
	h := newPersonaHost(personas.NewRegistry(nina, nil), L, filepath.Join(root, "personas-web"), "")
	f, m := &fakePersonaDialogue{}, &fakeMoods{}
	h.d, h.charter, h.moods = f, func(c, _ string) (string, error) { return "CHARTER\n" + c, nil }, m
	ninaHold := func() any {
		for _, e := range f.personas["list"].([]map[string]any) {
			if e["name"] == "nina" {
				return e["hold"]
			}
		}
		return nil
	}

	if ok, err := h.around(func() (bool, error) { m.ninaHold = "calm"; return true, nil }); !ok || err != nil { // her look: graphite
		t.Fatal(ok, err)
	}
	if f.personas == nil || ninaHold() != "calm" {
		t.Fatalf("Who is here today after her look was set: %v", f.personas)
	}
	n := len(f.events)
	if _, err := h.around(func() (bool, error) { return true, nil }); err != nil { // CONTROL: her name, a slider: no look moved
		t.Fatal(err)
	}
	if len(f.events) != n {
		t.Errorf("CONTROL: published with no look moved: %v", f.events[n:])
	}
}
