package core

import (
	"sort"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// hostContract: the names of hers her host acts on by name (s-30d5fdc4 X3, the host contract): her conclusions and
// readings, and her aims, which pick what it does for a pursuit. Her rules decide whether; her host does what. Her
// port states the same names (nina-narratives ontology/port/her.llp: host_reads, host_aim); contractGaps finds a
// difference either way. A name compared in core that is not here is no contract: TestAdhocRatchet lists it as debt.
var hostContract = []string{
	"pursuing", "budget", "patience", "awaits", "waits_on", "serves", "satisfied", "given_up", // her pursuits' state
	"doing", "asks", "propose", "suggest", "guessed", "go", "say_now", // what she would do, or says now
	"going", "coming", "at", "level_is", "became", "felt", "why", "supposed", "wanted_for", "offered", "alerted", // read
	"wish", "question", // her aims
}

// contractGaps: the names her host acts on that her port does not state, and the ones her port states that no host
// handles. None: the contract holds.
func contractGaps(her ontolink.Rows, table []string) (unstated, unhandled []string) {
	port := map[string]bool{}
	for _, p := range []string{"host_reads", "host_aim"} {
		for _, r := range her.Row(p) {
			if len(r) == 1 {
				port[r[0]] = true
			}
		}
	}
	host := map[string]bool{}
	for _, n := range table {
		host[n] = true
		if !port[n] {
			unstated = append(unstated, n)
		}
	}
	for n := range port {
		if !host[n] {
			unhandled = append(unhandled, n)
		}
	}
	sort.Strings(unstated)
	sort.Strings(unhandled)
	return unstated, unhandled
}

// checkContract: at open, a contract that does not hold is said in her log (her port missing: nothing to check).
func (k *Core) checkContract() {
	her := k.herRows()
	if len(her.Row("host_reads")) == 0 || k.Log == nil {
		return
	}
	if unstated, unhandled := contractGaps(her, hostContract); len(unstated)+len(unhandled) > 0 {
		k.Log.Diagnostic(k.Cfg.Now(), "core", "host contract",
			"her port does not state "+joinOr(unstated)+"; no host handles "+joinOr(unhandled))
	}
}

func joinOr(xs []string) string {
	if len(xs) == 0 {
		return "-"
	}
	return strings.Join(xs, ", ")
}
