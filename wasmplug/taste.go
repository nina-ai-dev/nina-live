package wasmplug

// Her taste for a module (ABI.md: taste): a rule package's host in a plugin (Home Assistant's glow: the bedroom light's
// colours) registers its items, tells what the person kept or skipped, and asks what to offer now, from the semantic
// world's taste model, Nina's (metis-worlds semworld), never a copy in the module. Nina gives her world's taste once
// her world is open (what a host linked into her process had: core.Tasted), else a taste of the plugin's own, in
// memory, for as long as it is loaded. Allocates on her side (each request parsed): a host asks a few times a beat.

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"
	"github.com/tetratelabs/wazero/api"

	"github.com/nina-ai-dev/nina-live/taste"
)

// tasteState is the plugin's own taste, made at its first use when Nina gives none.
type tasteState struct {
	once sync.Once
	mem  *taste.Memory
}

func (p *Plugin) tasteClient() taste.Client {
	if p.c.Taste != nil {
		if t := p.c.Taste(); t != nil {
			return t
		}
	}
	p.t.once.Do(func() { p.t.mem = taste.NewMemory() })
	return p.t.mem
}

// taste(req, out) → n: req is `register {"id","kind","name","ref","tags"}`, `prefer {"id","part","mood","delta"}` or
// `select {"kind","tags","part","mood","exclude"}`; out: select's choice `{"id","p","match","explored"}` (none: the
// failure "none"), else nothing.
func (p *Plugin) fTaste(_ context.Context, m api.Module, st []uint64) {
	outP, outCap := st[2], st[3]
	fail := func(why string) { i32res(st, refuse(m, outP, outCap, why)) }
	verb, arg, _ := strings.Cut(string(view(m, st[0], st[1])), " ")
	t := p.tasteClient()
	switch verb {
	case "register":
		var it sw.Item
		if err := json.Unmarshal([]byte(arg), &it); err != nil || it.ID == "" || it.Kind == "" {
			fail("taste register: {id, kind, name, ref, tags}")
			return
		}
		t.Register(it)
		i32res(st, 0)
	case "prefer":
		var a struct {
			ID    string  `json:"id"`
			Part  string  `json:"part"`
			Mood  string  `json:"mood"`
			Delta float64 `json:"delta"`
		}
		if err := json.Unmarshal([]byte(arg), &a); err != nil || a.ID == "" {
			fail("taste prefer: {id, part, mood, delta}")
			return
		}
		t.Prefer(a.ID, sw.Context{Part: a.Part, Mood: a.Mood}, a.Delta)
		i32res(st, 0)
	case "select":
		var a struct {
			Kind    string   `json:"kind"`
			Tags    []string `json:"tags"`
			Part    string   `json:"part"`
			Mood    string   `json:"mood"`
			Exclude []string `json:"exclude"`
		}
		if err := json.Unmarshal([]byte(arg), &a); err != nil || a.Kind == "" {
			fail("taste select: {kind, tags, part, mood, exclude}")
			return
		}
		c, ok := t.Select(a.Kind, a.Tags, sw.Context{Part: a.Part, Mood: a.Mood}, a.Exclude)
		if !ok {
			fail("none")
			return
		}
		b, _ := json.Marshal(c)
		i32res(st, give(m, outP, outCap, b))
	default:
		fail("taste: register, prefer or select")
	}
}
