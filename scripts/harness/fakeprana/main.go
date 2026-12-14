// fakeprana: an invented Prana recuperator on localhost, for the harness (office.sh FAKEPRANA=1): the unit nina-prana-plugin's
// module talks to (its local HTTP: GET /info, GET /getState, POST /setSpeedIsOn, POST /setSwitch), so her air member has a
// unit to carry airing and heating out on (rules-run-on step 4, claudia's live cases). Never a real unit.
//
// What the world does after her deed is the test's to choose (its effect): with -effect ENTITY=STATE, once its fans have
// run -after seconds, it sets that reading of the invented home (scripts/harness/fakehome) through her panel's
// plugin_call, as the room's air would answer; with none, the room does not answer (the window that does nothing).
// ENTITY=FROM>TO walks the reading from FROM to TO by -step every -every seconds, as a sensor reports a room drying: her
// world refuses a reading far from what it believes (metis-worlds semworld Gauss.Observe: about 9 points of humidity once
// it has settled), so a jump is not an answer she can see. A test changes it between cases, with no restart:
// POST /fake/effect {"effect":"ENTITY=STATE","after":20} ("" none).
// GET /fake/log: every command it was given, in order, as JSON lines (what her rules sent out, and how often).
//
//	go run ./scripts/harness/fakeprana -addr 127.0.0.1:18891 -panel http://127.0.0.1:18871 -effect sensor.fake_kitchen_humidity=52 -after 20
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type fan struct {
	Speed    int  `json:"speed"`
	On       bool `json:"is_on"`
	MaxSpeed int  `json:"max_speed"`
}

type state struct {
	Supply   fan  `json:"supply"`
	Extract  fan  `json:"extract"`
	Bounded  fan  `json:"bounded"`
	Bound    bool `json:"bound"`
	Heater   bool `json:"heater"`
	Auto     bool `json:"auto"`
	AutoPlus bool `json:"auto_plus"`
	Night    bool `json:"night"`
	Boost    bool `json:"boost"`
	Winter   bool `json:"winter"`
	Outside  int  `json:"outside_temperature"` // tenths of °C
	Inside   int  `json:"inside_temperature"`
}

type unit struct {
	mu      sync.Mutex
	st      state
	since   time.Time // its fans on since (zero: off)
	effect  string    // ENTITY=STATE, "" none
	after   time.Duration
	applied bool // the effect was set for this run of its fans
	log     []string
	panel   string
	step    float64       // a ramp's step
	every   time.Duration // a ramp's period
	ramp    []string      // a ramp's readings still to come (FROM>TO)
	next    time.Time
}

func (u *unit) note(what string, v any) {
	b, _ := json.Marshal(map[string]any{"at": time.Now().Format(time.RFC3339), "what": what, "value": v})
	u.log = append(u.log, string(b))
	log.Printf("%s %v", what, v)
}

// tick: the effect, once the fans have run long enough (a ramp: its next reading when its period is up).
func (u *unit) tick() {
	u.mu.Lock()
	due := u.effect != "" && !u.applied && !u.since.IsZero() && time.Since(u.since) >= u.after
	entity, st, _ := strings.Cut(u.effect, "=")
	if due {
		u.applied = true
		if from, to, ok := strings.Cut(st, ">"); ok {
			u.ramp, u.next = rampOf(from, to, u.step), time.Now()
		}
	}
	if len(u.ramp) > 0 && u.effect != "" && !u.since.IsZero() && !time.Now().Before(u.next) {
		due, st, u.ramp, u.next = true, u.ramp[0], u.ramp[1:], time.Now().Add(u.every)
	} else if len(u.ramp) > 0 || strings.Contains(st, ">") {
		due = false
	}
	u.mu.Unlock()
	if !due {
		return
	}
	u.set(entity, st)
}

// rampOf: the readings from FROM to TO by STEP (TO the last).
func rampOf(from, to string, step float64) []string {
	a, e1 := strconv.ParseFloat(from, 64)
	b, e2 := strconv.ParseFloat(to, 64)
	if e1 != nil || e2 != nil || step <= 0 {
		return []string{to}
	}
	var out []string
	for v := a; (a > b && v > b) || (a < b && v < b); {
		out = append(out, strconv.FormatFloat(v, 'f', 1, 64))
		if a > b {
			v -= step
		} else {
			v += step
		}
	}
	return append(out, to)
}

// set: a reading of the invented home, through her panel.
func (u *unit) set(entity, st string) {
	effect := entity + "=" + st
	body, _ := json.Marshal(map[string]string{"entity": entity, "state": st})
	arg, _ := json.Marshal(map[string]any{"plugin": "fakehome", "path": "/ui/set", "body": json.RawMessage(body)})
	req, _ := json.Marshal(map[string]string{"action": "plugin_call", "arg": string(arg)})
	resp, err := http.Post(u.panel+"/api/do", "application/json", bytes.NewReader(req))
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil {
		u.note("effect_failed", err.Error())
		return
	}
	resp.Body.Close()
	u.note("effect", effect)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18891", "where it listens (127.0.0.1 only)")
	panel := flag.String("panel", "http://127.0.0.1:18871", "her panel, for the effect")
	effect := flag.String("effect", "", "ENTITY=STATE set in the invented home once its fans have run -after seconds")
	after := flag.Int("after", 20, "seconds its fans run before the effect")
	step := flag.Float64("step", 2, "a ramp's step (ENTITY=FROM>TO)")
	every := flag.Int("every", 5, "a ramp's period, seconds")
	outside := flag.Float64("outside", 8, "the outside air, °C")
	flag.Parse()
	if !strings.HasPrefix(*addr, "127.0.0.1:") {
		log.Fatal("-addr: 127.0.0.1 only")
	}
	u := &unit{effect: *effect, after: time.Duration(*after) * time.Second, panel: *panel, step: *step,
		every: time.Duration(*every) * time.Second}
	u.st = state{Supply: fan{MaxSpeed: 60}, Extract: fan{MaxSpeed: 60}, Bounded: fan{MaxSpeed: 60}, Bound: true,
		Outside: int(*outside * 10), Inside: 215}
	go func() {
		for range time.Tick(time.Second) {
			u.tick()
		}
	}()
	h := http.NewServeMux()
	h.HandleFunc("GET /info", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"manufactureId":"FAKE0001","fwVersion":48,"pranaModel":1,"label":"fake kitchen unit"}`)
	})
	h.HandleFunc("GET /getState", func(w http.ResponseWriter, _ *http.Request) {
		u.mu.Lock()
		defer u.mu.Unlock()
		json.NewEncoder(w).Encode(u.st)
	})
	h.HandleFunc("POST /setSpeedIsOn", func(w http.ResponseWriter, r *http.Request) {
		var x struct {
			Value   bool   `json:"value"`
			FanType string `json:"fanType"`
		}
		if json.NewDecoder(r.Body).Decode(&x) != nil {
			http.Error(w, "body", 400)
			return
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		for _, f := range []*fan{&u.st.Supply, &u.st.Extract, &u.st.Bounded} {
			f.On = x.Value
			f.Speed = map[bool]int{true: 30, false: 0}[x.Value]
		}
		switch {
		case x.Value && u.since.IsZero():
			u.since, u.applied = time.Now(), false
		case !x.Value:
			u.since = time.Time{}
		}
		u.note("fans", x.Value)
		fmt.Fprint(w, "{}")
	})
	h.HandleFunc("POST /setSwitch", func(w http.ResponseWriter, r *http.Request) {
		var x struct {
			SwitchType string `json:"switchType"`
			Value      bool   `json:"value"`
		}
		if json.NewDecoder(r.Body).Decode(&x) != nil {
			http.Error(w, "body", 400)
			return
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		switch x.SwitchType {
		case "heater":
			u.st.Heater = x.Value
		case "winter":
			u.st.Winter = x.Value
		case "night":
			u.st.Night = x.Value
		case "boost":
			u.st.Boost = x.Value
		default:
			http.Error(w, "switchType", 400)
			return
		}
		u.note(x.SwitchType, x.Value)
		fmt.Fprint(w, "{}")
	})
	h.HandleFunc("POST /fake/effect", func(w http.ResponseWriter, r *http.Request) {
		var x struct {
			Effect string `json:"effect"`
			After  *int   `json:"after"`
		}
		if json.NewDecoder(r.Body).Decode(&x) != nil || (x.Effect != "" && !strings.Contains(x.Effect, "=")) {
			http.Error(w, `{"effect":"ENTITY=STATE" or "","after":SECONDS}`, 400)
			return
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		u.effect, u.applied, u.ramp = x.Effect, false, nil
		if x.After != nil {
			u.after = time.Duration(*x.After) * time.Second
		}
		u.note("set_effect", x.Effect)
		fmt.Fprint(w, "{}")
	})
	h.HandleFunc("GET /fake/log", func(w http.ResponseWriter, _ *http.Request) {
		u.mu.Lock()
		defer u.mu.Unlock()
		fmt.Fprint(w, strings.Join(u.log, "\n"))
	})
	log.Printf("fakeprana on %s (effect %q after %v)", *addr, u.effect, u.after)
	log.Fatal(http.ListenAndServe(*addr, h))
}
