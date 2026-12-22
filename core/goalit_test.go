package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// The person's bare words keep their "it" (Pascal, 2026-12-13): a contact touched, "send her a message" was handed to
// her task as "send Mara L. a message" and the touched address was never filled. The name the voice put in is "it"
// again, whole or the first name alone. CONTROLS: the person's own words naming them; nothing before them; their
// words unknown; another name: the goal as the voice gave it.
func TestTheVoicesNameForWhatIsBeforeThemIsItAgain(t *testing.T) {
	now := 1000.0
	k := &Core{}
	k.Cfg.Now = func() float64 { return now }
	k.pointing.entry, k.pointing.at, k.pointing.until = &Entry{Name: "Mara L."}, now-10, now+100
	for _, c := range []struct{ goal, words, want string }{
		{"send Mara L. a message: test from the card", "send her a message: test from the card", "send it a message: test from the card"},
		{"Send mara l. the document", "share the document with her", "Send it the document"},
		{"send Mara a message: hi", "send him a message: hi", "send it a message: hi"},
		{"send Mara L. a message: hi", "send Mara a message: hi", "send Mara L. a message: hi"}, // CONTROL: their own word
		{"send Mara L. a message: hi", "", "send Mara L. a message: hi"},                        // CONTROL: words unknown
		{"send Erin a message: hi", "send her a message: hi", "send Erin a message: hi"},        // CONTROL: another name
		{"send it a message: hi", "send her a message: hi", "send it a message: hi"},            // already "it"
		{"remind Maralyn to call", "remind her to call", "remind Maralyn to call"},              // CONTROL: a longer word
	} {
		if got := k.goalWithIt(c.goal, c.words); got != c.want {
			t.Errorf("%q after %q: got %q, want %q", c.goal, c.words, got, c.want)
		}
	}
	now += 200 // CONTROL: nothing before them any more
	if got := k.goalWithIt("send Mara L. a message", "send her a message"); got != "send Mara L. a message" {
		t.Errorf("nothing before them: %q", got)
	}
}

// A goal handed to her task with "it" (the voice's home_escalate, it: true) is handed over as it is: the "it" stays in
// its words for her task's own call to fill (Pascal, 2026-12-13: refused as "nothing is before them" though a contact
// was). CONTROL: a home card's verb with it and nothing to fill it with is still refused.
// The decision is her rules' (attention carry, carries_it(task): adhoc-to-rules T4), so the rig carries her ontology.
func TestAGoalWithItIsHandedOverAsItIs(t *testing.T) {
	withOntology(t, ontologyDir(t))
	r := newRig(t, tasks.All)
	k := r.k
	if !k.knows("it_carried(") {
		t.Fatal("her director has no attention carry: the escalate card's it would be refused")
	}
	args, ask := k.homeIt("escalate", map[string]any{"goal": "send a message to it: hi", "intent": "ESCALATE", "it": true})
	if ask != "" || args["goal"] != "send a message to it: hi" || args["it"] != nil {
		t.Errorf("escalate: %v %q", args, ask)
	}
	if _, ask := k.homeIt("timers", map[string]any{"intent": "CANCEL", "it": true}); ask == "" {
		t.Error("CONTROL: a timer's cancel with it and nothing to fill it was not refused")
	}
}

// A goal whose "it" is what is before them gets no earlier turns (Pascal, 2026-12-13: her task took a name said
// minutes before from them, and looked that up instead of writing it). CONTROLS: nothing before them, or a goal with no
// "it": her memory as before.
func TestAGoalsItIsNotTakenFromHerMemory(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	if err := L.RememberFact(900, "send the message to Parul Taiya", "send the message to Parul Taiya"); err != nil {
		t.Fatal(err)
	}
	now := 1000.0
	k := &Core{Log: L}
	k.Cfg.Now = func() float64 { return now }
	ctx := context.Background()
	if len(k.Earlier(ctx, "send it the message: test", now)) == 0 {
		t.Fatal("CONTROL: nothing before them, and her memory gave nothing")
	}
	k.pointing.entry, k.pointing.at, k.pointing.until = &Entry{Name: "Mara L."}, now-10, now+100
	if got := k.Earlier(ctx, "send it the message: test", now); len(got) != 0 {
		t.Errorf("a goal's it while a contact is before them: %v", got)
	}
	if len(k.Earlier(ctx, "send the message to the team", now)) == 0 {
		t.Error("CONTROL: a goal with no it got no memory")
	}
}

// What was before them a while ago is asked of first (ask_meant), and the question comes with the entry it asks of:
// her host holds the call for the person's yes (app/gesture.go holdMeant). CONTROL: a call again is asked again (a
// yes is the person's, read by her host, never her model's calling again; 282ed1f's window is gone).
func TestDoYouMeanItComesWithWhatItAsksOf(t *testing.T) {
	now := 1000.0
	k := &Core{}
	k.Cfg.Now = func() float64 { return now }
	k.pointing.entry, k.pointing.at, k.pointing.until = &Entry{Name: "Mara L.", Address: "mara@example.org"}, now-150, now+450
	e, ask := k.ItFor("tell")
	if !strings.Contains(ask, "whether they mean Mara L.") || e.Address != "mara@example.org" {
		t.Fatalf("a while ago: %+v %q", e, ask)
	}
	now += 20
	if _, ask := k.ItFor("tell"); ask == "" {
		t.Error("CONTROL: called again, filled without the person's yes")
	}
	k.pointing.at = now - 10
	if e, ask := k.ItFor("tell"); ask != "" || e.Address != "mara@example.org" {
		t.Errorf("CONTROL: a moment ago, meant: %+v %q", e, ask)
	}
}

// An address of what is before them in the voice's goal is her host's to fill: "it" (Pascal, 2026-12-13, case 10:
// "send Mara L. at <address> this mail" went with no question). CONTROL: an address the person typed is theirs.
func TestAnAddressInTheGoalIsItAgain(t *testing.T) {
	now := 1000.0
	k := &Core{}
	k.Cfg.Now = func() float64 { return now }
	k.pointing.entry, k.pointing.at, k.pointing.until = &Entry{Name: "Mara L.", Address: "mara.k@example.org"}, now-150, now+100
	for _, c := range []struct{ goal, words, want string }{
		{"send Mara L. at mara.k@example.org this mail: case ten", "send her a mail: case ten", "send it this mail: case ten"},
		{"draft a mail to mara.k@example.org: hi", "send her a mail: hi", "draft a mail to it: hi"},
		{"mail Mara L. (mara.k@example.org): hi", "mail her: hi", "mail it: hi"},
		{"mail mara.k@example.org: hi", "mail mara.k@example.org: hi", "mail mara.k@example.org: hi"}, // CONTROL: typed by them
	} {
		if got := k.goalWithIt(c.goal, c.words); got != c.want {
			t.Errorf("%q (%q) → %q, want %q", c.goal, c.words, got, c.want)
		}
	}
}
