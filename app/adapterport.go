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
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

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
	ties, devs := map[string]toolTie{}, devicesOf(plugin, b.Types, b.KnownAs)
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
	reached := map[string][]string{}                   // each deed tool's parts of a contact, as its first verb said them
	reach := func(tool string, parts []string) error { // one tool reaches as each of its verbs does
		if was, seen := reached[tool]; seen && !slices.Equal(was, parts) {
			return fmt.Errorf("%s: its verbs reach different parts (%v, %v)", tool, was, parts)
		}
		reached[tool] = parts
		return nil
	}
	for verb, o := range b.Offers { // a deed on a class of hers
		tool := toolOf(verb, o.Cmd)
		t := ties[tool]
		if t.Read || t.Host {
			return adapter{}, fmt.Errorf("%s is a read and a deed (%s)", tool, verb)
		}
		if len(o.By) == 0 {
			if t.By != "" || t.Deed != "" || t.Kinds != nil {
				return adapter{}, fmt.Errorf("%s is %s and another deed besides", tool, verb)
			}
			if err := reach(tool, o.Reaches); err != nil {
				return adapter{}, err
			}
			t.Deed, t.Class, t.Kinds, t.devices, t.Reaches = o.Deed, o.Class, kindsOf(o), devs, o.Reaches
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
			t.By, t.Deeds[value] = slot, deedTie{Deed: o.Deed, Class: o.Class, Kinds: kindsOf(o)}
		}
		t.devices = devs
		if err := reach(tool, o.Reaches); err != nil {
			return adapter{}, err
		}
		t.Reaches = o.Reaches
		ties[tool] = t
	}
	return adapter{ties: ties, provides: b.Provides}, nil
}

// kindsOf: a verb's deed for each kind of device (Offer.Kinds), as ties: a verb on one kind of device (Offer.Device)
// is that kind's deed alone, so a call on a device of another kind is declined, never taken for it (a switch's
// brightness is no light's); nil for a verb on no device.
func kindsOf(o ontolink.Offer) map[string]deedTie {
	k := o.Kinds
	if len(k) == 0 && o.Device != "" {
		k = map[string]ontolink.DeedOn{o.Device: {Deed: o.Deed, Class: o.Class}}
	}
	if len(k) == 0 {
		return nil
	}
	out := make(map[string]deedTie, len(k))
	for typ, d := range k {
		out[typ] = deedTie{Deed: d.Deed, Class: d.Class}
	}
	return out
}

// devices: the kinds of one plugin's devices, as her host declared them (declareDevice), over its port's types (each
// under the one above it). The device a call names is its "device" argument, as in her link's frame (ontolink.Ask).
type devices struct {
	mu      sync.RWMutex
	parent  map[string]string // a type of the port's → the type above it
	knownAs map[string]string // the plugin's own label for a kind (its discovery's) → that type (known_as)
	of      map[string]string // a device's name (as the person and the plugin say it, case aside) → its type
	// labels: a device's name → the label its plugin's discovery gave it (declareDeviceAs), its kind whatever its
	// port's known_as says it is, the port read before or after
	labels map[string]string
}

var pluginDevices = struct {
	sync.Mutex
	of map[string]*devices
}{of: map[string]*devices{}}

// devicesOf: a plugin's devices, its types now its port's (read again when its port is).
func devicesOf(plugin string, types, knownAs map[string]string) *devices {
	pluginDevices.Lock()
	defer pluginDevices.Unlock()
	d := pluginDevices.of[plugin]
	if d == nil {
		d = &devices{of: map[string]string{}}
		pluginDevices.of[plugin] = d
	}
	d.mu.Lock()
	d.parent, d.knownAs = types, knownAs
	d.mu.Unlock()
	return d
}

// declareDeviceAs: her host declares a device by the label the plugin's discovery gives it (a tuya category, a Home
// Assistant domain), the kind its port says that label names (known_as). A plugin whose port is not read yet keeps the
// label until it is. A label its port has not is refused: the device stays undeclared, and a deed that depends on its
// kind is declined, never guessed. label "" forgets the device.
func declareDeviceAs(plugin, name, label string) error {
	pluginDevices.Lock()
	d := pluginDevices.of[plugin]
	if d == nil { // its port not read yet: the label waits for it
		d = &devices{of: map[string]string{}}
		pluginDevices.of[plugin] = d
	}
	pluginDevices.Unlock()
	key := strings.ToLower(strings.TrimSpace(name))
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.of, key)
	if label == "" {
		delete(d.labels, key)
		return nil
	}
	if d.labels == nil {
		d.labels = map[string]string{}
	}
	d.labels[key] = label
	if d.knownAs != nil && d.knownAs[label] == "" {
		return fmt.Errorf("device %s: %s's port knows no kind as %q", name, plugin, label)
	}
	return nil
}

// foundKind: one of a provider's devices by its own label, under every name its tools take it by (its discovery's
// kinds: nina-tuya-plugin nina_home_discover).
type foundKind struct {
	Label string   `json:"label"`
	Names []string `json:"names"`
}

// declareFound: a provider's discovered devices declared by their labels (declareDeviceAs), each under each of its
// names; what its port knows no kind of is said, and stays undeclared.
func declareFound(plugin string, kinds []foundKind, logf func(string, ...any)) {
	for _, k := range kinds {
		for _, n := range k.Names {
			if err := declareDeviceAs(plugin, n, k.Label); err != nil {
				logf("plugin %s: %v", plugin, err)
				break
			}
		}
	}
}

// declareDevice: her host says what one of a plugin's devices is, by a type of its port (ontolink.Link.Device's
// counterpart for a module plugin's tools), as it learns of it. typ "" forgets the device. A type its port does not
// have is refused, as is a plugin whose port was not read.
func declareDevice(plugin, name, typ string) error {
	pluginDevices.Lock()
	d := pluginDevices.of[plugin]
	pluginDevices.Unlock()
	if d == nil {
		return fmt.Errorf("device %s: plugin %s has no port read", name, plugin)
	}
	key := strings.ToLower(strings.TrimSpace(name))
	d.mu.Lock()
	defer d.mu.Unlock()
	if typ == "" {
		delete(d.of, key)
		delete(d.labels, key)
		return nil
	}
	if _, ok := d.parent[typ]; !ok {
		return fmt.Errorf("device %s: %s has no type %s in its port", name, plugin, typ)
	}
	d.of[key] = typ
	return nil
}

// kind: the deed for the device a call names, where its verb is a deed for each kind (d.Kinds): its declared type's,
// else the nearest type above it with one. why: the call is declined, never guessed (no device named, its kind not
// declared, or none of its kind has the deed).
func (d *devices) kind(t deedTie, args map[string]any) (deedTie, string) {
	if len(t.Kinds) == 0 {
		return t, ""
	}
	name, _ := args["device"].(string)
	if strings.TrimSpace(name) == "" {
		return deedTie{}, "it names no device, and what it does depends on the kind of device: name the device"
	}
	if d == nil {
		return deedTie{}, fmt.Sprintf("what %s is was never said to her, so she cannot tell what this does to it", name)
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	key := strings.ToLower(strings.TrimSpace(name))
	typ := d.of[key]
	if typ == "" {
		typ = d.knownAs[d.labels[key]] // declared by its label: the kind its port names
	}
	if typ == "" {
		return deedTie{}, fmt.Sprintf("what %s is was never said to her, so she cannot tell what this does to it", name)
	}
	for seen := map[string]bool{}; typ != "" && !seen[typ]; typ = d.parent[typ] { // up its types, each once
		seen[typ] = true
		if k, ok := t.Kinds[typ]; ok {
			return k, ""
		}
	}
	return deedTie{}, fmt.Sprintf("%s is a %s, which this does nothing to", name, cmp.Or(d.of[key], d.knownAs[d.labels[key]]))
}
