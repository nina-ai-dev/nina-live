package core

// Narration in the loop (docs/design/narration-in-the-loop.md; subject s-102d2886): what her rules concluded is said
// in their own %% sentences, the rules each question fired, in order, handed back by her link (ontolink Link.Fired)
// in the same step. Her host keeps no sentence of its own per predicate: logic to words is one sentence per fired
// rule, bound with the person's own words; her model says it in its next turn, no narrator's call.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/dagent"
	"github.com/metis-lang-dev/metis-runtime/pkg/ontolink"
)

// told is one rule a question fired, as she says it.
type told struct {
	line             string // its sentence, its slots in the person's words, how sure and whose word it rests on ("" none)
	doc              string // its sentence as it is written in its rule, its slots unbound ("" none)
	word             bool   // it consumed a person's word, not a reading
	rule             string // ground: name[K=v,…]
	q, l             string // its quality and level (Q, L), when it binds both: a line true only while Q is at L here
	link             bool   // a qui rule: it fires when a stage is quiet, the director moving on (its control flow)
	consume, produce []string
}

// loopFired: the rules a question to her director fired (Link.Fired), by the question's cause. While her loop tells
// her director, its own question's ("the world": Tell, Consider) join what her loop says; a request her link asks
// meanwhile (her own proposal carried out: another cause) does not. Told late (owed), they are kept with their cause
// for that question's Considered, which the link calls right after it (flush): it takes them only if the cause is
// its own, so a question that has none (not held) is replaced by the next, and two late questions never mix
// (nina-controller's review, part 2).
func (k *Core) loopFired(cause string, fired []ontolink.Fired) {
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	if k.loop.lifting > 0 {
		if cause == worldCause {
			k.loop.got.fired = append(k.loop.got.fired, fired...)
		}
		return
	}
	k.loop.lateFired = lateFired{cause, fired}
}

// lateFired: the rules the last question told outside her loop fired, with its cause
type lateFired struct {
	cause string
	fired []ontolink.Fired
}

// worldCause: the cause her link gives a question of the world's (ontolink Link.Tell, Consider)
const worldCause = "the world"

// takeLateFired: the rules the question told late as cause fired (taken once); another question's, none.
func (k *Core) takeLateFired(cause string) []ontolink.Fired {
	k.loop.mu.Lock()
	defer k.loop.mu.Unlock()
	l := k.loop.lateFired
	if l.cause != cause {
		return nil
	}
	k.loop.lateFired = lateFired{}
	return l.fired
}

// loopNarration: the fired rules, in order, each said once: its %% sentence bound with the person's own words for
// what it names (wordFor: called_<class>, the nameless classes' words too; a class's name in words, never with its
// underscores), and that it rests on a person's word where it consumed one not read. A rule with no sentence is kept
// (an idea's chain passes through it) with no line. Its probability (P) is not said: it is how likely that choice was
// among its tier's, not how sure she is that the sentence is true (nina-controller's review, s-102d2886).
func (k *Core) loopNarration(fired []ontolink.Fired) []told {
	if len(fired) == 0 {
		return nil
	}
	word := k.personsWords()
	seen := map[string]bool{}
	var out []told
	for _, f := range fired {
		t := told{rule: f.Rule, link: f.Kind == "link", consume: f.Consume, produce: f.Produce, doc: strings.TrimSpace(f.Doc)}
		t.word = slices.ContainsFunc(f.Consume, func(a string) bool { return word[a] })
		b := ruleBindings(f.Rule)
		if b["Q"] != "" && b["L"] != "" {
			t.q, t.l = b["Q"], b["L"]
		}
		if line := k.sayRule(f.Doc, f.Rule, f.Consume, word); line != "" {
			if !seen[line] {
				seen[line] = true
				t.line = line
			}
		}
		out = append(out, t)
	}
	return out
}

// sayRule: a rule's sentence, bound from its ground name with the person's words, and marked when what it consumed
// rests on a person's word (word: personsWords) ("" it has none). The one binding: what fired now, and a conclusion
// kept in the world (loopConclusions), are said by it.
func (k *Core) sayRule(doc, rule string, consumed []string, word map[string]bool) string {
	doc = strings.TrimSpace(doc)
	if doc == "" {
		return ""
	}
	line := strings.TrimSpace(dagent.BindLine(doc, rule, k.wordFor))
	if slices.ContainsFunc(consumed, func(a string) bool { return word[a] }) {
		line = strings.TrimRight(line, ". ") + " (on a person's word, not read)."
	}
	return line
}

// A conclusion of her rules that stands is a statement in the world, by her rules (nina-controller's review, part
// 2): its relation concluded_<the ground rule>, its value the ground rule and the atoms it consumed, its end the
// world's. The rule is kept, not its sentence: the sentence is the director's (Link.Sentence), bound when it is
// said, so a word the person gives later reaches it, and a sentence mended in its rule is mended for what stands.
// Any later question can read it. (A restart is no concern: after one, the work is repopulated and starts anew.)
const concludedRel = "concluded_"

// loopConclude: what her rules concluded, kept in the world until end.
func (k *Core) loopConclude(t told, end float64) {
	k.loopTellAs(herRules, concludedRel+t.rule, t.rule+"|"+strings.Join(t.consume, " "), end)
}

// loopConclusions: her rules' conclusions that stand, each said in its rule's sentence; one whose rule binds a
// quality and its level (Q, L) stands only while the level here is that (a level read anew that moved takes it
// back: "high because of the cooking" after it read fair, claudia 2026-12-11). Not under k.loop.mu.
func (k *Core) loopConclusions() (out []string) {
	if k.World == nil || k.gate == nil || k.gate.L.Sentence == nil {
		return nil
	}
	now := k.Cfg.Now()
	h := k.World.Home
	h.W.Lock()
	told := h.W.Tolds(now)
	h.W.Unlock()
	var word map[string]bool
	for _, s := range told {
		if s.About != Place || s.Who != herRules || !strings.HasPrefix(s.Relation, concludedRel) {
			continue
		}
		rule, cons, _ := strings.Cut(s.Value, "|")
		b := ruleBindings(rule)
		if q, l := b["Q"], b["L"]; q != "" && l != "" {
			if now := k.loopLevel(q, "here"); now != "" && now != l {
				k.loopTellAs(herRules, s.Relation, "", 0)
				continue
			}
		}
		if word == nil {
			word = k.personsWords()
		}
		if line := k.sayRule(k.gate.L.Sentence(rule), rule, strings.Fields(cons), word); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// personsWords: what stands of the place on a person's word and is not read (a level no sensor reads as it was said,
// an occurrence said to go on): the atoms a rule that consumed one rests on.
func (k *Core) personsWords() map[string]bool {
	said, _ := k.loopStanding()
	read := k.levels()
	out := map[string]bool{}
	for _, a := range said {
		if n, x := atomOf(a); n == "level_is" && len(x) == 3 && read[x[0]+","+x[1]] == x[2] {
			continue // a sensor reads it so: a reading, not only a word
		}
		out[a] = true
	}
	return out
}

// ruleBindings: a ground rule's bindings (name[K=v,…] → K: v).
func ruleBindings(rule string) map[string]string {
	out := map[string]string{}
	_, b, ok := strings.Cut(rule, "[")
	if !ok {
		return out
	}
	for _, kv := range strings.Split(strings.TrimSuffix(b, "]"), ",") {
		if key, v, ok := strings.Cut(kv, "="); ok {
			out[key] = v
		}
	}
	return out
}

// lines: the sentences said, in order.
func lines(ts []told) []string {
	var out []string
	for _, t := range ts {
		if t.line != "" {
			out = append(out, t.line)
		}
	}
	return out
}

// cone: the rows in the why-cone of the atoms, in the order fired: each row that produced one of them, and every
// earlier row that produced what a kept row consumed. What a question left is said through its cone only: the
// director's own steps (routing, its bookkeeping) left nothing of the asker's and are not in it.
func cone(ts []told, atoms ...string) []bool {
	need := map[string]bool{}
	for _, a := range atoms {
		need[a] = true
	}
	keep := make([]bool, len(ts))
	for i := len(ts) - 1; i >= 0; i-- {
		if !slices.ContainsFunc(ts[i].produce, func(a string) bool { return need[a] }) {
			continue
		}
		keep[i] = true
		for _, c := range ts[i].consume {
			need[c] = true
		}
	}
	return keep
}

// coneRows: coneLines' rows, as a keep mask.
func coneRows(ts []told, atoms ...string) []bool {
	keep := cone(ts, atoms...)
	for i, t := range ts {
		keep[i] = keep[i] && t.line != "" && (!t.link || slices.ContainsFunc(t.produce, func(a string) bool { return slices.Contains(atoms, a) }))
	}
	return keep
}

// chainRows: chainTo's rows, in order.
func chainRows(ts []told, atom string) []int {
	keep := cone(ts, atom)
	own := -1
	for i := len(ts) - 1; i >= 0 && own < 0; i-- {
		if slices.Contains(ts[i].produce, atom) {
			own = i
		}
	}
	var out []int
	for i, t := range ts {
		if keep[i] && i != own && t.line != "" && !t.link {
			out = append(out, i)
		}
	}
	return out
}

// linesOf: the sentences of these rows, in order.
func linesOf(ts []told, rows []int) []string {
	out := make([]string, 0, len(rows))
	for _, i := range rows {
		out = append(out, ts[i].line)
	}
	return out
}

// rowsWhere: the mask, with only the rows ok keeps.
func rowsWhere(mask []bool, ok func(int) bool) []bool {
	out := slices.Clone(mask)
	for i := range out {
		out[i] = out[i] && ok(i)
	}
	return out
}

// maskRows: a mask's rows, in order.
func maskRows(mask []bool) []int {
	var out []int
	for i, k := range mask {
		if k {
			out = append(out, i)
		}
	}
	return out
}

// announces: the row's rule announced a deed the member answered as not to be done (gone: "D,K"): its proposal or
// its doing (A1).
func announces(t told, gone []string) bool {
	return len(gone) > 0 && slices.ContainsFunc(t.produce, func(a string) bool {
		n, x := atomOf(a)
		return (n == "propose" || n == "doing") && len(x) == 2 && slices.Contains(gone, x[0]+","+x[1])
	})
}

// coneLines: the sentences of the cone of the atoms, in order; a qui rule's only when it left one of them itself (a
// verdict), not when it only moved the director on to its next stage ("the options are ready to price": nina-
// controller's review, s-102d2886).
func coneLines(ts []told, atoms ...string) []string {
	return linesOf(ts, maskRows(coneRows(ts, atoms...)))
}

// chainTo: an idea's reason: the sentences of the cone of its atom, the producing row's own left out (it is the idea
// itself). nil: no rule produced it.
func chainTo(ts []told, atom string) []string {
	if rows := chainRows(ts, atom); len(rows) > 0 {
		return linesOf(ts, rows)
	}
	return nil
}

// leftBy: the sentences of the rules that left one of these atoms (what a question concluded and kept).
func leftBy(ts []told, atoms []string) []told {
	var out []told
	for _, t := range ts {
		if t.line != "" && slices.ContainsFunc(t.produce, func(a string) bool { return slices.Contains(atoms, a) }) {
			out = append(out, t)
		}
	}
	return out
}

// The path, for her task's model (the maintainer, 2026-12-14): a step of her loop hands her task what her rules did
// as they did it, not retold: PATH, the rows the question fired, in order (the ground rule, what it took and what it
// left), and RULES, each rule of the path as it is written (its name and its sentence, the slots unbound). A rule is
// given once in a task: one given in an earlier step of the same task is in its context already and is not sent
// again (a pursuit's rounds fire the same few rules step after step). How to read the two is in the task runner's
// charter, with examples (app.go taskCharter). Her voice is told in sentences as before (loopConcluded): it keeps no
// step's context to look a rule up in.

// pathKeep: the rows of a question that are said (coneLines' rows): in the cone of what it left, with a sentence, a
// qui rule only when it left one of the atoms itself.
func pathKeep(ts []told, atoms ...string) []bool {
	keep := cone(ts, atoms...)
	for i, t := range ts {
		if keep[i] && (t.doc == "" || t.link && !slices.ContainsFunc(t.produce, func(a string) bool { return slices.Contains(atoms, a) })) {
			keep[i] = false
		}
	}
	return keep
}

// rowsOf: the rows that are among these (leftBy's rows), as a keep mask.
func rowsOf(ts []told, of []told) []bool {
	keep := make([]bool, len(ts))
	for i, t := range ts {
		keep[i] = t.doc != "" && slices.ContainsFunc(of, func(o told) bool { return o.rule == t.rule })
	}
	return keep
}

// shownRulesMax: how many tasks' given rules are remembered (a task that ended is forgotten by the next ones)
const shownRulesMax = 32

// loopPath: the kept rows as RULES (those not yet given to this task) and PATH. "" none kept. task "": every rule is
// given (nothing is remembered).
func (k *Core) loopPath(task string, ts []told, keep []bool) string {
	var rules, path []string
	k.loop.mu.Lock()
	shown := k.loop.given[task]
	if shown == nil && task != "" {
		if k.loop.given == nil {
			k.loop.given = map[string]map[string]bool{}
		}
		if len(k.loop.givenOrder) >= shownRulesMax {
			delete(k.loop.given, k.loop.givenOrder[0])
			k.loop.givenOrder = k.loop.givenOrder[1:]
		}
		shown = map[string]bool{}
		k.loop.given[task] = shown
		k.loop.givenOrder = append(k.loop.givenOrder, task)
	}
	given := map[string]bool{}
	for i, t := range ts {
		if i >= len(keep) || !keep[i] || t.doc == "" {
			continue
		}
		name, _, _ := strings.Cut(t.rule, "[")
		if !given[name] && !shown[name] {
			rules = append(rules, "- "+name+": "+strconv.Quote(t.doc))
		}
		given[name] = true
		row := fmt.Sprintf("%d. %s: %s -> %s", len(path)+1, t.rule, firstNonEmpty(strings.Join(t.consume, " "), "nothing"),
			firstNonEmpty(strings.Join(t.produce, " "), "nothing"))
		if t.word {
			row += "   (on a person's word, not read)"
		}
		path = append(path, row)
	}
	for name := range given {
		if shown != nil {
			shown[name] = true
		}
	}
	k.loop.mu.Unlock()
	if len(path) == 0 {
		return ""
	}
	var b strings.Builder
	if len(rules) > 0 {
		b.WriteString("RULES\n" + strings.Join(rules, "\n") + "\n")
	}
	b.WriteString("PATH\n" + strings.Join(path, "\n"))
	if words := k.pathWords(ts, keep); words != "" {
		b.WriteString("\nWORDS (the person's own, for what a binding names)\n" + words)
	}
	return b.String()
}

// pathWords: the person's own word for what a kept row binds (wordFor: called_<class>, a nameless class's too), where
// it is not the class's name: "unnamed_a = the dog barking". "" none.
func (k *Core) pathWords(ts []told, keep []bool) string {
	var out []string
	seen := map[string]bool{}
	for i, t := range ts {
		if i >= len(keep) || !keep[i] {
			continue
		}
		for _, v := range ruleBindings(t.rule) {
			if seen[v] {
				continue
			}
			seen[v] = true
			if w := k.wordFor(v); w != "" && w != v && w != plainWord(v) {
				out = append(out, v+" = "+w)
			}
		}
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}
