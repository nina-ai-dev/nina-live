package chat

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// pipe is one Nina's channel in a group the two share: what she sends arrives at the other as a message of her number
// in that group (its mark kept or lost on the way, as a channel might).
type pipe struct {
	mu       sync.Mutex
	from     string // her number
	to       *Hub
	keepMark bool
	n        int
	sent     []string
}

func (p *pipe) Send(_ context.Context, chat, text, reply string) (string, error) {
	p.mu.Lock()
	p.n++
	id := fmt.Sprintf("%s-%d", p.from, p.n)
	p.sent = append(p.sent, text)
	p.mu.Unlock()
	if !p.keepMark {
		text = strings.TrimPrefix(text, Mark)
	}
	m := fmt.Sprintf(`{"chat":%q,"chat_name":"Studio","kind":"group","id":%q,"sender":%q,"from":"Nina","text":%q,"reply_to":%q}`,
		chat, id, p.from, text, reply)
	time.AfterFunc(10*time.Millisecond, func() { p.to.In("whatsapp", []byte(m)) }) // as the channel tells it, a moment later
	return id, nil
}

func (p *pipe) Typing(context.Context, string) {}

func (p *pipe) count() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.sent) }

// twoNinas: two Ninas, each answering whatever names her, in one group both were given.
func twoNinas(t *testing.T, keepMark bool) (a, b *Hub, pa, pb *pipe) {
	t.Helper()
	MinGapOff(t)
	open := func(who string) *Hub {
		h, err := Open(filepath.Join(t.TempDir(), who+".db"), Hooks{
			Task: func(context.Context, string) (string, error) { return "Here is what Nina thinks.", nil },
			Now:  time.Now, Logf: t.Logf})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.Close() })
		return h
	}
	a, b = open("a"), open("b")
	pa, pb = &pipe{from: "4915100000001@s.whatsapp.net", to: b, keepMark: keepMark}, &pipe{from: "4915100000002@s.whatsapp.net", to: a, keepMark: keepMark}
	for _, x := range []struct {
		h *Hub
		p *pipe
	}{{a, pa}, {b, pb}} {
		if err := x.h.Attach("whatsapp", "", "whatsapp", x.p); err != nil {
			t.Fatal(err)
		}
		if err := x.h.Set("whatsapp", Change{Show: map[string]bool{"g1@g.us": true}}); err != nil {
			t.Fatal(err)
		}
	}
	return a, b, pa, pb
}

// settle waits until neither Nina sends any more: the count unchanged for quiet ticks in a row (one tick was not
// enough on a slow runner: CI, 2026-12-13, "1 and 0 answers", the other Nina's first answer still on its way).
func settle(pa, pb *pipe) {
	const quiet = 8
	last, same := -1, 0
	for i := 0; i < 300 && same < quiet; i++ {
		time.Sleep(30 * time.Millisecond)
		if n := pa.count() + pb.count(); n == last {
			same++
		} else {
			last, same = n, 0
		}
	}
}

// A person asks in a group two Ninas are in; each answers, and her answer names Nina, so each answers the other's.
// With her mark kept, each keeps the other's answer and the exchange ends at once. With it lost (an older Nina, a
// channel that strips it), the loop guard ends it: her answer to the person, then at most MaxRun to the other Nina
// while nobody else writes (the other's first message is somebody she has not answered: a run of its own). CONTROL: a
// person writing again is answered again (the guard holds Ninas, not people).
func TestTwoNinasInOneGroupStop(t *testing.T) {
	human := func(h *Hub, id string) {
		h.In("whatsapp", []byte(`{"chat":"g1@g.us","chat_name":"Studio","kind":"group","id":"`+id+`","sender":"4915100000099@s.whatsapp.net","from":"Hugo","text":"nina, what do you two think?"}`))
	}

	_, _, pa, pb := twoNinas(t, true)
	human(pa.to, "h1") // b's
	human(pb.to, "h1") // a's
	settle(pa, pb)
	if pa.count() != 1 || pb.count() != 1 {
		t.Errorf("with her mark: each answers the person once and never the other: %d and %d", pa.count(), pb.count())
	}

	a, _, pa, pb := twoNinas(t, false)
	human(a, "h1") // a answers the person, naming Nina; b answers that, and so on
	settle(pa, pb)
	if pa.count() > 1+MaxRun || pb.count() > 1+MaxRun || pa.count() < 3 {
		t.Fatalf("without her mark: %d and %d answers (at most 1+%d each, and they did answer each other)", pa.count(), pb.count(), MaxRun)
	}
	before := pa.count()
	human(a, "h2")
	settle(pa, pb)
	if pa.count() <= before {
		t.Errorf("CONTROL: the person, writing again, is not answered: %d then %d", before, pa.count())
	}
	if pa.count() > before+1+MaxRun || pb.count() > 2*(1+MaxRun) {
		t.Errorf("after the person wrote again: %d and %d answers", pa.count(), pb.count())
	}
}

// The number's own chat (the person themselves) is never held; a direct chat is: one sender answered MaxRun times in a
// row, then kept until RunQuiet passes.
func TestARunIsHeldButNotThePersonsOwnChat(t *testing.T) {
	MinGapOff(t)
	r := newRig(t)
	for i := 0; i < MaxRun+2; i++ {
		r.in(t, fmt.Sprintf(`{"chat":"self","chat_name":"self","kind":"direct","id":"s%d","sender":"self","from":"Me","text":"note %d","self":true}`, i, i))
		r.wait()
	}
	if n := len(r.s.got()); n != MaxRun+2 {
		t.Errorf("the person's own chat: %d answers, want %d", n, MaxRun+2)
	}
	var last string
	for i := 0; i < MaxRun+1; i++ {
		last = r.in(t, dm("42", fmt.Sprintf("d%d", i), "and then?"))
		r.wait()
	}
	if n := len(r.s.got()) - (MaxRun + 2); n != MaxRun || !strings.HasPrefix(last, Kept+": throttled") || !strings.Contains(last, "nobody else writing") {
		t.Errorf("a direct chat's run: %d answers, last %q", n, last)
	}
	r.mu.Lock()
	r.now = r.now.Add(RunQuiet)
	r.mu.Unlock()
	if got := r.in(t, dm("42", "dq", "still there?")); got != Answering {
		t.Errorf("after %s of quiet: %q", RunQuiet, got)
	}
	r.wait()
}
