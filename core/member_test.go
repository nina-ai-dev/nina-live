package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/sky-valley/pi/ai/providers"
)

// Step 3's contract (rules-run-on, steps/step3-design.md "Tests"): her host under rules.keep, with her real director
// keeping the pursuit unit's state (member.go). A wish is wish(Q); her host carries doing(D, K), asks asks(D, K) once,
// tells done(D, K) when the deed has had its time, and the person's answer as chosen or declined.

// rigClock: her clock in a member rig: the real one, moved on by the test (a deed's span passes at once).
type rigClock struct{ off atomic.Int64 } // milliseconds

func (c *rigClock) now() float64 { return float64(time.Now().UnixMilli()+c.off.Load()) / 1e3 }

func (c *rigClock) pass(minutes float64) { c.off.Add(int64(minutes * 60e3)) }

func withClock(c *rigClock) func(*Config) { return func(cfg *Config) { cfg.Now = c.now } }

// memberHome: where a member rig lives: her catalog's copy (with a fixture's facts), a home map whose bedroom (r1)
// has a thermometer, and the calls her home's devices were given.
type memberHome struct {
	place wishPlace
	mapAt string
	calls keptCalls
	clock *rigClock
}

func newMemberHome(t *testing.T, facts ...string) *memberHome {
	t.Helper()
	b, err := os.ReadFile("../catalog/world/home.map.json")
	if err != nil {
		t.Skip("no home map beside the catalog")
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m["thermometers"] = map[string]any{"r1": map[string]any{"temperature": "sensor.test_bedroom_temperature", "humidity": "sensor.test_bedroom_humidity"}}
	h := &memberHome{place: wishCatalog(t, facts...), mapAt: filepath.Join(t.TempDir(), "home.map.json"),
		calls: keptCalls{calls: make(chan string, 256)}, clock: &rigClock{}}
	b, _ = json.Marshal(m)
	if err := os.WriteFile(h.mapAt, b, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("METIS_HOME_MAP", h.mapAt)
	return h
}

// open: her rig on it (a second open on the same home is her restart).
func (h *memberHome) open(t *testing.T) *rig {
	t.Helper()
	rigMap, rigDevice = h.mapAt, h.calls
	defer func() { rigMap, rigDevice = "", nil }()
	r := wishOpen(t, h.place, withClock(h.clock))
	r.k.ConsiderTool()
	t.Cleanup(func() { dumpIfFailed(t, r) })
	return r
}

// reads: the bedroom's sensor reads v, a minute later.
func (h *memberHome) reads(t *testing.T, r *rig, entity string, v float64) {
	t.Helper()
	h.clock.pass(1)
	at := h.clock.now()
	for _, ev := range hevs([]semhome.Event{{At: at, Kind: "ha_state", HA: &semhome.HAState{EntityID: entity, State: strconv.FormatFloat(v, 'f', 1, 64)}},
		{At: at + 1, Kind: "settle"}}) {
		if _, err := r.k.World.Apply(ev); err != nil {
			t.Fatal(err)
		}
	}
}

// cold: the bedroom reads cold, and her rules know it; its unit runs, so its heater may be begun.
func (h *memberHome) cold(t *testing.T, r *rig) {
	t.Helper()
	for _, f := range []string{"supply", "extract"} {
		r.k.World.Apply(hev(semhome.Event{At: h.clock.now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "fan.bedroom_badriom_" + f + "_fan", State: "on"}}))
	}
	for c := 21.0; c >= 15; c -= 1 {
		h.reads(t, r, "sensor.test_bedroom_temperature", c)
	}
	waitFor(t, "the temperature read low here", func() bool { return r.k.loopLevel("temperature", "here") == "low" })
}

// heaterOn: the bedroom unit's heater was begun, as her own deed (waits for the call).
func (h *memberHome) heaterOn(t *testing.T) {
	t.Helper()
	for deadline := time.After(10 * time.Second); ; {
		select {
		case c := <-h.calls.calls:
			if strings.HasPrefix(c, "unit u1 ") && strings.Contains(c, "heat") {
				return
			}
		case <-deadline:
			t.Fatalf("the bedroom's heater was not begun")
		}
	}
}

// rows: her log's rows of a kind in stream ontology.
func rows(r *rig, kind string) []map[string]any {
	var out []map[string]any
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Stream == "ontology" && e.Kind == kind {
			row := map[string]any{}
			json.Unmarshal(e.Data, &row)
			out = append(out, row)
		}
		return nil
	})
	return out
}

// toldHer: the member rows that told her director an atom with that prefix.
func toldHer(r *rig, prefix string) []string {
	var out []string
	for _, row := range rows(r, "member") {
		if xs, ok := row["told"].([]any); ok {
			for _, x := range xs {
				if s := fmt.Sprint(x); strings.HasPrefix(s, prefix) {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// ended: how her pursuit of that aim and quality ended ("" not yet).
func ended(r *rig, aim, q string) string {
	how := ""
	for _, row := range rows(r, "pursuit") {
		if row["aim"] == aim && row["quality"] == q && row["how"] != "taken up" && row["how"] != "suspended" && row["how"] != "resumed" {
			how = fmt.Sprint(row["how"])
		}
	}
	return how
}

// carried: the member rows that carried the deed out, with their status.
func carried(r *rig, d, c string) []string {
	var out []string
	for _, row := range rows(r, "member") {
		if strings.HasPrefix(fmt.Sprint(row["how"]), "carried") && row["deed"] == d && row["class"] == c {
			out = append(out, fmt.Sprint(row["status"]))
		}
	}
	return out
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("waited 10 s for %s", what)
}

func keptOf(r *rig, prefixes ...string) []string { return picked(kept(r), prefixes...) }

// THE AIR, the world answers: a person wants it right in a cold bedroom; nothing her rules know explains the cold, so
// the way against it goes out: her host begins the bedroom unit's heater as her own deed (no task of hers acts), and
// writes its receipt. The bedroom warms before the heating's span is over: the wish is reached by her rules' own base
// case, nothing is told done before it, and when it is over her director keeps nothing of the wish.
func TestAWishsDeedIsCarriedAndTheWorldAnswers(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	h.cold(t, r)
	r.k.lift(thePerson, "wanted", "temperature", "fair", "here", "", "")
	h.heaterOn(t)
	waitFor(t, "the heating carried for the wish", func() bool { return slices.Contains(carried(r, "begin", "heating"), "done") })
	if got := keptOf(r, "doing(", "waits_on("); !slices.Contains(got, "doing(begin,heating)") || !slices.Contains(got, "waits_on(temperature,begin,heating)") {
		t.Fatalf("her director keeps %v (want the deed out and the wish waiting on it)", got)
	}
	if _, ok := r.k.receipts()["begin,heating"]; !ok {
		t.Fatalf("no receipt for the heating")
	}
	if n := len(r.k.loop.running); n > 0 {
		t.Errorf("%d task(s) of hers act on the wish: its ways are her rules'", n)
	}
	for c := 16.0; c <= 21; c++ {
		h.reads(t, r, "sensor.test_bedroom_temperature", c)
	}
	waitFor(t, "the wish reached", func() bool { return ended(r, "wish", "temperature") == "satisfied" })
	if d := toldHer(r, "done("); len(d) > 0 {
		t.Errorf("a done was told before the deed had its time: %v", d)
	}
	waitFor(t, "nothing of the wish kept", func() bool { return len(keptOf(r, "doing(", "waits_on(", "pursuing(wish", "asks(")) == 0 })
}

// THE AIR, the world does not answer: the heating had its time (an hour) and the bedroom is still cold. Her host
// tells done(begin, heating), her rules close that way for the wish, find no other, and stop, saying so.
func TestAWishsDeedThatBringsNothingIsHerStop(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	h.cold(t, r)
	r.k.lift(thePerson, "wanted", "temperature", "fair", "here", "", "")
	h.heaterOn(t)
	waitFor(t, "the heating carried for the wish", func() bool { return slices.Contains(carried(r, "begin", "heating"), "done") })
	h.clock.pass(30)
	r.k.memberBeat()
	if d := toldHer(r, "done("); len(d) > 0 {
		t.Fatalf("done told after half its span: %v", d)
	}
	h.clock.pass(31)
	waitFor(t, "done(begin,heating) told", func() bool { return len(toldHer(r, "done(begin,heating)")) == 1 })
	waitFor(t, "her stop", func() bool { return ended(r, "wish", "temperature") == "stuck" })
	if len(keptOf(r, "doing(", "waits_on(", "pursuing(wish", "closed(")) > 0 {
		t.Errorf("her director still keeps %v", keptOf(r, "doing(", "waits_on(", "pursuing(wish", "closed("))
	}
}

// Finding 2: a done is told in a question of its own, never with a reading edge, and a reading that moved at the same
// moment goes first. The heating had its time just as the bedroom warmed: the reading's question, then the done's.
func TestADoneAndAReadingAreTwoQuestionsTheReadingFirst(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	h.cold(t, r)
	r.k.lift(thePerson, "wanted", "temperature", "fair", "here", "", "")
	h.heaterOn(t)
	waitFor(t, "the heating carried for the wish", func() bool { return slices.Contains(carried(r, "begin", "heating"), "done") })
	// the two arrive together: the bedroom warms and the heating's hour is over while a done is being told (her
	// sensing waits for it, holding what it read); the done's step (memberDone) runs then
	r.k.mbr.edgeMu.Lock()
	h.clock.pass(61)
	h.reads(t, r, "sensor.test_bedroom_temperature", 21)
	h.reads(t, r, "sensor.test_bedroom_temperature", 22)
	r.k.memberDone([]string{"begin,heating"})
	r.k.mbr.edgeMu.Unlock()
	waitFor(t, "done(begin,heating) told", func() bool { return len(toldHer(r, "done(begin,heating)")) == 1 })
	time.Sleep(300 * time.Millisecond) // her sensing and her beat after it: nothing more is told
	if n := len(toldHer(r, "done(begin,heating)")); n != 1 {
		t.Errorf("done told %d times", n)
	}
	var order []string
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Stream != "ontology" || e.Kind != "tick-question" {
			return nil
		}
		var q struct{ Atoms []string }
		json.Unmarshal(e.Data, &q)
		edge, done := false, false
		for _, a := range q.Atoms {
			edge = edge || a == "became(temperature,here,fair)" // the bedroom warmed: the reading that came with the done
			done = done || strings.HasPrefix(a, "done(")
		}
		switch {
		case edge && done:
			t.Errorf("a done told with a reading edge: %v", q.Atoms)
		case edge:
			order = append(order, "reading")
		case done:
			order = append(order, "done")
		}
		return nil
	})
	if !slices.Equal(order, []string{"reading", "done"}) {
		t.Errorf("questions in the order %v (want the reading's, then the done's)", order)
	}
}

// lasting: a fixture after the experiment's (fixture-lasting: ending a procedure eases what it makes; lasting(end,
// procedure) is hers already), so a wish reaches a person's yes. NOT her knowledge. The washing's noise has two easing
// ways then, its pause (mild) and its end (lasting): her rules pool both every look (remedy's walk). The end is on the
// walk's chain of easing deeds already, after the pause (nina-narratives end-the-cause: a running function that is
// the cause is eased by its end), so only the row is the fixture's.
var lasting = []string{"eases(end, procedure, noise)."}

// noisy: it is noisy here while the washing goes on; a person wants it right. Her rules come to ask whether to end the
// washing: one question, the wish's, and no card of her offer beside it. Where they pass the pause first, it has its
// moment (two minutes) and brings nothing (no reading here): that way is closed and the end is asked.
func (h *memberHome) noisy(t *testing.T, r *rig) {
	t.Helper()
	h.toTheEnd(t, r, "the wish's question", func() bool { return asked(r, wishAsk+"end,washing") })
}

// toTheEnd: the noise wished away while the washing goes on, until her rules come to its end (there: the pause had
// its moment first, where they passed it first).
func (h *memberHome) toTheEnd(t *testing.T, r *rig, what string, there func() bool) {
	t.Helper()
	toolRoute(r, "fakehome_washer", "end", "washing", "done") // the end has a route: a question is asked of it
	r.k.lift(thePerson, "is", "noise", "high", "here", "", "")
	r.k.lift(thePerson, "going", "", "", "here", "washing", "")
	r.k.lift(thePerson, "wanted", "noise", "fair", "here", "", "")
	waitFor(t, what+", or the pause first", func() bool { return there() || len(carried(r, "pause", "washing")) > 0 })
	if !there() {
		h.clock.pass(3)
		waitFor(t, what+" after the pause", there)
	}
}

func asked(r *rig, id string) bool { return slices.Contains(r.k.Asking(), id) }

// A LASTING WAY, a yes: ONE question (asks), their yes is chosen(end, washing, noise, high), and the deed goes out.
func TestALastingWayIsOneQuestionAndTheirYesSendsItOut(t *testing.T) {
	h := newMemberHome(t, lasting...)
	r := h.open(t)
	h.noisy(t, r)
	if a := r.k.Asking(); len(a) != 1 {
		t.Errorf("questions open: %v (want the wish's one)", a)
	}
	r.faux.SetResponses([]providers.FauxResponseStep{call("fakehome_washer", map[string]any{"on": false}), providers.FauxStatic(say("It stopped."))})
	if err := r.k.ConfirmTap(ConfirmCard+wishAsk+"end,washing", ConfirmYes); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "chosen told", func() bool { return len(toldHer(r, "chosen(end,washing,noise,high)")) == 1 })
	waitFor(t, "the deed sent out on the yes", func() bool { return slices.Equal(carried(r, "end", "washing"), []string{"done"}) })
	if got := keptOf(r, "asks("); len(got) > 0 {
		t.Errorf("her director still holds the question: %v", got)
	}
}

// A LASTING WAY, a no: declined(end, washing); the way is closed for the wish, no other is left, and she stops. Nothing
// goes out.
func TestALastingWayTheirNoClosesIt(t *testing.T) {
	h := newMemberHome(t, lasting...)
	r := h.open(t)
	h.noisy(t, r)
	if err := r.k.ConfirmTap(ConfirmCard+wishAsk+"end,washing", ConfirmNo); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "declined told", func() bool { return len(toldHer(r, "declined(end,washing)")) == 1 })
	waitFor(t, "her stop", func() bool { return ended(r, "wish", "noise") == "stuck" })
	if c := carried(r, "end", "washing"); len(c) > 0 {
		t.Errorf("sent out on a no: %v", c)
	}
}

// A WISH WITHDRAWN: their question is open and they say it is enough: the wish is over, its question is taken off her
// screens, and her director holds no question for nobody's wish.
func TestAWishWithdrawnTakesItsQuestionAway(t *testing.T) {
	h := newMemberHome(t, lasting...)
	r := h.open(t)
	h.noisy(t, r)
	r.k.liftWith(thePerson, "wanted", "noise", "", "here", "", "that is enough", "enough", "", "", "")
	waitFor(t, "the wish over", func() bool { return ended(r, "wish", "noise") == "satisfied" })
	waitFor(t, "its question withdrawn", func() bool { return !asked(r, wishAsk+"end,washing") })
	waitFor(t, "nothing of it kept", func() bool { return len(keptOf(r, "asks(", "waits_on(", "pursuing(wish")) == 0 })
	if c := carried(r, "end", "washing"); len(c) > 0 {
		t.Errorf("sent out after the wish was withdrawn: %v", c)
	}
}

// THE EMPTY ROOM: with a presence sensor that sees nobody, the wish's question is held (not asked into an empty room,
// so it cannot lapse there); someone comes in and it is asked.
func TestAWishsQuestionWaitsForSomeoneThere(t *testing.T) {
	h := newMemberHome(t, lasting...)
	r := h.open(t)
	r.k.Presence(Presence{Present: false})
	h.toTheEnd(t, r, "the question held", func() bool {
		for _, row := range rows(r, "member") {
			if row["how"] == "held: nobody is present" && row["deed"] == "end" && row["class"] == "washing" {
				return true
			}
		}
		return false
	})
	if asked(r, wishAsk+"end,washing") {
		t.Fatalf("asked into an empty room")
	}
	r.k.Presence(Presence{Present: true, Distance: 2})
	waitFor(t, "asked when someone is there", func() bool { return asked(r, wishAsk+"end,washing") })
}

// TWO WISHES AT ONCE: the bedroom is damp while cooking, dry air outside, and the air is stale. The damp's wish sends
// the airing out in the bedroom (after the dehumidifying, which no verb here does, if her rules draw it first); then
// the stale air's wish: a deed out for one wish is the other's too (way_wait_out): nothing more goes out, and both
// wait on the airing.
func TestTwoWishesShareTheDeedOutForOne(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	for _, v := range []float64{55, 70, 80, 82} {
		h.reads(t, r, "sensor.test_bedroom_humidity", v)
	}
	waitFor(t, "the humidity read high here", func() bool { return r.k.loopLevel("humidity", "here") == "high" })
	r.k.lift(thePerson, "is", "humidity", "fair", "outside", "", "")
	r.k.lift(thePerson, "going", "", "", "here", "cooking", "")
	r.k.lift(thePerson, "wanted", "humidity", "fair", "here", "", "")
	waitFor(t, "the airing out for the damp", func() bool { return slices.Contains(carried(r, "begin", "airing"), "done") })
	r.k.lift(thePerson, "is", "freshness", "low", "here", "", "")
	r.k.lift(thePerson, "wanted", "freshness", "fair", "here", "", "")
	waitFor(t, "both wishes waiting on the airing", func() bool {
		w := keptOf(r, "waits_on(")
		return slices.Contains(w, "waits_on(freshness,begin,airing)") && slices.Contains(w, "waits_on(humidity,begin,airing)")
	})
	time.Sleep(300 * time.Millisecond)
	if c := carried(r, "begin", "airing"); len(c) != 1 {
		t.Errorf("the airing carried %v (want once)", c)
	}
}

// A DEED BY WORD THAT NEEDS A DEVICE: the stale air is said, not read, so no room is known and the airing cannot be
// given its unit (inRooms: never a guess). Her rules' way is not carried: the person hears that she cannot tell which
// unit is meant, and that on their word it is done (as loopAnswer says a cannot of her link's).
func TestAWishsDeedThatNeedsADeviceIsACannotForTheirWord(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	r.k.lift(thePerson, "is", "freshness", "fair", "outside", "", "")
	r.k.lift(thePerson, "is", "freshness", "low", "here", "", "")
	r.k.lift(thePerson, "wanted", "freshness", "fair", "here", "", "")
	waitFor(t, "the airing tried for the wish", func() bool { return len(carried(r, "begin", "airing")) > 0 })
	var why string
	for _, row := range rows(r, "member") {
		if strings.HasPrefix(fmt.Sprint(row["how"]), "cannot: ") && row["deed"] == "begin" && row["class"] == "airing" {
			why = fmt.Sprint(row["why"])
		}
	}
	if why != "no device" {
		t.Fatalf("the cannot said for %q (want: no device)", why)
	}
	r.k.loop.mu.Lock()
	var heard []string
	for key, i := range r.k.loop.ideas {
		heard = append(heard, key+": "+i.words)
	}
	r.k.loop.mu.Unlock()
	if !slices.ContainsFunc(heard, func(w string) bool {
		return strings.Contains(w, "to begin the airing") && strings.Contains(w, "cannot tell which is meant (no device); on the person's word, it is done by the tool home_air")
	}) {
		t.Errorf("what the person hears: %q", heard)
	}
	if c := carried(r, "begin", "airing"); slices.Contains(c, "done") {
		t.Errorf("carried %v (want: not done)", c)
	}
	// the way stays open while the offer stands: the airing has its span (a quarter for the freshness), for the
	// person's word to carry it through. Nobody's word carried it: it never went out, so it is unreachable, not done
	// (A2, step 4; TestACannotNobodyCarriedIsUnreachableAtItsSpan has the word carried through)
	if at := r.k.receipts()["begin,airing"]; at == 0 {
		t.Errorf("the receipt %v (want: written at now)", at)
	}
	h.clock.pass(14)
	time.Sleep(300 * time.Millisecond)
	if n := len(toldHer(r, "done(begin,airing)")); n != 0 {
		t.Errorf("done told %d times before the airing's span", n)
	}
	h.clock.pass(2)
	waitFor(t, "unreachable(begin,airing) after its span", func() bool { return len(unreachableFor(r, "begin", "airing")) == 1 })
	if n := len(toldHer(r, "done(begin,airing)")); n != 0 {
		t.Errorf("done told %d times for a deed that never went out", n)
	}
}

// A DEED THAT IS SO ALREADY: the bedroom's unit runs (its fans are on) when the damp's way is to begin the airing, and
// the unit says it runs already. That is no refusal of the way: the receipt is written now, the world answers within
// the airing's span, and the way is not closed at once.
func TestAWishsDeedThatIsSoAlreadyIsCarried(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	for _, f := range []string{"supply", "extract"} {
		r.k.World.Apply(hev(semhome.Event{At: h.clock.now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "fan.bedroom_badriom_" + f + "_fan", State: "on"}}))
	}
	for _, v := range []float64{55, 70, 80, 82} {
		h.reads(t, r, "sensor.test_bedroom_humidity", v)
	}
	waitFor(t, "the humidity read high here", func() bool { return r.k.loopLevel("humidity", "here") == "high" })
	r.k.lift(thePerson, "is", "humidity", "fair", "outside", "", "")
	r.k.lift(thePerson, "going", "", "", "here", "cooking", "")
	r.k.lift(thePerson, "wanted", "humidity", "fair", "here", "", "")
	waitFor(t, "the airing carried", func() bool { return len(carried(r, "begin", "airing")) > 0 })
	if at := r.k.receipts()["begin,airing"]; at == 0 {
		t.Errorf("the receipt %v (want: written at now)", at)
	}
	h.clock.pass(1)
	time.Sleep(300 * time.Millisecond) // her beats: the airing has its time
	if n := len(toldHer(r, "done(begin,airing)")); n != 0 {
		t.Errorf("done told %d times before the airing's span", n)
	}
	if got := keptOf(r, "closed(begin,airing,"); len(got) > 0 {
		t.Errorf("the way closed at once: %v", got)
	}
}

// A RESTART IN THE MIDDLE: the heating is out for the wish when she stops. Her director's memory comes back (keep.go),
// the receipt is her world's: nothing is carried again, and when the heating has had its time she tells it done and
// her rules go on from there.
func TestARestartInTheMiddleOfAWish(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	h.cold(t, r)
	r.k.lift(thePerson, "wanted", "temperature", "fair", "here", "", "")
	h.heaterOn(t)
	waitFor(t, "the heating carried for the wish", func() bool { return slices.Contains(carried(r, "begin", "heating"), "done") })
	stopped(r)
	again := h.open(t)
	if got := keptOf(again, "doing(", "waits_on(", "pursuing(wish"); !slices.Contains(got, "doing(begin,heating)") || !slices.Contains(got, "pursuing(wish,temperature,fair)") {
		t.Fatalf("after the restart her director keeps %v", got)
	}
	time.Sleep(300 * time.Millisecond) // her first beats after the start
	if c := carried(again, "begin", "heating"); len(c) != 1 {
		t.Errorf("carried %v in all (want once: the receipt stood)", c)
	}
	h.clock.pass(61)
	waitFor(t, "done(begin,heating) told after the restart", func() bool { return len(toldHer(again, "done(begin,heating)")) == 1 })
	waitFor(t, "her stop", func() bool { return ended(again, "wish", "temperature") == "stuck" })
}

// SWITCH OFF: a wish is pursued as before: pursue(wish, Q, L) and its state told to her world; nothing of member.go.
func TestWithTheSwitchOffAWishIsAsBefore(t *testing.T) {
	r := wishOpen(t, wishCatalog(t), func(c *Config) { c.RulesKeep = false })
	r.k.ConsiderTool()
	t.Cleanup(func() { dumpIfFailed(t, r) })
	if r.k.member() {
		t.Fatalf("rules.keep off, yet her host is the member's")
	}
	r.k.lift(thePerson, "is", "freshness", "low", "here", "", "")
	r.k.lift(thePerson, "going", "", "", "here", "cooking", "")
	r.k.lift(thePerson, "wanted", "freshness", "fair", "here", "", "")
	if r.k.placeSaid(pursuitRel(keyPursuit, "wish", "freshness")) != "fair" {
		t.Errorf("the wish's state is not her world's: %q", r.k.placeSaid(pursuitRel(keyPursuit, "wish", "freshness")))
	}
	if len(rows(r, "member")) > 0 {
		t.Errorf("member rows with the switch off: %v", rows(r, "member"))
	}
}

// dumpIfFailed: what her host did, for a test that failed.
func dumpIfFailed(t *testing.T, r *rig) {
	if !t.Failed() {
		return
	}
	r.k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		switch {
		case e.Stream == "ontology" && (e.Kind == "member" || e.Kind == "pursuit" || e.Kind == "lift" || e.Kind == "tick-question"),
			e.Stream == "confirm":
			t.Logf("%s/%s %.6000s", e.Stream, e.Kind, e.Data)
		}
		return nil
	})
	t.Logf("kept %v", kept(r))
}

// damp: the bedroom reads damp and so is it outside, and a person wants it fair here: nothing her rules know explains
// it and the airing would draw no drier air in, so the way is against the level: to begin a dehumidifier.
func (h *memberHome) damp(t *testing.T, r *rig) {
	t.Helper()
	for _, v := range []float64{55, 70, 80, 82} {
		h.reads(t, r, "sensor.test_bedroom_humidity", v)
	}
	waitFor(t, "the humidity read high here", func() bool { return r.k.loopLevel("humidity", "here") == "high" })
	r.k.lift(thePerson, "is", "humidity", "high", "outside", "", "")
	r.k.lift(thePerson, "wanted", "humidity", "fair", "here", "", "")
}

// concludedHer: what the member rows' questions concluded, of the atoms with that prefix.
func concludedHer(r *rig, prefix string) []string {
	var out []string
	for _, row := range rows(r, "member") {
		if xs, ok := row["concluded"].([]any); ok {
			for _, x := range xs {
				if s := fmt.Sprint(x); strings.HasPrefix(s, prefix) {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// unreachableFor: the member rows that told her rules a deed was unreachable, with why.
func unreachableFor(r *rig, d, c string) []string {
	var out []string
	for _, row := range rows(r, "member") {
		if row["how"] == "unreachable" && row["deed"] == d && row["class"] == c {
			out = append(out, fmt.Sprint(row["why"]))
		}
	}
	return out
}

// A DEED NOTHING CARRIES: the damp's way is to begin a dehumidifier, and no member's verb nor plugin's tool does it.
// Nothing goes out: her rules are told unreachable(begin, dehumidifying), the way closes for the wish as unreachable
// (no round spent), no receipt is written and no done is told (CONTROL: before, its receipt was written at 0, done
// was told at once and the way closed as no_effect, a lesson of a deed that never went out).
func TestADeedNothingCarriesIsUnreachable(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	h.damp(t, r)
	waitFor(t, "the dehumidifier told unreachable", func() bool { return len(toldHer(r, "unreachable(begin,dehumidifying)")) > 0 })
	waitFor(t, "the way closed as unreachable", func() bool {
		return len(concludedHer(r, "closed(begin,dehumidifying,humidity,unreachable)")) > 0
	})
	if got := concludedHer(r, "closed(begin,dehumidifying,humidity,no_effect)"); len(got) > 0 {
		t.Errorf("closed as no_effect: %v", got)
	}
	// no other way is left: the wish stops there, and no round was spent on it
	waitFor(t, "the wish stopped", func() bool { return ended(r, "wish", "humidity") == "stuck" })
	if at, ok := r.k.receipts()["begin,dehumidifying"]; ok {
		t.Errorf("a receipt written (%v)", at)
	}
	h.clock.pass(61)
	time.Sleep(300 * time.Millisecond)
	if n := len(toldHer(r, "done(begin,dehumidifying)")); n != 0 {
		t.Errorf("done told %d times for a deed that never went out", n)
	}
}

// toolRoute: a plugin's task tool that does the deed on the class (as fakehome's dehumidifier does, claudia's step 4
// case), known to her as that deed (loopOffers: what JudgeDeed adds when a tool's deed is judged); the calls made to
// it. The rig's home has no member's verb for such a deed: without a route it is unreachable.
func toolRoute(r *rig, tool, deed, class, status string) *atomic.Int32 {
	var n atomic.Int32
	r.k.loopOffers("fakehome", tool, deed, class)
	r.k.Tasks.AddTool(tasks.Tool{Name: tool, Bound: true, Description: "Do it (" + deed + " the " + class + ").",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"on": map[string]any{"type": "boolean"}}},
		Call: func(ctx context.Context, args map[string]any) (string, string) {
			n.Add(1)
			return status, tool + ": " + status
		}})
	return &n
}

func toolDeed(r *rig, status string) *atomic.Int32 {
	return toolRoute(r, "fakehome_dehumidifier", "begin", "dehumidifying", status)
}

// A PLUGIN TOOL'S DEED, CARRIED: the dehumidifier's only route is a plugin's task tool. One of her tasks is bounded to
// it, makes the call, and the tool answers: its receipt is written at the call's time, nothing is told done before
// the dehumidifier's span (an hour), and done follows after it. The person hears it as done, once (CONTROL: before,
// no verb carried it, its receipt was written at 0 and done was told at once).
func TestAPluginToolsDeedIsCarriedByOneTask(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	calls := toolDeed(r, "done")
	r.faux.SetResponses([]providers.FauxResponseStep{call("fakehome_dehumidifier", map[string]any{"on": true}), providers.FauxStatic(say("It runs."))})
	h.damp(t, r)
	waitFor(t, "the dehumidifier carried by a task", func() bool { return slices.Contains(carried(r, "begin", "dehumidifying"), "done") })
	if n := calls.Load(); n != 1 {
		t.Errorf("the tool was called %d times (want once)", n)
	}
	if at := r.k.receipts()["begin,dehumidifying"]; at == 0 {
		t.Errorf("the receipt %v (want: written at the call's time)", at)
	}
	if got := unreachableFor(r, "begin", "dehumidifying"); len(got) > 0 {
		t.Errorf("told unreachable: %v", got)
	}
	h.clock.pass(58)
	time.Sleep(300 * time.Millisecond)
	if n := len(toldHer(r, "done(begin,dehumidifying)")); n != 0 {
		t.Errorf("done told %d times before the dehumidifier's span", n)
	}
	h.clock.pass(3)
	waitFor(t, "done(begin,dehumidifying) after its span", func() bool { return len(toldHer(r, "done(begin,dehumidifying)")) == 1 })
}

// A PLUGIN TOOL'S DEED NOT CARRIED: the task bounded to the dehumidifier's tool made no call (its model only wrote
// that it would). Nothing went out: her rules are told unreachable, the way closes as such, and no done is told
// (CONTROL for the one above: the same route, a task with no call).
func TestAPluginToolsTaskThatMadeNoCallIsUnreachable(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	calls := toolDeed(r, "done")
	r.faux.SetResponses([]providers.FauxResponseStep{providers.FauxStatic(say("I turned the dehumidifier on."))})
	h.damp(t, r)
	waitFor(t, "the dehumidifier told unreachable", func() bool { return len(unreachableFor(r, "begin", "dehumidifying")) > 0 })
	waitFor(t, "the way closed as unreachable", func() bool {
		return len(concludedHer(r, "closed(begin,dehumidifying,humidity,unreachable)")) > 0
	})
	if n := calls.Load(); n != 0 {
		t.Errorf("the tool was called %d times", n)
	}
	if at, ok := r.k.receipts()["begin,dehumidifying"]; ok {
		t.Errorf("a receipt written (%v)", at)
	}
	if n := len(toldHer(r, "done(begin,dehumidifying)")); n != 0 {
		t.Errorf("done told %d times", n)
	}
}

// R12 (adhoc-to-rules, s-30d5fdc4; claudia's step 4 case 3, its first run in a fresh home): A PLUGIN TOOL DECLARED,
// NEVER CALLED, IS A ROUTE. A fresh home whose plugin's adapter names a tool as the deed (begin dehumidifying), given
// to her as the app gives it (Config.StepTools, from the adapters at start: "tool (plugin)") and to her tasks (bound),
// with no call of it made yet: the damp's way is that deed, and it is carried by one task bounded to the tool, not
// told unreachable. CONTROL: today a tool is a route only after a call of it went through JudgeDeed (loopOffers), so
// the same home says unreachable(begin,dehumidifying) (stepRoutes, core/loop.go).
func TestAPluginToolDeclaredNeverCalledIsARoute(t *testing.T) {
	h := newMemberHome(t)
	rigMap, rigDevice = h.mapAt, h.calls
	r := wishOpen(t, h.place, withClock(h.clock), func(c *Config) {
		c.StepTools = func() map[string][]string { // as app/adapter.go stepTools reads fakehome's ontology.yaml
			return map[string][]string{"begin dehumidifying": {"fakehome_dehumidifier (fakehome, action on)"},
				"end dehumidifying": {"fakehome_dehumidifier (fakehome, action off)"}}
		}
	})
	rigMap, rigDevice = "", nil
	r.k.ConsiderTool()
	t.Cleanup(func() { dumpIfFailed(t, r) })
	var calls atomic.Int32
	r.k.Tasks.AddTool(tasks.Tool{Name: "fakehome_dehumidifier", Bound: true, Description: "Switch the kitchen's dehumidifier on or off.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"action": map[string]any{"type": "string", "enum": []any{"on", "off"}}}},
		Call: func(ctx context.Context, args map[string]any) (string, string) {
			calls.Add(1)
			return "done", `{"ok":true,"dehumidifier":"on"}`
		}})
	r.faux.SetResponses([]providers.FauxResponseStep{call("fakehome_dehumidifier", map[string]any{"action": "on"}), providers.FauxStatic(say("It runs."))})
	h.damp(t, r)
	waitFor(t, "the dehumidifier carried, or told unreachable", func() bool {
		return slices.Contains(carried(r, "begin", "dehumidifying"), "done") || len(unreachableFor(r, "begin", "dehumidifying")) > 0
	})
	if got := unreachableFor(r, "begin", "dehumidifying"); len(got) > 0 {
		t.Fatalf("a declared plugin tool, never called, was no route: unreachable %v", got)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("the tool was called %d times (want once)", n)
	}
	if at := r.k.receipts()["begin,dehumidifying"]; at == 0 {
		t.Errorf("the receipt %v (want: written at the call's time)", at)
	}
}

// A1 (rules-run-on step 4, claudia's case 11 ON; nina-controller's steps/step4-answers.md): HER VOICE IS NEVER TOLD A
// DEED IS DONE THAT DID NOT GO OUT. The damp's way, begin dehumidifying, has no route here (unreachable). What her
// voice's consider call gets back neither says nor implies that the dehumidifier was begun: her rules' sentence for
// doing(D, K) is an intention, and when the member has answered before the result returns (here: unreachable), the
// result says what became of the deed, not "you are on it". CONTROL (today): "I begin the dehumidifying. … Tell the
// person in one sentence that you are on it.", with unreachable already told.
func TestHerVoiceIsNotToldAnUnreachableDeedIsDone(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	for _, v := range []float64{55, 70, 80, 82} {
		h.reads(t, r, "sensor.test_bedroom_humidity", v)
	}
	waitFor(t, "the humidity read high here", func() bool { return r.k.loopLevel("humidity", "here") == "high" })
	r.k.lift(thePerson, "is", "humidity", "high", "outside", "", "")
	_, text := r.k.lift(thePerson, "wanted", "humidity", "fair", "here", "", "") // her voice's consider call
	low := strings.ToLower(text)
	for _, done := range []string{"i begin the dehumidifying", "i begin a dehumidifying", "i began", "begun", "is on now",
		"turned on", "switched on", "you are on it"} {
		if strings.Contains(low, done) {
			t.Errorf("consider's result says or implies it was done (%q): %s", done, text)
		}
	}
	if told := unreachableFor(r, "begin", "dehumidifying"); len(told) > 0 { // the member answered before the result came back
		said := false
		for _, w := range []string{"unreachable", "nothing in this home can", "nothing here can", "cannot", "can't", "could not", "no way"} {
			said = said || strings.Contains(low, w)
		}
		if !said {
			t.Errorf("the deed was unreachable before the result returned (%v), and the result does not say so: %s", told, text)
		}
	}
}

// A plugin tool declared on a class above the deed's is no route for it (claudia, rules-run-on step 5 O4-a): Tuya's
// adapter declares tuya_control on the generic class function, and every way of hers is a function, so loopBest
// scored it a route for begin dehumidifying (within), and a task was told to dehumidify with Tuya's control, its
// argument the model's to choose: a switch turned on for a deed it does not do, or a task's worth of time before the
// deed was unreachable. A tool carries only a deed on its own class, or on one below it. CONTROL: the same tool declared
// on dehumidifying itself is the route (R12's contract above).
func TestAToolOnAGenericClassIsNoRouteForAWay(t *testing.T) {
	h := newMemberHome(t)
	rigMap, rigDevice = h.mapAt, h.calls
	r := wishOpen(t, h.place, withClock(h.clock), func(c *Config) {
		c.StepTools = func() map[string][]string { // as app/adapter.go stepTools reads nina-tuya-plugin's ontology.yaml
			return map[string][]string{"begin function": {"tuya_control (tuya, action on)"}, "end function": {"tuya_control (tuya, action off)"}}
		}
	})
	rigMap, rigDevice = "", nil
	r.k.ConsiderTool()
	t.Cleanup(func() { dumpIfFailed(t, r) })
	var calls atomic.Int32
	r.k.Tasks.AddTool(tasks.Tool{Name: "tuya_control", Bound: true, Description: "Switch one of the person's Tuya devices.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"device": map[string]any{"type": "string"},
			"action": map[string]any{"type": "string", "enum": []any{"on", "off"}}}},
		Call: func(ctx context.Context, args map[string]any) (string, string) {
			calls.Add(1)
			return "done", `{"ok":true}`
		}})
	r.faux.SetResponses([]providers.FauxResponseStep{call("tuya_control", map[string]any{"device": "socket", "action": "on"}), providers.FauxStatic(say("Done."))})
	if rt, _, ok := r.k.loopBest("begin", "dehumidifying"); ok {
		t.Errorf("begin dehumidifying routed to %s %s (a tool on function, the class above it)", rt.plugin, rt.verb)
	}
	h.damp(t, r)
	waitFor(t, "the dehumidifying carried, or told unreachable", func() bool {
		return slices.Contains(carried(r, "begin", "dehumidifying"), "done") || len(unreachableFor(r, "begin", "dehumidifying")) > 0
	})
	if n := calls.Load(); n != 0 {
		t.Errorf("Tuya's control was called %d times for begin dehumidifying (want: unreachable, no call)", n)
	}
}

// X2's regression (nina-controller, 2026-12-16): a deed refused as so already is judged by what goes on now, not by
// her last beat's look. The ventilation is switched on and the deed refused before any beat looked again: it is so
// already. CONTROL: with the fans off it is not.
func TestSoAlreadyIsWhatGoesOnNowNotAtTheLastBeat(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	refused := metishome.Outcome{Status: "refused", Text: "the bedroom ventilation is already running."}
	if r.k.alreadySo("begin", "airing", refused) {
		t.Fatalf("CONTROL: the fans off, and airing is so already")
	}
	r.k.loop.mu.Lock()
	r.k.loop.going = map[string]string{} // her last beat looked before the fans went on
	r.k.loop.mu.Unlock()
	for _, f := range []string{"supply", "extract"} {
		r.k.World.Apply(hev(semhome.Event{At: h.clock.now(), Kind: "ha_state", HA: &semhome.HAState{EntityID: "fan.bedroom_badriom_" + f + "_fan", State: "on"}}))
	}
	r.k.loop.mu.Lock()
	_, seen := r.k.loop.going["airing"]
	r.k.loop.mu.Unlock()
	if !r.k.alreadySo("begin", "airing", refused) {
		t.Fatalf("the fans on, refused as running, and not so already (her beat had seen it: %v)", seen)
	}
}

// The pursuits' keys are terms (s-30d5fdc4, the last of X2's kind): pursuits() reads a pursuit's level, budget,
// patience and asker under pursuit(A,Q) and the rest, never words cut apart at "_". CONTROL: the old key, told
// without the migration, is no pursuit.
func TestAPursuitIsReadUnderItsTerms(t *testing.T) {
	r := wishOpen(t, wishCatalog(t), func(c *Config) { c.RulesKeep = false })
	r.k.loopTellAs(herRules, pursuitRel(keyPursuit, "wish", "freshness"), "fair", pursuitStands)
	r.k.loopTellAs(herRules, pursuitRel(keyBudget, "wish", "freshness"), "4", pursuitStands)
	r.k.loopTellAs(herRules, pursuitRel(keyAsker, "wish", "freshness"), "person", pursuitStands)
	r.k.loopTellAs(herRules, "pursuit_question_noise", "high", pursuitStands) // CONTROL: an old key, not migrated
	p, ok := r.k.pursuitOf("wish", "freshness")
	if !ok || p.l != "fair" || p.budget != "4" || p.asker != "person" {
		t.Errorf("the wish for freshness under its terms: %+v %v", p, ok)
	}
	if p, ok := r.k.pursuitOf("question", "noise"); ok {
		t.Errorf("CONTROL: an old key read as a pursuit: %+v", p)
	}
}

// ONE CARRIER (step 6, slice 1; step 5 case 20: the voice started the music by its own call, her rules never had it,
// and her lower music had nothing to lower). A person's own call carries a deed out (the voice begins the bedroom's
// heater): her host writes its receipt and tells her rules called(begin, heating); it is her doing, the member does not
// carry it again (one call to the unit), and its done is told once when its span is over (none: no wish waits on it,
// so at the next beat), and nothing of it is kept after. CONTROLS: before, the voice's
// deed was nobody's: no called, no doing, no receipt (the hook taken out, this test fails at the first wait); without
// memberDo's receipt guard, the member carries it a second time.
func TestAPersonsOwnDeedIsHersOnce(t *testing.T) {
	h := newMemberHome(t)
	r := h.open(t)
	h.cold(t, r)
	route, ties, ok := r.k.loopBest("begin", "heating")
	if !ok || len(ties) > 0 || strings.HasPrefix(route.plugin, "tool:") {
		t.Fatalf("no member's verb begins the heating: %+v %v %v", route, ties, ok)
	}
	calls, none := r.k.inRooms(route.plugin, strings.Join(r.k.classRooms("heating"), ","), map[string]any{"intent": route.verb})
	var bedroom map[string]any
	for _, c := range calls {
		if strings.Contains(fmt.Sprint(c["device"]), "bedroom") {
			bedroom = c
		}
	}
	if bedroom == nil {
		t.Fatalf("the bedroom heater's call: %v (%s)", calls, none)
	}
	if out := r.k.Call(metishome.WithRole(context.Background(), FromVoice), "home_"+route.plugin, bedroom); out.Status != "done" {
		t.Fatalf("the voice's call: %s %q", out.Status, out.Text)
	}
	h.heaterOn(t)
	waitFor(t, "her rules told the person's deed", func() bool { return slices.Contains(toldHer(r, "called("), "called(begin,heating)") })
	// her doing, or already over: no wish waits on it, so its span is none, and the next beat tells it done
	waitFor(t, "the deed hers", func() bool {
		return slices.Contains(keptOf(r, "doing("), "doing(begin,heating)") || slices.Contains(toldHer(r, "done("), "done(begin,heating)")
	})
	if called := rows(r, "member"); !slices.ContainsFunc(called, func(row map[string]any) bool {
		return row["how"] == "carried: the person's call" && row["deed"] == "begin" && row["class"] == "heating"
	}) {
		t.Fatal("no receipt written for the person's deed")
	}
	select {
	case c := <-h.calls.calls:
		if strings.HasPrefix(c, "unit u1 ") && strings.Contains(c, "heat") {
			t.Fatalf("the heating was carried again: %s", c)
		}
	case <-time.After(1500 * time.Millisecond):
	}
	if got := carried(r, "begin", "heating"); len(got) != 1 {
		t.Errorf("carried %v, want once (the person's call)", got)
	}
	h.clock.pass(1)
	r.k.memberBeat()
	waitFor(t, "its done told", func() bool { return slices.Contains(toldHer(r, "done("), "done(begin,heating)") })
	waitFor(t, "nothing of it kept", func() bool { return len(keptOf(r, "doing(")) == 0 })
	if d := toldHer(r, "done("); len(d) != 1 {
		t.Errorf("done told %v, want once", d)
	}
}
