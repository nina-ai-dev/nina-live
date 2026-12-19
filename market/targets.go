package market

import (
	"fmt"
	"strings"
)

// Targets: the devices a plugin is deployed on, its plugin.yaml's "targets" (its listing's copy for one not fetched
// yet): "host" (a computer of her own, a Pi or a PC: cmd/nina), "android" (her app on a phone or a tablet), "ios"
// (her app on an iPhone or an iPad, when she runs there). None said: every one. The user, 2026-12-19: "we need the tag
// in plugin, which is reflected in marketplace, and installation on device should match this tag."
var KnownTargets = []string{"host", "android", "ios"}

// ForTarget: whether a plugin with these targets is deployed on target (""; a deployment that says none: every one).
func ForTarget(targets []string, target string) bool {
	if target == "" || len(targets) == 0 {
		return true
	}
	for _, t := range targets {
		if t == target {
			return true
		}
	}
	return false
}

// TargetsOf is a plugin's targets: its plugin.yaml's, where it is loaded from (dir; "": not here), else its listing's.
func TargetsOf(e Entry, dir string) []string {
	var m struct {
		Targets []string `yaml:"targets"`
	}
	if dir != "" && Manifest(expand(dir), &m) == nil && len(m.Targets) > 0 {
		return m.Targets
	}
	return e.Targets
}

// notForTarget: the refusal said when a plugin is not deployed on this device.
func notForTarget(name string, targets []string, target string) error {
	return fmt.Errorf("%s is for %s, and this Nina runs on %s", name, targetWords(targets), targetWord(target))
}

func targetWords(ts []string) string {
	var w []string
	for _, t := range ts {
		w = append(w, targetWord(t))
	}
	return strings.Join(w, " and ")
}

func targetWord(t string) string {
	switch t {
	case "host":
		return "a computer (a Pi or a PC)"
	case "android":
		return "an Android phone or tablet"
	case "ios":
		return "an iPhone or iPad"
	}
	return t
}
