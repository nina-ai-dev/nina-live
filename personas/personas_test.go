package personas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// bundle writes a persona bundle (persona.md's text, with or without a wake word) into a new folder.
func bundle(t *testing.T, name, character string, wake bool, standsIn bool) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "persona-"+name)
	files := map[string]string{
		"plugin.yaml":       "name: persona-" + name + "\ntitle: " + strings.Title(name) + "\nversion: 0.1.0\nkind: persona\nprovides: {persona: " + name + "}\n",
		"persona.yaml":      "name: " + name + "\nsaid: " + strings.Title(name) + "\nstands_in: " + map[bool]string{true: "true", false: "false"}[standsIn] + "\nnames: [" + strings.Title(name) + "]\nvoice: {default: Achernar, alternative: Vindemiatrix}\ncharacter: persona.md\ntemperament: temperament.yaml\nface: face\nwake: wake/wake.yaml\ncredit: \"" + name + " · CC0 · AI-generated\"\n",
		"persona.md":        character,
		"temperament.yaml":  "cycles: nina\nmoods: {}\n",
		"face/neutral.webp": "x",
		"face/smile.webp":   "x",
	}
	if wake {
		files["wake/wake.yaml"] = "model: " + name + ".onnx\nthreshold: 0.4\n"
		files["wake/"+name+".onnx"] = "x"
	}
	for p, c := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(d, p)), 0o755)
		os.WriteFile(filepath.Join(d, p), []byte(c), 0o644)
	}
	return d
}

// A stand-in's bundle (BUNDLE.md final 1): its manifest, character, temperament, face and wake word read; a frame
// of its face served only when the bundle has it. CONTROLS: a bundle with no wake model loads (the cloud's name
// match only); a stand-in whose character says she is Nina is refused; a plugin of another kind is not a persona.
func TestAPersonaBundleLoads(t *testing.T) {
	b, err := Load(bundle(t, "solenne", "# Solenne\n\nYou are Solenne, not Nina.\n{{premises.intro}}\n", true, true))
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "solenne" || b.Said != "Solenne" || !b.StandsIn || b.Voice.Default != "Achernar" || b.Voice.Alternative != "Vindemiatrix" ||
		b.WakeWord == nil || b.WakeWord.Threshold != 0.4 || !strings.Contains(b.CharacterMD, "{{premises.intro}}") || b.TempPath == "" {
		t.Fatalf("%+v", b)
	}
	if _, ok := b.HasFrame("smile"); !ok {
		t.Error("its smile not served")
	}
	if _, ok := b.HasFrame("blink"); ok {
		t.Error("a frame it does not have served")
	}
	if _, ok := b.HasFrame("../persona"); ok {
		t.Error("a path outside its face served")
	}
	nw, err := Load(bundle(t, "teodor", "# Teodor\n", false, true))
	if err != nil || nw.WakeWord != nil {
		t.Fatalf("CONTROL: no wake model: %+v %v", nw, err)
	}
	if _, err := Load(bundle(t, "fake", "# Fake\n\nHello, I'm Nina.\n", false, true)); err == nil {
		t.Error("CONTROL: a stand-in claiming to be Nina loaded")
	}
	d := bundle(t, "x", "# X\n", false, true)
	os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte("name: x\nkind: endpoints\n"), 0o644)
	if _, err := Load(d); err == nil {
		t.Error("CONTROL: a plugin of another kind loaded as a persona")
	}
}

// Who can be here: Nina first, then the installed persona plugins by name; other plugins passed over; one that does not
// load left out with its reason; Nina's own name not taken by a plugin.
func TestTheRegistry(t *testing.T) {
	nina, err := Load(bundle(t, "nina", "# Nina\n\nYou are Nina.\n", true, false)) // #0: not a stand-in, may say so
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "tuya")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, "plugin.yaml"), []byte("name: tuya\nkind: endpoints\n"), 0o644)
	bad := bundle(t, "fake", "# Fake\n\nI am Nina.\n", false, true)
	r := NewRegistry(nina, []string{bundle(t, "teodor", "# Teodor\n", false, true), other, bundle(t, "elio", "# Elio\n", false, true), bad,
		bundle(t, "nina", "# Not her\n", false, true)})
	var names []string
	for _, b := range r.List() {
		names = append(names, b.Name)
	}
	if strings.Join(names, ",") != "nina,elio,teodor" {
		t.Fatalf("list %v", names)
	}
	if len(r.Errors) != 2 {
		t.Errorf("errors %v", r.Errors)
	}
	if b, err := r.Get(""); err != nil || b != nina {
		t.Error("\"\" is Nina")
	}
	if b, err := r.Get("Elio"); err != nil || b.Name != "elio" {
		t.Error("elio")
	}
	if _, err := r.Get("silas"); err == nil {
		t.Error("CONTROL: a persona not installed")
	}
}

// The assembled stand-ins (PERSONA_BUNDLES: their folder, e.g. ~/repo/r4t/personas-research/bundles) all load: each
// with its face, its voices and its wake word.
func TestTheAssembledBundles(t *testing.T) {
	root := os.Getenv("PERSONA_BUNDLES")
	if root == "" {
		t.Skip("PERSONA_BUNDLES not set")
	}
	ds, _ := filepath.Glob(filepath.Join(root, "persona-*"))
	if len(ds) == 0 {
		t.Fatal("no bundle there")
	}
	for _, d := range ds {
		b, err := Load(d)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(d), err)
			continue
		}
		for _, f := range Frames {
			if _, ok := b.HasFrame(f); !ok {
				t.Errorf("%s: no %s", b.Name, f)
			}
		}
		t.Logf("%s (%s): voice %s/%s, wake %v, names %v", b.Name, b.Said, b.Voice.Default, b.Voice.Alternative, b.WakeWord != nil, b.Names)
	}
}

// A persona's attires (the user, 2026-12-16: Elio in formal clothes at the office): its heads by attire, in the file's
// order; work on an office's premises, weekend at home, else its first; a frame of the attire's head. CONTROLS: an
// attire's folder outside the bundle, one with no neutral, a name given twice, are refused; a persona without attires
// keeps its one face.
func TestAPersonasAttires(t *testing.T) {
	d := bundle(t, "elio", "# Elio\nYou are Elio.\n", false, true)
	man := filepath.Join(d, "persona.yaml")
	base, _ := os.ReadFile(man)
	os.MkdirAll(filepath.Join(d, "face-work"), 0o755)
	os.WriteFile(filepath.Join(d, "face-work", "neutral.webp"), []byte("work"), 0o644)
	os.WriteFile(man, append(append([]byte(nil), base...), "attires: {weekend: face, work: face-work}\n"...), 0o644)
	b, err := Load(d)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(b.AttireNames(), ","); got != "weekend,work" {
		t.Fatalf("attires %q, in the file's order", got)
	}
	for premises, want := range map[string]string{"office": "work", "house": "weekend", "home": "weekend", "": "weekend", "shop": "weekend"} {
		if got := b.DefaultAttire(premises); got != want {
			t.Errorf("on %q premises: %q, want %q", premises, got, want)
		}
	}
	if p, ok := b.FrameOf("work", "neutral"); !ok || filepath.Base(filepath.Dir(p)) != "face-work" {
		t.Fatalf("work's neutral: %q %v", p, ok)
	}
	if _, ok := b.FrameOf("work", "smile"); ok {
		t.Fatal("a frame its work head does not have")
	}
	if p, ok := b.FrameOf("", "smile"); !ok || filepath.Base(filepath.Dir(p)) != "face" {
		t.Fatalf("no attire: its face: %q %v", p, ok)
	}
	for _, bad := range []string{"attires: {weekend: face, work: ../x}\n", "attires: {weekend: face, work: wake}\n", "attires: {work: face, Work: face-work}\n"} {
		os.WriteFile(man, append(append([]byte(nil), base...), bad...), 0o644)
		if _, err := Load(d); err == nil {
			t.Errorf("taken: %s", bad)
		}
	}
	os.WriteFile(man, base, 0o644)
	if b, err := Load(d); err != nil || b.AttireNames() != nil || b.DefaultAttire("office") != "" || b.FaceOf("work") != b.FaceDir {
		t.Fatalf("no attires: its one face (%v)", err)
	}
}
