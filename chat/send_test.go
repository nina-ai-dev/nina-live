package chat

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Her own message goes only to one of her chosen groups or a person of her groups (the maintainer, 2026-12-11; her
// book since 2026-12-13): a group by its title, a person by the name they write under in a group of hers. It goes
// with her mark, is kept as hers, and names a chat it opens. CONTROLS: a group she was not given, someone who only
// wrote to her number (Ana), a person she never saw, an empty message are refused, and nothing is sent.
func TestSheSendsOnlyToHerGroupsAndPeopleSheKnows(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	r.h.h.Task = func(context.Context, string) (string, error) { return "", nil }
	r.choose(t, "-100")
	r.in(t, grp("1", "morning all", ""))                                                                              // Bob, in her group
	r.in(t, `{"chat":"-200","chat_name":"Neighbours","kind":"group","id":"5","sender":"8","from":"Eve","text":"hi"}`) // not hers
	r.in(t, dm("42", "2", "hello"))                                                                                   // Ana's own chat
	r.wait()
	before := len(r.s.got())

	for _, c := range []struct{ to, chat, kind string }{{"office", "-100", Group}, {"bob", "7", Direct}} {
		tg, err := r.h.To(context.Background(), "", c.to)
		if err != nil || tg.Chat != c.chat || tg.Kind != c.kind || tg.Channel != "telegram" {
			t.Fatalf("to %s: %+v %v", c.to, tg, err)
		}
	}
	for _, to := range []string{"Neighbours", "Eve", "Ana", "Mallory", ""} {
		if tg, err := r.h.To(context.Background(), "", to); err == nil {
			t.Errorf("CONTROL: to %q found %+v", to, tg)
		}
	}
	if _, err := r.h.To(context.Background(), "", "Eve"); !errors.Is(err, ErrUnknown) {
		t.Errorf("CONTROL: a stranger's error: %v", err)
	}
	bob, _ := r.h.To(context.Background(), "", "Bob")
	if err := r.h.Post(context.Background(), bob, "the meeting is at three"); err != nil {
		t.Fatal(err)
	}
	if err := r.h.Post(context.Background(), bob, "  "); err == nil {
		t.Error("CONTROL: an empty message sent")
	}
	got := r.s.got()[before:]
	if len(got) != 1 || got[0] != "7||the meeting is at three" {
		t.Fatalf("sent: %v", got)
	}
	if c, ok := r.h.st.chat("telegram", "7"); !ok || c.Name != "Bob" || c.LastFrom != "Nina" {
		t.Errorf("the chat she opened: %+v %v", c, ok)
	}
	if !strings.Contains(r.h.Read("telegram", "Bob", 5), "the meeting is at three") {
		t.Errorf("her message is not kept: %s", r.h.Read("telegram", "Bob", 5))
	}
}
