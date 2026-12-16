// Package personas reads persona bundles (the maintainer, 2026-12-06: a persona plugin replaces Nina for a short
// period; persona-plugin s-76e348cd, BUNDLE.md "final 1"). A persona is content only, one per plugin:
//
//	persona-<name>/
//	  plugin.yaml       name: persona-<name>, title, version, kind: persona, provides: {persona: <name>}
//	  persona.yaml      the manifest (Manifest)
//	  persona.md        her character: the charter's "Who you are" block (its {{premises.…}} slots are the house's)
//	  temperament.yaml  catalog/persona.yaml's format (her moods, each of the house's eight kinds)
//	  face/             neutral, talk-a, talk-b, blink, smile, depth (.webp): one head for every mood
//	  face-work/        optional: another attire's head (persona.yaml attires: {weekend: face, work: face-work}),
//	                    chosen per persona on her Settings; her panel serves the chosen one as its face
//	  wake/wake.yaml    {model, threshold}: the openWakeWord classifier for her name (optional: the cloud's name
//	                    match alone without it)
//	  CREDIT.md         the card's corner label, "AI-generated", the source's terms
//
// Nina is #0 in the same format (stands_in: false), so nothing of a persona is built into the persona's code.
package personas

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Frames are a face's files (each <frame>.webp); neutral is the one a face cannot do without.
var Frames = []string{"neutral", "talk-a", "talk-b", "blink", "smile", "depth"}

// Manifest is persona.yaml.
type Manifest struct {
	Name     string   `yaml:"name"`      // fixed: the wake word is trained on it
	Said     string   `yaml:"said"`      // as written and spoken
	StandsIn bool     `yaml:"stands_in"` // false only for Nina (#0)
	Names    []string `yaml:"names"`     // what the ears take as addressing her
	Voice    struct {
		Default     string `yaml:"default"`
		Alternative string `yaml:"alternative"`
	} `yaml:"voice"`
	Character   string `yaml:"character"`
	Temperament string `yaml:"temperament"`
	Face        string `yaml:"face"`
	Wake        string `yaml:"wake"`
	Credit      string `yaml:"credit"`
	Looks       string `yaml:"looks"` // optional (Nina's): a head per mood kind
	// Attires: optional, its heads by attire ({weekend: face, work: face-work}), in the file's order; none: its one face
	Attires Attires `yaml:"attires"`
}

// Attires is persona.yaml's attires: each attire's name and its face's folder, in the file's order.
type Attires []Attire

// Attire is one of a persona's heads: its name (work, weekend) and its face's folder (Dir: as read, then the path).
type Attire struct{ Name, Dir string }

func (a *Attires) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errors.New("attires: a map of an attire's name to its face's folder")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		*a = append(*a, Attire{Name: strings.ToLower(strings.TrimSpace(n.Content[i].Value)), Dir: strings.TrimSpace(n.Content[i+1].Value)})
	}
	return nil
}

// Wake is a persona's own wake word: its classifier and threshold.
type Wake struct {
	Model     string  // the .onnx file
	Threshold float64 // 0: the default (0.5)
}

// Bundle is one persona, read from its folder.
type Bundle struct {
	Manifest
	Dir         string // its folder
	Plugin      string // its plugin's name (persona-<name>)
	Title       string
	Version     string
	CharacterMD string // her character block's text
	TempPath    string // temperament.yaml's path
	FaceDir     string // the face's folder ("" none: the card keeps the frames it has)
	WakeWord    *Wake  // nil: none (the cloud's name match only)
}

var claimsNina = regexp.MustCompile(`(?i)\b(i am|i'm|my name is|call me)\s+nina\b`)

// Load reads a persona bundle from its folder. Errors: not a persona plugin, a manifest that does not hold, a
// character a stand-in may not have (one that says she is Nina).
func Load(dir string) (*Bundle, error) {
	var pl struct {
		Name     string         `yaml:"name"`
		Title    string         `yaml:"title"`
		Version  string         `yaml:"version"`
		Kind     string         `yaml:"kind"`
		Provides map[string]any `yaml:"provides"`
	}
	if err := readYAML(filepath.Join(dir, "plugin.yaml"), &pl); err != nil {
		return nil, err
	}
	if pl.Kind != "persona" {
		return nil, fmt.Errorf("%s: kind %q, not persona", pl.Name, pl.Kind)
	}
	b := &Bundle{Dir: dir, Plugin: pl.Name, Title: pl.Title, Version: pl.Version}
	if err := readYAML(filepath.Join(dir, "persona.yaml"), &b.Manifest); err != nil {
		return nil, err
	}
	if b.Name == "" || strings.ContainsAny(b.Name, "/\\ ") {
		return nil, fmt.Errorf("%s: persona.yaml: a name (one word)", pl.Name)
	}
	if b.Said == "" {
		b.Said = strings.ToUpper(b.Name[:1]) + b.Name[1:]
	}
	if len(b.Names) == 0 {
		b.Names = []string{b.Said}
	}
	in := func(rel string) (string, error) { // a file of the bundle's, never outside it
		if rel == "" {
			return "", nil
		}
		p := filepath.Clean(filepath.Join(dir, rel))
		if r, err := filepath.Rel(dir, p); err != nil || strings.HasPrefix(r, "..") {
			return "", fmt.Errorf("%s: %q leaves its folder", b.Name, rel)
		}
		return p, nil
	}
	cp, err := in(b.Character)
	if err != nil {
		return nil, err
	}
	if cp == "" {
		return nil, fmt.Errorf("%s: persona.yaml: its character (persona.md)", b.Name)
	}
	md, err := os.ReadFile(cp)
	if err != nil {
		return nil, fmt.Errorf("%s: its character: %v", b.Name, err)
	}
	b.CharacterMD = string(md)
	if b.StandsIn && claimsNina.MatchString(b.CharacterMD) { // the format's rule: a stand-in never claims to be Nina
		return nil, fmt.Errorf("%s: a stand-in's character says she is Nina", b.Name)
	}
	if b.TempPath, err = in(b.Temperament); err != nil {
		return nil, err
	}
	if b.TempPath != "" {
		if _, err := os.Stat(b.TempPath); err != nil {
			return nil, fmt.Errorf("%s: its temperament: %v", b.Name, err)
		}
	}
	if b.FaceDir, err = in(b.Face); err != nil {
		return nil, err
	}
	if b.FaceDir != "" {
		if _, err := os.Stat(filepath.Join(b.FaceDir, "neutral.webp")); err != nil {
			return nil, fmt.Errorf("%s: its face has no neutral.webp", b.Name)
		}
	}
	seen := map[string]bool{}
	for i, a := range b.Attires {
		if a.Name == "" || strings.ContainsAny(a.Name, "/\\ ") || seen[a.Name] {
			return nil, fmt.Errorf("%s: persona.yaml: attire %q (one word, once)", b.Name, a.Name)
		}
		seen[a.Name] = true
		d, err := in(a.Dir)
		if err != nil {
			return nil, err
		}
		if d == "" {
			return nil, fmt.Errorf("%s: attire %s: its face's folder", b.Name, a.Name)
		}
		if _, err := os.Stat(filepath.Join(d, "neutral.webp")); err != nil {
			return nil, fmt.Errorf("%s: attire %s: its face has no neutral.webp", b.Name, a.Name)
		}
		b.Attires[i].Dir = d
	}
	if b.FaceDir == "" && len(b.Attires) > 0 { // attires and no face: its first attire is its face
		b.FaceDir = b.Attires[0].Dir
	}
	if wp, err := in(b.Wake); err != nil {
		return nil, err
	} else if wp != "" {
		var w struct {
			Model     string  `yaml:"model"`
			Threshold float64 `yaml:"threshold"`
		}
		if readYAML(wp, &w) == nil && w.Model != "" { // a wake word that is not there: the cloud's name match only
			m := filepath.Join(filepath.Dir(wp), w.Model)
			if _, err := os.Stat(m); err == nil {
				b.WakeWord = &Wake{Model: m, Threshold: w.Threshold}
			}
		}
	}
	return b, nil
}

// AttireNames: its attires' names, in order (none: it has one face).
func (b *Bundle) AttireNames() []string {
	var out []string
	for _, a := range b.Attires {
		out = append(out, a.Name)
	}
	return out
}

// DefaultAttire: the attire it wears unless one is chosen: work on an office's premises, weekend in a house or a home,
// when it has them; else its first ("" none).
func (b *Bundle) DefaultAttire(premises string) string {
	if len(b.Attires) == 0 {
		return ""
	}
	want := map[string]string{"office": "work", "house": "weekend", "home": "weekend"}[strings.ToLower(premises)]
	for _, a := range b.Attires {
		if a.Name == want {
			return a.Name
		}
	}
	return b.Attires[0].Name
}

// FaceOf: the face's folder of an attire of its ("" or one it does not have: its face).
func (b *Bundle) FaceOf(attire string) string {
	for _, a := range b.Attires {
		if a.Name == attire {
			return a.Dir
		}
	}
	return b.FaceDir
}

// HasFrame: the face has that frame (its .webp), served for her card.
func (b *Bundle) HasFrame(frame string) (string, bool) { return b.FrameOf("", frame) }

// FrameOf: an attire's face has that frame (its .webp; attire "": its face).
func (b *Bundle) FrameOf(attire, frame string) (string, bool) {
	dir := b.FaceOf(attire)
	if dir == "" {
		return "", false
	}
	ok := false
	for _, f := range Frames {
		ok = ok || f == frame
	}
	if !ok {
		return "", false
	}
	p := filepath.Join(dir, frame+".webp")
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

func readYAML(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %v", filepath.Base(path), err)
	}
	return nil
}

// Registry is the personas she can be: Nina (#0) first, then the installed persona plugins, by name.
type Registry struct {
	Nina   *Bundle
	others map[string]*Bundle
	Errors []string // plugins of kind persona that did not load, and why
}

// NewRegistry reads Nina's own bundle (nina) and each installed plugin folder of kind persona (dirs: any plugin's;
// the others are passed over). A persona that does not load is left out, its reason kept.
func NewRegistry(nina *Bundle, dirs []string) *Registry {
	r := &Registry{Nina: nina, others: map[string]*Bundle{}}
	for _, d := range dirs {
		var pl struct {
			Kind string `yaml:"kind"`
		}
		if readYAML(filepath.Join(d, "plugin.yaml"), &pl) != nil || pl.Kind != "persona" {
			continue
		}
		b, err := Load(d)
		if err != nil {
			r.Errors = append(r.Errors, err.Error())
			continue
		}
		if nina != nil && b.Name == nina.Name {
			r.Errors = append(r.Errors, fmt.Sprintf("%s: Nina's own name", b.Plugin))
			continue
		}
		r.others[b.Name] = b
	}
	return r
}

// Get is the persona of that name ("" or Nina's: Nina).
func (r *Registry) Get(name string) (*Bundle, error) {
	if name == "" || (r.Nina != nil && strings.EqualFold(name, r.Nina.Name)) {
		if r.Nina == nil {
			return nil, errors.New("personas: no Nina")
		}
		return r.Nina, nil
	}
	if b, ok := r.others[strings.ToLower(name)]; ok {
		return b, nil
	}
	return nil, fmt.Errorf("personas: no persona %q installed", name)
}

// List is who can be here: Nina first, then the others by name.
func (r *Registry) List() []*Bundle {
	var out []*Bundle
	if r.Nina != nil {
		out = append(out, r.Nina)
	}
	names := make([]string, 0, len(r.others))
	for n := range r.others {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, r.others[n])
	}
	return out
}
