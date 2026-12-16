package core

// Her host under rules.keep (rules-run-on step 3, nina-controller's steps/step3-design.md): her pursuit unit keeps a
// wish's state in her director, and her host stops carrying its recursion. With the switch on, and only then:
//
//   - A wish a person says (a level wanted right here) is given as the edge wish(Q); the unit finds the ways itself.
//     Her acting task is not started for it (it stays the fallback: a wish for a level that is not "fair", which the
//     unit's wish(Q) does not say, is pursued as before, its state kept by her director).
//   - Her host tells no pursuit's state again (pursuing, budget, patience, awaits, serves: her director keeps them,
//     devices/director/keeps.yaml); it reads them from what her director holds. pursue(question, Q, L) is an edge, and
//     a question taken up (by her rules, or raised for a wish: serves) starts her search.
//   - It acts on two conclusions and gives edges back:
//     doing(D, K): the deed carried out by the member's verb, as her own; its receipt is written to her world, and
//     when the deed has had its time (shows_within(K, Q, span) of each wish that waits on it, the span's minutes
//     from rules.spans) it tells done(D, K), in a question of its own, after any reading that moved (finding 2);
//     asks(D, K): one held question to the person (her confirm protocol); their yes is chosen(D, K, Q, L) for each
//     wish that waits on it, their no or its lapse declined(D, K). Held only while someone is present (with no
//     presence sensor she asks as before): it waits for a presence edge, and its lapse starts when it is asked.
//   - A restart keeps all of it: her director's memory comes back (keep.go), the receipts are her world's, a deed
//     concluded and not carried is carried, a question concluded and not open is asked.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/strain"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// DefaultSpans: the minutes of each span her rules name (behavior/pursuit facts.llp shows_within), when rules.spans
// gives none (nina-controller, step3-rules-answers.md).
var DefaultSpans = map[string]float64{"moment": 2, "quarter": 15, "half_hour": 30, "hour": 60}

const (
	receiptStands = 7 * 24 * 3600.0 // a receipt stands until its done is told, a week at most
	wishAsk       = "wish-"         // a held question's ID for a deed a wish waits on
)

// memberHost: what her host keeps of its own under the switch (nothing of her rules').
type memberHost struct {
	beat    sync.Mutex // one memberBeat at a time (her beat, and a test's)
	mu      sync.Mutex
	started bool
	held    map[heldKey]bool             // {doing, "D,K"} / {asks, "D,K"}: concluded, waiting (quiet; nobody present)
	carried map[string]metishome.Outcome // "D,K" → what the last carrying of it gave (a yes waits for it)
	tasks   map[string]string            // "D,K" → the task of hers that carries it now (a plugin tool's deed)
	unsent  map[string]unsentCarry       // "D,K" → a cannot: nothing went out, it waits for the person's word
	spans   map[string]map[string]string // class → quality → span (her ontology's shows_within)
	named   map[string]string            // quality → the room the person named in their wish for it (O2)
	stated  map[string]statedRoom        // quality → the room the person named in a statement of how it is, and where
	// edgeMu: a reading's edges and a done are told one after the other, never together (finding 2): her sensing
	// takes what its port holds and tells it under it, and so does a done, after what the port holds then
	edgeMu sync.Mutex
}

// member: her host runs her pursuit unit's way (rules.keep, and an ontology whose unit takes wish(Q)).
func (k *Core) member() bool { return k.Cfg.RulesKeep && k.knows("wish(") }

// memberHolds: what her director keeps of her pursuits now.
type memberHolds struct {
	pursuits []pursuit
	waits    map[string][]string // "D,K" → the wishes' qualities that wait on it
	doing    map[string]bool     // "D,K"
	asks     map[string]bool
	serves   map[string]string // a question's quality → the wish's quality it serves
	opened   map[string]bool   // a wish's quality: it has looked (wayless, a tie, or a look's mark)
}

func (k *Core) memberHeld() memberHolds {
	h := memberHolds{waits: map[string][]string{}, doing: map[string]bool{}, asks: map[string]bool{}, serves: map[string]string{}, opened: map[string]bool{}}
	if k.Home == nil {
		return h
	}
	by := map[string]*pursuit{}
	var order []string
	for _, a := range k.Home.DirectorHolds() {
		n, x := atomOf(a)
		switch {
		case n == "pursuing" && len(x) == 3:
			key := x[0] + "," + x[1]
			if by[key] == nil {
				by[key] = &pursuit{}
				order = append(order, key)
			}
			by[key].aim, by[key].q, by[key].l = x[0], x[1], x[2]
		case (n == "budget" || n == "patience") && len(x) == 4, n == "awaits" && len(x) == 3:
			key := x[0] + "," + x[1]
			if by[key] == nil {
				by[key] = &pursuit{}
				order = append(order, key)
			}
			switch n {
			case "budget":
				by[key].budget = x[3]
			case "patience":
				by[key].patience = x[3]
			default:
				by[key].awaits = true
			}
		case n == "waits_on" && len(x) == 3:
			d := x[1] + "," + x[2]
			h.waits[d] = append(h.waits[d], x[0])
			h.opened[x[0]] = true
		case n == "doing" && len(x) == 2:
			h.doing[x[0]+","+x[1]] = true
		case n == "asks" && len(x) == 2:
			h.asks[x[0]+","+x[1]] = true
		case n == "serves" && len(x) == 4:
			h.serves[x[0]] = x[2]
		case len(x) > 0 && k.herVals().opens[n]: // a mark of hers that the wish has looked (her port's opens)
			h.opened[x[0]] = true
		}
	}
	sort.Strings(order)
	for _, key := range order {
		if p := by[key]; p.l != "" {
			p.asker = k.placeSaid(pursuitRel(keyAsker, p.aim, p.q))
			h.pursuits = append(h.pursuits, *p)
		}
	}
	return h
}

// memberWish: the atoms that take a person's wish for q at l up under the switch: wish(Q) for a level wanted right;
// opening(Q) for a wish her rules took up already from a relative word (relative_read: pursue(wish, Q, fair), which
// does not look for the ways); nil: not the unit's to take (another level: the fallback, pursueWish).
func (k *Core) memberWish(q, l string) []string {
	if l != k.herVals().fair {
		return nil
	}
	h := k.memberHeld()
	for _, p := range h.pursuits {
		if p.aim == "wish" && p.q == q {
			if h.opened[q] {
				return []string{} // pursued and looking: nothing to tell
			}
			return k.knownOnly([]string{"opening(" + q + ")"})
		}
	}
	return []string{"wish(" + q + ")"}
}

// memberKeep: what a question to her director concluded of her pursuits, acted on (pursuitKeep under the switch).
// Nothing of their state is told to the world.
func (k *Core) memberKeep(out []string) {
	var doing, asks [][]string
	ended := false
	for _, a := range out {
		switch n, x := atomOf(a); {
		case n == "pursuing" && len(x) == 3:
			k.loopLog("pursuit", map[string]any{"aim": x[0], "quality": x[1], "level": x[2], "how": "taken up", "kept": "her director"})
			switch {
			case x[0] == "question": // its body: her search, reading only (raised for a wish too: serves)
				go k.loopSearch(x[1], x[2])
			case x[0] == "wish" && x[2] != k.herVals().fair: // not the unit's: her acting task, as before
				go k.pursueAct(x[1], x[2])
			}
		case n == "satisfied" && len(x) == 3:
			ended = true
			k.memberEnd(x[0], x[1], x[2], "satisfied")
		case n == "given_up" && len(x) == 4:
			ended = true
			k.memberEnd(x[0], x[1], x[2], x[3])
		case n == "doing" && len(x) == 2:
			doing = append(doing, x)
		case n == "asks" && len(x) == 2:
			asks = append(asks, x)
		}
	}
	for _, x := range doing {
		k.memberDo(x[0], x[1])
	}
	for _, x := range asks {
		k.memberAsk(x[0], x[1])
	}
	if ended {
		k.memberWithdraw()
	}
}

// memberEnd: a pursuit her rules ended (her director took it already: nothing of it is read back).
func (k *Core) memberEnd(aim, q, l, how string) {
	if aim == "wish" {
		k.mbr.mu.Lock()
		delete(k.mbr.named, q)
		k.mbr.mu.Unlock()
	}
	p := pursuit{aim: aim, q: q, l: l, asker: k.placeSaid(pursuitRel(keyAsker, aim, q))}
	k.loopTellAs(herRules, pursuitRel(keyAsker, aim, q), "", 0)
	k.pursuitEnded(p, l, how)
}

// memberDo: a deed her rules sent out for a wish, carried out now by the member's verb, as her own (loopCarry's way),
// and its receipt written; held while quiet is asked. A deed whose route is a plugin's tool is carried by one of her
// tasks bounded to it (memberTask); a deed nothing carries is unreachable (memberUnreachable: no receipt, no done).
// A deed whose call did not go has had its time at once: the world will not answer it (its receipt is written expired).
func (k *Core) memberDo(d, c string) {
	key := d + "," + c
	if _, out := k.receipts()[key]; out { // carried already: by a person's own call (memberCalled), or before a restart
		k.memberUnhold("doing", key)
		return
	}
	if !k.loopMay() && !k.memberTheirs(key) { // quiet holds what her rules take up on their own (O6)
		k.memberHold("doing", key)
		return
	}
	k.memberUnhold("doing", key)
	r, ties, ok := k.loopBest(d, c)
	switch {
	case !ok: // nothing carries it: nothing goes out, and her rules are told so (rules-run-on step 4)
		k.memberUnreachable(d, c, "no member's verb nor plugin's tool does it")
		return
	case strings.HasPrefix(r.plugin, "tool:"):
		k.memberTask(d, c, r)
		return
	}
	o := metishome.Outcome{Status: "refused", Text: "no single verb of a member does it"}
	cannot := ""       // refused for want of a device: what is missing, said for the person's word
	if len(ties) > 0 { // several intents of the member fit: which one is the person's to say, as for a device (B)
		cannot = "which intent"
	}
	if len(ties) == 0 {
		// where the wishes it is for read as they do now: the room's one device there (inRooms: never a guess); a
		// quality nothing reads, the room memberRooms finds for it
		var rooms []string
		for _, q := range k.memberHeld().waits[key] {
			rooms = append(rooms, k.memberRooms(q, c)...)
		}
		sort.Strings(rooms)
		calls, none := k.inRooms(r.plugin, strings.Join(slices.Compact(rooms), ","), map[string]any{"intent": r.verb})
		o = metishome.Outcome{Status: "refused", Text: "Nothing was done: " + none + "."}
		for _, a := range calls {
			ctx, cancel := context.WithTimeout(forClass(metishome.WithRole(context.Background(), FromHer), c), max(k.Cfg.CallTimeout, 10*time.Second))
			if x := k.Call(ctx, "home_"+r.plugin, a); o.Status != "done" { // done in one room is done
				o = x
			}
			cancel()
		}
		if len(calls) == 0 {
			cannot = none // no room where it was read has one device of it (inRooms)
		} else if slot, ok := neededSlot(o); ok && o.Status != "done" {
			cannot = "no " + slot // which one is meant: the person's to say
		}
	}
	at, how := k.Cfg.Now(), "carried"
	already := k.alreadySo(d, c, o)
	if already {
		cannot = "" // so already: nothing is missing
	}
	k.mbr.mu.Lock()
	if k.mbr.carried == nil {
		k.mbr.carried = map[string]metishome.Outcome{}
	}
	k.mbr.carried[key] = o // a yes that waits for it reads it (memberAnswer), whatever became of it
	delete(k.mbr.unsent, key)
	k.mbr.mu.Unlock()
	switch {
	case o.Status == "done":
		k.loop.mu.Lock()
		k.loop.actedN++
		k.loop.mu.Unlock()
	case already: // the world has it already: it answers within the span, as for a deed carried now
		how = "carried: already so"
	case cannot != "": // offered for the person's word (below): the way has its span, for their word to carry it through
		how = "carried: cannot"
		k.mbr.mu.Lock()
		if k.mbr.unsent == nil {
			k.mbr.unsent = map[string]unsentCarry{}
		}
		k.mbr.unsent[key] = unsentCarry{r, at} // its span ending with nothing carried is no round of the world's (memberDone)
		k.mbr.mu.Unlock()
	default: // refused by the device, not so already: it never went out, so it taught nothing (A2, step 4: no_effect
		// is only for a deed that went out; a receipt at 0 was told done at the next beat, and closed it as no_effect)
		k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "refused", "plugin": r.plugin, "verb": r.verb, "status": o.Status, "text": o.Text})
		k.memberUnreachable(d, c, "refused: "+firstNonEmpty(o.Text, o.Status))
		return
	}
	k.loopTellAs(herRules, receiptRel(d, c), strconv.FormatFloat(at, 'f', 0, 64), receiptStands)
	k.loopLog("member", map[string]any{"deed": d, "class": c, "how": how, "plugin": r.plugin, "verb": r.verb, "status": o.Status, "text": o.Text})
	words := fmt.Sprintf("to %s the %s, for what the person wished", plainWord(d), plainWord(c))
	switch {
	case o.Status == "done":
		k.loopSayDone(r.plugin+","+r.verb+","+key, words, "a wish of the person's")
	case cannot != "": // as loopAnswer says a cannot of her link's: the person hears which one is missing
		route := k.loopRoute(d, c)
		if strings.HasPrefix(cannot, "there is no ") {
			words += ". They would do it themselves where it was read, and cannot: " + cannot + ". If the person names " +
				"another, on their word, " + route
		} else {
			words += ". They would do it themselves and cannot tell which is meant (" + plainWord(cannot) + "); on the person's word, " + route
		}
		said := k.loopOffer(r.plugin+","+r.verb+","+key, words, "a wish of the person's")
		k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "cannot: " + said, "why": cannot})
	}
}

// memberCalled: a deed a person's own call carried out (step 6, slice 1: one carrier). Its receipt is written as for a
// deed of hers, and her rules are told called(D, K): it is her doing (pursuit called_doing), its done told once when
// its span is over (memberDue), and a wish it is a way for waits on it. memberDo carries nothing whose receipt stands,
// so the deed goes out once, by the person's call. Her rules that do not know the deed take nothing of it.
func (k *Core) memberCalled(d, c string, o metishome.Outcome) {
	key := d + "," + c
	at := k.Cfg.Now()
	k.mbr.mu.Lock()
	if k.mbr.carried == nil {
		k.mbr.carried = map[string]metishome.Outcome{}
	}
	k.mbr.carried[key] = o
	k.mbr.mu.Unlock()
	k.loopTellAs(herRules, receiptRel(d, c), strconv.FormatFloat(at, 'f', 0, 64), receiptStands)
	k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "carried: the person's call", "status": o.Status, "text": o.Text})
	k.memberTold("called(" + key + ")")
}

// memberRooms: where a deed for the wish for q is done (O2.1's order). The room the person named in their wish (or in
// what they said of how it is, just before: memberNamed); else where it is read: the rooms that read it as it is now.
// Nothing reads q here (no light sensor; step5-answers.md, O2): the one room where somebody is (presence); else the
// one room a device of the deed's class is in. Never a guess among several: none, and which one is the person's to
// say (B). Step 5 case 17: "too dark in the studio", "more light there": the studio, not the room that read it.
func (k *Core) memberRooms(q, c string) []string {
	k.mbr.mu.Lock()
	named := k.mbr.named[q]
	k.mbr.mu.Unlock()
	rooms, from := k.placeRooms(q, c, named)
	if from != "" {
		k.loopLog("member", map[string]any{"quality": q, "class": c, "rooms": rooms, "how": from})
	}
	return rooms
}

// requestRooms: where the person's own request for q is done (O1, under O2.1's order): the room their words name,
// else where it reads so, else where somebody is. Nothing of it is kept: no wish of hers stands for it.
func (k *Core) requestRooms(q, words string) []string {
	rooms, _ := k.placeRooms(q, "", k.roomNamed(words))
	return rooms
}

// placeRooms: O2.1's order. The room named; else the rooms that read q as it is now; else the one room where somebody
// is; else the one room with a device of the class c. → the rooms, and from which ("" none: never a guess).
func (k *Core) placeRooms(q, c, named string) (rooms []string, from string) {
	if named != "" {
		return []string{named}, "the room they named"
	}
	if k.levels()[q+",here"] != "" {
		return k.levelRooms(q, k.herVals().here, k.loopLevel(q, k.herVals().here)), ""
	}
	switch present, devices := k.levelRooms("presence", k.herVals().here, "high"), k.classRooms(c); {
	case len(present) == 1:
		return present, "nothing reads it: where somebody is"
	case len(devices) == 1:
		return devices, "nothing reads it: the one room with a device of it"
	}
	return nil, ""
}

// roomName: a room of her home map by its name (its id when it has none).
func (k *Core) roomName(id string) string {
	if k.World != nil && k.World.Home != nil && k.World.Home.M != nil {
		if r, ok := k.World.Home.M.Rooms[id]; ok && r.Name != "" {
			return r.Name
		}
	}
	return id
}

// classRooms: the rooms of her home map that have a device of the class (a light for lighting; a unit for what a
// unit does).
func (k *Core) classRooms(c string) []string {
	if k.World == nil || k.World.Home == nil || k.World.Home.M == nil {
		return nil
	}
	m := k.World.Home.M
	var out []string
	switch c {
	case "lighting":
		for _, l := range m.Lights {
			out = append(out, l.Room)
		}
	case "airing", "heating", "cooling", "dehumidifying":
		for _, u := range m.Units {
			out = append(out, u.Room)
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// statedRoom: the room a person's statement of how q is named, with where they said it was (the sphere the voice
// gave), and when.
type statedRoom struct {
	room, sphere string
	at           float64
}

// statedFor: how long the room a statement named waits for the wish that follows it (the same conversation).
const statedFor = 5 * 60.0

// memberNamed: the room the person's words name for their wish for q (one of her home map's rooms, by its name or
// its words; several named: none), kept for memberRooms while the wish stands. Their wish names none: the room they
// named in what they said of how q is, just before, when the wish is in the same sphere ("there", as the studio
// was); a wish of another sphere drops it ("more light here" is here). The two spheres are the voice's, compared.
func (k *Core) memberNamed(q, words, sphere string) {
	if sphere == "" {
		sphere = k.herVals().here
	}
	room := k.roomNamed(words)
	k.mbr.mu.Lock()
	defer k.mbr.mu.Unlock()
	st, ok := k.mbr.stated[q]
	delete(k.mbr.stated, q) // a statement's room is taken by the one wish after it, or by none
	if room == "" && ok && st.sphere == sphere && k.Cfg.Now()-st.at <= statedFor {
		room = st.room
	}
	if room == "" {
		return
	}
	if k.mbr.named == nil {
		k.mbr.named = map[string]string{}
	}
	k.mbr.named[q] = room
}

// memberStated: the room the person's statement of how q is names, and its sphere, kept a while for the wish that
// may follow (memberNamed). Words naming no room change nothing (the voice's few words of the same statement).
func (k *Core) memberStated(q, words, sphere string) {
	if sphere == "" {
		sphere = k.herVals().here
	}
	room := k.roomNamed(words)
	if room == "" {
		return
	}
	k.mbr.mu.Lock()
	defer k.mbr.mu.Unlock()
	if k.mbr.stated == nil {
		k.mbr.stated = map[string]statedRoom{}
	}
	k.mbr.stated[q] = statedRoom{room: room, sphere: sphere, at: k.Cfg.Now()}
}

// roomNamed: the one room of her home map the words name, by its name or its words ("": none, or several).
func (k *Core) roomNamed(words string) string {
	if k.World == nil || k.World.Home == nil || k.World.Home.M == nil || strings.TrimSpace(words) == "" {
		return ""
	}
	low := " " + strings.ToLower(words) + " "
	var hit []string
	for id, r := range k.World.Home.M.Rooms {
		for _, w := range append([]string{r.Name}, r.Words...) {
			if w = strings.ToLower(strings.TrimSpace(w)); w != "" && regexp.MustCompile(`\b`+regexp.QuoteMeta(w)+`\b`).MatchString(low) {
				hit = append(hit, id)
				break
			}
		}
	}
	if len(hit) != 1 {
		return ""
	}
	return hit[0]
}

// memberTheirs: a wish a person asked for waits on the deed (its asker: the person). Quiet (her narration lowered or
// off, do-not-disturb, the premises' quiet hours) means "do not disturb me": doing what the person has just asked for
// does not disturb them, so it is carried while quiet, and only its news is held (newsHeld). What her rules take up on
// their own, nobody asking, is held, deed and news (step5-answers.md, O6).
func (k *Core) memberTheirs(key string) bool {
	h := k.memberHeld()
	for _, q := range h.waits[key] {
		for _, p := range h.pursuits {
			if p.aim == "wish" && p.q == q && p.asker == "person" {
				return true
			}
		}
	}
	return false
}

// memberUnreachable: a deed her host has no way to carry. Her rules are told unreachable(D, K) in a question of its
// own: the way closes for each wish that waits on it, no round is spent, and the walk goes on. No receipt is written
// and no done is told (rules-run-on step 4, nina-controller's step4-tool-answers.md: a receipt at 0 was done at once,
// and her rules learned no_effect of a deed that never went out).
func (k *Core) memberUnreachable(d, c, why string) {
	k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "unreachable", "why": why})
	k.memberTold("unreachable(" + d + "," + c + ")")
}

// memberTask: a deed whose route is a plugin's tool, carried by one of her tasks bounded to it: her host cannot call
// the tool itself, its arguments are a model's to fill (rules-run-on step 4). Its one tool (tasks.WithOnly), its goal
// the deed on the class, as herself with the force of a request: her rules decided it already (a mild deed, or a
// lasting one on the person's yes). Quiet: it tells the person nothing of its own; loopSayDone says it, as for a verb.
// One task a deed at a time. Done when a call of it went out and was answered (done or pending): the receipt at the
// call's time, and done after the span. A call that did not go out, or was refused, is unreachable; one that did not
// go for want of her model is held, as a body is suspended (the deed is not closed for a model's outage).
func (k *Core) memberTask(d, c string, r loopRoute) {
	key := d + "," + c
	if k.Tasks == nil {
		k.memberUnreachable(d, c, "no task of hers can carry it")
		return
	}
	if k.modelDown() {
		k.memberHold("doing", key)
		k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "held: her model is out of reach"})
		return
	}
	k.mbr.mu.Lock()
	if k.mbr.tasks[key] != "" {
		k.mbr.mu.Unlock()
		return
	}
	if k.mbr.tasks == nil {
		k.mbr.tasks = map[string]string{}
	}
	k.mbr.tasks[key] = "starting"
	k.mbr.mu.Unlock()
	plugin := strings.TrimPrefix(r.plugin, "tool:")
	goal := fmt.Sprintf("Your home's rules decided to %s the %s, for what a person wished, and %s's tool %s does it. Call that "+
		"tool once for it, its arguments as the home has them. Do nothing else: ask nobody, show nothing, send nothing. End "+
		"with one line: what the tool answered.", plainWord(d), plainWord(c), plugin, r.verb)
	ctx := tasks.WithOnly(metishome.WithRole(dialoguegate.WithForce(context.Background(), "request"), FromHer), r.verb)
	t := k.Tasks.DelegateContext(ctx, goal, tasks.Quiet)
	k.mbr.mu.Lock()
	k.mbr.tasks[key] = t.ID
	k.mbr.mu.Unlock()
	k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "a task carries it", "plugin": r.plugin, "verb": r.verb, "task": t.ID})
	go func() {
		<-t.Done
		k.mbr.mu.Lock()
		delete(k.mbr.tasks, key)
		k.mbr.mu.Unlock()
		row := map[string]any{"deed": d, "class": c, "plugin": r.plugin, "verb": r.verb, "task": t.ID, "calls": t.Calls,
			"worked": t.Worked, "text": t.Result}
		if t.Err != nil {
			row["error"] = t.Err.Error()
		}
		o := metishome.Outcome{Status: "refused", Text: t.Result}
		if t.Worked > 0 {
			o.Status = "done"
		}
		at := t.WorkedAt
		switch {
		case o.Status == "done":
			row["how"], row["status"] = "carried: by a task", "done"
			if at == 0 {
				at = k.Cfg.Now()
			}
			k.loop.mu.Lock()
			k.loop.actedN++
			k.loop.mu.Unlock()
		case t.Err != nil && strain.Kind(t.Err.Error()) != "": // for want of her model: held, tried again at a beat
			row["how"] = "held: her model is out of reach"
			k.loopLog("member", row)
			k.memberHold("doing", key)
			return
		case k.alreadySo(d, c, o):
			row["how"], row["status"], at = "carried: already so", o.Status, k.Cfg.Now()
		default:
			row["how"] = "a task made no call that worked"
			k.loopLog("member", row)
			k.memberUnreachable(d, c, "its task made no call that worked")
			return
		}
		k.mbr.mu.Lock()
		if k.mbr.carried == nil {
			k.mbr.carried = map[string]metishome.Outcome{}
		}
		k.mbr.carried[key] = o
		k.mbr.mu.Unlock()
		k.loopTellAs(herRules, receiptRel(d, c), strconv.FormatFloat(at, 'f', 0, 64), receiptStands)
		k.loopLog("member", row)
		if o.Status == "done" {
			k.loopSayDone(r.plugin+","+r.verb+","+key, fmt.Sprintf("to %s the %s, for what the person wished", plainWord(d), plainWord(c)),
				"a wish of the person's")
		}
	}()
}

// alreadySo: a deed refused because what it would bring is so already: an occurrence that goes on here (begin,
// resume) or does not (end), as her rules read it (loop.going, what was said of the place) or the members' levels say
// it now (a beat may not have looked since the device was switched on); a subject package's deed
// whose every order was left as already so.
func (k *Core) alreadySo(d, c string, o metishome.Outcome) bool {
	if o.Status == "done" {
		return false
	}
	if strings.Contains(o.Text, "(already so)") && !strings.Contains(strings.ReplaceAll(o.Text, "(already so)", ""), "(") {
		return true
	}
	k.loop.mu.Lock()
	_, going := k.loop.going[c]
	k.loop.mu.Unlock()
	if !going { // her last beat's look is not now: a device switched on since then goes on already
		_, going = k.loopOccurring()[c]
	}
	going = going || k.goingOn(c)
	switch d {
	case "begin", "resume":
		return going
	case "end":
		return !going
	}
	return false
}

// memberAsk: a deed a wish waits on that is a person's to decide: ONE held question (her confirm protocol). Held while
// nobody is present (a presence sensor says so); asked when someone is.
func (k *Core) memberAsk(d, c string) {
	key := d + "," + c
	if slices.Contains(k.Asking(), wishAsk+key) {
		k.memberUnhold("asks", key)
		return
	}
	if _, _, ok := k.loopBest(d, c); !ok { // nothing could carry it: never a question, her rules are told so
		k.memberUnhold("asks", key)
		k.memberUnreachable(d, c, "no member's verb nor plugin's tool does it")
		return
	}
	k.mu.Lock()
	nobody := k.presenceSeen && !k.presence.Present
	k.mu.Unlock()
	if nobody {
		k.memberHold("asks", key)
		k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "held: nobody is present"})
		return
	}
	if !k.loopMay() && !k.memberTheirs(key) { // quiet holds what her rules take up on their own (O6)
		k.memberHold("asks", key)
		k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "held: quiet is asked"})
		return
	}
	k.memberUnhold("asks", key)
	tool, plugin := "home", ""
	if r, ties, ok := k.loopBest(d, c); ok && len(ties) == 0 && !strings.HasPrefix(r.plugin, "tool:") {
		tool, plugin = "home_"+r.plugin+" "+r.verb, r.plugin
	}
	qs := k.memberHeld().waits[key]
	what := fmt.Sprintf("%s the %s", plainWord(d), plainWord(c))
	if len(qs) > 0 {
		what += " (for the " + strings.Join(mapWords(qs), " and ") + " they want right)"
	}
	how := k.HoldForConfirmation(Held{ID: wishAsk + key, Demander: "rules", Plugin: plugin, Tool: tool, Deed: d, Class: c, What: what,
		Answer: func(choice string) (string, error) { return k.memberAnswer(d, c, choice) }})
	k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "asked: " + how})
	if how == "dropped" || how == "refused" { // nobody may be asked for it: their no
		k.memberTold("declined(" + key + ")")
	}
}

// memberAnswer: a person's answer to a wish's question, told to her rules: yes (or always; the owner near) is
// chosen(D, K, Q, L) for each wish that waits on the deed, at the level read here now; no, or nobody answered, is
// declined(D, K). → what the yes carried out.
func (k *Core) memberAnswer(d, c, choice string) (string, error) {
	key := d + "," + c
	if choice == ConfirmNo { // told apart: a lapse is settled in her beat, and what follows may be a deed to carry
		k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "declined"})
		go k.memberTold("declined(" + key + ")")
		return "", nil
	}
	var atoms []string
	for _, q := range k.memberHeld().waits[key] {
		if l := k.loopLevel(q, k.herVals().here); l != "" {
			atoms = append(atoms, fmt.Sprintf("chosen(%s,%s,%s,%s)", d, c, q, l))
		}
	}
	k.mbr.mu.Lock()
	delete(k.mbr.carried, key)
	k.mbr.mu.Unlock()
	if len(atoms) > 0 {
		k.memberTold(atoms...)
	}
	k.mbr.mu.Lock()
	o, carried := k.mbr.carried[key]
	k.mbr.mu.Unlock()
	k.loopLog("member", map[string]any{"deed": d, "class": c, "how": "chosen", "chosen": atoms, "carried": carried, "status": o.Status})
	switch {
	case !carried:
		return "", fmt.Errorf("her rules sent nothing out on it: the level it was for is no longer read")
	case o.Status != "done":
		return o.Text, fmt.Errorf("%s", firstNonEmpty(o.Text, o.Status))
	}
	return o.Text, nil
}

// memberTold: an edge of hers told to her director in a question of its own.
func (k *Core) memberTold(atoms ...string) []string {
	g := k.gate
	if g == nil {
		return nil
	}
	atoms = k.knownOnly(atoms)
	if len(atoms) == 0 {
		return nil
	}
	out, got, err := k.loopTold(g, k.loopMay(), nil, atoms...)
	var fired []string
	for _, f := range got.fired {
		fired = append(fired, f.Rule)
	}
	d := map[string]any{"told": atoms, "concluded": out, "fired": fired}
	if err != nil {
		d["error"] = err.Error()
	}
	k.loopLog("member", d)
	return out
}

// memberWithdraw: a wish's question whose deed no open wish waits on any longer (the wish was reached, given up, or
// withdrawn) is taken off her screens, and told as their no, so her director holds no question for nobody's wish.
func (k *Core) memberWithdraw() {
	h := k.memberHeld()
	k.confirm.mu.Lock()
	var gone []*asking
	for _, a := range k.confirm.open {
		if key, ok := strings.CutPrefix(a.ID, wishAsk); ok && len(h.waits[key]) == 0 {
			gone = append(gone, a)
		}
	}
	k.confirm.mu.Unlock()
	for _, a := range gone {
		k.close(a)
		k.confirmLog("withdrawn", a.Held, map[string]any{"why": "no wish waits on it"})
	}
	k.mbr.mu.Lock()
	var held []string
	for x := range k.mbr.held {
		if x.kind == "asks" && len(h.waits[x.key]) == 0 {
			held = append(held, x.key)
			delete(k.mbr.held, x)
		}
	}
	k.mbr.mu.Unlock()
	for _, a := range gone {
		held = append(held, a.Deed+","+a.Class)
	}
	sort.Strings(held)
	for _, key := range slices.Compact(held) {
		if h.asks[key] {
			k.memberTold("declined(" + key + ")")
		}
	}
}

// heldKey: what her host holds back: a deed concluded (doing) or a question (asks), of the deed's key "D,K".
type heldKey struct{ kind, key string }

func (k *Core) memberHold(kind, key string) {
	k.mbr.mu.Lock()
	defer k.mbr.mu.Unlock()
	if k.mbr.held == nil {
		k.mbr.held = map[heldKey]bool{}
	}
	k.mbr.held[heldKey{kind, key}] = true
}

func (k *Core) memberUnhold(kind, key string) {
	k.mbr.mu.Lock()
	defer k.mbr.mu.Unlock()
	delete(k.mbr.held, heldKey{kind, key})
}

// memberBeat: each beat under the switch, apart from her beat (a deed it carries is a call her home answers in a
// beat), one at a time. At the first: what her director kept and her host did not finish (a
// restart) is taken up again. Then what was held is tried again, and the deeds that have had their time are told done.
func (k *Core) memberBeat() {
	if !k.member() || k.Home == nil || !k.mbr.beat.TryLock() {
		return
	}
	defer k.mbr.beat.Unlock()
	k.mbr.mu.Lock()
	first := !k.mbr.started
	k.mbr.started = true
	k.mbr.mu.Unlock()
	h := k.memberHeld()
	if first {
		receipts := k.receipts()
		for _, key := range slices.Sorted(maps.Keys(h.doing)) {
			if _, ok := receipts[key]; !ok { // concluded, not carried before the restart
				k.memberHold("doing", key)
			}
		}
		for _, key := range slices.Sorted(maps.Keys(h.asks)) {
			if !slices.Contains(k.Asking(), wishAsk+key) { // its question went with the restart: asked again
				k.memberHold("asks", key)
			}
		}
	}
	k.mbr.mu.Lock()
	held := slices.SortedFunc(maps.Keys(k.mbr.held), func(a, b heldKey) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.key, b.key))
	})
	k.mbr.mu.Unlock()
	for _, x := range held {
		kind, key := x.kind, x.key
		d, c, _ := strings.Cut(key, ",")
		switch {
		case kind == "doing" && !h.doing[key], kind == "asks" && !h.asks[key]:
			k.memberUnhold(kind, key) // her rules took it meanwhile
		case kind == "doing":
			k.memberDo(d, c)
		case len(h.waits[key]) == 0: // a question for no wish
			k.memberUnhold(kind, key)
			k.memberTold("declined(" + key + ")")
		default:
			k.memberAsk(d, c)
		}
	}
	k.memberDue(h)
}

// receipts: the deeds her host carried for a wish and has not told done yet: "D,K" → when (0: it did not go).
// receiptRel: the relation, told of the place, that a deed D on a class C went out (its value: when).
func receiptRel(d, c string) string {
	return dagent.Term{Pred: "receipt", Args: []string{d, c}}.String()
}

func (k *Core) receipts() map[string]float64 {
	out := map[string]float64{}
	if k.World == nil {
		return out
	}
	now := k.Cfg.Now()
	w := k.World.Home
	w.W.Lock()
	defer w.W.Unlock()
	for _, s := range w.W.Tolds(now) {
		t, ok := dagent.ParseTerm(s.Relation)
		if s.About != Place || !ok || t.Pred != "receipt" || len(t.Args) != 2 || s.Value == "" {
			continue
		}
		if at, err := strconv.ParseFloat(s.Value, 64); err == nil {
			out[t.Args[0]+","+t.Args[1]] = at
		}
	}
	return out
}

// memberDue: each deed whose receipt's span is over is told done(D, K), in a question of its own (finding 2: never
// with a reading edge; a reading that moved meanwhile goes first, in its own question). The span is the longest of
// the wishes that wait on it (shows_within); a deed no wish waits on any longer has had its time; a way with no row
// is never told done (check.py keeps every way with one).
func (k *Core) memberDue(h memberHolds) {
	var due []string
	now := k.Cfg.Now()
	for key, at := range k.receipts() {
		if !h.doing[key] { // told done before (or her director has it no longer)
			d, c, _ := strings.Cut(key, ",")
			k.loopTellAs(herRules, receiptRel(d, c), "", 0)
			continue
		}
		span, ok := k.spanOf(key, h.waits[key])
		if ok && now-at >= span {
			due = append(due, key)
		}
	}
	if len(due) == 0 {
		return
	}
	sort.Strings(due)
	k.mbr.edgeMu.Lock()
	defer k.mbr.edgeMu.Unlock()
	standing := k.receipts() // told meanwhile (a beat that waited for the lock): not again
	k.memberDone(slices.DeleteFunc(due, func(key string) bool { _, ok := standing[key]; return !ok }))
}

// memberDone: the deeds told done, each in a question of its own, after the readings that moved and are not told
// yet (her sensing's port, then the levels read now). Under k.mbr.edgeMu.
func (k *Core) memberDone(due []string) {
	k.tellEdgesNow(k.senseTake())
	k.tellEdgesNow(k.levelEdges(k.levels(), nil))
	h := k.memberHeld()
	for _, key := range due {
		d, c, _ := strings.Cut(key, ",")
		k.mbr.mu.Lock()
		u, unsent := k.mbr.unsent[key]
		delete(k.mbr.unsent, key)
		k.mbr.mu.Unlock()
		k.loopTellAs(herRules, receiptRel(d, c), "", 0)
		if unsent && !k.calledSince(u.route, u.at) { // a cannot whose span ended and the person's word carried nothing
			k.memberUnreachable(d, c, "it could not be done here, and nobody's word carried it in its time")
			continue
		}
		unread := k.memberUnread(h, key)
		for _, p := range unread { // their word for how it was stands no longer: it is asked again (below)
			k.tellLevel(thePerson, p.q, k.herVals().here, "", 0)
		}
		k.memberTold("done(" + key + ")")
		for _, p := range unread {
			k.memberAskRight(p, d, c)
		}
	}
}

// memberUnread: the open wishes waiting on the deed whose quality nothing reads here (O2): with no reading, the deed's
// time over shows nothing, and only the person can say whether it is right now.
func (k *Core) memberUnread(h memberHolds, key string) []pursuit {
	var out []pursuit
	for _, q := range h.waits[key] {
		if k.levels()[q+",here"] != "" {
			continue
		}
		for _, p := range h.pursuits {
			if p.aim == "wish" && p.q == q {
				out = append(out, p)
			}
		}
	}
	return out
}

// memberAskRight: a deed for a wish whose quality nothing reads has had its time: the person is asked whether it is
// right for them now (step5-answers.md, O2), and her rules are told a round that asked (asked_a_person: it awaits
// them). Their yes is "that is enough" (enough: satisfied); their no, said as how it is, is a round (world_round).
func (k *Core) memberAskRight(p pursuit, d, c string) {
	k.memberTold("round(wish,"+p.q+","+p.l+")", "gained(wish,"+p.q+","+p.l+",asked)")
	note := fmt.Sprintf("Your home's rules carried a way for the person's wish (%s %s): to %s the %s has had its time, and "+
		"nothing here reads the %s. Ask the person whether it is right for them now: their yes is consider with "+
		"direction=enough; if it is not, consider what=is with how it is for them.", plainWord(p.q), p.l, plainWord(d),
		plainWord(c), plainWord(p.q))
	if k.newsHeld() {
		k.keepNote("news wish,"+p.q, note)
	} else {
		k.View.Say("rules", "info", note)
	}
	k.loopLog("said", map[string]any{"kind": "asked right", "quality": p.q, "level": p.l, "deed": d, "class": c, "held": k.newsHeld()})
}

// unsentCarry: a cannot's route and when it was carried (her clock as it was, to the millisecond: its receipt is told
// in whole seconds, rounded, so a call in the same second could read as before it).
type unsentCarry struct {
	route loopRoute
	at    float64
}

// calledSince: a call of the route's member and verb went through at or after at (her log's call rows: every done call
// of a device, the person's word carried through by her voice included). A call at the very time of the carry counts.
func (k *Core) calledSince(r loopRoute, at float64) bool {
	if k.Log == nil {
		return false
	}
	found := false
	k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if found || e.At < at || e.Kind != r.plugin {
			return nil
		}
		var hc struct {
			Args map[string]any `json:"args"`
		}
		if json.Unmarshal(e.Data, &hc) == nil {
			in, _ := hc.Args["intent"].(string)
			found = strings.EqualFold(strings.TrimSpace(in), r.verb)
		}
		return nil
	}, "call")
	return found
}

// spanOf: how long the deed takes to show, in seconds, for the wishes that wait on it (the longest); none waits: 0.
// false: a wish waits on it and no row of her ontology says how long.
func (k *Core) spanOf(key string, qs []string) (float64, bool) {
	if len(qs) == 0 {
		return 0, true
	}
	_, c, _ := strings.Cut(key, ",")
	spans := k.memberSpans()
	best, found := 0.0, false
	for _, q := range qs {
		word := spans[c][q]
		m, ok := k.Cfg.Spans[word]
		if !ok {
			m, ok = DefaultSpans[word]
		}
		if word == "" || !ok {
			continue
		}
		found = true
		best = max(best, m*60)
	}
	if !found {
		k.loopLog("member", map[string]any{"deed_class": key, "wishes": qs, "how": "no span: never told done"})
	}
	return best, found
}

// memberSpans: her shows_within rows (class, quality, span), as her port states them (herRows), read once.
func (k *Core) memberSpans() map[string]map[string]string {
	k.mbr.mu.Lock()
	defer k.mbr.mu.Unlock()
	if k.mbr.spans != nil {
		return k.mbr.spans
	}
	k.mbr.spans = map[string]map[string]string{}
	for _, r := range k.herRows().Row("shows_within") {
		if len(r) != 3 {
			continue
		}
		if k.mbr.spans[r[0]] == nil {
			k.mbr.spans[r[0]] = map[string]string{}
		}
		k.mbr.spans[r[0]][r[1]] = r[2]
	}
	return k.mbr.spans
}

func mapWords(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = plainWord(x)
	}
	return out
}

// memberSince: what the member answered of the deeds a question concluded (doing, asks), after seq from: the latest
// answer of each, in words for her voice. consider's result ends with it, so it speaks from the latest answer and not
// from the question's conclusions alone (rules-run-on step 4, A1: "I turned on the dehumidifier" when it was
// unreachable, its answer logged before the result returned). "" when none answered yet.
func (k *Core) memberSince(from int64, out []string) (said string, notDone bool, gone []string) {
	deeds := map[string]bool{}
	for _, a := range out {
		if n, x := atomOf(a); (n == "doing" || n == "asks") && len(x) == 2 {
			deeds[x[0]+","+x[1]] = true
		}
	}
	if len(deeds) == 0 || k.Log == nil {
		return "", false, nil
	}
	latest := map[string]map[string]any{}
	var order []string
	k.Log.Read(context.Background(), from, func(e nlog.Event) error {
		if e.Kind != "member" {
			return nil
		}
		row := map[string]any{}
		if json.Unmarshal(e.Data, &row) != nil {
			return nil
		}
		d, _ := row["deed"].(string)
		c, _ := row["class"].(string)
		if key := d + "," + c; deeds[key] {
			if latest[key] == nil {
				order = append(order, key)
			}
			latest[key] = row
		}
		return nil
	}, "ontology")
	var says []string
	for _, key := range order {
		row := latest[key]
		d, c, _ := strings.Cut(key, ",")
		deed := fmt.Sprintf("to %s the %s", plainWord(d), plainWord(c))
		how, _ := row["how"].(string)
		why, _ := row["why"].(string)
		status, _ := row["status"].(string)
		switch {
		case how == "unreachable":
			says, notDone = append(says, fmt.Sprintf("%s cannot be done here, so it was not done (%s)", deed, why)), true
			gone = append(gone, key)
		case how == "refused":
			says, notDone = append(says, deed+" was refused, so it was not done"), true
			gone = append(gone, key)
		case how == "carried: already so":
			says = append(says, deed+" was not needed: it was so already")
		case how == "carried: cannot" || strings.HasPrefix(how, "cannot"):
			says, notDone = append(says, deed+" cannot be done without the person's word: it was not done"), true
			gone = append(gone, key)
		case how == "carried" && status == "done":
			says = append(says, deed+" was done")
		case strings.HasPrefix(how, "asked"):
			says, notDone = append(says, deed+" was not done: the person is asked first"), true
		case strings.HasPrefix(how, "held"), how == "a task carries it":
			says, notDone = append(says, deed+" is not done yet"), true
		}
	}
	if len(says) == 0 {
		return "", false, nil
	}
	return " Since it was asked, what came of it: " + strings.Join(says, "; ") + ". Say only that; never that it was done " +
		"unless it says so here.", notDone, gone
}

// unsaid: her rules' sentences that announced a deed the member has answered as not to be done (gone: "D,K"; it could
// not be done here, was refused, or waits for the person's word) are taken out of what her voice is told: her rules
// said them before the answer came, and what came of it is said instead (memberSince). Her rules are as they are
// (agency's own: "I begin a dehumidifying."); only what is passed on of them changes (A1, claudia's contract).
func (k *Core) unsaid(text string, fired []ontolink.Fired, gone []string) string {
	if len(gone) == 0 {
		return text
	}
	for _, t := range k.loopNarration(fired) {
		if t.line == "" || !slices.ContainsFunc(t.produce, func(a string) bool {
			n, x := atomOf(a)
			return (n == "propose" || n == "doing") && len(x) == 2 && slices.Contains(gone, x[0]+","+x[1])
		}) {
			continue
		}
		text = strings.Replace(text, " "+t.line, "", 1)
		text = strings.Replace(text, t.line+" ", "", 1)
	}
	return text
}
