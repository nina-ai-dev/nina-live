package app

// Who is here (persona-plugin s-76e348cd; the maintainer, 2026-12-06: a stand-in replaces Nina for a while, one head,
// its own voice, temperament and wake word). The registry (personas/) has Nina as #0 and the installed plugins of kind
// persona; the switch is one interface, the panel's action
//
//	persona NAME             who is here now ("" or nina: Nina); her charter's character block, the names that wake
//	                         her and her voice change, the voice session opened anew; memory, world and log stay
//	persona_voice NAME VOICE that persona's voice ("" its own default), kept for it
//	persona_hold NAME MOOD   that persona's temperament held in one of its moods ("" follow her days), kept for it
//	                         (a stand-in's runs in her core while it stands in; Nina's hold is her look, her core's setting)
//
// Each is an event in her log (stream persona: active, prefs), read back at her start; her screens get the list as the
// event "personas" (her Settings: Who is here today, Her voice, Her temperament).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	stdlog "log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-core/core"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	nlog "github.com/nina-ai-dev/nina-core/log"
	"github.com/nina-ai-dev/nina-core/personas"
)

// personaPrefs are a persona's own choices, kept for it.
type personaPrefs struct {
	Voice string `json:"voice,omitempty"` // a Live voice ("" its default)
	Hold  string `json:"hold,omitempty"`  // one of its moods held ("" follow its days)
	// Attire: the attire it wears (persona.yaml attires; "" its default: work in an office, weekend at home)
	Attire string `json:"attire,omitempty"`
}

// personaHost runs the switch for the app.
type personaHost struct {
	reg     *personas.Registry
	charter func(character, said string) (string, error) // her charter with this character block, for who is here
	d       interface {
		SetPersona(system string, names []string, voice string) error
		SetVoiceName(voice string) error
		SetWakeWord(model, label string, threshold float64) error
		Log(kind string, f map[string]any)
	}
	regMu  sync.RWMutex // reg: read again when a plugin is installed or taken away (reload)
	log    *nlog.Log
	webDir string // personas-web: NAME/face → the bundle's face (her panel's /personas/)
	mu     sync.Mutex
	active string
	prefs  map[string]personaPrefs
	// moods: her core's temperaments (nina-core core/standin.go): a stand-in's runs while it stands in, held as kept
	// for it; Nina's own hold is her look, her core's setting (nil: no core)
	moods interface {
		StandIn(name, path string) error
		HoldMood(name, mood string) error
		HeldMood(name string) string
	}
	// premises: what she is bound to (office, house; "" premise-free): which attire a persona wears unless chosen
	premises string
	faceV    map[string]string // each persona's served face's version (its neutral's digest): her card's ?v=
}

// newPersonaHost reads who can be here and who was (her log), and puts each face where her panel serves it.
func newPersonaHost(reg *personas.Registry, L *nlog.Log, webDir, premises string) *personaHost {
	h := &personaHost{reg: reg, log: L, webDir: webDir, premises: premises, prefs: map[string]personaPrefs{}, faceV: map[string]string{}}
	if L != nil {
		L.Read(context.Background(), 0, func(e nlog.Event) error {
			switch e.Kind {
			case "active":
				var a struct{ Name string }
				if json.Unmarshal(e.Data, &a) == nil {
					h.active = a.Name
				}
			case "prefs":
				var p struct {
					Name string
					personaPrefs
				}
				if json.Unmarshal(e.Data, &p) == nil && p.Name != "" {
					h.prefs[p.Name] = p.personaPrefs
				}
			}
			return nil
		}, "persona")
	}
	if _, err := reg.Get(h.active); err != nil { // uninstalled since: Nina
		h.active = ""
	}
	h.faces()
	return h
}

func (h *personaHost) registry() *personas.Registry {
	h.regMu.RLock()
	defer h.regMu.RUnlock()
	return h.reg
}

// reload reads who can be here again from the installed plugins' folders (the maintainer, 2026-12-06: a persona just
// installed was not in her Settings' selector until her next start): the new ones can be chosen at once, each one's
// face is served, and if the one here was taken away, Nina is here again.
func (h *personaHost) reload(dirs []string) {
	if h == nil {
		return
	}
	reg := personas.NewRegistry(h.registry().Nina, dirs)
	h.regMu.Lock()
	h.reg = reg
	h.regMu.Unlock()
	for _, e := range reg.Errors {
		stdlog.Printf("personas: %s", e)
	}
	h.mu.Lock()
	active := h.active
	h.mu.Unlock()
	if _, err := reg.Get(active); err != nil { // the one here was uninstalled: Nina
		if err := h.apply(reg.Nina); err != nil {
			stdlog.Printf("personas: Nina again after %s was taken away: %v", active, err)
		}
		h.mu.Lock()
		h.active = ""
		h.mu.Unlock()
		h.append("active", map[string]any{"name": reg.Nina.Name})
		h.d.Log("persona_here", map[string]any{"name": reg.Nina.Name, "said": reg.Nina.Said, "stands_in": false,
			"text": reg.Nina.Said + " is here now"})
	}
	h.faces()
	h.publish()
}

// personaDirs: the installed plugins' folders (any kind: the registry passes over those that are no persona).
func personaDirs(listed []Plugin) []string {
	var dirs []string
	for _, p := range listed {
		if p.Path != "" {
			dirs = append(dirs, expand(p.Path))
		}
	}
	return dirs
}

// faces copies each persona's face into personas-web (what was there before taken away first).
func (h *personaHost) faces() {
	if h.webDir == "" {
		return
	}
	// emptied, never taken away: her panel serves the folder it opened at her start (an os.Root), and a folder made
	// anew is not that one (the NUC, 2026-12-14: personas installed while she ran showed no face until her restart)
	os.MkdirAll(h.webDir, 0o755) // there even with no face to serve: her panel mounts /personas/ at her start
	if old, err := os.ReadDir(h.webDir); err == nil {
		for _, e := range old {
			os.RemoveAll(filepath.Join(h.webDir, e.Name()))
		}
	}
	v := map[string]string{}
	for _, b := range h.registry().List() {
		if b.FaceDir == "" {
			continue
		}
		// copied, not linked: her panel serves a static folder through an os.Root, which refuses a link out of it
		d := filepath.Join(h.webDir, b.Name, "face")
		if os.MkdirAll(d, 0o755) != nil {
			continue
		}
		attire := h.attireOf(b) // the chosen attire's head is its face: her card asks for /personas/NAME/face
		sum := sha256.New()
		sum.Write([]byte(attire))
		for _, f := range personas.Frames {
			if src, ok := b.FrameOf(attire, f); ok {
				if raw, err := os.ReadFile(src); err == nil {
					os.WriteFile(filepath.Join(d, f+".webp"), raw, 0o644)
					sum.Write(raw)
				}
			}
		}
		v[b.Name] = hex.EncodeToString(sum.Sum(nil))[:12]
	}
	h.mu.Lock()
	h.faceV = v
	h.mu.Unlock()
}

// attireOf: the attire a persona wears: the one chosen for it, else its default on these premises ("" none).
func (h *personaHost) attireOf(b *personas.Bundle) string {
	h.mu.Lock()
	chosen, premises := h.prefs[b.Name].Attire, h.premises
	h.mu.Unlock()
	for _, a := range b.AttireNames() {
		if a == chosen {
			return a
		}
	}
	return b.DefaultAttire(premises)
}

// Active is who is here now.
func (h *personaHost) Active() *personas.Bundle {
	h.mu.Lock()
	n := h.active
	h.mu.Unlock()
	b, _ := h.registry().Get(n)
	return b
}

// wakeWord: the name that wakes who is here (Nina's: the one her config gave her), "" before her start.
func (h *personaHost) wakeWord() string {
	if h == nil {
		return ""
	}
	b := h.Active()
	if b == nil {
		return ""
	}
	if len(b.Names) > 0 && b.Names[0] != "" {
		return b.Names[0]
	}
	return b.Said
}

// voiceOf: the persona's voice: the one kept for it, else its own default.
func (h *personaHost) voiceOf(b *personas.Bundle) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if v := h.prefs[b.Name].Voice; v != "" {
		return v
	}
	return b.Voice.Default
}

// apply makes the dialogue this persona: her charter with its character, its names, its voice; the temperament held
// as kept for it.
func (h *personaHost) apply(b *personas.Bundle) error {
	ch, err := h.charter(b.CharacterMD, b.Said)
	if err != nil {
		return err
	}
	if err := h.d.SetPersona(ch, b.Names, h.voiceOf(b)); err != nil {
		return err
	}
	// the other personas she knows here: a call to one of them is not hers (fsttm-live SetOthers; the maintainer,
	// 2026-12-10: compared here, never through the transcriber)
	if o, ok := h.d.(interface{ SetOthers([]string) }); ok {
		o.SetOthers(h.othersThan(b))
	}
	// her own wake word on the microphone (the maintainer, 2026-12-06: each persona's from the HDMI mic); Nina's (and a
	// persona with none): the config's own; one that does not load leaves the cloud's name match, said in her log
	model, th := "", 0.0
	if b.WakeWord != nil && b.StandsIn {
		model, th = b.WakeWord.Model, b.WakeWord.Threshold
	}
	if err := h.d.SetWakeWord(model, strings.ToUpper(b.Name), th); err != nil {
		h.d.Log("persona_wake_error", map[string]any{"name": b.Name, "err": err.Error()})
	}
	// its temperament: a stand-in's own runs while it stands in, held as kept for it; Nina's own again when she is back,
	// her look as her settings have it (never this host's copy: the fence, nina-controller 2026-12-25)
	if h.moods != nil {
		name, path := "", ""
		if b.StandsIn {
			name, path = b.Name, b.TempPath
		}
		if err := h.moods.StandIn(name, path); err != nil {
			h.d.Log("persona_temperament_error", map[string]any{"name": b.Name, "err": err.Error()})
		} else if name != "" && path != "" {
			h.mu.Lock()
			hold := h.prefs[b.Name].Hold
			h.mu.Unlock()
			if err := h.moods.HoldMood(name, hold); err != nil {
				h.d.Log("persona_temperament_error", map[string]any{"name": b.Name, "err": err.Error()})
			}
		}
	}
	return nil
}

func (h *personaHost) append(kind string, data any) {
	if h.log != nil {
		h.log.Append(float64(time.Now().UnixNano())/1e9, "persona", kind, "", "", data, 1)
	}
}

// Action is the panel's persona actions; false: not one of them.
func (h *personaHost) Action(action, arg string) (bool, error) {
	if h == nil {
		return false, nil
	}
	switch action {
	case "persona":
		name := strings.ToLower(strings.TrimSpace(arg))
		b, err := h.registry().Get(name)
		if err != nil {
			return true, err
		}
		if err := h.apply(b); err != nil {
			return true, err
		}
		h.mu.Lock()
		h.active = b.Name
		h.mu.Unlock()
		h.append("active", map[string]any{"name": b.Name})
		say := fmt.Sprintf("%s is here now", b.Said)
		if b.StandsIn {
			say += ", standing in for Nina"
		}
		h.d.Log("persona_here", map[string]any{"name": b.Name, "said": b.Said, "stands_in": b.StandsIn, "text": say})
		h.publish()
		return true, nil
	case "persona_attire":
		name, val, _ := strings.Cut(strings.TrimSpace(arg), " ")
		b, err := h.registry().Get(strings.ToLower(name))
		if err != nil {
			return true, err
		}
		val = strings.ToLower(strings.TrimSpace(val))
		if val != "" && !contains(b.AttireNames(), val) {
			return true, fmt.Errorf("persona_attire: %q is not one of %s's attires", val, b.Said)
		}
		h.mu.Lock()
		p := h.prefs[b.Name]
		p.Attire = val
		h.prefs[b.Name] = p
		h.mu.Unlock()
		h.append("prefs", map[string]any{"name": b.Name, "voice": p.Voice, "hold": p.Hold, "attire": p.Attire})
		h.faces() // its face is the chosen attire's now; its version changes, so an open card loads it again
		h.publish()
		return true, nil
	case "persona_voice", "persona_hold":
		name, val, _ := strings.Cut(strings.TrimSpace(arg), " ")
		b, err := h.registry().Get(strings.ToLower(name))
		if err != nil {
			return true, err
		}
		val = strings.TrimSpace(val)
		h.mu.Lock()
		p := h.prefs[b.Name]
		h.mu.Unlock()
		voice := action == "persona_voice"
		if voice {
			if val != "" && !contains(dialogue.LiveVoices, val) {
				return true, fmt.Errorf("persona_voice: %q is not one of the Live voices", val)
			}
			p.Voice = val
		} else {
			if val != "" && !contains(moodsOf(b), val) {
				return true, fmt.Errorf("persona_hold: %q is not one of %s's moods", val, b.Said)
			}
			p.Hold = val
		}
		h.mu.Lock()
		h.prefs[b.Name] = p
		here := h.active == b.Name || (h.active == "" && !b.StandsIn)
		h.mu.Unlock()
		h.append("prefs", map[string]any{"name": b.Name, "voice": p.Voice, "hold": p.Hold, "attire": p.Attire})
		switch {
		case !voice && !b.StandsIn && h.moods != nil: // Nina's hold is her look: hers whoever is here
			if err := h.moods.HoldMood("", p.Hold); err != nil {
				return true, err
			}
		case !here: // a stand-in's, at its next coming
		case voice: // the one here now: at once
			if err := h.d.SetVoiceName(h.voiceOf(b)); err != nil {
				return true, err
			}
		case h.moods != nil && b.TempPath != "":
			if err := h.moods.HoldMood(b.Name, p.Hold); err != nil {
				return true, err
			}
		}
		h.publish()
		return true, nil
	}
	return false, nil
}

// around runs an action of her core's own; if it moved Nina's hold (her look, set on her Settings' Nina card), Who is here
// today says so at once, not at its next publish (claudia's 'not done' of 2026-12-25, nina-controller's order).
func (h *personaHost) around(act func() (bool, error)) (bool, error) {
	if h == nil || h.moods == nil {
		return act()
	}
	before := h.moods.HeldMood("")
	ok, err := act()
	if h.moods.HeldMood("") != before {
		h.publish()
	}
	return ok, err
}

// moodsOf: a persona's moods (its temperament's), in their order.
func moodsOf(b *personas.Bundle) []string {
	if b.TempPath == "" {
		return nil
	}
	raw, err := os.ReadFile(b.TempPath)
	if err != nil {
		return nil
	}
	var t struct {
		Moods yaml.Node `yaml:"moods"`
	}
	if yaml.Unmarshal(raw, &t) != nil || t.Moods.Kind != yaml.MappingNode {
		return nil
	}
	var out []string
	for i := 0; i+1 < len(t.Moods.Content); i += 2 {
		out = append(out, t.Moods.Content[i].Value)
	}
	return out
}

// publish tells her screens who can be here, who is, and each one's choices (the event personas).
func (h *personaHost) publish() {
	h.mu.Lock()
	active := h.active
	prefs := map[string]personaPrefs{}
	for k, v := range h.prefs {
		prefs[k] = v
	}
	faceV := h.faceV
	h.mu.Unlock()
	if b, err := h.registry().Get(active); err == nil {
		active = b.Name
	}
	var list []map[string]any
	for _, b := range h.registry().List() {
		// names: what the ears take as addressing it (her screens drop a noise heard as one of them: nina-kiosk nina-who.js)
		e := map[string]any{"name": b.Name, "said": b.Said, "names": b.Names, "stands_in": b.StandsIn, "credit": b.Credit,
			"voice": b.Voice.Default, "alternative": b.Voice.Alternative, "moods": moodsOf(b), "face": b.FaceDir != ""}
		if p, ok := prefs[b.Name]; ok {
			e["chosen_voice"], e["hold"] = p.Voice, p.Hold
		}
		if !b.StandsIn && h.moods != nil { // Nina's hold is her look, as her settings have it now
			e["hold"] = h.moods.HeldMood("")
		}
		if v := faceV[b.Name]; v != "" {
			e["face_v"] = v // her card's ?v= for its frames: a new attire, a new version
		}
		if as := b.AttireNames(); len(as) > 0 {
			e["attires"], e["attire"] = as, h.attireOf(b)
		}
		list = append(list, e)
	}
	voices := append([]string(nil), dialogue.LiveVoices...)
	sort.Strings(voices)
	h.d.Log("personas", map[string]any{"list": list, "active": active, "voices": voices, "errors": h.registry().Errors})
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// startPersonas builds who can be here (Nina as #0 from her own files: her character, temperament, name and voice;
// then each installed plugin of kind persona), and makes the dialogue who was here before her start.
func startPersonas(nina *personas.Bundle, cc core.Config, k *core.Core, d *dialogue.Dialogue, L *nlog.Log, listed []Plugin,
	charter func(character, said string) (string, error), webDir, premises string) *personaHost {
	if nina == nil {
		return nil
	}
	nina = ninaCopy(nina)
	if nina.TempPath == "" { // her temperament: her rules' (the composition's persona.yaml), unless her plugin has one
		nina.TempPath = cc.Temperament
	}
	if k != nil && k.Cfg.WakeName != "" { // the name the person gave her (her Settings)
		nina.Names = []string{k.Cfg.WakeName}
	}
	h := newPersonaHost(personas.NewRegistry(nina, personaDirs(listed)), L, webDir, premises)
	h.d, h.charter = d, charter
	if k != nil {
		h.moods = k
	}
	for _, e := range h.registry().Errors {
		stdlog.Printf("personas: %s", e)
	}
	if b := h.Active(); b != nil && b.StandsIn {
		if err := h.apply(b); err != nil {
			stdlog.Printf("personas: %s at her start: %v (Nina instead)", b.Name, err)
			h.active = ""
		} else {
			stdlog.Printf("personas: %s is here (since before her start)", b.Said)
		}
	}
	h.publish()
	return h
}

// othersThan: the names of every persona she knows here but b (their own names, not b's even if shared).
func (h *personaHost) othersThan(b *personas.Bundle) []string {
	mine := map[string]bool{}
	for _, n := range b.Names {
		mine[strings.ToLower(strings.TrimSpace(n))] = true
	}
	var out []string
	for _, o := range h.registry().List() {
		if o.Name == b.Name {
			continue
		}
		for _, n := range o.Names {
			if k := strings.ToLower(strings.TrimSpace(n)); k != "" && !mine[k] {
				out = append(out, n)
			}
		}
	}
	return out
}

// ninaOf is Nina herself (#0): her persona plugin (personas/nina: plugin.yaml, persona.yaml, persona.md), as every
// persona is (the user, 2026-12-14: "Nina character and Nina voice should be only in Nina plugin"). path is the
// config's persona: her plugin's folder, or a character file as before (a phone's assets: nina/nina.md); a config
// from before names prompts/nina.md, gone from there: her plugin beside it (../personas/nina) is read.
func ninaOf(path string) (*personas.Bundle, error) {
	p := expand(path)
	if p == "" {
		return nil, fmt.Errorf("no persona")
	}
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		return personas.Load(p)
	}
	md, err := os.ReadFile(p)
	if err == nil {
		b := &personas.Bundle{CharacterMD: string(md), Plugin: "persona-nina", Title: "Nina"}
		b.Name, b.Said, b.Names, b.Voice.Default = "nina", "Nina", []string{"Nina"}, "Zephyr"
		b.Credit = "Claudia by anabology · AI-generated"
		return b, nil
	}
	if d := filepath.Join(filepath.Dir(filepath.Dir(p)), "personas", "nina"); fileExists(filepath.Join(d, "plugin.yaml")) {
		return personas.Load(d)
	}
	return nil, err
}

// ninaCopy: her bundle, its lists her own (the host sets her names).
func ninaCopy(b *personas.Bundle) *personas.Bundle {
	c := *b
	c.Names = append([]string(nil), b.Names...)
	return &c
}
