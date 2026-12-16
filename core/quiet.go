package core

import (
	"strings"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// Quiet is the person's own: what her voice may bring up by herself (its narration level: info, important, urgent,
// off) is a setting they change on her screens or by asking her. Like a strain of her services (strain.go) it is
// written to the world on her own entry, and the world offers it as the port quiet (urgent and off: quiet asked).
// The rules read that (agency: a plain thing waits, harm passes); her voice filters its notes by the same level.

// Narration: her voice's narration level is LEVEL now (REF: where it was set). Written only when it changed.
func (k *Core) Narration(level, ref string) {
	if k.World == nil {
		return
	}
	if level = strings.ToLower(strings.TrimSpace(level)); level == "" {
		level = "info" // the voice's own default
	}
	k.World.Home.W.Lock()
	same := false
	if v := k.World.Home.W.Var(semhome.Self, semhome.Narration); v != nil {
		same = v.P(level) == 1
	}
	k.World.Home.W.Unlock()
	if same {
		return
	}
	if _, err := k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "narration", Value: level, Ref: ref}); err != nil {
		k.Log.Diagnostic(k.Cfg.Now(), "core", "narration", err.Error())
	}
}

// quietNow: is quiet asked now: the person's narration setting (the world's port), or the premises' quiet hours.
func (k *Core) quietNow() bool {
	if k.World != nil {
		if p, known := k.World.Home.Quiet(); known && p >= 0.5 {
			return true
		}
	}
	return k.Cfg.Quiet != nil && k.Cfg.Quiet()
}

// nobody_near, the other reading of who is near (World, gate.go): her radar's last reading has nobody near her (1.5 m),
// and no paired phone of the owner's is near. Her rules keep a plain word (a greeting, a remark) while something that
// minds noise goes on (a meeting) and nobody is near (agency tell_hushed; methodology/OFFICE-SENSING.md 4.1): nothing
// is said across the room. No radar: not known, no reading, and the word is said as before.

// ownerNear: a reading for her rules, the owner's paired phone is near her (docs/design/near-phone.md; the
// maintainer, 2026-12-07). Her rules decide what it approves (owner_near_approves, the office's consent).
func (k *Core) ownerNear() bool {
	if k.World == nil {
		return false
	}
	p, known := k.World.Home.OwnerNearP()
	return known && p >= 0.5
}

// DND: do-not-disturb is ON or off (REF: where: her settings card, the person's phone through Nina Pocket). Another
// source of the same quiet (the maintainer, 2026-12-07): either it or the narration level asks it.
func (k *Core) DND(on bool, ref string) error {
	if k.World == nil {
		return nil
	}
	v := "off"
	if on {
		v = "on"
	}
	_, err := k.World.Apply(semhome.Event{At: k.Cfg.Now(), Kind: "dnd", Value: v, Ref: ref})
	return err
}
