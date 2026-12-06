package routines

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-live/timers"
)

// parse reads a routine from a request's slots (the card's: intent.yaml), and says what it names that is not
// here: a variable the world lacks, a card she has not, a reading that variable never has. Under the lock.
func (h *Host) parse(a map[string]any) (*Def, error) {
	d := &Def{Name: str(a["name"])}
	if d.Name == "" {
		return nil, fmt.Errorf("the routine has no name")
	}
	d.ID = slug(d.Name)
	at, every, on := str(a["at"]), str(a["every"]), str(a["on"])
	minutes := number(a["minutes"])
	switch {
	case on != "":
		w := When{Key: on, From: str(a["from"]), Held: number(a["held"]) * 60}
		var err error
		if w.To, w.Thresh, w.Level, err = reading(str(a["to"])); err != nil {
			return nil, err
		}
		if err := h.readable(on, w.Thresh, w.From, w.To); err != nil {
			return nil, err
		}
		d.When = w
	case at == "sunrise" || at == "sunset": // the sun's hour at her place, each day; offset: minutes after (before: negative)
		if h.Sun == nil {
			return nil, fmt.Errorf("no place is known for the %s: the weather's place gives it", at)
		}
		d.When = When{Sun: at, Offset: number(a["offset"]) * 60}
	case at != "":
		cron, err := timers.CronOf(at, every)
		if err != nil {
			return nil, err
		}
		d.When = When{At: at, Days: orDaily(every), Cron: cron}
	case minutes > 0:
		d.When = When{Every: minutes * 60}
	default:
		return nil, fmt.Errorf("the routine has no moment: a time, a period, or a change")
	}
	if g := number(a["gap"]); g > 0 { // "at most once every …": minutes
		d.When.Gap = g * 60
	}
	for _, part := range strings.Split(str(a["if"]), ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		t, err := test(part)
		if err != nil {
			return nil, err
		}
		if err := h.readable(t.Key, t.Thresh, t.Is); err != nil {
			return nil, err
		}
		d.If = append(d.If, t)
	}
	var raw []map[string]any
	if s := str(a["steps"]); s != "" {
		if err := json.Unmarshal([]byte(s), &raw); err != nil {
			return nil, fmt.Errorf("the steps are not a list of calls: %v", err)
		}
	}
	for i, m := range raw {
		st := Step{}
		switch {
		case m["wait_on"] != nil:
			st.WaitOn, st.To, st.Within = str(m["wait_on"]), str(m["to"]), number(m["within"])*60
			if err := h.readable(st.WaitOn, "", st.To); err != nil {
				return nil, err
			}
		case m["wait"] != nil:
			if st.Wait = number(m["wait"]) * 60; st.Wait <= 0 {
				return nil, fmt.Errorf("step %d waits no time", i+1)
			}
		default:
			st.Card = str(m["card"])
			if st.Card == "" {
				return nil, fmt.Errorf("step %d names no card", i+1)
			}
			if st.Card == "home_routines" {
				return nil, fmt.Errorf("a routine does not make or run routines")
			}
			if h.Card != nil && !h.Card(st.Card) {
				return nil, fmt.Errorf("I have no card %s", st.Card)
			}
			delete(m, "card")
			st.Args = m
			if h.Deed != nil {
				if deed, lasting := h.Deed(st.Card, m); lasting && !slices.Contains(d.Lasting, deed) {
					d.Lasting = append(d.Lasting, deed)
				}
			}
		}
		d.Steps = append(d.Steps, st)
	}
	if len(d.Steps) == 0 {
		return nil, fmt.Errorf("the routine has nothing to do")
	}
	if d.Steps[len(d.Steps)-1].Card == "" {
		return nil, fmt.Errorf("the routine ends on a wait")
	}
	return d, nil
}

// readable: the world has the variable, of a kind the readings fit.
func (h *Host) readable(key, thresh string, readings ...string) error {
	if h.Read == nil {
		return nil
	}
	v, ok := h.Read(key)
	if !ok {
		return fmt.Errorf("%s is not something I can watch", key)
	}
	switch {
	case thresh != "" && v.Kind != "gauss":
		return fmt.Errorf("%s is not a quantity", key)
	case thresh == "" && v.Kind == "gauss":
		for _, r := range readings {
			if r != "" {
				return fmt.Errorf("%s is a quantity: above or below a level", key)
			}
		}
	case v.Kind == "cat":
		for _, r := range readings {
			known := r == ""
			for _, x := range v.Values {
				known = known || x == r
			}
			if !known {
				return fmt.Errorf("%s is never %q (it is one of %s)", key, r, strings.Join(v.Values, ", "))
			}
		}
	case v.Kind == "odds" || v.Kind == "fact":
		for _, r := range readings {
			if r != "" && r != "yes" && r != "no" {
				return fmt.Errorf("%s is yes or no, not %q", key, r)
			}
		}
	}
	return nil
}

// reading is a reading as the card gives it: a value, or "above 24" / "below 20".
func reading(s string) (to, thresh string, level float64, err error) {
	f := strings.Fields(strings.ToLower(s))
	if len(f) == 2 && (f[0] == "above" || f[0] == "below") {
		if level, err = strconv.ParseFloat(f[1], 64); err != nil {
			return "", "", 0, fmt.Errorf("%q is not a level", f[1])
		}
		return "", f[0], level, nil
	}
	return strings.TrimSpace(s), "", 0, nil
}

// test is one condition as the card gives it: key=reading, key>level, key<level.
func test(s string) (Test, error) {
	for _, op := range []string{">", "<", "="} {
		k, v, ok := strings.Cut(s, op)
		if !ok {
			continue
		}
		t := Test{Key: strings.TrimSpace(k)}
		v = strings.TrimSpace(v)
		if op == "=" {
			t.Is = v
			return t, nil
		}
		lvl, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return t, fmt.Errorf("%q is not a level", v)
		}
		t.Thresh, t.Level = map[string]string{">": "above", "<": "below"}[op], lvl
		return t, nil
	}
	return Test{}, fmt.Errorf("%q is not a condition (key=reading)", s)
}

func orDaily(s string) string {
	if strings.TrimSpace(s) == "" {
		return "daily"
	}
	return s
}

func number(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	}
	return 0
}

// Describe is a routine in a sentence, as she reads it back and as her context has it.
func Describe(d Def) string {
	var b strings.Builder
	fmt.Fprintf(&b, "“%s”: %s: ", d.Name, Moment(d))
	for i, st := range d.Steps {
		if i > 0 {
			b.WriteString("; then ")
		}
		if st.Card == "" {
			b.WriteString("wait " + waitWords(st))
			continue
		}
		args, _ := json.Marshal(st.Args)
		fmt.Fprintf(&b, "%s %s", st.Card, args)
	}
	if len(d.Lasting) > 0 { // what the yes consents to: said when it is read back
		fmt.Fprintf(&b, ". Keeping it is a yes, each time, to what is not taken back at a word: %s", strings.Join(d.Lasting, ", "))
	}
	return b.String()
}

// Plain is what a routine does, for her screens: each step by its card's name and what is asked of it, no braces.
func Plain(d Def) string {
	var parts []string
	for _, st := range d.Steps {
		if st.Card == "" {
			parts = append(parts, "wait "+waitWords(st))
			continue
		}
		words := []string{strings.TrimPrefix(st.Card, "home_") + ":", strings.ToLower(str(st.Args["intent"]))}
		for _, k := range slices.Sorted(maps.Keys(st.Args)) {
			if k != "intent" {
				words = append(words, strings.TrimSpace(fmt.Sprint(st.Args[k])))
			}
		}
		parts = append(parts, strings.Join(words, " "))
	}
	return strings.Join(parts, ", then ")
}

// Moment is when a routine starts, and the test it then makes, in words.
func Moment(d Def) string {
	var b strings.Builder
	w := d.When
	switch {
	case w.Key != "" && w.Thresh != "":
		fmt.Fprintf(&b, "when %s goes %s %v", w.Key, w.Thresh, w.Level)
	case w.Key != "" && w.To != "":
		fmt.Fprintf(&b, "when %s becomes %s", w.Key, w.To)
	case w.Key != "":
		fmt.Fprintf(&b, "when %s changes", w.Key)
	case w.Cron != "":
		fmt.Fprintf(&b, "at %s, %s", w.At, w.Days)
	case w.Sun != "" && w.Offset < 0:
		fmt.Fprintf(&b, "%s before %s, daily", ago(-w.Offset), w.Sun)
	case w.Sun != "" && w.Offset > 0:
		fmt.Fprintf(&b, "%s after %s, daily", ago(w.Offset), w.Sun)
	case w.Sun != "":
		fmt.Fprintf(&b, "at %s, daily", w.Sun)
	case w.Once > 0:
		fmt.Fprintf(&b, "once, at %s", time.Unix(int64(w.Once), 0).Format("15:04"))
	default:
		fmt.Fprintf(&b, "every %s", ago(w.Every))
	}
	if w.Gap > 0 {
		fmt.Fprintf(&b, ", at most once in %s", ago(w.Gap))
	}
	if w.Held > 0 {
		fmt.Fprintf(&b, " and stays so for %s", ago(w.Held))
	}
	for i, t := range d.If {
		b.WriteString(map[bool]string{true: ", if ", false: " and "}[i == 0])
		if t.Thresh != "" {
			fmt.Fprintf(&b, "%s is %s %v", t.Key, t.Thresh, t.Level)
		} else {
			fmt.Fprintf(&b, "%s is %s", t.Key, t.Is)
		}
	}
	return b.String()
}

// Summary is what she keeps, for her context: each routine, on or off, and the one read back and not kept yet.
func (h *Host) Summary() string {
	defs := h.Defs()
	var b strings.Builder
	if len(defs) == 0 {
		b.WriteString("Routines: none kept.")
	} else {
		b.WriteString("Routines:")
		for _, d := range defs {
			state := "on"
			if !d.Armed {
				state = "off"
			}
			if d.Hers {
				state += ", her own"
			}
			fmt.Fprintf(&b, "\n- %s (%s)", Describe(d), state)
		}
	}
	if d, ok := h.Draft(); ok {
		fmt.Fprintf(&b, "\nRead back, not kept until the person says yes: %s", Describe(d))
	}
	return b.String()
}
