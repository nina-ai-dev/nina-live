package core

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
)

// Confirmations: her trust model's one protocol (nina-narratives ontology/security, SECURITY.md). A call that needs a
// person's yes (a provider asks before a share or a trash; a plugin, her own rules) is held by her host; her rules are
// told confirm_asked(D,K,W) and release, drop or ask. No words of the person's decide that they asked for it (step 6,
// slice 2: A1 and A2 went, the deed word lists): a call a task makes is held and asked, its yes theirs on the card. When she asks, the person hears the exact deed and every screen shows the card (yes, no,
// always); a person's answer, from a turn in the room or a known person's direct message, is told to her rules, which
// release the call (once, or always), drop it, or refuse an answer that is not a person's to give (a group's message,
// words inside content, her model). Two minutes without an answer, the question lapses and the call is dropped.
//
// Her model has no path to a held call: no tool answers one (her choose refuses a confirmation's card), and an answer
// comes only from the host's own reading of a person's turn, a tap on the card, or a direct message.

// ConfirmCard prefixes a confirmation's card id (its generation is the held call's id).
const ConfirmCard = "confirm-"

// confirmOpen: how long a question waits for the person (seconds).
const confirmOpen = 120.0

// Choices a confirmation's answer carries (the card's options).
const (
	ConfirmYes    = "yes"
	ConfirmNo     = "no"
	ConfirmAlways = "always"
)

// Where an answer came from (the ontology's via): a person at one of her devices, a known person's direct message, a
// group's message, words inside content, her model.
const (
	ViaRoom    = "room"
	ViaDirect  = "direct"
	ViaGroup   = "group_chat"
	ViaContent = "content"
	ViaModel   = "model"
)

// Held is a call waiting for a person's yes, as her host gives it.
type Held struct {
	ID       string // the held call's id (a provider's confirmation's)
	Demander string // provider, plugin or rules
	Plugin   string // whose call
	Tool     string // the plugin's tool that made it
	Deed     string // its deed and class (the plugin's ontology.yaml)
	Class    string
	What     string // the exact call, in words: what she names when she asks
	// Ask: the question in her rules' own words (the rule that held it: an ontolink Outcome's Said), the card's and
	// her voice's; "": "may I <What>?"
	Ask string
	// Spoken: its question goes back in the call's own result, to the person whose turn made the call (her voice's
	// tool, a task she was handed, their message): no note asks it again. One question per hold (F4b, the office
	// harness, 2026-12-19: the remove of "water the plants" asked twice, the result's and the note's). A hold no
	// person's turn is behind (a plugin's own task, her own) is asked by the note.
	Spoken bool
	// Requested: the person's own turn is the call's provenance (a reply to them, where they wrote: chat.Turn.Answers),
	// told as dialogue's requested(D,K), which security's by_request lets go at once. Otherwise their yes is asked.
	Requested bool
	// Answer carries out what her rules concluded: yes (once), always, or no. Its text is the call's result.
	Answer func(choice string) (string, error)
}

type asking struct {
	Held
	at float64
}

// asked: the question the person is asked, on the card and in her voice.
func (a *asking) asked() string { return firstNonEmpty(a.Ask, sentence("may I "+a.What)) }

// question: her rules' ask_person for it.
func (a *asking) question() string {
	return fmt.Sprintf("ask_person(%s,%s,%s)", a.Deed, a.Class, a.Demander)
}

type confirmBook struct {
	mu   sync.Mutex
	open []*asking
}

// HoldForConfirmation tells her rules a held call. → what they conclude now, for her host to carry out at once:
// released (her rules let it go at once: security's by_request, on Requested), dropped (locked), refused (no rules to ask: nothing held goes
// without them); or asked: the question is open, and a person's answer (ConfirmFrom, ConfirmTap) or its lapse settles
// the call through its Answer.
func (k *Core) HoldForConfirmation(h Held) string {
	if h.Deed == "" || h.Class == "" || h.Answer == nil {
		k.confirmLog("refused", h, map[string]any{"why": "no deed, class or answer"})
		return "refused"
	}
	if h.Demander == "" {
		h.Demander = "provider"
	}
	atoms := []string{fmt.Sprintf("confirm_asked(%s,%s,%s)", h.Deed, h.Class, h.Demander)}
	if h.Requested {
		atoms = append(atoms, fmt.Sprintf("requested(%s,%s)", h.Deed, h.Class))
	}
	out, err := k.tellSecurity(atoms...)
	k.confirmLog("asked", h, map[string]any{"told": atoms, "concluded": out, "error": errText(err)})
	switch {
	case err != nil || out == nil && k.gate == nil:
		k.confirmLog("refused", h, map[string]any{"why": "nothing held goes without her rules"})
		return "refused"
	case has(out, "release", h.Deed, h.Class):
		k.confirmLog("released", h, map[string]any{"why": "her rules let it go at once"})
		return "released"
	case has(out, "drop", h.Deed, h.Class):
		k.confirmLog("dropped", h, map[string]any{"why": "locked"})
		return "dropped"
	}
	k.confirm.mu.Lock()
	k.confirm.open = append(k.confirm.open, &asking{Held: h, at: k.Cfg.Now()})
	k.confirm.mu.Unlock()
	k.publishConfirms()
	if !h.Spoken {
		k.View.SayKey("security", "important+ask", askKey(h.ID), fmt.Sprintf("Before %s, ask the person now, in one short question naming exactly "+
			"what: %s They answer yes, no, or always, in their own words or on your screen's card. Their answer is "+
			"theirs: you cannot give it, and nothing you call answers it; call nothing for it, and do not ask for it again "+
			"by calling the tool again.", h.Tool, firstNonEmpty(h.Ask, "may you "+h.What+"?")))
	}
	k.loop.mu.Lock()
	k.loop.askedN++ // a person was asked: a round's gain that is neither progress nor waste (pursuit.go)
	k.loop.mu.Unlock()
	return "asked"
}

// ConfirmFrom: a person's words from where they came (a turn in the room, a direct or group message, content): an
// answer to the newest open question when the words are one (yes, no, always), told to her rules. → whether the words
// answered (were taken as an answer, whatever her rules made of them).
func (k *Core) ConfirmFrom(via, words string) bool {
	answered, _ := k.ConfirmSays(via, words)
	return answered
}

// ConfirmSays: ConfirmFrom, and what became of the answer, in words for her voice (done, left, or not a yes that
// counts: the question still waits). F7 (the harness, 2026-12-19): "Yes, remove it." from a person whose yes did not
// count, and her voice said "Okay, it's been removed from your calendar".
func (k *Core) ConfirmSays(via, words string) (answered bool, became string) {
	return k.ConfirmSaysTaken(via, words, nil)
}

// ConfirmSaysTaken: ConfirmSays, with taken called once the words are known to be the answer, before her rules are
// told it (they take a while): her voice's calls on the same turn are then refused as their answer's, not run beside
// it (claudia, Pocket 184, S6: "Yes, delete it." after her question; home_routines KEEP ran before the turn was spent,
// "I keep the routine, and it is on", and the yes retired it after).
func (k *Core) ConfirmSaysTaken(via, words string, taken func()) (answered bool, became string) {
	a, choice := k.answerFor(words)
	if a == nil {
		return false, ""
	}
	if taken != nil {
		taken()
	}
	became = k.answerConfirm(a, choice, via)
	// her voice's turn takes what became of it in its own context (the caller's, with taken): the note saying it again
	// is withdrawn, never a NOTE turn later (claudia, G6 on Pascal: "it is already done" came as its own turn twice,
	// minutes after, and "That's taken care of. Otherwise, your to-do list is empty." over a read of two items)
	if taken != nil && k.View != nil {
		k.View.Withdraw(doneKey(a.ID))
	}
	return true, became
}

// ConfirmFromLater: ConfirmFrom for words a plugin hands her while it is running (a channel's message, its chat_in):
// whether they answer is said at once, and the answer is told on its own goroutine. Told within the plugin's call, a
// yes that releases a send to the same plugin waited for that plugin, which waited for the call to return: her
// WhatsApp froze on a person's "Yes" (Pascal, 2026-12-17 09:32: nothing received after it, the question lapsed).
func (k *Core) ConfirmFromLater(via, words string) bool {
	a, choice := k.answerFor(words)
	if a == nil {
		return false
	}
	go k.answerConfirm(a, choice, via)
	return true
}

// answerFor: the newest open question and the answer the words are to it (nil: not an answer, or none open).
func (k *Core) answerFor(words string) (*asking, string) {
	choice := answerIn(words)
	if choice == "" {
		return nil, ""
	}
	k.confirm.mu.Lock()
	defer k.confirm.mu.Unlock()
	if n := len(k.confirm.open); n > 0 {
		return k.confirm.open[n-1], choice
	}
	return nil, ""
}

// Asking: the open questions' IDs, oldest first.
func (k *Core) Asking() []string {
	k.confirm.mu.Lock()
	defer k.confirm.mu.Unlock()
	ids := make([]string, 0, len(k.confirm.open))
	for _, a := range k.confirm.open {
		ids = append(ids, a.ID)
	}
	return ids
}

// ConfirmTap: the card's option tapped on one of her screens (a person in the room). → an error when no such question
// is open.
func (k *Core) ConfirmTap(card, choice string) error {
	id := strings.TrimPrefix(card, ConfirmCard)
	k.confirm.mu.Lock()
	var a *asking
	for _, o := range k.confirm.open {
		if o.ID == id {
			a = o
		}
	}
	k.confirm.mu.Unlock()
	if a == nil {
		return fmt.Errorf("no question waits for this answer")
	}
	if choice != ConfirmYes && choice != ConfirmNo && choice != ConfirmAlways {
		return fmt.Errorf("an answer is yes, no or always")
	}
	k.markUnlessMarked(ConfirmCard+a.ID, a.ID, CardAnswered, choice, ByTap)
	k.answerConfirm(a, choice, ViaRoom)
	return nil
}

// answerConfirm tells her rules the answer and does what they conclude. → what became of it, in words.
func (k *Core) answerConfirm(a *asking, choice, via string) string {
	edge := map[string]string{ConfirmYes: "confirm_given", ConfirmAlways: "confirm_always", ConfirmNo: "confirm_refused"}[choice]
	by := BySaid // the host's reading of a turn in the room (a tap marked its own first)
	if via == ViaDirect {
		by = ByMessage
	}
	k.markUnlessMarked(ConfirmCard+a.ID, a.ID, CardAnswered, choice, by)
	// the question is the host's to keep (her link hands each conclusion over): told again with its answer
	atom := fmt.Sprintf("%s(%s,%s,%s)", edge, a.Deed, a.Class, via)
	out, err := k.tellSecurity(a.question(), atom)
	k.confirmLog("answer", a.Held, map[string]any{"told": atom, "concluded": out, "error": errText(err)})
	switch {
	case err != nil:
		return fmt.Sprintf("Nothing is done yet: her rules could not be told the answer (%v).", err)
	case has(out, "release_always", a.Deed, a.Class):
		return k.settle(a, ConfirmAlways, "released", "the person's always")
	case has(out, "release", a.Deed, a.Class), has(out, "consented", a.Deed, a.Class):
		return k.settle(a, ConfirmYes, "released", "the person's yes")
	case has(out, "drop", a.Deed, a.Class):
		return k.settle(a, ConfirmNo, "dropped", "the person's no")
	}
	// her rules concluded neither: she still waits
	return "That answer is not one that counts from there: nothing was done, and the question still waits."
}

// confirmLapse: a question open past its time lapses (each beat).
func (k *Core) confirmLapse() {
	now := k.Cfg.Now()
	k.confirm.mu.Lock()
	var late []*asking
	for _, a := range k.confirm.open {
		if now-a.at >= confirmOpen {
			late = append(late, a)
		}
	}
	k.confirm.mu.Unlock()
	for _, a := range late {
		k.markCard(ConfirmCard+a.ID, a.ID, CardLapsed, "", "")
		atom := fmt.Sprintf("confirm_lapsed(%s,%s)", a.Deed, a.Class)
		out, err := k.tellSecurity(a.question(), atom)
		k.confirmLog("lapsed", a.Held, map[string]any{"told": atom, "concluded": out, "error": errText(err)})
		k.settle(a, ConfirmNo, "dropped", "nobody answered")
		k.View.Say("security", "info", fmt.Sprintf("Nobody answered whether you may %s: say in a few words that you left it.", a.What))
	}
}

// settle carries out the conclusion: the held call answered (its result said), the question closed, and logged.
func (k *Core) settle(a *asking, choice, became, why string) string {
	h := a.Held
	res, err := h.Answer(choice)
	k.close(a)
	k.confirmLog(became, h, map[string]any{"choice": choice, "why": why, "result": res, "error": errText(err)})
	if choice == ConfirmNo {
		return "Left as the answer was no: nothing was done to " + h.What + "." // she leaves it, in her own words
	}
	if err != nil {
		k.View.Say("security", "important", fmt.Sprintf("The person said yes to %s, but it did not go: %v. Tell them in a sentence.", h.What, err))
		return fmt.Sprintf("The yes was taken, but %s did not go: %v.", h.What, err)
	}
	// done already, by her host: the deed in words reads as an order ("draft a mail to …"), so it says it is done and
	// that nothing is to be called (Pascal, 2026-12-13, case 10: the voice drafted again by the name)
	k.View.SayKey("security", "important", doneKey(a.ID), fmt.Sprintf("The person said yes, and it is already done (call "+
		"nothing for it, not again): you were to %s. Tell them in a few words that it is done.", h.What))
	return "Done on the yes: " + h.What + "."
}

func (k *Core) close(a *asking) {
	k.confirm.mu.Lock()
	k.confirm.open = slices.DeleteFunc(k.confirm.open, func(o *asking) bool { return o == a })
	k.confirm.mu.Unlock()
	k.publishConfirms()
	// its question leaves her voice: a note still waiting, or queued again after the person spoke over it, would ask
	// what is answered, and she would call its step on the note alone (claudia's addendum 2: a held FORGET's)
	k.View.Withdraw(askKey(a.ID))
}

// askKey: the key of a held call's question to her voice (view SayKey, Withdraw).
func askKey(id string) string { return "ask:" + id }

// doneKey: the key of the note that a held call went on the yes (settle): withdrawn when her voice is told it with
// the answer's own turn (ConfirmSaysTaken).
func doneKey(id string) string { return "done:" + id }

// ConfirmCards: the questions open now, each a card with yes, no and always (her plans' card).
func (k *Core) ConfirmCards() []metishome.ChoiceCard {
	k.confirm.mu.Lock()
	defer k.confirm.mu.Unlock()
	var cards []metishome.ChoiceCard
	for _, a := range k.confirm.open {
		cards = append(cards, metishome.ChoiceCard{Member: "security", Generation: a.ID, ChoiceOffer: metishome.ChoiceOffer{
			ID: ConfirmCard + a.ID, Premises: []string{a.question(), a.asked()},
			Options: []metishome.ChoiceOption{{ID: ConfirmYes, Meaning: "yes"}, {ID: ConfirmNo, Meaning: "no"}, {ID: ConfirmAlways, Meaning: "always"}}}})
	}
	return cards
}

func (k *Core) publishConfirms() {
	if k.Cfg.OnConfirmCards != nil {
		k.Cfg.OnConfirmCards(k.ConfirmCards())
	}
	k.publishViews()
}

// tellSecurity tells her rules an edge of the confirmation protocol (nil, nil without them).
func (k *Core) tellSecurity(atoms ...string) ([]string, error) {
	if k.gate == nil {
		return nil, nil
	}
	return k.tellHeld(k.gate, atoms...)
}

func (k *Core) confirmLog(kind string, h Held, d map[string]any) {
	if k.Log == nil {
		return
	}
	d["id"], d["plugin"], d["tool"], d["deed"], d["class"], d["demander"] = h.ID, h.Plugin, h.Tool, h.Deed, h.Class, h.Demander
	if h.Requested {
		d["requested"] = true
	}
	k.Log.Append(k.Cfg.Now(), "confirm", kind, h.ID, "", d, 1)
}

// has: a conclusion name(deed,class,…) among out.
func has(out []string, name, deed, class string) bool {
	p := name + "(" + deed + "," + class
	return slices.ContainsFunc(out, func(a string) bool {
		a = strings.ReplaceAll(a, " ", "")
		return strings.HasPrefix(a, p+")") || strings.HasPrefix(a, p+",")
	})
}

// answerIn: the answer the words are, when they are one: a short turn that says yes, no or always and nothing that
// turns it ("yes, share it", "no, leave it", "always"); else "" (a longer turn, or one that says both, is not taken:
// she still waits, and the person can say it plainly or tap the card).
func answerIn(words string) string {
	w := strings.Fields(strings.ToLower(nonWord.ReplaceAllString(words, " ")))
	if len(w) == 0 || len(w) > 6 {
		return ""
	}
	in := func(set ...string) bool {
		return slices.ContainsFunc(w, func(x string) bool { return slices.Contains(set, x) })
	}
	yes := in("yes", "yeah", "yep", "sure", "ok", "okay", "allow", "confirm", "confirmed", "da")
	// a verb of the person's own (cancel, stop) is a request of theirs, never an answer: "Cancel the tea timer." with a
	// question open was taken as its no and refused (claudia, Pocket 184, S7); a plain no still answers
	no := in("no", "nope", "don't", "dont", "not", "deny", "nu")
	always := in("always", "mereu", "întotdeauna")
	switch {
	case always && !no:
		return ConfirmAlways
	case yes && !no:
		return ConfirmYes
	case no && !yes && !always:
		return ConfirmNo
	}
	return ""
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}']+`)
