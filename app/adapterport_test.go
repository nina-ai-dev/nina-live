package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// tieView: a tool's ties as her host uses them: a read (of a class), her host's, or each value's deed on its class.
func tieView(ties map[string]toolTie) []string {
	var out []string
	for name, t := range ties {
		switch {
		case t.Host:
			out = append(out, name+": host")
		case t.Read:
			out = append(out, name+": read "+t.Reads)
		case t.Deed != "":
			out = append(out, fmt.Sprintf("%s: %s %s", name, t.Deed, t.Class))
		default:
			for v := range t.Deeds {
				d, c := t.deed(map[string]any{t.By: v})
				out = append(out, fmt.Sprintf("%s %s=%s: %s %s", name, t.By, v, d, c))
			}
		}
	}
	sort.Strings(out)
	return out
}

// providedSets: each skill's classes as a set (sorted): rows come sorted, a YAML list as written.
func providedSets(p map[string][]string) string {
	out := map[string][]string{}
	for skill, cs := range p {
		out[skill] = slices.Sorted(slices.Values(cs))
	}
	return fmt.Sprint(out)
}

// onlyThe: a copy of an adapter fixture with only one of its two forms (port.rows, or ontology.yaml).
func onlyThe(t *testing.T, plugin, file string, change func(string) string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), plugin)
	os.MkdirAll(dir, 0o755)
	b, err := os.ReadFile(filepath.Join("testdata/adapters", plugin, file))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if change != nil {
		s = change(s)
	}
	os.WriteFile(filepath.Join(dir, file), []byte(s), 0o600)
	return dir
}

// AN ADAPTER READ AS ITS PORT IS THE SAME TO HER HOST AS ITS ONTOLOGY.YAML (s-bc9a6dee O4, step B; skills/nina/
// plugin-writing 4d): a plugin that ships port.rows has its tools tied by them, its skills provided, its deeds listed
// for plans and for what her tasks can do, as from the YAML it replaces. Two unrelated plugins: tuya (a device plugin
// whose one tool is three deeds by its action, their class its light's is_a) and travel (reads, notions, a skill).
// CONTROL: a port that says one thing otherwise (brightness as begin) is told apart, so the comparison has teeth.
func TestAnAdapterReadAsItsPortIsItsYAML(t *testing.T) {
	for _, plugin := range []string{"tuya", "travel"} {
		t.Run(plugin, func(t *testing.T) {
			rows, yml := onlyThe(t, plugin, "port.rows", nil), onlyThe(t, plugin, "ontology.yaml", nil)
			fromRows, err := adapterOf(rows)
			if err != nil {
				t.Fatalf("its port: %v", err)
			}
			fromYAML, err := adapterOf(yml)
			if err != nil {
				t.Fatalf("its ontology.yaml: %v", err)
			}
			if a, b := tieView(fromRows.ties), tieView(fromYAML.ties); !slices.Equal(a, b) {
				t.Errorf("ties from its port %v, from its YAML %v", a, b)
			}
			if a, b := providedSets(fromRows.provides), providedSets(fromYAML.provides); a != b { // a set of classes
				t.Errorf("provides from its port %s, from its YAML %s", a, b)
			}
			byRows, byYAML := []Plugin{{Name: plugin, Path: rows}}, []Plugin{{Name: plugin, Path: yml}}
			if a, b := tasksCan(byRows, nil), tasksCan(byYAML, nil); !slices.Equal(a, b) {
				t.Errorf("what her tasks can do, from its port %v, from its YAML %v", a, b)
			}
			if a, b := fmt.Sprint(stepTools(byRows, nil, nil)), fmt.Sprint(stepTools(byYAML, nil, nil)); a != b {
				t.Errorf("plan steps from its port %s, from its YAML %s", a, b)
			}
		})
	}
	t.Run("CONTROL: a port that says brightness is begin", func(t *testing.T) {
		other := onlyThe(t, "tuya", "port.rows", func(s string) string {
			return strings.Replace(s, "h brightness set *tuya_light", "h brightness begin *tuya_light", 1)
		})
		a, err := adapterOf(other)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := adapterOf(onlyThe(t, "tuya", "ontology.yaml", nil))
		if slices.Equal(tieView(a.ties), tieView(b.ties)) {
			t.Errorf("told the same: %v", tieView(a.ties))
		}
	})
}

// A PORT'S TOOLS ARE TIED BY ITS ROWS (O4 step B): tuya_control with action=on is begin on lighting, the class her
// ontology states for a tuya light (is_a), never a class written in Go; an action with no row is a read, as with
// its YAML. CONTROLS: a tool its port does not name is hidden from her tasks; a port whose device type has no class
// of hers (its is_a row gone) does not read, and every tool of the plugin is hidden, with the reason.
func TestAPortsToolsAreTiedByItsRows(t *testing.T) {
	dir := onlyThe(t, "tuya", "port.rows", nil)
	a, err := adapterOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	tie := a.ties["tuya_control"]
	if d, c := tie.deed(map[string]any{"action": "on"}); d != "begin" || c != "lighting" {
		t.Errorf("action=on is %s %s, want begin lighting", d, c)
	}
	if d, _ := tie.deed(map[string]any{"action": "toggle"}); d != "" {
		t.Errorf("an action with no row is %s, want a read", d)
	}
	tool := func(name string) tasks.Tool {
		return tasks.Tool{Name: name, Call: func(context.Context, map[string]any) (string, string) { return "done", "" }}
	}
	var said []string
	logf := func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }
	var kept []string
	for _, t := range tied("tuya", dir, []tasks.Tool{tool("tuya_control"), tool("tuya_devices"), tool("tuya_unnamed")}, nil, nil, nil, logf) {
		kept = append(kept, t.Name)
	}
	if !slices.Equal(kept, []string{"tuya_control", "tuya_devices"}) {
		t.Errorf("CONTROL: her tasks got %v, want the two its port names", kept)
	}
	untyped := onlyThe(t, "tuya", "port.rows", func(s string) string {
		return strings.Replace(s, "h *tuya_light lighting\n", "", 1)
	})
	said = nil
	if got := tied("tuya", untyped, []tasks.Tool{tool("tuya_control")}, nil, nil, nil, logf); len(got) != 0 {
		t.Errorf("CONTROL: a device type with no class of hers, and its tools were given: %v", got)
	}
	if len(said) == 0 || !strings.Contains(said[0], "port.rows") {
		t.Errorf("CONTROL: hidden without the reason: %v", said)
	}
}
