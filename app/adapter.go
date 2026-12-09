package app

// A plugin's adapter to her ontology (nina-narratives methodology/ONTOLOGY-FIRST.md, step 4; the maintainer,
// 2026-12-09): ontology.yaml beside its plugin.yaml names each of its own tools as a read, its own state, or a deed
// on a class. A tool it does not name is not offered to her tasks (hidden: nothing says what it would do to the
// world). A read is called as it is. A deed is asked of her rules first, as a person's request carried by the task,
// and called only when they admit it; what became of it is told back (done, or not).
//
//	tools:
//	  tuya_devices: read
//	  lamp_dim:     {deed: set, class: lighting}
//	  tuya_control: {class: function, by: action, deeds: {"on": begin, "off": end, brightness: set}}
//
// by: the argument whose value says which deed; a value with no deed is a read.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// toolTie is one tool's place in the ontology.
type toolTie struct {
	Read  bool              // read or own: changes nothing of the world
	Deed  string            `yaml:"deed"`
	Class string            `yaml:"class"`
	By    string            `yaml:"by"`
	Deeds map[string]string `yaml:"deeds"`
}

func (t *toolTie) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		if n.Value != "read" && n.Value != "own" {
			return fmt.Errorf("line %d: %q (read, own, or a deed on a class)", n.Line, n.Value)
		}
		t.Read = true
		return nil
	}
	type plain toolTie
	if err := n.Decode((*plain)(t)); err != nil {
		return err
	}
	if t.Class == "" || (t.Deed == "") == (t.By == "" || len(t.Deeds) == 0) {
		return fmt.Errorf("line %d: a class with one deed, or with by and deeds", n.Line)
	}
	return nil
}

// deed: the deed this call is ("" a read).
func (t toolTie) deed(args map[string]any) string {
	if t.Read {
		return ""
	}
	if t.Deed != "" {
		return t.Deed
	}
	return t.Deeds[fmt.Sprint(args[t.By])]
}

// readAdapter reads a plugin folder's ontology.yaml → its tools' ties (nil: no file, or one that does not read: every
// tool hidden, and why).
func readAdapter(dir string) (map[string]toolTie, error) {
	b, err := os.ReadFile(filepath.Join(dir, "ontology.yaml"))
	if err != nil {
		return nil, fmt.Errorf("no ontology.yaml")
	}
	var a struct {
		Tools map[string]toolTie `yaml:"tools"`
	}
	if err := yaml.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("ontology.yaml: %v", err)
	}
	return a.Tools, nil
}

// Judge asks her rules about a deed a plugin's tool would do (core.JudgeDeed): done, to call with what became of it
// when admitted; or the refusal to give the task.
type Judge func(plugin, tool, deed, class string) (done func(ok bool), refusal string)

// tied gives a plugin's tools to her tasks by its adapter: the unnamed hidden, the deeds judged first.
func tied(plugin, dir string, ts []tasks.Tool, judge Judge, logf func(string, ...any)) []tasks.Tool {
	ties, err := readAdapter(dir)
	if err != nil && len(ts) > 0 {
		logf("plugin %s: %v: its %d tools are hidden from her tasks", plugin, err, len(ts))
		return nil
	}
	out := make([]tasks.Tool, 0, len(ts))
	for _, t := range ts {
		tie, ok := ties[t.Name]
		if !ok {
			logf("plugin %s: tool %s is not named in its ontology.yaml: hidden from her tasks", plugin, t.Name)
			continue
		}
		if !tie.Read && judge != nil {
			call, name := t.Call, t.Name
			t.Call = func(ctx context.Context, args map[string]any) (string, string) {
				deed := tie.deed(args)
				if deed == "" {
					return call(ctx, args)
				}
				done, refusal := judge(plugin, name, deed, tie.Class)
				if refusal != "" {
					return "refused", refusal
				}
				status, text := call(ctx, args)
				done(status != "error" && status != "refused")
				return status, text
			}
		}
		out = append(out, t)
	}
	return out
}
