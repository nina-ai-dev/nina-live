package core

import (
	"context"
	"strings"
	"testing"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/tasks"
)

func surpriseRows(k *Core) (n int, domains []string) {
	k.Log.Read(context.Background(), 0, func(e nlog.Event) error {
		if e.Kind == "surprise" {
			n++
			domains = append(domains, e.Key)
		}
		return nil
	}, "surprise")
	return
}

func (v *voice) notesWith(sub string) []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []string
	for _, n := range v.notes {
		if strings.Contains(n, sub) {
			out = append(out, n)
		}
	}
	return out
}

// TestASurpriseReachesHerInAConversation: outside a conversation a surprise is a word at most every half hour (info);
// within one (the person spoke in the last two minutes) every surprise goes to her at once, as an important note;
// and what contradicts her belief in words is a surprise of hers (the surprised tool), logged like the others.
func TestASurpriseReachesHerInAConversation(t *testing.T) {
	r := newRig(t, tasks.All)
	k := r.k
	k.surprise("lights", map[string]any{"kind": "unexpected"})
	k.surprise("lights", map[string]any{"kind": "unexpected"})
	if ns := r.v.notesWith("surprised you"); len(ns) != 1 || !strings.HasPrefix(ns[0], "info:") {
		t.Fatalf("outside a conversation, one info note: %v", ns)
	}
	k.Log.Append(k.Cfg.Now(), "dialog", "turn", "", "", map[string]any{"text": "Turn on the lab ventilation."}, 1)
	k.surprise("air", map[string]any{"kind": "unexpected"})
	k.surprise("air", map[string]any{"kind": "unexpected"})
	if ns := r.v.notesWith("Something in the air surprised you"); len(ns) != 2 || !strings.HasPrefix(ns[0], "important:") {
		t.Fatalf("in a conversation, each at once and important: %v", ns)
	}
	st, text := k.SurprisedTool().Call(context.Background(), map[string]any{"heard": "the person says the TV is on",
		"believed": "the TV is off", "about": "tv"})
	if st != "done" || !strings.Contains(text, "surprise") {
		t.Fatalf("surprised: %s %s", st, text)
	}
	n, ds := surpriseRows(k)
	if n != 5 || ds[4] != "conversation" {
		t.Fatalf("the log's surprises: %d %v", n, ds)
	}
	// the user, 2026-12-19: the person's talk about her features ("barge_in, surprises waiting") on her Surprises
	// page: a surprise about nothing of her home is not recorded. CONTROL: the TV's above was.
	st, text = k.SurprisedTool().Call(context.Background(), map[string]any{"heard": "barge_in, surprises waiting",
		"believed": "nothing in my record about that"})
	if st != "done" || !strings.Contains(text, "Not recorded") {
		t.Fatalf("about nothing of hers: %s %s", st, text)
	}
	if n, _ := surpriseRows(k); n != 5 {
		t.Fatalf("about nothing of hers, recorded: %d", n)
	}
	if ns := r.v.notesWith("conversation"); len(ns) != 0 {
		t.Fatalf("her own surprise is not told back to her: %v", ns)
	}
}
