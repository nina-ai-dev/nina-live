// The recursion of her loop, in her host (nina-narratives ontology/pursuit, LOOP.md).
//
// A pursuit is the first input and nothing else: a wish (a level wanted here) or a question (why is it so). Its body
// is her agent loop: one of her tasks (pi-core, her task model) looks, tries or asks, and each of its steps is a round;
// so is a thing a person says that bears on it, and a level read anew. Her rules alone learn nothing new: the body is
// where new input comes from. After each round her rules say what becomes of it (go on, satisfied, given up: spent or
// stuck, or waiting for a person), and that verdict is steered into the task before its next request. The rules'
// budget is the task's limit, not the runner's flat count of turns.
//
// The state is the semantic world's (her director keeps nothing between beats): statements about the place by "her
// rules": pursuit(aim,quality): level, budget(…): left, patience(…): left, awaits(…), asker(…), serves(quality).
// Her rules never see a number: left is a word (zero … eight), as a level is.
//
// Consent inside the loop: the first input is a yes to the end, never to the means. A task her rules started reads
// only (tasks.WithReading, the force of a question); what her rules propose in a beat goes the way every idea of hers
// goes (a mild deed done, a lasting one asked with the card); a person asked is neither progress nor a wasted round.
//
// NOT VALIDATED on a live turn (2026-12-11): written to the accepted design, compiled, its rules traced; the tests
// are claudia's.
package core

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"

	"github.com/nina-ai-dev/nina-live/strain"
	"github.com/nina-ai-dev/nina-live/tasks"
)

const (
	herRules       = "her rules"
	herModel       = "her model"
	pursuitStands  = endStands
	supposedStands = 6 * 3600.0
	calledStands   = 6 * 3600.0
	shiftStands    = 24 * 3600.0
	awaitStands    = 150.0
)

// pursuit: one open pursuit, as the world holds it.
type pursuit struct {
	aim, q, l        string
	budget, patience string
	asker            string // person, or rules
	awaits           bool
}

func (p pursuit) args() string { return p.aim + "," + p.q + "," + p.l }

// pursuitRun: a task of hers that is a pursuit's body, and what stood at its last round (a round's gain is what
// changed since).
type pursuitRun struct {
	aim, q, l          string
	level              string
	told, acted, asked int
	closing            bool
}

var leftN = map[string]int{"zero": 0, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8}

// placeSaid: what stands of the place under that relation ("" nothing).
// The keys her host tells her pursuits' state under (s-30d5fdc4, the last of X2's kind): terms, never words joined
// with "_" and cut apart again: pursuit(A,Q) its level, budget(A,Q) and patience(A,Q) what is left, awaits(A,Q),
// asker(A,Q), serves(Q) the wish's quality a question serves. A store with the old keys is moved once (toldkeys.go).
const (
	keyPursuit  = "pursuit"
	keyBudget   = "budget"
	keyPatience = "patience"
	keyAwaits   = "awaits"
	keyAsker    = "asker"
	keyServes   = "serves"
)

// pursuitKinds: the keys a pursuit's end takes back.
var pursuitKinds = [...]string{keyPursuit, keyBudget, keyPatience, keyAwaits, keyAsker}

// pursuitRel: the key of a pursuit's statement of that kind.
func pursuitRel(kind string, args ...string) string {
	return dagent.Term{Pred: kind, Args: args}.String()
}

func (k *Core) placeSaid(relation string) string {
	if k.World == nil {
		return ""
	}
	now := k.Cfg.Now()
	h := k.World.Dom
	h.World().Lock()
	defer h.World().Unlock()
	for _, s := range h.World().Tolds(now) {
		if s.About == Place && s.Relation == relation {
			return s.Value
		}
	}
	return ""
}

// wordFor: the person's own word for it when they gave one (called_<class>), else the class's.
func (k *Core) wordFor(x string) string {
	if w := k.placeSaid("called_" + x); w != "" {
		return strings.TrimPrefix(w, "the ") // her sentences bring their own article
	}
	return plainWord(x)
}

// unnamed: the nameless member that stands for these words (a closed type holds a few free ones): the one already
// bound to them, else, when it may be made, a free one, bound for as long as the words stand ("" none).
func (k *Core) unnamed(v *loopVocab, who, words string, make bool) string {
	words = strings.TrimSpace(words)
	if words == "" {
		return ""
	}
	free := ""
	for _, c := range v.os {
		if !v.nameless[c] {
			continue
		}
		switch w := k.placeSaid("called_" + c); {
		case wordsMeet(w, words): // "the dog" is the "dog barking" said before (claudia, 2026-12-11: a second member, no cause)
			return c
		case w == "" && free == "":
			free = c
		}
	}
	if free != "" && make {
		k.loopTellAs(who, "called_"+free, words, calledStands)
		k.loopLog("unnamed", map[string]any{"member": free, "words": words, "who": who})
		return free
	}
	return ""
}

// wordsMeet: two namings of one nameless occurrence: the same words, or every word of one in the other ("the dog",
// "the dog barking"), articles and the like aside.
func wordsMeet(a, b string) bool {
	if strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) {
		return a != ""
	}
	words := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			switch w {
			case "a", "an", "the", "some", "this", "that", "my", "our", "their", "his", "her", "its", "of":
				continue
			}
			out[w] = true
		}
		return out
	}
	x, y := words(a), words(b)
	if len(x) == 0 || len(y) == 0 {
		return false
	}
	if len(x) > len(y) {
		x, y = y, x
	}
	for w := range x {
		if !y[w] {
			return false
		}
	}
	return true
}

// pursuits: what she pursues now, read from the world (under rules.keep: from what her director keeps, member.go).
func (k *Core) pursuits() []pursuit {
	if k.member() {
		return k.memberHeld().pursuits
	}
	if k.World == nil {
		return nil
	}
	now := k.Cfg.Now()
	h := k.World.Dom
	h.World().Lock()
	told := h.World().Tolds(now)
	h.World().Unlock()
	by := map[string]*pursuit{}
	var order []string
	get := func(aim, q string) *pursuit {
		x := aim + "," + q
		if by[x] == nil {
			by[x] = &pursuit{aim: aim, q: q}
			order = append(order, x)
		}
		return by[x]
	}
	for _, s := range told {
		if s.About != Place || s.Value == "" {
			continue
		}
		t, ok := dagent.ParseTerm(s.Relation)
		if !ok || len(t.Args) != 2 {
			continue
		}
		switch t.Pred {
		case keyPursuit:
			get(t.Args[0], t.Args[1]).l = s.Value
		case keyBudget:
			get(t.Args[0], t.Args[1]).budget = s.Value
		case keyPatience:
			get(t.Args[0], t.Args[1]).patience = s.Value
		case keyAsker:
			get(t.Args[0], t.Args[1]).asker = s.Value
		case keyAwaits:
			get(t.Args[0], t.Args[1]).awaits = true
		}
	}
	sort.Strings(order)
	var out []pursuit
	for _, x := range order {
		if p := by[x]; p.l != "" {
			out = append(out, *p)
		}
	}
	return out
}

func (k *Core) pursuitOf(aim, q string) (pursuit, bool) {
	for _, p := range k.pursuits() {
		if p.aim == aim && p.q == q {
			return p, true
		}
	}
	return pursuit{}, false
}

// pursuitAtoms: what stands of her pursuits, as her rules read it in every beat of the loop (inert but for the base
// case: a wish read as wanted, a question a cause is found for).
func (k *Core) pursuitAtoms() []string {
	if k.member() { // her director keeps them: told again, they would be counted twice
		return nil
	}
	var atoms []string
	for _, p := range k.pursuits() {
		a := p.args()
		atoms = append(atoms, "pursuing("+a+")")
		if p.budget != "" {
			atoms = append(atoms, "budget("+a+","+p.budget+")")
		}
		if p.patience != "" {
			atoms = append(atoms, "patience("+a+","+p.patience+")")
		}
	}
	return k.knownOnly(atoms)
}

// pursuitKeep: what a beat concluded of her pursuits, kept in the world: one taken up (its budget and patience, and
// for a question its body: one of her tasks looks), what is left after a round, one that ended, one that waits.
func (k *Core) pursuitKeep(out []string) {
	if k.member() {
		k.memberKeep(out)
		return
	}
	type upd struct{ budget, patience string }
	ups := map[string]*upd{}
	up := func(x []string) *upd {
		a := strings.Join(x[:3], ",")
		if ups[a] == nil {
			ups[a] = &upd{}
		}
		return ups[a]
	}
	ended := map[string]bool{}
	for _, a := range out {
		switch n, x := atomOf(a); {
		// one token each, counted in place (ontology/pursuit normalised, 2026-12-14: budget_now and patience_now are
		// gone): what a beat leaves of them is what is left, and a beat that changed neither leaves them as told
		case n == "budget" && len(x) == 4:
			up(x).budget = x[3]
		case n == "patience" && len(x) == 4:
			up(x).patience = x[3]
		case n == "satisfied" && len(x) == 3:
			ended[strings.Join(x, ",")] = true
			k.pursuitEnd(x[0], x[1], x[2], "satisfied")
		case n == "given_up" && len(x) == 4:
			ended[strings.Join(x[:3], ",")] = true
			k.pursuitEnd(x[0], x[1], x[2], x[3])
		case n == "awaits" && len(x) == 3:
			k.loopTellAs(herRules, pursuitRel(keyAwaits, x[0], x[1]), x[2], awaitStands)
		case n == "serves" && len(x) == 4:
			k.loopTellAs(herRules, pursuitRel(keyServes, x[0]), x[2], pursuitStands)
		}
	}
	var keys []string
	for a := range ups {
		keys = append(keys, a)
	}
	sort.Strings(keys)
	for _, a := range keys {
		u, x := ups[a], strings.Split(a, ",")
		if ended[a] || len(x) != 3 {
			continue
		}
		was, stood := k.pursuitOf(x[0], x[1])
		stood = stood && was.l == x[2]
		// only what changed is told the world (a beat that left them as told writes nothing)
		if u.budget != "" && !(stood && u.budget == was.budget) {
			k.loopTellAs(herRules, pursuitRel(keyBudget, x[0], x[1]), u.budget, pursuitStands)
		}
		if u.patience != "" && !(stood && u.patience == was.patience) {
			k.loopTellAs(herRules, pursuitRel(keyPatience, x[0], x[1]), u.patience, pursuitStands)
		}
		if stood {
			continue
		}
		k.loopTellAs(herRules, pursuitRel(keyPursuit, x[0], x[1]), x[2], pursuitStands)
		k.loopLog("pursuit", map[string]any{"aim": x[0], "quality": x[1], "level": x[2], "how": "taken up", "budget": u.budget, "patience": u.patience})
		switch x[0] {
		case "question": // its body: her agent loop, reading only
			go k.loopSearch(x[1], x[2])
		case "wish": // its body: her agent loop, acting as herself (pursueAct)
			go k.pursueAct(x[1], x[2])
		}
	}
}

// pursuitEnd: a pursuit ended (satisfied; given up: spent, stuck; moot). Its statements are taken back, her context
// says what came of it, and a wish given up is said to the person who wished it. A question that served a wish gives
// the wish a round: it learned something.
func (k *Core) pursuitEnd(aim, q, l, how string) {
	p, stood := k.pursuitOf(aim, q)
	for _, kind := range pursuitKinds {
		k.loopTellAs(herRules, pursuitRel(kind, aim, q), "", 0)
	}
	if !stood {
		return
	}
	k.pursuitEnded(p, l, how)
}

// pursuitEnded: what a pursuit that ended leaves her: her log's row, her context's line, and for a wish given up its
// news to the person.
func (k *Core) pursuitEnded(p pursuit, l, how string) {
	aim, q := p.aim, p.q
	k.loopLog("pursuit", map[string]any{"aim": aim, "quality": q, "level": l, "how": how, "budget": p.budget, "patience": p.patience, "asker": p.asker})
	why := map[string]string{"spent": "what it was worth is spent", "stuck": "nothing more brought it nearer"}[how]
	words := ""
	switch {
	case aim == "wish" && how == "satisfied":
		k.loopTell("wanted_"+q, "", 0)
		words = fmt.Sprintf("the %s is %s here now, as it was wanted", plainWord(q), l)
	case aim == "wish":
		k.loopTell("wanted_"+q, "", 0)
		words = fmt.Sprintf("you stopped trying to get the %s %s here (%s): say so plainly, with what you know", plainWord(q), l, why)
		// said once, as news: giving up is no idea to offer and nothing waits for a yes (localhost, 2026-12-11: it was
		// an open idea, "offer, do on a yes", in her context)
		go k.loopSayNews(aim+","+q, fmt.Sprintf("I am not getting further with the %s (%s): I stop here. It is %s here now",
			plainWord(q), why, firstNonEmpty(k.loopLevel(q, k.herVals().here), "not known")), "her rules gave the wish up: "+how)
	case how == "satisfied":
		words = fmt.Sprintf("why the %s is %s here is known now", plainWord(q), l)
		k.loop.mu.Lock()
		k.dropStuck(q)
		k.loop.mu.Unlock()
		if wq := k.placeSaid(pursuitRel(keyServes, q)); wq != "" {
			k.loopTellAs(herRules, pursuitRel(keyServes, q), "", 0)
			if w, ok := k.pursuitOf("wish", wq); ok {
				go k.pursuitRound("wish", w.q, w.l, "learned")
			}
		}
	case how == "moot":
		return
	default:
		words = fmt.Sprintf("you looked into why the %s is %s here and stopped (%s): nothing you could read explains it", plainWord(q), l, why)
	}
	k.loop.mu.Lock()
	if k.loop.holds == nil {
		k.loop.holds = map[string]float64{}
	}
	k.loop.holds[words] = k.Cfg.Now() + holdStands
	if aim == "question" && how != "satisfied" { // stopped: true while the level is, and until a cause is known
		if k.loop.holdOn == nil {
			k.loop.holdOn = map[string]string{}
		}
		if k.loop.stuck == nil {
			k.loop.stuck = map[string]string{}
		}
		k.loop.holdOn[words] = q + "," + l
		k.loop.stuck[q] = words
	}
	k.loop.mu.Unlock()
}

// pursue: a question her rules could not answer is taken up as a pursuit (asker: person, or rules when nobody asked).
// Her rules grant its budget; taken up, one of her tasks looks (pursuitKeep). An ontology without pursuits: as
// before, one search when nobody is there to say.
func (k *Core) pursue(aim, q, l, asker string) {
	g := k.gate
	if g == nil {
		return
	}
	if p, ok := k.pursuitOf(aim, q); ok && p.l == l {
		return
	}
	atoms := k.knownOnly([]string{"pursue(" + aim + "," + q + "," + l + ")"})
	if len(atoms) == 0 {
		if aim == "question" && asker == "rules" {
			k.loopSearch(q, l)
		}
		return
	}
	k.loopTellAs(herRules, pursuitRel(keyAsker, aim, q), asker, pursuitStands)
	if _, _, err := k.loopTold(g, false, nil, atoms...); err != nil {
		k.loopLog("pursuit", map[string]any{"aim": aim, "quality": q, "level": l, "error": err.Error()})
	}
}

// pursueWish: what a person wants here is taken up. helped: her rules' own step already knew a cause or had an idea;
// when it did not, why it is as it is must be known first: a question of its own, paid from the wish's budget.
func (k *Core) pursueWish(q, l, cur string, helped bool) {
	g := k.gate
	if g == nil || cur == l {
		return
	}
	var atoms []string
	if p, ok := k.pursuitOf("wish", q); !ok || p.l != l {
		atoms = append(atoms, "pursue(wish,"+q+","+l+")")
	}
	// taken up already, by her rules from what was said (a relative word's toward, wanted_): still the person's, and
	// its question still to be raised (localhost, 2026-12-11: "I would like it warmer" took up a wish of eight with no
	// question and no asker). Told in a later beat, her rules raise it from the budget the world keeps
	// (nina-narratives ontology/pursuit raise_question_later)
	if _, asked := k.pursuitOf("question", q); !asked && !helped && cur != "" && cur != k.herVals().fair {
		atoms = append(atoms, fmt.Sprintf("raise(%s,%s,%s,%s)", q, cur, q, l))
		k.loopTellAs(herRules, pursuitRel(keyAsker, "question", q), "person", pursuitStands) // the wish's asker is its question's too
	}
	k.loopTellAs(herRules, pursuitRel(keyAsker, "wish", q), "person", pursuitStands)
	if atoms = k.knownOnly(atoms); len(atoms) == 0 {
		return
	}
	if _, _, err := k.loopTold(g, false, nil, atoms...); err != nil {
		k.loopLog("pursuit", map[string]any{"aim": "wish", "quality": q, "level": l, "error": err.Error()})
	}
}

// pursuitEdge: a level read anew here is a round of the wish for that quality (what it brought is in the level her
// rules read in the same beat: as wanted, the base case).
func (k *Core) pursuitEdge(q string) []string {
	if k.member() { // the member counts its own rounds: the world's answer to a deed out for it (world_round)
		return nil
	}
	p, ok := k.pursuitOf("wish", q)
	if !ok || p.budget == "" {
		return nil
	}
	if k.servedWish(q) && k.loopLevel(q, k.herVals().here) != p.l { // its question is its round now: it paid for it (claudia's
		return nil // pass 2: each step of the question took one from the wish too); a reading as wished still counts
	}
	return []string{"round(" + p.args() + ")"}
}

// servedWish: a question her rules raised for the wish for q is open (serves_<question>: the wish's quality).
func (k *Core) servedWish(q string) bool {
	if k.member() {
		for _, w := range k.memberHeld().serves {
			if w == q {
				return true
			}
		}
		return false
	}
	for _, p := range k.pursuits() {
		if p.aim == "question" && k.placeSaid(pursuitRel(keyServes, p.q)) == q {
			return true
		}
	}
	return false
}

// pursuitSaid: a thing a person says of the place is a round of every pursuit that no task of hers is the body of
// now: something was learned.
func (k *Core) pursuitSaid() []string {
	k.loop.mu.Lock()
	busy := map[string]bool{}
	for _, r := range k.loop.running {
		busy[r.aim+","+r.q] = true
	}
	k.loop.mu.Unlock()
	var atoms []string
	for _, p := range k.pursuits() {
		if busy[p.aim+","+p.q] || p.budget == "" || p.aim == "wish" && k.servedWish(p.q) {
			continue // a wish whose question is open learns through it (pursuitEnd: its round "learned")
		}
		atoms = append(atoms, "round("+p.args()+")", "gained("+p.args()+",learned)")
	}
	return atoms
}

// pursuitRound: her rules are told one round of a pursuit and what it brought ("" nothing; learned, moved, acted,
// asked) → their verdict: satisfied, spent, stuck, awaits, go_on (less: it brought nothing, a patience is gone),
// gone (it stands no longer), owed (they could not be asked); and the budget left.
func (k *Core) pursuitRound(aim, q, l, gain string) (verdict, left string, less bool) {
	verdict, left, less, _ = k.pursuitRoundSaid(aim, q, l, gain, "")
	return verdict, left, less
}

// pursuitRoundSaid: pursuitRound, and the verdict in her rules' own sentences: those of the rules that left something
// of this pursuit's (its verdict, its budget, its patience) in the round (docs/design/narration-in-the-loop.md).
// task: the task that is the pursuit's body is told the round as its path, each rule once (loopPath); "": in sentences.
func (k *Core) pursuitRoundSaid(aim, q, l, gain, task string) (verdict, left string, less bool, said string) {
	g := k.gate
	before, ok := k.pursuitOf(aim, q)
	if g == nil || !ok || before.l != l {
		return "gone", "", false, ""
	}
	a := before.args()
	atoms := []string{"round(" + a + ")"}
	if gain != "" {
		atoms = append(atoms, "gained("+a+","+gain+")")
	}
	if atoms = k.knownOnly(atoms); len(atoms) == 0 {
		return "gone", "", false, ""
	}
	// a round is told without carrying: what her rules propose is done in the beats that say what is so (lift, a level
	// read), where it is rendered and said
	out, got, err := k.loopTold(g, false, nil, atoms...)
	if err != nil || out == nil {
		return "owed", before.budget, false, ""
	}
	var mine []string // what the round left of this pursuit's: the atoms whose first arguments are its own
	for _, o := range out {
		if _, x := atomOf(o); len(x) >= 3 && strings.Join(x[:3], ",") == a {
			mine = append(mine, o)
		}
	}
	ts := k.loopNarration(got.fired)
	by := leftBy(ts, mine)
	said = strings.Join(lines(by), " ")
	sentences := said // her log keeps the round in sentences either way
	verdict, left = "go_on", before.budget
	pat := ""
	for _, o := range out {
		n, x := atomOf(o)
		if len(x) < 3 || strings.Join(x[:3], ",") != a {
			continue
		}
		switch n {
		case "satisfied":
			verdict = "satisfied"
		case "given_up":
			if len(x) == 4 {
				verdict = x[3]
			}
		case "awaits":
			verdict = "awaits"
		case "budget":
			left = x[3]
		case "patience":
			pat = x[3]
		}
	}
	less = verdict == "go_on" && pat != "" && leftN[pat] < leftN[before.patience]
	if task != "" {
		if path := k.loopPath(task, ts, rowsOf(ts, by)); path != "" {
			said = path
		}
	}
	k.loopLog("round", map[string]any{"aim": aim, "quality": q, "level": l, "gain": gain, "verdict": verdict, "left": left, "patience": pat, "said": sentences})
	return verdict, left, less, said
}

// taskRound is the task runner's hook after each step of a task (tasks.Config.Round): a task that is a pursuit's body
// has the step told to her rules as a round, and hears their verdict before its next request. What the step brought
// is what crossed into the world since the last round: the level moved, she did a deed, something was told (consider:
// a finding that is not told to her rules is no progress), a person was asked. Ended by the rules, the task is told
// to close with one line, and is stopped at its next step if it goes on.
func (k *Core) taskRound(task string, turn int) (words string, stop, mine bool) {
	k.loop.mu.Lock()
	run := k.loop.running[task]
	var told, acted, asked int
	if run != nil {
		told, acted, asked = k.loop.toldN, k.loop.actedN, k.loop.askedN
	}
	k.loop.mu.Unlock()
	if run == nil {
		return "", false, false
	}
	if run.closing {
		return "", true, true
	}
	gain, level := "", k.loopLevel(run.q, k.herVals().here)
	switch {
	case level != run.level:
		gain = "moved"
	case acted > run.acted:
		gain = "acted"
	case told > run.told:
		gain = "learned"
	case asked > run.asked:
		gain = "asked"
	}
	run.level, run.told, run.acted, run.asked = level, told, acted, asked
	verdict, left, less, said := k.pursuitRoundSaid(run.aim, run.q, run.l, gain, task)
	n := leftN[left]
	// why: her rules' own sentences for the verdict (pursuit.llp: explained, stuck, spent, asked_a_person, …); what
	// follows is what her host asks of the task, never a reason of its own
	why := ""
	if strings.HasPrefix(said, "RULES\n") || strings.HasPrefix(said, "PATH\n") { // the path (loopPath): read as the charter says
		why = "Your home's rules on your last step:\n" + said + "\n"
	} else if said != "" {
		why = "Your home's rules: " + said + " "
	}
	switch verdict {
	case "satisfied", "gone":
		run.closing = true
		return why + "This is settled now. End here with one line: what you found.", false, true
	case "spent", "stuck":
		run.closing = true
		return why + "Your home's rules stop this here. Call nothing more: end with one line, what you found or that nothing explains it.", false, true
	case "awaits":
		return why + "A person was asked, and their answer is awaited. Do not ask again and do not tell them to do it " +
			"themselves; go on only with what does not depend on it.", false, true
	case "owed":
		return "", false, true
	}
	if less {
		return why + fmt.Sprintf("A finding counts when you tell it with consider. Try another way: %d step(s) left, and they "+
			"stop sooner if the next bring nothing either.", n), false, true
	}
	return why + fmt.Sprintf("%d step(s) left for this.", n), false, true
}

// herOwnTask: a task's calls are her own ideas (the home's tools ask as FromHerTask: her agency's nina).
type herOwnTask struct{}

// pursueAct: a wish's body, one of her tasks that acts as herself (the maintainer, 2026-12-11: a wish gets an acting
// task; its deeds are judged as her ideas). Her agency decides each call: a mild deed is done; a lasting one is held
// and the person is asked with the card (askRules; the round awaits them); a deed barred to her is refused. Like her
// search it is given only the tools her rules are asked about (tasks.WithReading), and her rules' verdict steers each
// step (taskRound). One acting task per wish.
func (k *Core) pursueAct(q, l string) {
	if k.Tasks == nil {
		return
	}
	if k.pursuitWaits("wish", q, l) {
		return
	}
	k.loop.mu.Lock()
	for _, run := range k.loop.running {
		if run.aim == "wish" && run.q == q && !run.closing {
			k.loop.mu.Unlock()
			return
		}
	}
	k.loop.mu.Unlock()
	cur := firstNonEmpty(k.loopLevel(q, k.herVals().here), "not known")
	// her planner's way, in the goal: the first step can act (localhost, 2026-12-14: told to "ask the rules first: plan,
	// or consider with what=wanted", its first call was refused and its second, plan, brought nothing new: its patience
	// was at zero before the first deed)
	way := "Ask the rules what would help when you see no way: plan. "
	if w := k.loopPlan(q, l, false); w != "" {
		way = "Your rules' planner looked ahead already. " + w + " Take that way first; ask the rules again (plan) only when it does not work. "
	}
	goal := fmt.Sprintf("A person wants the %s %s here; it is %s now. Bring it there with the home's tools. Each call you make "+
		"is your own idea, and the home's rules judge it: what is easily taken back is done; what would last is put to the "+
		"person on their screens (say so in one line, do not call it again, and go on only with what does not depend on "+
		"it); what is not yours to do is refused (leave it). %sTell the rules what you find with consider (what=is, going "+
		"or coming; what is wanted is the person's to say, not yours). Change nothing else, show nothing, send nothing. "+
		"They count your steps and say after each what is left: a step that changes or finds nothing is lost. End with "+
		"one line: what you did, and how the %s is now, only as a reading says it.",
		plainWord(q), l, cur, way, plainWord(q))
	ctx := tasks.WithReading(context.WithValue(context.Background(), herOwnTask{}, true))
	t := k.Tasks.DelegateContext(ctx, goal, tasks.Quiet)
	k.pursuitBody(t.ID, "wish", q, l, t.Done)
	k.loopLog("act", map[string]any{"quality": q, "level": l, "task": t.ID})
	go func() {
		<-t.Done
		d := map[string]any{"quality": q, "level": l, "task": t.ID, "result": t.Result, "turns": t.Turns, "calls": t.Calls}
		if t.Err != nil {
			d["error"] = t.Err.Error()
		}
		k.loopLog("acted", d)
		k.pursuitFailed("wish", q, l, t.Err)
		k.pursuitActed(q, l, t)
	}()
}

// pursuitBody: the task that is a pursuit's body, from its start to its end.
func (k *Core) pursuitBody(task, aim, q, l string, done <-chan struct{}) {
	level := k.loopLevel(q, k.herVals().here)
	k.loop.mu.Lock()
	if k.loop.running == nil {
		k.loop.running = map[string]*pursuitRun{}
	}
	k.loop.running[task] = &pursuitRun{aim: aim, q: q, l: l, level: level, told: k.loop.toldN, acted: k.loop.actedN, asked: k.loop.askedN}
	k.loop.mu.Unlock()
	go func() {
		<-done
		k.loop.mu.Lock()
		delete(k.loop.running, task)
		k.loop.mu.Unlock()
	}()
}

// supposedRel: the relation, told of the place, of her model's judgement of a class's quality (its value: the level).
func supposedRel(c, q string) string {
	return dagent.Term{Pred: "supposed", Args: []string{c, q}}.String()
}

// supposedAtom: her model's judgement that stands (supposed(C,Q): L), as her rules read it, supposed(C,Q,L).
func supposedAtom(relation, value string) (string, bool) {
	t, ok := dagent.ParseTerm(relation)
	if !ok || t.Pred != "supposed" || len(t.Args) != 2 {
		return "", false
	}
	return dagent.Term{Pred: "supposed", Args: append(t.Args, value)}.String(), true
}

// Suspend, don't spend (design/ontology/sensing-and-query.md; the user, 2026-12-11: "imagine that network is down,
// but rules and automation still have to fire"). A pursuit's body is one of her tasks, and a task needs her model.
// With the model out of reach (her strain: offline, busy or tired, core/strain.go) the body is not started: the
// pursuit stands as her rules took it up, its budget and patience as they were, nothing "stuck" or "spent" for want of
// a model. Her rules, the world and the home's own automation go on meanwhile; they need no model. When the model is
// back (a success after the strain) the waiting bodies start; while it is not, one is tried again every suspendRetry,
// the try itself being the probe.

// suspendRetry: how long a suspended body waits before it is tried again with no news of the model.
var suspendRetry = 5 * time.Minute

// modelDown: her tasks' model is out of reach now (strained: "mind" is her tasks' source, app/app.go).
func (k *Core) modelDown() bool {
	k.strainMu.Lock()
	defer k.strainMu.Unlock()
	return k.strained["mind"]
}

// pursuitWaits: the body of the pursuit waits for the model (and is kept to start when it is back): true when it does.
func (k *Core) pursuitWaits(aim, q, l string) bool {
	if !k.modelDown() {
		return false
	}
	k.pursuitSuspend(aim, q, l, "her model is out of reach")
	return true
}

// pursuitFailed: a body that ended for want of its model is suspended like one never started.
func (k *Core) pursuitFailed(aim, q, l string, err error) {
	if err == nil || strain.Kind(err.Error()) == "" {
		return
	}
	k.loop.mu.Lock()
	if aim == "question" {
		k.loop.searched = 0 // the search that failed is no search: the next may start as soon as the model is back
	}
	k.loop.mu.Unlock()
	k.pursuitSuspend(aim, q, l, strain.Gist(err.Error()))
}

func (k *Core) pursuitSuspend(aim, q, l, why string) {
	key := aim + "," + q
	k.loop.mu.Lock()
	if k.loop.suspended == nil {
		k.loop.suspended = map[string]string{}
	}
	_, was := k.loop.suspended[key]
	k.loop.suspended[key] = l
	k.loop.mu.Unlock()
	if was {
		return
	}
	k.loopLog("pursuit", map[string]any{"aim": aim, "quality": q, "level": l, "how": "suspended", "why": why})
	k.loop.mu.Lock()
	if k.loop.retry == nil { // one retry for all that wait (the review, 2026-12-11: a timer each multiplied)
		k.loop.retry = time.AfterFunc(suspendRetry, func() {
			k.loop.mu.Lock()
			k.loop.retry = nil
			k.loop.mu.Unlock()
			k.pursuitResume()
		})
	}
	k.loop.mu.Unlock()
}

// pursuitResume: the suspended bodies whose pursuits still stand, started (each checks the model again, and waits
// again if it is still out of reach).
func (k *Core) pursuitResume() {
	k.loop.mu.Lock()
	if k.loop.resuming { // single-flight: the retry and her model's return may both call it
		k.loop.mu.Unlock()
		return
	}
	k.loop.resuming = true
	defer func() { k.loop.mu.Lock(); k.loop.resuming = false; k.loop.mu.Unlock() }()
	waiting := k.loop.suspended
	k.loop.suspended = nil
	busy := map[string]bool{}
	for _, run := range k.loop.running {
		if !run.closing {
			busy[run.aim+","+run.q] = true
		}
	}
	k.loop.mu.Unlock()
	for key, l := range waiting {
		aim, q, _ := strings.Cut(key, ",")
		if p, ok := k.pursuitOf(aim, q); !ok || p.l != l || busy[key] {
			continue // ended meanwhile (a reading reached it, a person said enough), or a body runs
		}
		k.loopLog("pursuit", map[string]any{"aim": aim, "quality": q, "level": l, "how": "resumed"})
		switch aim {
		case "question":
			go k.loopSearch(q, l)
		case "wish":
			if k.member() && l == k.herVals().fair { // the unit's own: its ways are her rules', no task acts on it
				continue
			}
			go k.pursueAct(q, l)
		}
	}
}

// pursuitsAtStart: the pursuits that stand in her world from before (a restart keeps them: they are world statements)
// get their bodies again; what waited for her model before the restart is not remembered, so each is tried, and waits
// again if the model is still out of reach.
func (k *Core) pursuitsAtStart() {
	standing := k.pursuits() // read before her loop's lock (the world's own lock is taken inside)
	k.loop.mu.Lock()
	if k.loop.suspended == nil {
		k.loop.suspended = map[string]string{}
	}
	for _, p := range standing {
		if p.budget != "" && p.l != "" {
			k.loop.suspended[p.aim+","+p.q] = p.l
		}
	}
	k.loop.mu.Unlock()
	k.pursuitResume()
}

// pursuitActed: a wish's acting task ended. What came of it reaches the person who wished it, as news (now, or kept
// while quiet is asked or nobody is there: loopSayNews' rule): the task ran quiet, and nobody was told the light was
// switched on (localhost, 2026-12-14). A wish still open then is one whose level no reading shows as wished (no light
// sensor): the person is asked whether it is right now, and her rules are told a round that asked (pursuit.llp
// asked_a_person: it awaits them; their "that is enough" ends it: enough). Left open and unasked, it took a round
// from whatever was said next and was given up later as "I am not getting further with the light".
func (k *Core) pursuitActed(q, l string, t *tasks.Task) {
	result := strings.TrimSpace(t.Result)
	if t.Err != nil || result == "" {
		return
	}
	p, open := k.pursuitOf("wish", q)
	open = open && p.l == l
	words := "your task for the " + plainWord(q) + " ended: " + strings.TrimRight(result, ". ")
	if t.Calls == 0 { // no call went out, so nothing was done, whatever its answer says (localhost, 2026-12-15: a local
		// model wrote its calls as text, none was made, and "I turned on the kitchen ventilation" reached the person)
		words = "your task for the " + plainWord(q) + " ended with nothing done: none of its calls went out"
	}
	if open {
		words += fmt.Sprintf(". No reading here shows the %s as %s yet: after telling them, ask whether it is right for them now "+
			"(their yes is consider with direction=enough)", plainWord(q), l)
	}
	note := "Your home's rules tell you what became of a wish (" + plainWord(q) + " " + l + "): " + words + ". Tell the person in " +
		"one sentence what was done; say how it is now only as a reading says it."
	if k.newsHeld() {
		k.keepNote("news wish,"+q, note)
	} else {
		k.View.Say("rules", "info", note)
	}
	k.loopLog("said", map[string]any{"kind": "acted", "quality": q, "level": l, "open": open, "held": k.newsHeld()})
	if open {
		k.pursuitRound("wish", q, l, "asked")
	}
}
