package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// a world to push: the kitchen's thermometer read every ten minutes, each reading settled
type pushRig struct {
	*rig
	t  *testing.T
	at float64
}

func newPushRig(t *testing.T) *pushRig {
	r := newRig(t, tasks.All)
	if len(r.k.carriers) == 0 || r.k.gate == nil || r.k.World == nil {
		t.Skip("this catalog's ontology has no carriers' reads, or the ontology is off")
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.k.senseRun(ctx)
	return &pushRig{rig: r, t: t, at: r.k.Cfg.Now()}
}

func (p *pushRig) reads(celsius float64) {
	p.at += 600
	if _, err := p.k.World.Apply(semhome.Event{At: p.at, Kind: "ha_state",
		HA: &semhome.HAState{EntityID: "sensor.kitchen_vlad_s_echo_dot_temperature", State: strconv.FormatFloat(celsius, 'f', 1, 64)}}); err != nil {
		p.t.Fatal(err)
	}
	if _, err := p.k.World.Apply(semhome.Event{At: p.at + 1, Kind: "settle"}); err != nil {
		p.t.Fatal(err)
	}
}

// edges: the level edges her rules were told (the ontology's "level" log), waiting up to wait for at least n.
func (p *pushRig) edges(n int, wait time.Duration) (out []string) {
	deadline := time.Now().Add(wait)
	for {
		out = nil
		p.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == "level" {
				var d struct{ Edge string }
				json.Unmarshal(e.Data, &d)
				out = append(out, d.Edge)
			}
			return nil
		}, "ontology")
		if len(out) >= n || time.Now().After(deadline) {
			return out
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The world tells her rules a level that moved: readings and settles only, nobody looks (no beat, no tellLevels).
// The first level known is no edge; a level that moved is one, once. CONTROL: the same readings with nothing changing
// tell nothing (the port is quiet when the do-lines are).
func TestTheWorldTellsHerRulesALevelThatMoved(t *testing.T) {
	p := newPushRig(t)
	for _, c := range []float64{20.3, 20.4, 20.4} {
		p.reads(c)
	}
	if got := p.edges(1, 500*time.Millisecond); len(got) != 0 {
		t.Fatalf("a first level, and readings that stay fair: %v", got)
	}
	quiet := p.k.sense.settles
	p.reads(20.4)
	if p.k.sense.settles != quiet {
		t.Fatalf("CONTROL: a settle with nothing changed reached the port")
	}
	for c := 20.9; c < 31; c += 0.5 { // up slowly, as a room warms: the world takes no jump
		p.reads(c)
	}
	got := p.edges(1, 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	got = p.edges(1, 0)
	if len(got) != 1 || got[0] != "became(temperature,here,high)" {
		t.Fatalf("her rules were told: %v (the port: %d settles that changed something, %d edges)", got, p.k.sense.settles, p.k.sense.told)
	}
}

// With her model out of reach (the network down), the home's sensing and her rules go on: a level that moved is told
// to her rules and they conclude, with no model asked. What needs the model waits: the pursuit her rules took up is
// suspended, not charged (its budget as taken up, no search started), and its body starts when the model is back (the
// user, 2026-12-11: "imagine that network is down, but rules and automation still have to fire").
func TestWithTheNetworkDownSensingAndRulesGoOnAndThePursuitWaits(t *testing.T) {
	p := newPushRig(t)
	if !p.k.knows("pursue(") {
		t.Skip("an ontology without pursuits")
	}
	p.k.Strain("mind", errors.New("dial tcp: lookup generativelanguage.googleapis.com: no such host"))
	if !p.k.modelDown() {
		t.Fatal("the strain was not read as her model out of reach")
	}
	for c := 20.3; c < 31; c += 0.5 {
		p.reads(c)
	}
	if got := p.edges(1, 10*time.Second); len(got) != 1 || got[0] != "became(temperature,here,high)" {
		t.Fatalf("with the network down, her rules were told: %v", got)
	}
	events := func(kind string) (out []map[string]any) {
		p.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			if e.Kind == kind {
				var d map[string]any
				json.Unmarshal(e.Data, &d)
				out = append(out, d)
			}
			return nil
		}, "ontology")
		return
	}
	var concluded bool
	for _, d := range events("level") {
		concluded = concluded || d["concluded"] != nil && d["error"] == nil
	}
	if !concluded {
		t.Fatalf("her rules did not conclude on the edge: %v", events("level"))
	}
	hows := func() (out []string) {
		for _, d := range events("pursuit") {
			out = append(out, fmt.Sprint(d["aim"], " ", d["how"]))
		}
		return
	}
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Contains(hows(), "question suspended") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if got := hows(); !slices.Contains(got, "question taken up") || !slices.Contains(got, "question suspended") {
		t.Fatalf("the pursuit, with no model: %v", got)
	}
	for _, d := range events("search") {
		if d["task"] != nil {
			t.Fatalf("a search was started with no model: %v", d)
		}
	}
	if q, ok := p.k.pursuitOf("question", "temperature"); !ok || q.budget != "six" {
		t.Fatalf("suspended, not charged: %+v %v", q, ok)
	}
	p.k.Strain("mind", nil) // the model is back
	deadline = time.Now().Add(5 * time.Second)
	started := false
	for !started && time.Now().Before(deadline) {
		for _, d := range events("search") {
			started = started || d["task"] != nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !started || !slices.Contains(hows(), "question resumed") {
		t.Fatalf("the model back, the body did not start: %v", hows())
	}
}

// A pursuit that waited for her model before a restart gets its body at the start: what waited is not remembered
// across a restart (the pursuit is: a world statement), so each standing pursuit is tried. CONTROL: with no start-up
// resume, nothing looks into it, the model back or not.
func TestAPursuitStandingFromBeforeARestartGetsItsBody(t *testing.T) {
	p := newPushRig(t)
	if !p.k.knows("pursue(") {
		t.Skip("an ontology without pursuits")
	}
	p.k.Strain("mind", errors.New("dial tcp: connect: network is unreachable"))
	p.k.loopTellAs(thePerson, "level_temperature_here", "low", levelStands)
	p.k.pursue("question", "temperature", "low", "rules")
	if q, ok := p.k.pursuitOf("question", "temperature"); !ok || q.budget == "" {
		t.Fatalf("the pursuit: %+v %v", q, ok)
	}
	waited := func() bool {
		p.k.loop.mu.Lock()
		defer p.k.loop.mu.Unlock()
		_, ok := p.k.loop.suspended["question,temperature"]
		return ok
	}
	for deadline := time.Now().Add(5 * time.Second); !waited() && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if !waited() {
		t.Fatal("the pursuit's body did not wait for the model")
	}
	p.k.loop.mu.Lock()
	p.k.loop.suspended = nil // a restart: what waited is not remembered
	p.k.loop.mu.Unlock()
	p.k.strainMu.Lock()
	delete(p.k.strained, "mind") // a new process has heard no strain yet
	p.k.strainMu.Unlock()
	p.k.pursuitsAtStart()
	started := func() (yes bool) {
		p.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			var d struct{ Task string }
			if e.Kind == "search" && json.Unmarshal(e.Data, &d) == nil && d.Task != "" {
				yes = true
			}
			return nil
		}, "ontology")
		return
	}
	deadline := time.Now().Add(5 * time.Second)
	for !started() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !started() {
		t.Fatal("the standing pursuit got no body at the start")
	}
}
