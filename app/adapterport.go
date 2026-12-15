package app

// A plugin's adapter read as its port (skills/nina/plugin-writing 4d; s-bc9a6dee O4): a module plugin that ships a
// port.rows beside its plugin.yaml says what each of its tools is in her terms as rows of a port, checked by the
// compiler against her classes and deeds (metisc --rows) and read by her link (metis-runtime ontolink.ReadPort). A
// plugin with no port.rows is read from its ontology.yaml, as before, until its port is written.
//
// A verb of the port is one of the plugin's tools, or one value of a tool's argument: its tool is its command
// (`runs(on, tuya_control)`), else the verb itself; `by(on, action, on)` says which value. The class of a verb's deed
// is the one her ontology states for the plugin's device type (its is_a): no class is named in Go.

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	"gopkg.in/yaml.v3"
)

// adapter: what a plugin's adapter says that her host reads: its tools' ties and the skills it provides.
type adapter struct {
	ties     map[string]toolTie
	provides map[string][]string // a skill of hers → the classes it is provided for here
}

// adapterOf: a plugin folder's adapter, from its port.rows when it has one, else from its ontology.yaml.
func adapterOf(dir string) (adapter, error) {
	if b, err := os.ReadFile(filepath.Join(dir, "port.rows")); err == nil {
		a, err := adapterFromRows(filepath.Base(dir), string(b))
		if err != nil {
			return adapter{}, fmt.Errorf("port.rows: %v", err)
		}
		return a, nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "ontology.yaml"))
	if err != nil {
		return adapter{}, fmt.Errorf("no ontology.yaml")
	}
	ties, err := parseAdapter(b)
	if err != nil {
		return adapter{}, err
	}
	var p struct {
		Provides map[string][]string `yaml:"provides"`
	}
	_ = yaml.Unmarshal(b, &p) // parseAdapter read the same text
	return adapter{ties: ties, provides: p.Provides}, nil
}

// adapterFromRows: a port's rows as its tools' ties. A device type with no class of hers, or two, and a verb that is
// two deeds, are refused by the reader: the plugin's tools are then hidden, as for an ontology.yaml that does not read.
func adapterFromRows(plugin, rows string) (adapter, error) {
	b, err := ontolink.ReadPort(plugin, rows, nil)
	if err != nil {
		return adapter{}, err
	}
	ties := map[string]toolTie{}
	toolOf := func(verb, cmd string) string {
		if cmd != "" {
			return cmd
		}
		return verb
	}
	for verb, o := range b.Own { // no deed of hers: a read, its own state, or her host's only
		tool := toolOf(verb, o.Cmd)
		t := ties[tool]
		t.Read, t.Reads, t.Host = !o.Hosted, o.Reads, o.Hosted
		ties[tool] = t
	}
	for verb, o := range b.Offers { // a deed on a class of hers
		tool := toolOf(verb, o.Cmd)
		t := ties[tool]
		if t.Read || t.Host {
			return adapter{}, fmt.Errorf("%s is a read and a deed (%s)", tool, verb)
		}
		if len(o.By) == 0 {
			if t.By != "" || t.Deed != "" {
				return adapter{}, fmt.Errorf("%s is %s and another deed besides", tool, verb)
			}
			t.Deed, t.Class = o.Deed, o.Class
			ties[tool] = t
			continue
		}
		for slot, value := range o.By { // one value of the tool's argument: this deed, on its own class (the tool's
			// Class stays empty: every value says its own)
			if t.Deed != "" || t.By != "" && t.By != slot {
				return adapter{}, fmt.Errorf("%s: its verbs are told by two arguments, or by one and none", tool)
			}
			if t.Deeds == nil {
				t.Deeds = map[string]deedTie{}
			}
			t.By, t.Deeds[value] = slot, deedTie{Deed: o.Deed, Class: o.Class}
		}
		ties[tool] = t
	}
	return adapter{ties: ties, provides: b.Provides}, nil
}
