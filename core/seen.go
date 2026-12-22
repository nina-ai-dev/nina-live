package core

import (
	sw "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/semworld"

	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

// The devices people carry (a scanner's report: Bluetooth, the office network, her Pocket app): a constellation that
// says who may be here and how near, for the people who asked her to know them by it. An identifier is personal
// data, so:
//   - a device's address never leaves this file: it is turned into a key (a salted hash, Cfg.DeviceSalt) at once;
//   - a device nobody linked is kept only here, in memory, for SeenSpan, and never logged: it is how she finds which
//     device a person who opts in carries ("you may know me by my phone": the strongest one that came in with them);
//   - a linked device's sightings are the world's (seen events, with their RSSI, so presence and the dialogue can be
//     compared later); taking the link back forgets it there.

// SeenSpan: how long a device nobody linked is remembered in memory (seconds).
const SeenSpan = 120.0

// Sighting is one device a scanner reports.
type Sighting struct {
	Address string  `json:"address"` // as the scanner knows it (a MAC, a client id): hashed at once
	RSSI    float64 `json:"rssi"`    // dBm
	Via     string  `json:"via"`     // ble, lan, pocket
}

type unlinked struct {
	rssi        float64
	first, last float64
}

type seenState struct {
	seenMu   sync.Mutex
	unlinked map[string]unlinked   // key → in memory only
	lastSeen map[string][2]float64 // key → the last seen event written (at, rssi)
}

// deviceKey: the opaque key of an address.
func (k *Core) deviceKey(address string) string {
	sum := sha256.Sum256([]byte(k.Cfg.DeviceSalt + "\x00" + strings.ToLower(strings.TrimSpace(address))))
	return hex.EncodeToString(sum[:8])
}

// Seen takes a scanner's report. A linked device's sighting goes to the world when it moved (6 dB) or a minute
// passed; any other is kept in memory for SeenSpan.
func (k *Core) Seen(report []Sighting) {
	if k.World == nil || k.Cfg.DeviceSalt == "" {
		return // no salt: nothing could be kept safely
	}
	now := k.Cfg.Now()
	k.seenMu.Lock()
	defer k.seenMu.Unlock()
	if k.unlinked == nil {
		k.unlinked, k.lastSeen = map[string]unlinked{}, map[string][2]float64{}
	}
	for key, u := range k.unlinked {
		if now-u.last > SeenSpan {
			delete(k.unlinked, key)
		}
	}
	for _, s := range report {
		if s.Address == "" || s.RSSI > 0 || s.RSSI < -130 {
			continue
		}
		key := k.deviceKey(s.Address)
		k.World.Dom.World().Lock()
		_, linked := k.World.Dom.World().Told(sw.DevicePrefix+key, sw.DeviceOf, now)
		k.World.Dom.World().Unlock()
		if !linked {
			u, ok := k.unlinked[key]
			if !ok {
				u.first = now
			}
			u.rssi, u.last = s.RSSI, now
			k.unlinked[key] = u
			continue
		}
		if l, ok := k.lastSeen[key]; ok && now-l[0] < 60 && math.Abs(l[1]-s.RSSI) < 6 {
			continue
		}
		via := s.Via
		if via == "" {
			via = "scan"
		}
		if _, err := k.World.Apply(sw.Event{At: now, Kind: "seen", ID: key, Value: fmt.Sprintf("%.0f", s.RSSI), Ref: via}); err == nil {
			k.lastSeen[key] = [2]float64{now, s.RSSI}
		}
	}
}

// linkHere: the person here, named NAME (their world entry PERSON), asks her to know them by a device: the strongest
// unlinked one that came in within SeenSpan. → what to say when there is none.
func (k *Core) linkHere(person, ref string) error {
	now := k.Cfg.Now()
	k.seenMu.Lock()
	var keys []string
	for key, u := range k.unlinked {
		if now-u.last <= 30 && now-u.first <= SeenSpan {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return k.unlinked[keys[i]].rssi > k.unlinked[keys[j]].rssi })
	k.seenMu.Unlock()
	if len(keys) == 0 {
		return fmt.Errorf("no device came in with you that I could tell apart")
	}
	if _, err := k.World.Apply(sw.Event{At: now, Kind: "link", Person: "the person", ID: keys[0], Value: person, Ref: ref}); err != nil {
		return err
	}
	k.seenMu.Lock()
	delete(k.unlinked, keys[0])
	k.seenMu.Unlock()
	return nil
}

// unlinkAll: PERSON takes back every device of theirs (forgotten in the world).
func (k *Core) unlinkAll(person, ref string) int {
	now := k.Cfg.Now()
	var keys []string
	k.World.Dom.World().Lock()
	for id := range k.World.Dom.World().Entries {
		if key, ok := strings.CutPrefix(id, sw.DevicePrefix); ok {
			if s, linked := k.World.Dom.World().Told(id, sw.DeviceOf, now); linked && s.Value == person {
				keys = append(keys, key)
			}
		}
	}
	k.World.Dom.World().Unlock()
	for _, key := range keys {
		k.World.Apply(sw.Event{At: now, Kind: "link", Person: "the person", ID: key, Ref: ref})
	}
	return len(keys)
}

// nearLines: who may be here by their devices (for her context): the strongest sighting of each person seen in the
// last two minutes, in words.
func (k *Core) nearLines() []string {
	self, ok := k.World.Self()
	if !ok {
		return nil
	}
	var out []string
	for person, s := range self.Constellation(k.Cfg.Now(), SeenSpan) {
		near := "nearby"
		switch {
		case s[0].RSSI >= -65:
			near = "close"
		case s[0].RSSI < -85:
			near = "far off"
		}
		out = append(out, fmt.Sprintf("%s may be here: a device of theirs is %s", strings.ReplaceAll(strings.TrimPrefix(person, "person_"), "_", " "), near))
	}
	sort.Strings(out)
	return out
}
