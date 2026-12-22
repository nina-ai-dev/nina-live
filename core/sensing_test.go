package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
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
	p.readsAt("sensor.kitchen_echo_dot_temperature", celsius)
}

func (p *pushRig) readsAt(entity string, celsius float64) {
	p.at += 600
	if _, err := p.k.World.Apply(hev(semhome.Event{At: p.at, Kind: "ha_state",
		HA: &semhome.HAState{EntityID: entity, State: strconv.FormatFloat(celsius, 'f', 1, 64)}})); err != nil {
		p.t.Fatal(err)
	}
	if _, err := p.k.World.Apply(hev(semhome.Event{At: p.at + 1, Kind: "settle"})); err != nil {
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

// a device that keeps what it was asked
type keptCalls struct{ calls chan string }

func (d keptCalls) Do(kind, role, op string, _ any) bool {
	select {
	case d.calls <- kind + " " + role + " " + op:
	default:
	}
	return true
}

// With the network down her rules act and what came of it waits for the person: a person wanted it warmer, the room's
// reading comes up from cold to fair (not yet warm), and her rules begin the heating themselves (remedy.llp reach:
// below(Q, M) and a function that pushes Q there; beginning a function is mild, hers to do), no model asked. Her own
// deed reaches the home's member and its answer comes back. Her voice is out of reach: nothing is said meanwhile, the
// news is kept; when her voice is back it is said as one digest.
//
// (The answer here is a refusal: her own deed on "here" names no device, and the air domain never picks a room
// (air_which.llp). Where her own deed acts is a question for the design: design/ontology/sensing-and-query.md.)
func TestWithTheNetworkDownHerRulesActAndTheNewsWaitsForHerVoice(t *testing.T) {
	p := newPushRig(t)
	down := errors.New("dial tcp: lookup generativelanguage.googleapis.com: no such host")
	p.k.Strain("mind", down)
	p.k.Strain("voice", down)
	for c := 14.0; c <= 16.0; c += 0.5 { // cold: the first level known, no edge
		p.reads(c)
	}
	p.k.loopTellAs(thePerson, "wanted_temperature", "high", levelStands)
	for c := 16.5; c <= 21; c += 0.5 { // up to fair
		p.reads(c)
	}
	carried := func() (out []string) {
		p.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			var d struct{ Verb, Status string }
			if e.Kind == "carried" && json.Unmarshal(e.Data, &d) == nil {
				out = append(out, d.Verb+" "+d.Status)
			}
			return nil
		}, "ontology")
		return
	}
	for deadline := time.Now().Add(10 * time.Second); len(carried()) == 0 && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
	if got := carried(); len(got) == 0 || !strings.HasPrefix(got[0], "HEAT_ON ") {
		t.Fatalf("with the network down her rules did not carry out their own deed: %v (edges %v)", got, p.edges(0, 0))
	}
	notes := func() []string {
		p.v.mu.Lock()
		defer p.v.mu.Unlock()
		return slices.Clone(p.v.notes)
	}
	time.Sleep(300 * time.Millisecond)
	for _, n := range notes() {
		if strings.Contains(n, "heat") {
			t.Fatalf("said with her voice out of reach: %s", n)
		}
	}
	p.k.loop.mu.Lock()
	kept := len(p.k.loop.kept)
	p.k.loop.mu.Unlock()
	if kept == 0 {
		t.Fatal("nothing kept for the person while her voice was out of reach")
	}
	p.k.Strain("voice", nil) // her voice is back
	var said []string
	for deadline := time.Now().Add(5 * time.Second); len(said) == 0 && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
		for _, n := range notes() {
			if strings.Contains(n, "heat") {
				said = append(said, n)
			}
		}
	}
	if len(said) != 1 {
		t.Fatalf("her voice back, what was kept was said %d times: %v", len(said), said)
	}
	t.Logf("said: %s", said[0])
	// the room holds: the kitchen, where the reading moved, has no unit: said so, and no other room is named
	if !strings.Contains(said[0], "there is no ventilation unit in the kitchen") || strings.Contains(said[0], "bedroom") {
		t.Fatalf("the refusal does not name the room the reading moved in: %s", said[0])
	}
	// the words survive: the world's own line for the reading, as her rules saw it, verbatim beside their conclusion
	var line string
	p.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		var d struct{ Words []string }
		if e.Kind == "level" && json.Unmarshal(e.Data, &d) == nil && len(d.Words) > 0 {
			line = d.Words[0]
		}
		return nil
	}, "ontology")
	if !strings.HasPrefix(line, "kitchen temperature: ") || !strings.Contains(said[0], line) {
		t.Fatalf("the world's words (%q) are not what reached her voice: %s", line, said[0])
	}
	p.k.loop.mu.Lock()
	defer p.k.loop.mu.Unlock()
	if len(p.k.loop.kept) != 0 {
		t.Fatalf("still kept after it was said: %v", p.k.loop.kept)
	}
}

// What is kept for the person is bounded and coalesced: one note a key (the newest), at most keptMax, the oldest
// dropped and counted.
func TestKeptNewsIsBoundedAndCoalesced(t *testing.T) {
	var k Core
	for i := 0; i < keptMax+5; i++ {
		k.keepNote(fmt.Sprint("news ", i), fmt.Sprint("note ", i))
		k.keepNote("news same", fmt.Sprint("same ", i))
	}
	if len(k.loop.kept) != keptMax || k.loop.keptDropped == 0 {
		t.Fatalf("kept %d, dropped %d", len(k.loop.kept), k.loop.keptDropped)
	}
	same := 0
	for _, n := range k.loop.kept {
		if n.key == "news same" {
			same++
			if n.note != fmt.Sprint("same ", keptMax+4) {
				t.Fatalf("not the newest: %s", n.note)
			}
		}
	}
	if same != 1 {
		t.Fatalf("one key kept %d times", same)
	}
}

// A read is no deed: home_read answers from her world and reaches no device, no gate and no rule of hers; it works
// with the network down. A device that does not answer is said not to, its last reading not passed off as now.
// CONTROL: the same question through a domain's QUERY verb crosses her gate.
func TestAReadIsAnsweredFromTheWorldAndIsNoDeed(t *testing.T) {
	d := keptCalls{calls: make(chan string, 16)}
	rigDevice = d
	defer func() { rigDevice = nil }()
	p := newPushRig(t)
	p.k.Strain("mind", errors.New("dial tcp: connect: network is unreachable"))
	p.reads(23.5)
	// the gate crossings of her tasks' calls only: the rig's standing routines cross it on their own clock meanwhile
	// (a scenes MOOD of role "standing" fell in the window, and the count was blind to whose it was)
	gates := func() (n int) {
		p.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
			var d struct{ Role string }
			if e.Kind == "gate" && json.Unmarshal(e.Data, &d) == nil && d.Role == "task" {
				n++
			}
			return nil
		}, "ontology")
		return
	}
	var read tasks.Tool
	for _, tool := range p.k.HomeToolsFrom(FromTask) {
		if tool.Name == "home_read" {
			read = tool
		}
	}
	if read.Call == nil || !read.Bound {
		t.Fatal("her tasks have no home_read, or it is not a reading tool")
	}
	before := gates()
	status, text := read.Call(tasks.WithReading(context.Background()), map[string]any{})
	if status != "done" || !strings.Contains(text, "bedroom ventilation: stopped (sure") || !strings.Contains(text, "the home's rules read the temperature here as fair") {
		t.Fatalf("home_read: %s %s", status, text)
	}
	t.Logf("home_read:\n%s", text)
	_, bed := read.Call(context.Background(), map[string]any{"about": "bedroom ventilation"})
	if strings.Contains(bed, "living room") || !strings.Contains(bed, "bedroom ventilation: stopped") {
		t.Fatalf("narrowed to the bedroom's ventilation: %s", bed)
	}
	if _, none := read.Call(context.Background(), map[string]any{"about": "garage"}); !strings.Contains(none, "has nothing about") {
		t.Fatalf("a thing the home does not have: %s", none)
	}
	time.Sleep(300 * time.Millisecond)
	if n := gates(); n != before {
		t.Fatalf("a read crossed her gate %d times", n-before)
	}
	select {
	case c := <-d.calls:
		t.Fatalf("a read asked a device: %s", c)
	default:
	}
	for _, tool := range p.k.HomeToolsFrom(FromTask) { // CONTROL: the old way, a QUERY, is a deed at the gate
		if tool.Name == "home_air" {
			tool.Call(context.Background(), map[string]any{"intent": "QUERY", "device": "lab ventilation"})
		}
	}
	if gates() == before {
		t.Fatal("CONTROL: a QUERY did not cross the gate either (the count is blind)")
	}
}

// Bounded with the network down (sensing-and-query.md, non-functional 6): the room's temperature swings between fair
// and warm for days of readings, the model and the voice out of reach; her rules are told each swing, and what is
// held for later (news kept for the person, pursuits waiting for the model, the sensing port) stays bounded, and her
// goroutines come back to where they were.
func TestWithTheNetworkDownSensingStaysBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("a soak")
	}
	p := newPushRig(t)
	down := errors.New("dial tcp: connect: network is unreachable")
	p.k.Strain("mind", down)
	p.k.Strain("voice", down)
	p.reads(20.0)
	time.Sleep(time.Second)
	base := runtime.NumGoroutine()
	const swings = 6
	// each half of a swing waits for its edge before the next: the port keeps a quality's newest level (bounded), so
	// readings fed faster than her rules take them fold a warm-and-back into nothing; live, a swing takes hours
	// (CI, 2026-12-18 on 6cd020c: 10 edges of 12 on a loaded runner)
	told := func() int { return len(p.edges(0, 0)) }
	for i := 0; i < swings; i++ {
		n := told()
		for c := 20.5; c <= 30; c += 0.5 {
			p.reads(c)
		}
		p.edges(n+1, 10*time.Second)
		n = told()
		for c := 29.5; c >= 20; c -= 0.5 {
			p.reads(c)
		}
		p.edges(n+1, 10*time.Second)
	}
	got := p.edges(2*swings, 30*time.Second)
	if len(got) < 2*swings {
		t.Fatalf("%d swings told her rules %d edges", swings, len(got))
	}
	var now int
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if now = runtime.NumGoroutine(); now <= base+5 {
			break
		}
	}
	if now > base+5 {
		t.Fatalf("goroutines: %d before, %d after %d swings", base, now, swings)
	}
	p.k.loop.mu.Lock()
	kept, waiting := len(p.k.loop.kept), len(p.k.loop.suspended)
	p.k.loop.mu.Unlock()
	p.k.sense.mu.Lock()
	pending := len(p.k.sense.pending)
	p.k.sense.mu.Unlock()
	if kept > keptMax || waiting > 2*len(p.k.carriers) || pending > len(p.k.carriers) {
		t.Fatalf("held: %d kept, %d waiting, %d pending", kept, waiting, pending)
	}
	t.Logf("%d edges; goroutines %d → %d; held: %d kept, %d waiting, %d pending", len(got), base, now, kept, waiting, pending)
}

// Her own deed acts where the reading moved (the user, 2026-12-11: the Metis domain acts, as a behaviour tree would):
// the bedroom has a thermometer and a ventilation unit; a person wanted it warmer; the bedroom's reading comes up from
// cold to fair and her rules begin the heating on the bedroom's unit, with the network down and nobody asked.
// CONTROL: the kitchen's reading (a room with no unit) begins nothing: no device is named for it.
func TestHerOwnDeedActsInTheRoomWhoseReadingMoved(t *testing.T) {
	b, err := os.ReadFile("../catalog/world/home.map.json")
	if err != nil {
		t.Skip("no home map beside the catalog")
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m["thermometers"] = map[string]any{"r1": map[string]any{"temperature": "sensor.test_bedroom_temperature", "humidity": ""}}
	mapPath := filepath.Join(t.TempDir(), "home.map.json")
	b, _ = json.Marshal(m)
	if err := os.WriteFile(mapPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	rigMap = mapPath
	d := keptCalls{calls: make(chan string, 64)}
	rigDevice = d
	defer func() { rigDevice, rigMap = nil, "" }()
	t.Setenv("METIS_HOME_MAP", mapPath)
	p := newPushRig(t)
	down := errors.New("dial tcp: connect: network is unreachable")
	p.k.Strain("mind", down)
	p.k.Strain("voice", down)
	for _, f := range []string{"supply", "extract"} { // the unit runs: its heater may be begun
		p.k.World.Apply(hev(semhome.Event{At: p.at, Kind: "ha_state", HA: &semhome.HAState{EntityID: "fan.bedroom_badriom_" + f + "_fan", State: "on"}}))
	}
	for c := 14.0; c <= 16.0; c += 0.5 {
		p.readsAt("sensor.test_bedroom_temperature", c)
	}
	p.k.loopTellAs(thePerson, "wanted_temperature", "high", levelStands)
	for c := 16.5; c <= 21; c += 0.5 {
		p.readsAt("sensor.test_bedroom_temperature", c)
	}
	var got []string
	for deadline := time.After(10 * time.Second); ; {
		select {
		case c := <-d.calls:
			got = append(got, c)
			if strings.HasPrefix(c, "unit u1 ") && strings.Contains(c, "heat") {
				ours := func() (room, carried string) { // the heater is her rules' deed: the edge's room, its outcome
					p.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
						var d struct{ Room, Verb, Status string }
						json.Unmarshal(e.Data, &d)
						if e.Kind == "level" && d.Room != "" {
							room = d.Room
						}
						if e.Kind == "carried" && d.Verb == "HEAT_ON" {
							carried = d.Status
						}
						return nil
					}, "ontology")
					return
				}
				room, carried := ours()
				for deadline := time.Now().Add(5 * time.Second); carried == "" && time.Now().Before(deadline); room, carried = ours() {
					time.Sleep(50 * time.Millisecond)
				}
				if room != "r1" || carried != "done" {
					t.Fatalf("the heater was asked (%s), but not as her rules' deed in the bedroom: room %q, carried %q", c, room, carried)
				}
				return
			}
			continue
		case <-deadline:
		}
		break
	}
	var seen []string
	p.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == "level" || e.Kind == "carried" {
			seen = append(seen, string(e.Data))
		}
		return nil
	}, "ontology")
	t.Fatalf("no heating begun in the bedroom; the device was asked: %v; her rules:\n%s", got, strings.Join(seen, "\n"))
}

// A level that moves after her restart is an edge, as before it (step 5 case 21: after a restart the kitchen dried
// from 78 to 58 % a point every 2 s, the world refused a reading as an outlier and took the room again, and her rules
// were never told; the said "high" stood and the drying was closed no_effect). As there: rules.keep on, the humidity,
// a quick drying. CONTROL: a reading that leaves the level where it was tells nothing after the restart.
func TestALevelThatMovesAfterARestartIsAnEdge(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "catalog", "world", "home.map.json"))
	if err != nil {
		t.Skip("no world map in this catalog")
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	m["thermometers"] = map[string]any{"r4": map[string]any{"temperature": "sensor.kitchen_echo_dot_temperature",
		"humidity": "sensor.kitchen_echo_dot_humidity"}}
	b, _ = json.Marshal(m)
	old := rigMap
	rigMap = filepath.Join(t.TempDir(), "home.map.json")
	t.Cleanup(func() { rigMap = old })
	if err := os.WriteFile(rigMap, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("METIS_HOME_MAP", rigMap)
	rigLog, rigConfig = filepath.Join(t.TempDir(), "nina.db"), func(c *Config) { c.RulesKeep = true }
	t.Cleanup(func() { rigLog, rigConfig = "", nil })
	const rh = "sensor.kitchen_echo_dot_humidity"
	read := func(p *pushRig, pct float64) { // a reading every 2 s, settled each second
		for _, e := range hevs([]semhome.Event{{At: p.at + 1, Kind: "settle"},
			{At: p.at + 2, Kind: "ha_state", HA: &semhome.HAState{EntityID: rh, State: strconv.FormatFloat(pct, 'f', 1, 64)}},
			{At: p.at + 2, Kind: "settle"}}) {
			if _, err := p.k.World.Apply(e); err != nil {
				t.Fatal(err)
			}
		}
		p.at += 2
	}
	p := newPushRig(t)
	read(p, 41)
	for pct := 41.0; pct <= 78; pct++ { // damp, slowly
		p.at += 600
		read(p, pct)
	}
	if got := p.edges(1, 10*time.Second); len(got) != 1 || got[0] != "became(humidity,here,high)" {
		t.Fatalf("before the restart: %v", got)
	}
	at := p.at
	p.stop() // her clean stop: a snapshot
	time.Sleep(200 * time.Millisecond)
	p.k.World.Flush()
	p.k.Log.Close()

	q := newPushRig(t) // her restart, on the same log
	q.at = at
	if got := q.k.levels()["humidity,here"]; got != "high" {
		t.Fatalf("the world put back: humidity here %q, want high", got)
	}
	q.k.levelMu.Lock()
	was := q.k.levelWas["humidity,here"]
	q.k.levelMu.Unlock()
	if was != "high" { // the world put back tells no do-line for a level that did not change: her start looks once
		t.Fatalf("after her start, before any reading, her last known humidity here is %q, want high", was)
	}
	read(q, 78) // CONTROL: a reading that leaves the level where it was
	time.Sleep(300 * time.Millisecond)
	if got := q.edges(2, 0); len(got) != 1 {
		t.Fatalf("CONTROL: a level that did not move was told after the restart: %v", got)
	}
	for pct := 77.0; pct >= 58; pct-- { // the dehumidifier: a point every 2 s
		read(q, pct)
	}
	for i := 0; i < 20; i++ { // then the sensor holds 58 and says nothing more
		q.at++
		q.k.World.Apply(hev(semhome.Event{At: q.at, Kind: "settle"}))
	}
	got := q.edges(2, 10*time.Second)
	if len(got) != 2 || got[1] != "became(humidity,here,fair)" {
		t.Fatalf("after the restart her rules were told %v, want the drying as became(humidity,here,fair); the world reads %q (the port: %d settles, %d edges)",
			got, q.k.levels()["humidity,here"], q.k.sense.settles, q.k.sense.told)
	}
}
