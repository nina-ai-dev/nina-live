package core

// What goes on in a place, for her rules (nina-narratives influence: family going(class, sphere) (going_on still);
// s-bc9a6dee, abstract rooms). For each class a port acts on and each place with a device of that kind, exactly one of
// going_on(J, here) and still(J, here) holds. The world reads which (semhome Home.Going, from the devices' own
// readings). In every place the world knows, each class a device keeps (her table: kept) is still unless something
// there reports it going on: a device her ports act on it as, reading on, or a port's sensor that signs it (a window's
// contact: airing). So her begin of airing in a room with no fan is proposed, and the carriers decide. Her rules read
// the rows with $ and never take them. A person's word that something goes on stays her rules' at.

import (
	"maps"
	"slices"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// deviceSigns: the readings of a device that report a class going on, by every port: its power (or playback) for
// each class a port that knows its kind acts on it as, and each port's sensor that signs a class (signs: a unit's
// heater, a window's contact), read where the device has that reading.
func (k *Core) deviceSigns(d semhome.Selected) []semhome.Sign {
	var out []semhome.Sign
	add := func(s semhome.Sign) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(k.gate.L.Plugins)) {
		p := k.gate.L.Plugins[name]
		if p == nil || p.Bridge == nil {
			continue
		}
		for _, sensor := range slices.Sorted(maps.Keys(p.Bridge.Signs)) {
			add(semhome.Sign{Class: p.Bridge.Signs[sensor], Reading: sensor})
		}
		typ := p.Bridge.KnownAs[labelOf(d)]
		if typ == "" {
			continue
		}
		for _, o := range p.Bridge.Offers {
			m, ok := o.For(typ, p.Bridge.Types)
			if !ok || len(o.Kinds) == 0 && !ofKind(typ, o.Device, p.Bridge.Types) || m.Class == "" {
				continue
			}
			add(semhome.Sign{Class: m.Class, Reading: "power"})
			add(semhome.Sign{Class: m.Class, Reading: "playback"})
		}
	}
	return out
}

// ofKind: TYP is KIND or a kind below it ("" kind: no device's). Each kind once: a tree with a cycle ends.
func ofKind(typ, kind string, parent map[string]string) bool {
	seen := map[string]bool{}
	for kind != "" && typ != "" && !seen[typ] {
		if typ == kind {
			return true
		}
		seen[typ] = true
		typ = parent[typ]
	}
	return false
}

// goingRows: the family's rows in the place a frame names (its room or floor; none: the home, her here), for each
// class a device keeps (her table: kept). None when her image has no family (an image before it).
func (k *Core) goingRows(f ontolink.Frame) []semhome.Going {
	if k.World == nil || k.World.Home == nil || k.gate == nil || !k.gate.L.T.Preds["still"] || len(k.gate.L.T.Kept) == 0 {
		return nil
	}
	kept := slices.Sorted(maps.Keys(k.gate.L.T.Kept))
	return k.World.Home.Going(semhome.Selection{Room: f["room"], Floor: f["floor"]}, kept, k.deviceSigns)
}

// goingAtoms: the rows as her rules read them, the place as here.
func goingAtoms(rows []semhome.Going) []string {
	var out []string
	for _, r := range rows {
		if r.On {
			out = append(out, "going_on("+r.Class+",here)")
		} else {
			out = append(out, "still("+r.Class+",here)")
		}
	}
	return out
}
