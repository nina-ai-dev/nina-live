package app

import (
	"context"
	"fmt"
	"github.com/nina-ai-dev/nina-core/dialoguegate"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-core/tasks"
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
			out = append(out, fmt.Sprintf("%s: %s %s%s", name, t.Deed, t.Class, reachView(t.Reaches)))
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

// reachView: the parts of a thing a deed reaches, as told ("" none said: any).
func reachView(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return " reaches " + strings.Join(slices.Sorted(slices.Values(parts)), ",")
}

// meantView: every deed a plugin's tools can be (toolTie.meant), "tool by=value: deed class"; with classes false, the
// deeds alone, for a port whose deeds are each kind's against its YAML's one class.
func meantView(ties map[string]toolTie, classes bool) []string {
	var out []string
	for name, t := range ties {
		for _, m := range t.meant() {
			line := name
			if m.value != "" {
				line += " " + t.By + "=" + m.value
			}
			line += ": " + m.deed
			if classes {
				line += " " + m.class
			}
			if !slices.Contains(out, line) {
				out = append(out, line)
			}
		}
	}
	sort.Strings(out)
	return out
}

// perKind: a plugin whose port says each kind's deed where its YAML said one class for all (the exception to the
// table test): what its port's deeds are on each kind, what her tasks can then do, and the steps her plans have.
var perKind = map[string]struct{ deeds, can, steps []string }{
	"tuya": { // a light's on, off and brightness are lighting; a switch's on and off a function of the home
		deeds: []string{"tuya_control action=brightness: set lighting", "tuya_control action=off: end function",
			"tuya_control action=off: end lighting", "tuya_control action=on: begin function", "tuya_control action=on: begin lighting"},
		can:   []string{"function: begin, end", "lighting: begin, end, set"},
		steps: []string{"begin function", "begin lighting", "end function", "end lighting", "set lighting"},
	},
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
// whose one tool is three deeds by its action, their class its light's is_a) and travel (reads, notions, a skill);
// and host, prana, feeds and search, migrated after them (a read and a sign; reads and signs; reads, deeds on a record
// and two skills; a skill alone); google (nine reads, nine deeds on her records and people, five skills) and
// communication (notions and two skills, no tools), each a copy of its plugin's port and of the ontology.yaml it retires;
// kitchen (six reads, four deeds on her entries and plans, two of her host's tools, a skill).
// CONTROL: a port that says one thing otherwise (brightness as begin) is told apart, so the comparison has teeth.
func TestAnAdapterReadAsItsPortIsItsYAML(t *testing.T) {
	for _, plugin := range []string{"tuya", "travel", "host", "prana", "feeds", "search", "google", "communication", "kitchen"} {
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
			byRows, byYAML := []Plugin{{Name: plugin, Path: rows}}, []Plugin{{Name: plugin, Path: yml}}
			if want, ok := perKind[plugin]; ok { // its deeds are each kind's: the same deeds, each on its kind's class
				if a, b := meantView(fromRows.ties, false), meantView(fromYAML.ties, false); !slices.Equal(a, b) {
					t.Errorf("deeds from its port %v, from its YAML %v", a, b)
				}
				if a := meantView(fromRows.ties, true); !slices.Equal(a, want.deeds) {
					t.Errorf("each kind's deeds from its port %v, want %v", a, want.deeds)
				}
				if a := tasksCan(byRows, nil); !slices.Equal(a, want.can) {
					t.Errorf("what her tasks can do, from its port %v, want %v", a, want.can)
				}
				if a := slices.Sorted(maps.Keys(stepTools(byRows, nil, nil))); !slices.Equal(a, want.steps) {
					t.Errorf("plan steps from its port %v, want %v", a, want.steps)
				}
			} else {
				if a, b := tieView(fromRows.ties), tieView(fromYAML.ties); !slices.Equal(a, b) {
					t.Errorf("ties from its port %v, from its YAML %v", a, b)
				}
				if a, b := tasksCan(byRows, nil), tasksCan(byYAML, nil); !slices.Equal(a, b) {
					t.Errorf("what her tasks can do, from its port %v, from its YAML %v", a, b)
				}
				if a, b := fmt.Sprint(stepTools(byRows, nil, nil)), fmt.Sprint(stepTools(byYAML, nil, nil)); a != b {
					t.Errorf("plan steps from its port %s, from its YAML %s", a, b)
				}
			}
			if a, b := providedSets(fromRows.provides), providedSets(fromYAML.provides); a != b { // a set of classes
				t.Errorf("provides from its port %s, from its YAML %s", a, b)
			}
		})
	}
	// kitchen's stock and coming (her host's settings over its tools' fields) are its host.yaml's beside its port, as
	// its ontology.yaml's were. CONTROL: a host.yaml without them reads no stock and nothing coming.
	t.Run("kitchen: its stock and what is coming", func(t *testing.T) {
		withHost := func(host string) string {
			dir := onlyThe(t, "kitchen", "port.rows", nil)
			os.WriteFile(filepath.Join(dir, "host.yaml"), []byte(host), 0o600)
			return dir
		}
		b, err := os.ReadFile("testdata/adapters/kitchen/host.yaml")
		if err != nil {
			t.Fatal(err)
		}
		byRows := []Plugin{{Name: "kitchen", Path: withHost(string(b))}}
		byYAML := []Plugin{{Name: "kitchen", Path: onlyThe(t, "kitchen", "ontology.yaml", nil)}}
		on := func(string) bool { return false }
		if a, b := fmt.Sprint(stocksOf(byRows, on, t.Logf)), fmt.Sprint(stocksOf(byYAML, on, t.Logf)); a != b || !strings.Contains(a, "kitchen_stock") {
			t.Errorf("its stock from its host.yaml %s, from its YAML %s", a, b)
		}
		if a, b := fmt.Sprint(comingsOf(byRows, on, t.Logf)), fmt.Sprint(comingsOf(byYAML, on, t.Logf)); a != b || !strings.Contains(a, "kitchen_week") {
			t.Errorf("what is coming from its host.yaml %s, from its YAML %s", a, b)
		}
		none := []Plugin{{Name: "kitchen", Path: withHost("readings: {tool: kitchen_readings}\ntold: {tool: kitchen_told}\n")}}
		if s, c := stocksOf(none, on, nil), comingsOf(none, on, nil); len(s) != 0 || len(c) != 0 {
			t.Errorf("CONTROL: a host.yaml without stock or coming read %v and %v", s, c)
		}
	})
	t.Run("CONTROL: a port that says following a feed is removing one", func(t *testing.T) {
		other := onlyThe(t, "feeds", "port.rows", func(s string) string {
			return strings.Replace(s, "h feeds_follow add feed", "h feeds_follow remove feed", 1)
		})
		a, err := adapterOf(other)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := adapterOf(onlyThe(t, "feeds", "ontology.yaml", nil))
		if slices.Equal(tieView(a.ties), tieView(b.ties)) {
			t.Errorf("told the same: %v", tieView(a.ties))
		}
	})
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
	// the two adapters migrated with nina-google-plugin's and nina-communication-plugin's ports (claudia): a share said as
	// an add, and a contact book without its groups, are told apart from their YAML too
	t.Run("CONTROL: google's port says a share is an add", func(t *testing.T) {
		a, err := adapterOf(onlyThe(t, "google", "port.rows", func(s string) string {
			return strings.Replace(s, "h google_doc_share publish record", "h google_doc_share add record", 1)
		}))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := adapterOf(onlyThe(t, "google", "ontology.yaml", nil))
		if slices.Equal(tieView(a.ties), tieView(b.ties)) {
			t.Errorf("told the same: %v", tieView(a.ties))
		}
	})
	// google's invite and share reach a contact at mail only (reaches rows, runtime 80c4ad2): offered for a contact
	// known by mail, never one known only by WhatsApp; a deed that says no reach is offered for any. CONTROL: its port
	// without the reaches rows is told apart from its YAML, which says reaches: [mail].
	t.Run("google's invite and share reach mail only", func(t *testing.T) {
		a, err := adapterOf(onlyThe(t, "google", "port.rows", nil))
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range []string{"google_calendar_invite", "google_doc_share"} {
			if tie := a.ties[tool]; !tie.reaches("mail") || tie.reaches("whatsapp") {
				t.Errorf("%s reaches %v: want mail only", tool, tie.Reaches)
			}
		}
		if tie := a.ties["google_calendar_add"]; !tie.reaches("whatsapp") {
			t.Errorf("google_calendar_add says no reach, so any: %v", tie.Reaches)
		}
	})
	t.Run("CONTROL: google's port without its reaches rows", func(t *testing.T) {
		a, err := adapterOf(onlyThe(t, "google", "port.rows", func(s string) string {
			return strings.NewReplacer("h google_calendar_invite mail\n", "", "h google_doc_share mail\n", "").Replace(s)
		}))
		if err != nil {
			t.Fatal(err)
		}
		if a.ties["google_doc_share"].reaches("whatsapp") == false {
			t.Fatalf("the rows were not changed: %v", a.ties["google_doc_share"].Reaches)
		}
		b, _ := adapterOf(onlyThe(t, "google", "ontology.yaml", nil))
		if slices.Equal(tieView(a.ties), tieView(b.ties)) {
			t.Errorf("told the same: %v", tieView(a.ties))
		}
	})
	t.Run("CONTROL: communication's port drops the groups from its contacts", func(t *testing.T) {
		a, err := adapterOf(onlyThe(t, "communication", "port.rows", func(s string) string {
			return strings.Replace(s, "h contacts group\n", "", 1)
		}))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := adapterOf(onlyThe(t, "communication", "ontology.yaml", nil))
		if providedSets(a.provides) == providedSets(b.provides) {
			t.Errorf("told the same: %s", providedSets(a.provides))
		}
	})
}

// A PORT'S TOOLS ARE TIED BY ITS ROWS (O4 step B): tuya_control with action=on on a light is begin on lighting, the class her
// ontology states for a tuya light (is_a), never a class written in Go; an action with no row is a read, as with
// its YAML. CONTROLS: a tool its port does not name is hidden from her tasks; a port whose device type has no class
// of hers (its is_a row gone) does not read, and every tool of the plugin is hidden, with the reason.
func TestAPortsToolsAreTiedByItsRows(t *testing.T) {
	dir := onlyThe(t, "tuya", "port.rows", nil)
	a, err := adapterOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := declareDeviceAs("tuya", "hall light", "dj"); err != nil {
		t.Fatal(err)
	}
	tie := a.ties["tuya_control"]
	if d, c := tie.deed(map[string]any{"action": "on", "device": "hall light"}); d != "begin" || c != "lighting" {
		t.Errorf("action=on on a light is %s %s, want begin lighting", d, c)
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

// A DEED OVER SEVERAL KINDS OF DEVICE IS THE CALLED DEVICE'S KIND'S (O4 step D): one switch tool for a plugin's lamp
// and its dehumidifier; her host declared each device's kind (declareDevice), and her rules are asked for begin on
// lighting for the lamp, begin on dehumidifying for the dehumidifier: the class each kind has in her ontology, two
// unrelated ones. CONTROLS: a device whose kind was never declared, a call naming no device, and a device forgotten
// are refused before anything is done, with no deed guessed and the plugin never called; a kind its port does not
// have is refused at declaring.
func TestADeedOverKindsIsTheCalledDevicesKinds(t *testing.T) {
	dir := onlyThe(t, "kinds", "port.rows", nil)
	if _, err := adapterOf(dir); err != nil {
		t.Fatal(err)
	}
	for name, typ := range map[string]string{"Desk lamp": "kinds_lamp", "dry1": "kinds_dehumidifier"} {
		if err := declareDevice("kinds", name, typ); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	judge := func(_ context.Context, plugin, tool, deed, class string, said dialoguegate.Said) (func(bool), string) {
		asked = append(asked, deed+" "+class)
		return func(bool) {}, ""
	}
	var ran int
	sw := tasks.Tool{Name: "kinds_switch", Call: func(context.Context, map[string]any) (string, string) { ran++; return "done", "" }}
	got := tied("kinds", dir, []tasks.Tool{sw}, judge, nil, nil, t.Logf)
	if len(got) != 1 {
		t.Fatalf("tools given: %d", len(got))
	}
	call := func(args map[string]any) (string, string) { return got[0].Call(context.Background(), args) }
	for _, c := range []struct {
		device, action, want string
	}{{"desk lamp", "on", "begin lighting"}, {"dry1", "on", "begin dehumidifying"}, {"dry1", "off", "end dehumidifying"}} {
		asked = nil
		if status, text := call(map[string]any{"device": c.device, "action": c.action}); status != "done" {
			t.Errorf("%s %s: %s %s", c.action, c.device, status, text)
		}
		if !slices.Equal(asked, []string{c.want}) {
			t.Errorf("%s %s: her rules were asked %v, want [%s]", c.action, c.device, asked, c.want)
		}
	}
	if err := declareDevice("kinds", "fan9", "kinds_fan"); err == nil {
		t.Errorf("CONTROL: a kind its port does not have was declared")
	}
	declareDevice("kinds", "dry1", "") // it went
	asked, ran = nil, 0
	for _, args := range []map[string]any{{"device": "fan9", "action": "on"}, {"action": "on"}, {"device": "dry1", "action": "on"}} {
		if status, text := call(args); status != "refused" || text == "" {
			t.Errorf("CONTROL: %v: %s %q, want refused with the reason", args, status, text)
		}
	}
	if len(asked) != 0 || ran != 0 {
		t.Errorf("CONTROL: a deed guessed for an undeclared device: rules asked %v, plugin called %d times", asked, ran)
	}
}

// A PORTED PLUGIN'S WATCH IS IN ITS HOST.YAML (O4, Q4): with its adapter a port, travel's watch (her host's setting
// over its tools' fields, not a cast) moves to host.yaml, and her host holds the same journey from it as from the
// ontology.yaml it replaces. CONTROL: a watch in host.yaml that is not whole is left out, and her log names host.yaml.
func TestAPortedPluginsWatchIsInItsHostYAML(t *testing.T) {
	ported := onlyThe(t, "travel", "port.rows", nil)
	b, _ := os.ReadFile("testdata/adapters/travel/host.yaml")
	os.WriteFile(filepath.Join(ported, "host.yaml"), b, 0o600)
	before := onlyThe(t, "travel", "ontology.yaml", nil)
	var said []string
	logf := func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }
	a, b2 := holdsOf([]Plugin{{Name: "travel", Path: ported}}, nil, logf), holdsOf([]Plugin{{Name: "travel", Path: before}}, nil, logf)
	if len(a) == 0 || fmt.Sprint(a) != fmt.Sprint(b2) {
		t.Errorf("held from its host.yaml %v, from its ontology.yaml %v", a, b2)
	}
	os.WriteFile(filepath.Join(ported, "host.yaml"), []byte(strings.Replace(string(b), "read: travel_journeys", "", 1)), 0o600)
	said = nil
	if got := holdsOf([]Plugin{{Name: "travel", Path: ported}}, nil, logf); len(got) != 0 {
		t.Errorf("CONTROL: a watch with no read was held: %v", got)
	}
	if len(said) == 0 || !strings.Contains(said[0], "host.yaml") {
		t.Errorf("CONTROL: left out without naming host.yaml: %v", said)
	}
}

// A DEVICE IS DECLARED BY ITS PLUGIN'S OWN LABEL (O4 step D, known_as): her host declares a device its plugin's
// discovery calls a "light" or a "dryer" by the kind the port says each label names, and the deed over kinds is then
// that kind's (on the lamp begin lighting, on the dehumidifier begin dehumidifying). CONTROL: a label the port does not
// know is refused, the device stays undeclared, and a call on it is refused, never guessed.
func TestADeviceIsDeclaredByItsPluginsLabel(t *testing.T) {
	dir := onlyThe(t, "kinds", "port.rows", nil)
	if _, err := adapterOf(dir); err != nil {
		t.Fatal(err)
	}
	for name, label := range map[string]string{"hall light": "light", "cellar": "dryer"} {
		if err := declareDeviceAs("kinds", name, label); err != nil {
			t.Fatal(err)
		}
	}
	var asked []string
	judge := func(_ context.Context, plugin, tool, deed, class string, said dialoguegate.Said) (func(bool), string) {
		asked = append(asked, deed+" "+class)
		return func(bool) {}, ""
	}
	sw := tasks.Tool{Name: "kinds_switch", Call: func(context.Context, map[string]any) (string, string) { return "done", "" }}
	got := tied("kinds", dir, []tasks.Tool{sw}, judge, nil, nil, t.Logf)
	for _, d := range []string{"hall light", "cellar"} {
		got[0].Call(context.Background(), map[string]any{"device": d, "action": "on"})
	}
	if !slices.Equal(asked, []string{"begin lighting", "begin dehumidifying"}) {
		t.Errorf("her rules were asked %v", asked)
	}
	if err := declareDeviceAs("kinds", "attic fan", "fan"); err == nil {
		t.Errorf("CONTROL: a label its port does not know declared a device")
	}
	asked = nil
	if status, _ := got[0].Call(context.Background(), map[string]any{"device": "attic fan", "action": "on"}); status != "refused" || len(asked) != 0 {
		t.Errorf("CONTROL: the undeclared fan: %s, her rules asked %v", status, asked)
	}
}

// A DEED REACHES THE PARTS ITS PORT SAYS (reaches, O4 C): two unrelated providers as ports, a mail draft reaching a
// contact's mail and a chat send their WhatsApp, as app/ontology.yaml's reaches: says for her own chat_send.
// CONTROLS: a port without the row reaches any part; a tool whose verbs reach different parts does not read.
func TestADeedReachesThePartsItsPortSays(t *testing.T) {
	for _, c := range []struct{ plugin, tool, part, not string }{{"mail", "mail", "mail", "whatsapp"}, {"chat", "chat_send", "whatsapp", "mail"}} {
		a, err := adapterOf(onlyThe(t, c.plugin, "port.rows", nil))
		if err != nil {
			t.Fatal(err)
		}
		tie := a.ties[c.tool]
		if !tie.reaches(c.part) || tie.reaches(c.not) {
			t.Errorf("%s reaches %v: want %s, not %s", c.tool, tie.Reaches, c.part, c.not)
		}
	}
	if own["chat_send"].Reaches == nil || !slices.Equal(own["chat_send"].Reaches, []string{"whatsapp"}) {
		t.Errorf("her own chat_send (YAML) reaches %v", own["chat_send"].Reaches)
	}
	a, _ := adapterOf(onlyThe(t, "tuya", "port.rows", nil))
	if !a.ties["tuya_control"].reaches("mail") {
		t.Errorf("CONTROL: a port without reaches does not reach any part")
	}
	split := onlyThe(t, "mail", "port.rows", func(s string) string {
		s = strings.Replace(s, "T mail_verb offered closed draft\n", "T mail_verb offered closed draft note\n", 1)
		s = strings.Replace(s, "H does\nh draft tell person\n", "H does\nh draft tell person\nh note tell person\n", 1)
		s = strings.Replace(s, "H runs\nh draft mail\n", "H runs\nh draft mail\nh note mail\n", 1)
		return strings.Replace(s, "H by\nh draft action draft\n", "H by\nh draft action draft\nh note action note\n", 1)
	})
	if _, err := adapterOf(split); err == nil || !strings.Contains(err.Error(), "different parts") {
		t.Errorf("CONTROL: a tool reaching mail by one verb and any part by another: %v", err)
	}
}

// A PROVIDER'S DEVICES ARE DECLARED FROM ITS DISCOVERY (O4, tuya as a port): its discover answer gives each device by
// its own label (a Tuya category) under every name its tools take it by; her host declares each, the port read before
// or after. tuya_control on is then begin lighting on its light (dj) and begin function on its plug (kg), two kinds
// of one tool, and brightness on the plug is nothing it does. CONTROL: a category its port names no kind of (kt, an
// air conditioner) is declined before anything is done, her rules never asked, no deed guessed.
func TestAProvidersDevicesAreDeclaredFromItsDiscovery(t *testing.T) {
	var said []string
	logf := func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }
	found := []foundKind{{Label: "dj", Names: []string{"aaaa0000light", "Porch light", "porch"}},
		{Label: "kg", Names: []string{"aaaa0000plug", "Kettle plug"}}, {Label: "kt", Names: []string{"aaaa0000cool", "Cooler"}}}
	pluginDevices.Lock()
	delete(pluginDevices.of, "tuya") // a fresh host: its discovery before its port is read
	pluginDevices.Unlock()
	declareFound("tuya", found, logf)
	dir := onlyThe(t, "tuya", "port.rows", nil)
	var asked []string
	judge := func(_ context.Context, plugin, tool, deed, class string, said dialoguegate.Said) (func(bool), string) {
		asked = append(asked, deed+" "+class)
		return func(bool) {}, ""
	}
	ran := 0
	ctl := tasks.Tool{Name: "tuya_control", Call: func(context.Context, map[string]any) (string, string) { ran++; return "done", "" }}
	got := tied("tuya", dir, []tasks.Tool{ctl}, judge, nil, nil, t.Logf)
	if len(got) != 1 {
		t.Fatalf("tools given: %d", len(got))
	}
	call := func(device, action string) string {
		status, _ := got[0].Call(context.Background(), map[string]any{"device": device, "action": action})
		return status
	}
	for _, c := range []struct{ device, action, want string }{{"porch", "on", "begin lighting"},
		{"Porch light", "brightness", "set lighting"}, {"kettle plug", "on", "begin function"}, {"aaaa0000plug", "off", "end function"}} {
		asked = nil
		if status := call(c.device, c.action); status != "done" || !slices.Equal(asked, []string{c.want}) {
			t.Errorf("%s %s: %s, her rules asked %v, want %s", c.action, c.device, status, asked, c.want)
		}
	}
	asked, ran = nil, 0
	if status := call("kettle plug", "brightness"); status != "refused" || len(asked) != 0 || ran != 0 {
		t.Errorf("brightness on the plug: %s, asked %v, ran %d", status, asked, ran)
	}
	if status := call("cooler", "on"); status != "refused" || len(asked) != 0 || ran != 0 {
		t.Errorf("CONTROL: an air conditioner, a category its port names no kind of: %s, asked %v, ran %d", status, asked, ran)
	}
	declareFound("tuya", found, logf) // again, its port now read: the unknown category is said
	if !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, `"kt"`) }) {
		t.Errorf("CONTROL: the unknown category not said: %v", said)
	}
}
