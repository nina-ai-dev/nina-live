package core

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// Where a request comes from, as the gate's log says it. It is not who may ask: for now everybody asks as the owner
// (the user, 2026-12-01, until there is a security ontology).
const (
	FromVoice    = "voice"     // the dialogue's tools
	FromTask     = "task"      // a background task's (a message's answer is a task's too)
	FromReplay   = "replay"    // "again", "the usual": an earlier request, asked as itself
	FromRoutine  = "routine"   // her day's plan turns the home's mood
	FromStanding = "standing"  // a routine's step: asked when its moment came, on the yes its routine was kept with
	FromPanel    = "panel"     // a button on her screens
	FromDevice   = "device"    // its own player stopped by itself (a station that failed)
	FromHer      = "nina"      // her own proposal, which her director decided (loop.go): asked as her agency's nina
	FromHerTask  = "nina_task" // a wish's acting task's call (pursuit.go): asked as her agency's nina; a deed of it
	//                            done, not a read, is the round's gain (rulesAsking.Done)
)

// gateOf makes the home's gate: every request is asked of the composition's own
// director, which has the ontology, before its package's rules see it. Its crossings go to the log (stream
// ontology). What the ontology would say by itself she says (core/loop.go); what it would do she offers, and a yes
// is a request like any other.
func (k *Core) gateOf(d metishome.DirectorImage) (metishome.DirectorGate, error) {
	g, err := ontolink.HomeGate(d.Rules, d.Dir, k.Cfg.Ontology, filepath.Join(k.Cfg.Root, "domains"), k.gated())
	if err != nil {
		return nil, err
	}
	// Everybody asks as the owner (the user, 2026-12-01), but a routine's step: it asks as itself (standing), and a
	// lasting deed of its goes only on the yes its routine was kept with (the user, 2026-12-06: the same policy as
	// anyone's: a mild deed needs no concern, a lasting one the person's consent).
	standing := false // the request being asked now is a routine's step (As and World run under the service's lock)
	g.As = func(q metishome.Request) string {
		if standing = q.Role == FromStanding; standing {
			return FromStanding
		}
		if q.Role == FromHer || q.Role == FromHerTask { // her own proposal carried out (loop.go loopCarry), or her
			return FromHer // acting task's call (pursuit.go): her agency's nina
		}
		return k.asksAs()
	}
	g.L.World = func(f ontolink.Frame) []string {
		deed, class, ok := strings.Cut(f["consent"], " ")
		var world []string
		if k.quietNow() { // a reading: somebody asked not to be disturbed (quiet.go)
			world = append(world, "quiet")
		}
		if k.nobodyNear.Load() { // a reading: her radar sees nobody near her (quiet.go)
			world = append(world, "nobody_near")
		}
		world = append(world, k.levelAtoms()...)             // the home's levels (core/levels.go)
		world = append(world, k.comingAtoms()...)            // what is planned for today (core/coming.go)
		world = k.loopWorld(world)                           // what was said and stands, laid over what is read (core/loop.go)
		world = append(world, goingAtoms(k.goingRows(f))...) // what goes on in the frame's place, the world's family (core/going.go)
		if standing && ok && f["routine"] != "" {
			world = append(world, fmt.Sprintf("consented(%s,%s)", deed, class))
		}
		return k.knownOnly(world) // a reading the image's rules do not know would fail the whole question
	}
	if k.Routines != nil { // who keeps what a deed done for a while owes (core/owed.go)
		g.Owed = func(q metishome.Request, verb string) { k.owed.Store(q.Domain, verb) }
	}
	k.gate = g
	attendCore.Store(k) // w_attend prices from this core's weights (core/attention.go)
	k.loopRoutes(g)     // who carries which deed out, for her own ideas (core/loop.go)
	k.carriers = readCarriers(ontologyOf(k.Cfg))
	k.senseInit() // the port from the world's settle to her rules, over these carriers (core/sensing.go)
	k.stockRows = readStockRows(ontologyOf(k.Cfg))
	k.planRows = readPlanRows(ontologyOf(k.Cfg))
	log := func(kind string, d map[string]any) { k.Log.Append(k.Cfg.Now(), "ontology", kind, "", "", d, 1) }
	g.L.Log = func(c ontolink.Crossing) {
		log("crossing", map[string]any{"from": c.From, "to": c.To, "what": c.What, "cause": c.Cause})
		k.packageCrossing(c) // an installed plugin's procedure begun or over (packages.go)
		if v, ok := strings.CutPrefix(c.What, "her own: "); ok && c.From == "link" && c.To != "nobody" {
			k.loopHerOwn(c.To, v) // her link carried a proposal of hers out (core/loop.go)
		}
		if c.From == "director" {
			k.loopDone(c.What) // a deed let go: her idea for it is open no longer (core/loop.go)
		}
	}
	// what a person had done, for a withdrawal to take back after she starts again as it would have before (ontolink
	// Kept, RememberDone; Pocket 193, 2026-12-19: "Cancel all the timers." as a withdrawal, the timers set before a
	// restart, was declined "left"); the latest row is what the link held last
	if ev, ok, err := k.Log.Latest(context.Background(), "ontology", "done-deeds"); err == nil && ok {
		var d struct {
			Deeds []ontolink.DoneDeed `json:"deeds"`
		}
		if json.Unmarshal(ev.Data, &d) == nil {
			g.L.RememberDone(d.Deeds)
		}
	}
	g.L.Kept = func(ds []ontolink.DoneDeed) { log("done-deeds", map[string]any{"deeds": ds}) }
	g.L.Carry = func(pr ontolink.Proposal) { // her own, while her loop tells her director (loop.go); else an installed plugin's wait
		if !k.loopHand(pr) {
			k.carryWait(pr)
		}
	}
	g.L.Fired = func(_ ontolink.Frame, cause string, fired []ontolink.Fired) { k.loopFired(cause, fired) } // what her rules concluded, in their sentences (loopnarrate.go)
	g.L.Considered = func(_ ontolink.Frame, cause string, out []string) {                                  // a stock's edge, told late (stock.go)
		fired := k.takeLateFired(cause)
		go func() {
			if said := k.stockConcluded(out); said != "" || len(out) > 0 {
				k.stockLog(map[string]any{"concluded": out, "why": cause, "note": said})
			}
			k.loopConcluded("told late: "+cause, nil, out, loopGot{fired: fired}, true) // what else it concluded: hers to offer (core/loop.go)
		}()
	}
	g.L.Say = k.loopSay // a suggestion, an alert: said, with its reasons (core/loop.go)
	return rulesAsking{g, k}, nil
}

// rulesAsking: the home's gate, whose doubted requests are her rules' questions to the person (confirm.go): the
// office's consent and a lasting deed with something against it go through the one protocol, and a person's yes
// releases the request as it waits (the runtime's Yes). No tool of her model's says yes.
type rulesAsking struct {
	*ontolink.Gate
	k *Core
}

// Checker: a domain's host that can say, doing nothing, that it would refuse a request (agenda.Host.Check: a removal
// of an event its backend would leave). "" it would go, or it cannot say.
type Checker interface {
	Check(ctx context.Context, verb string, args map[string]any) string
}

func (r rulesAsking) Ask(q metishome.Request) (metishome.Verdict, error) {
	v, err := r.Gate.Ask(q)
	// a question for the person's yes (doubted) about a request its host would refuse anyway: the refusal, first and
	// alone. A yes could carry nothing (nina-controller 2026-12-19, claudia's S5e: the office held the person's own
	// event for consent, then its calendar left it)
	if c, ok := r.k.checkers[q.Domain]; ok && err == nil && !v.OK && !v.Until.IsZero() {
		ctx, cancel := context.WithTimeout(context.Background(), r.k.Cfg.CallTimeout) // bounded as a call is: the service waits
		refusal := c.Check(ctx, q.Verb, q.Args)
		cancel()
		if len(refusal) > 0 {
			return metishome.Verdict{Text: refusal}, nil // refused: the service keeps no question for a yes
		}
	}
	if t, ok := v.Token.(ontolink.Ticket); ok && err == nil && !v.OK && t.Doubted && t.Deed != "" && t.Class != "" {
		go r.k.askRules(q, t) // not under the service's lock: her rules are told the question in a Hold
	}
	if err == nil && !v.OK && v.Instead != nil { // her rules ask whether to do it otherwise: on the same card (yes.go)
		go r.k.askInstead(q, *v.Instead)
	}
	return v, err
}

// Done: a deed her acting task asked, done, is the round's gain (pursuit.go taskRound). Only a deed: the ticket says
// a read (a question, a plugin's own verb) and a read is no gain (claudia's pass 2: an air QUERY as herself counted).
// A deed a person's own call carried out (the voice's, a panel's, a task of theirs) is hers to see through under the
// switch: one carrier (step 6, slice 1: memberCalled).
func (r rulesAsking) Done(q metishome.Request, v metishome.Verdict, o metishome.Outcome) error {
	err := r.Gate.Done(q, v, o)
	t, ok := v.Token.(ontolink.Ticket)
	deed := ok && o.Status == "done" && !t.Read // a deed done, not a read
	if deed && q.Role == FromHerTask {
		r.k.loop.mu.Lock()
		r.k.loop.actedN++
		r.k.loop.mu.Unlock()
	}
	if deed && personsCall(q.Role) && t.Deed != "" && t.Class != "" && r.k.member() {
		go r.k.memberCalled(t.Deed, t.Class, o) // not under the service's lock: her rules are told it in a question of its own
	}
	return err
}

// personsCall: a call a person made, by their words or their hand (the voice's tools, a panel's button, a task of
// theirs); not hers (her proposal, her acting task), nor a routine's, a replay's or a device's own.
func personsCall(role string) bool {
	return role == FromVoice || role == FromPanel || role == FromTask
}

// NoDeed: the card's own bridge says this request is no deed of hers (own: {QUERY: {effects: state}}, or a plugin of
// kind reads), as her director's link takes it (ontolink's Ticket.Read): a read, or a change of her own mood
// (temperament's MOMENT, YOURSELF). Not a draft (toward: the deed it leads to), nor a verb that runs a command of its
// plugin (cmd: the kitchen's NEXT, the recipe a step on). The voice's gate lets its words carry a request too; a call
// that is no deed is no habit.
func (k *Core) NoDeed(tool string, args map[string]any) bool {
	if k.gate == nil {
		return false
	}
	p := k.gate.L.Plugins[strings.TrimPrefix(tool, "home_")]
	if p == nil || p.Bridge == nil {
		return false
	}
	verb, _ := args["intent"].(string)
	own, mine := p.Bridge.Own[verb]
	return p.Bridge.Kind == "reads" && p.Bridge.Verbs[verb] || mine && own.Effects == "state" && own.Toward == "" && own.Cmd == ""
}

// gated are the packages that take requests.
func (k *Core) gated() (out []string) {
	for _, d := range k.Cfg.Packages {
		if _, err := metishome.ToolFor(k.Cfg.Root, d); err == nil {
			out = append(out, d)
		}
	}
	return out
}
