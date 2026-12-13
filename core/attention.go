package core

// A touch on her cards (the maintainer, 2026-12-13, docs/design/card-gestures.md, case C): a person touching a thing on
// one of her screens, asking for nothing, has put it before them. It is a turn without words: it never passes her voice
// model or the conversation. The card sends the item's reference, never its text, and her host reads the entry again
// from whoever provides it (a card is a plugin's web code: its words can be stale or wrong). What is touched is then:
//   - kept in her semantic world as what is before them (who touched it, until when: World.Tell, as a statement
//     lifted from a turn is), and in her log (stream "gesture");
//   - her voice's silent context (keyed "pointing"): the entry, its addresses and its id, so that what the person says
//     next ("send her the message", "invite him") is about that entry and names its id, not a name heard again. She says
//     nothing by it: a touched contact is silent (the maintainer: "no need to ask aloud for the contacts").
// It allows nothing and does nothing: a message goes only by the person's request and, where her rules ask, their yes.
// One at a time: a newer touch replaces it; ten minutes end it. Whether it is told of, and what words with no thing
// in them mean, are her rules' (nina-narratives ontology/attention), fed by the host once they are composed.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// Item is what a card marks as a thing: whose skill, which class, the provider's id, and which part of it was touched
// (a person's mail or WhatsApp).
type Item struct {
	Skill string `json:"skill"`
	Class string `json:"class"`
	ID    string `json:"id"`
	Part  string `json:"part,omitempty"`
}

// Entry is an item as its provider reads it now: what she knows it by.
type Entry struct {
	Item
	Name  string // "Erin Cooper"
	Words string // all she is to know of it: "Erin Cooper: WhatsApp …1234 (in Choir), send with to: wa-1a2b"
}

// pointingFor: how long a touched thing stays before them with nothing else touched (seconds); Attention, the world's
// entry for what is before them.
const (
	pointingFor = 600.0
	Attention   = "attention"
)

type pointing struct {
	mu    sync.Mutex
	n     int
	entry *Entry
	until float64
	told  map[string]float64 // id → when she last told of it (anew: not a moment ago)
}

// Point: a person at one of her screens touched an item (via: where the touch came from, ViaRoom for her screens). →
// the entry as read again, or why nothing was put before them.
func (k *Core) Point(ctx context.Context, it Item, via string) (Entry, error) {
	if k.Cfg.ReadItem == nil {
		return Entry{}, fmt.Errorf("nothing here reads what was touched")
	}
	if it.Skill == "" || it.Class == "" || it.ID == "" {
		return Entry{}, fmt.Errorf("an item is its skill, class and id")
	}
	e, err := k.Cfg.ReadItem(ctx, it)
	if err != nil {
		k.gestureLog("unread", it, via, err.Error())
		return Entry{}, err
	}
	e.Item = it // what was touched, whatever the reader filled in
	now := k.Cfg.Now()
	attend, tell := k.drawnTo(e, "touched")
	if !attend { // her rules keep what is before them (what rang): this one waits beside it
		k.gestureLog("beside", it, via, e.Name)
		return e, nil
	}
	k.pointing.mu.Lock()
	k.pointing.n++
	n := k.pointing.n
	k.pointing.entry, k.pointing.until = &e, now+pointingFor
	k.pointing.mu.Unlock()
	if k.World != nil {
		ev := semhome.Event{At: now, Kind: "tell", Person: "a person at her screen (" + via + ")", ID: Attention, Var: "before",
			Value: it.Class + " " + it.Skill + ":" + it.ID, Until: now + pointingFor}
		if _, err := k.World.Apply(ev); err != nil && k.Log != nil {
			k.Log.Diagnostic(now, "core", "attention: what was touched", err.Error())
		}
	}
	if v := k.Voice(); v != nil {
		v.Context("pointing", pointingLine(e, tell))
	}
	k.gestureLog("pointed", it, via, e.Name)
	if tell { // a thing with levels of its own: how it is, and whether that is right (ontology/attention tell)
		k.pointing.mu.Lock()
		if k.pointing.told == nil {
			k.pointing.told = map[string]float64{}
		}
		k.pointing.told[it.ID] = now
		k.pointing.mu.Unlock()
		if k.View != nil {
			k.View.Say("attention", "info", tellOfLine(e))
		}
		k.gestureLog("told", it, via, e.Name)
	}
	time.AfterFunc(time.Duration(pointingFor)*time.Second, func() { k.endPointing(n) })
	return e, nil
}

// drawnTo: her rules asked what becomes of a thing drawn to their attention (ontology/attention): whether it is before
// them now (attend; false: it waits beside what is), and whether she tells how it is (tell_of, said now: agency tell_now;
// quiet asked keeps it for later, and later is not built: it is then not said). The readings are her host's: what is
// before them now and how it was drawn, and whether she told of this one a moment ago. With no rules that know
// attention (an image without the member) it is before them, and nothing is said.
func (k *Core) drawnTo(e Entry, how string) (attend, tell bool) {
	K := e.Class
	if k.gate == nil || !k.knows("drawn(") || !k.gate.L.T.Classes[K] || !atomName(K) {
		return true, false
	}
	now := k.Cfg.Now()
	atoms := []string{fmt.Sprintf("drawn(%s,%s)", K, how)}
	k.pointing.mu.Lock()
	if p := k.pointing.entry; p != nil && now <= k.pointing.until && k.gate.L.T.Classes[p.Class] && atomName(p.Class) {
		atoms = append(atoms, fmt.Sprintf("attending(%s)", p.Class), "held_by(touched)")
	} else {
		atoms = append(atoms, "unattended")
	}
	if at, ok := k.pointing.told[e.ID]; !ok || now-at > pointingFor {
		atoms = append(atoms, fmt.Sprintf("anew(%s)", K))
	}
	k.pointing.mu.Unlock()
	out, err := k.tellHeld(k.gate, atoms...)
	if err != nil {
		if k.Log != nil {
			k.Log.Diagnostic(now, "core", "attention: her rules on a touch", err.Error())
		}
		return true, false
	}
	k.gestureLog("rules", e.Item, "", strings.Join(out, " "))
	attend = concluded(out, fmt.Sprintf("attend(%s,%s)", K, how))
	tell = concluded(out, fmt.Sprintf("tell_of(%s)", K)) && concluded(out, fmt.Sprintf("say_now(%s)", K))
	return attend, tell
}

// concluded: the atom among her rules' conclusions (written with or without spaces).
func concluded(out []string, atom string) bool {
	return slices.ContainsFunc(out, func(a string) bool { return strings.ReplaceAll(a, " ", "") == atom })
}

func atomName(s string) bool {
	for i, r := range s {
		if !(r >= 'a' && r <= 'z' || r == '_' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return s != ""
}

// tellOfLine: what her voice is to say of a touched thing with levels: how it is now, as its reader read it, and
// whether that is right for them (the maintainer, 2026-12-13: "narrate the current value and ask if it's comfortable").
func tellOfLine(e Entry) string {
	return "The person touched this on her screen: " + e.Words + ". Tell them in a sentence how it is now, from these " +
		"readings only, and ask whether that is comfortable for them. Change nothing: the touch asks for nothing."
}

// pointingLine: the voice's silent context for what is before them.
func pointingLine(e Entry, told bool) string {
	own := "Say nothing about it on your own."
	if told {
		own = "You were asked to say how it is, once; nothing more on your own."
	}
	return "The person touched this on her screen, so it is before you both: " + e.Words + ". " + own + " When the person's next words name no one or nothing (\"send the message\", \"invite her\", \"what " +
		"about him\"), they mean this " + e.Class + ": call the tool with its id or its address exactly as written here, " +
		"never a name heard again. Aloud, say of an address only what comes before the @ and of a number only its last " +
		"four digits. The touch itself asks for nothing."
}

// Pointing: what is before them now (false: nothing, or its time is over).
func (k *Core) Pointing() (Entry, bool) {
	k.pointing.mu.Lock()
	defer k.pointing.mu.Unlock()
	if k.pointing.entry == nil || k.Cfg.Now() > k.pointing.until {
		return Entry{}, false
	}
	return *k.pointing.entry, true
}

// endPointing: the touch n is over (a newer one has replaced it: nothing to do).
func (k *Core) endPointing(n int) {
	k.pointing.mu.Lock()
	if k.pointing.n != n || k.pointing.entry == nil {
		k.pointing.mu.Unlock()
		return
	}
	it := k.pointing.entry.Item
	k.pointing.entry = nil
	k.pointing.mu.Unlock()
	if v := k.Voice(); v != nil {
		v.Context("pointing", "")
	}
	k.gestureLog("over", it, "", "")
}

func (k *Core) gestureLog(kind string, it Item, via, detail string) {
	if k.Log == nil {
		return
	}
	d := map[string]any{"skill": it.Skill, "class": it.Class, "id": it.ID, "part": it.Part, "via": via}
	if detail != "" {
		d["detail"] = strings.TrimSpace(detail)
	}
	k.Log.Append(k.Cfg.Now(), "gesture", kind, "", "", d, 1)
}

// ReadPlace: a place her screens show (a room of her home's model, by its name there) as a touch reads it: what her
// home's model and her rules have of it now, in the words home_read gives. Nothing known of it: an error (a touch on
// it is not put before them: there is nothing to tell or to act on).
func (k *Core) ReadPlace(id string) (Entry, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Entry{}, fmt.Errorf("a place is its name")
	}
	text := k.homeRead(id)
	_, lines, ok := strings.Cut(text, ":\n")
	if !ok || !strings.HasPrefix(text, "The home now") {
		return Entry{}, fmt.Errorf("her home's model has nothing of %s now", id)
	}
	return Entry{Name: id, Words: "the " + id + ", now: " + strings.ReplaceAll(lines, "\n", "; ")}, nil
}
