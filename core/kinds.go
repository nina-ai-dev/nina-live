package core

// The devices card over kinds (s-bc9a6dee; nina-narratives devices/devices/port.llp over ontology/port/ha.llp): a
// card's verb whose deed is a deed for each kind of device (its port's Offer.Kinds: ON on a lamp is begin lighting, on
// a dehumidifier begin dehumidifying) is asked of her rules for the called device's kind, never one class for all.
//
// The convention (skills/nina/plugin-writing 4c): a device's kind is declared by its label, its entity's domain and
// `_` and its provider's device class when it has one (light, cover_blind, humidifier_dehumidifier; ha.llp known_as),
// as the call resolves its devices (semhome Home.Resolve, from what its provider discovered). A device whose label
// names no kind (a cover with no device class) stays undeclared, and a deed over kinds on it is refused, never
// guessed.
//
// A call that names several devices (a room, a floor, the home, "everything off") is split by class: her rules decide
// once for each class among them (its first device's call); the devices of an admitted class go ahead, those of a
// refused one are told with its reason, and one class refused never blocks another. The reply says which went and
// which did not.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// meanings: each deed a card's verb is: its own, or each kind's when it is over kinds of device (each said once), as
// her link's Offer.meanings: a route of her own for each (loop.go loopRoutes).
func meanings(o ontolink.Offer) []ontolink.Offer {
	if len(o.Kinds) == 0 {
		return []ontolink.Offer{o}
	}
	var out []ontolink.Offer
	for _, t := range slices.Sorted(maps.Keys(o.Kinds)) {
		m, _ := o.For(t, nil)
		if !slices.ContainsFunc(out, func(x ontolink.Offer) bool { return x.Deed == m.Deed && x.Class == m.Class }) {
			out = append(out, m)
		}
	}
	return out
}

type classKey struct{}

// forClass: a call that carries out her own deed on a class (a wish's begin lighting in a room): of the devices it
// names, only those whose kind's deed is on that class or one below it are called (byKinds). A room's fan is no way
// to light it.
func forClass(ctx context.Context, class string) context.Context {
	return context.WithValue(ctx, classKey{}, class)
}

// labelOf: a device's label in her ontology (ha.llp known_as): its entity's domain, and its device class when it has
// one.
func labelOf(d semhome.Selected) string {
	dom, _, _ := strings.Cut(d.Entity, ".")
	if d.DeviceClass != "" {
		return dom + "_" + d.DeviceClass
	}
	return dom
}

// homeMeans: a card's verb over kinds is a route for one kind's deed only while the home has a device of that kind,
// read as byKinds reads it (its label, through the port's known_as): a card with no dehumidifier carries no begin
// dehumidifying, and a plugin's own tool for it is the route (nina-controller, 6b255d5's regression).
func (k *Core) homeMeans(r loopRoute) bool {
	if k.gate == nil || k.World == nil || k.World.Home == nil {
		return false
	}
	p := k.gate.L.Plugins[r.plugin]
	if p == nil || p.Bridge == nil {
		return false
	}
	o := p.Bridge.Offers[r.verb]
	for _, d := range k.World.Home.Resolve(semhome.Selection{Home: true}) {
		typ := p.Bridge.KnownAs[labelOf(d)]
		if x, ok := o.For(typ, p.Bridge.Types); ok && typ != "" && x.Deed == r.deed && x.Class == r.class {
			return true
		}
	}
	return false
}

// byKinds: a call of a card verb over kinds, split by the classes of the devices it names; split false: not such a
// call, or one device already named by its handle (it goes on as any call).
func (k *Core) byKinds(ctx context.Context, tool string, args map[string]any) (out metishome.Outcome, split bool) {
	if k.gate == nil || k.World == nil || k.World.Home == nil {
		return out, false
	}
	domain := strings.TrimPrefix(tool, "home_")
	p := k.gate.L.Plugins[domain]
	if p == nil || p.Bridge == nil {
		return out, false
	}
	verb, _ := args["intent"].(string)
	o, ok := p.Bridge.Offers[verb]
	if !ok || len(o.Kinds) == 0 {
		return out, false
	}
	sel, _, _ := metishome.SelectionOf(args)
	devs := k.World.Home.Resolve(*sel)
	if len(devs) == 0 { // it names nothing: the card says so
		return out, false
	}
	kinds := make([]string, len(devs)) // each device's class for this verb ("": its kind not declared, or none has it)
	k.Home.Hold(func() {               // declared as her questions read them: under the service's lock
		for i, d := range devs {
			typ := p.Bridge.KnownAs[labelOf(d)]
			if err := k.gate.L.Device(domain, d.Handle, typ); err != nil {
				typ = ""
			}
			if x, ok := o.For(typ, p.Bridge.Types); ok && typ != "" {
				kinds[i] = x.Class
			}
		}
	})
	if c, _ := ctx.Value(classKey{}).(string); c != "" { // her own deed on a class: its devices only
		var keep []semhome.Selected
		var of []string
		for i, d := range devs {
			if kinds[i] != "" && k.within(kinds[i], c) {
				keep, of = append(keep, d), append(of, kinds[i])
			}
		}
		if len(keep) == 0 {
			return metishome.Outcome{Status: "refused", Text: fmt.Sprintf("Nothing was done: no device of %s there.", c)}, true
		}
		devs, kinds = keep, of
	}
	if len(devs) == 1 && args["device"] == devs[0].Handle {
		return out, false // named by its handle: its kind is declared, and the card is asked for it alone
	}
	one := func(d semhome.Selected) metishome.Outcome {
		a := maps.Clone(args)
		a["device"] = d.Handle // a device is the selection's first word: its room, kind and the rest only narrow to it
		return k.Call(ctx, tool, a)
	}
	if len(devs) == 1 {
		return one(devs[0]), true
	}
	var went, not []string
	refused := map[string]string{} // a class her rules refused → why (its first device's answer)
	for i, d := range devs {
		class := kinds[i]
		if class == "" {
			not = append(not, fmt.Sprintf("%s (what it is was never said to her, so she cannot tell what this does to it)", d.Handle))
			continue
		}
		if why, no := refused[class]; no {
			not = append(not, fmt.Sprintf("%s (%s: %s)", d.Handle, class, why))
			continue
		}
		r := one(d)
		if r.Status == "done" || r.Status == "auto" {
			went = append(went, fmt.Sprintf("%s (%s)", d.Handle, class))
			continue
		}
		refused[class] = strings.TrimSpace(r.Text)
		not = append(not, fmt.Sprintf("%s (%s: %s)", d.Handle, class, refused[class]))
	}
	k.Log.Append(k.Cfg.Now(), "ontology", "by-kinds", "", "", map[string]any{"tool": tool, "verb": verb, "went": went,
		"not": not}, 1)
	out = metishome.Outcome{Status: "done", Text: "Done: " + strings.Join(went, ", ") + "."}
	switch {
	case len(went) == 0:
		out = metishome.Outcome{Status: "refused", Text: "Not done: " + strings.Join(not, "; ") + ". Say so, and why."}
	case len(not) > 0:
		out.Text += " Not done: " + strings.Join(not, "; ") + ". Say which went and which did not, and why."
	}
	return out, true
}
