// Package seam names the common set: the part of nina-live that becomes nina-core (nina-split, s-06574e47; the
// user, 2026-12-22: "lift common parts in nina-core (new repo) and maintain two separate implementations, nina-car
// and nina-live"). nina-core is Apache-2.0 because nina-car (Apache-2.0) builds on it, and nina-live (GPL-3.0) pins
// it. Its tests are the guards that keep the set extractable:
//
//   - it is closed: what it imports from nina-live is in the set;
//   - it holds no home or Home Assistant types, plugin host, marketplace, HTTP panel or messaging (wire/): those stay
//     in nina-live;
//   - no module it is built from carries a GPL, LGPL or AGPL licence.
//
// Until the semantic world has a domain-neutral event (step 2), the home types are allowed only where they are used
// today (homeTypesAt in the test), and that list may only shrink.
package seam

// Packages are the set's Go packages, as directories of nina-live.
var Packages = []string{
	"agenda",
	"cognition",
	"core",
	"dialoguegate",
	"display",
	"escalate",
	"explain",
	"glow",
	"habits",
	"held",
	"log",
	"music",
	"persona",
	"personas",
	"port",
	"rigenv",
	"routines",
	"safehttp",
	"seam",
	"strain",
	"taste",
	"tasks",
	"timers",
	"view",
	"world",
}

// Data are the set's directories with no Go in them that go with it: her prompts (personas/ holds her persona's
// files beside its Go).
var Data = []string{"prompts"}
