package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/chat"
	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// groupChannel: a channel that makes groups, and what was asked of it.
type groupChannel struct {
	sentTo
	created []string
}

func (g *groupChannel) GroupCreate(_ context.Context, subject string, members []string) (string, error) {
	g.created = append(g.created, subject+": "+strings.Join(members, " "))
	return "k1", nil
}

func (g *groupChannel) GroupState(context.Context, string) (chat.GroupMade, error) {
	return chat.GroupMade{State: "made", Group: "g9", Subject: "Picnic", Added: []string{"491510002222@s.whatsapp.net"},
		Refused: []string{"491510003333@s.whatsapp.net"}, Link: "https://chat.whatsapp.com/INVg9"}, nil
}

// A group she makes (the user and nina-controller, 2026-12-13): a lasting deed, add on group, her rules judge it, and
// it is made only on the person's yes on her card, even when their own words asked for it; the card names the group
// and its people with masked numbers. Made: who is in it, who could not be added and the link for them, and that she
// answers there. CONTROLS: on no nothing is made; her rules refusing ask nobody and make nothing; a name outside her
// groups is refused before her rules are asked.
func TestAGroupIsMadeOnlyOnThePersonsYes(t *testing.T) {
	ch := &groupChannel{}
	h, err := chat.Open(filepath.Join(t.TempDir(), "chat.db"), chat.Hooks{
		Task: func(context.Context, string) (string, error) { return "", nil }, Logf: t.Logf, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	if err := h.Attach("whatsapp", "", "whatsapp", ch); err != nil {
		t.Fatal(err)
	}
	if err := h.Set("whatsapp", chat.Change{Show: map[string]bool{"g1": true}}); err != nil {
		t.Fatal(err)
	}
	for i, who := range []string{`"sender":"491510002222@s.whatsapp.net","from":"Tomas Brand"`, `"sender":"491510003333@s.whatsapp.net","from":"Vera Lindqvist"`} {
		if _, err := h.In("whatsapp", []byte(fmt.Sprintf(`{"chat":"g1","chat_name":"Studio","kind":"group","id":"%d",%s,"text":"hi"}`, i, who))); err != nil {
			t.Fatal(err)
		}
	}
	var held []core.Held
	var judged []string
	decide, refuse := "asked", ""
	p := &procs{logf: t.Logf,
		confirm: func(x core.Held) string { held = append(held, x); return decide },
		turnOf:  func(string) (string, bool) { return "make a group Picnic with Tomas and Vera", true },
		judge: func(plugin, tool, deed, class, _ string) (func(bool), string) {
			judged = append(judged, strings.Join([]string{plugin, tool, deed, class}, " "))
			return func(bool) {}, refuse
		}}
	create := p.chatGroupCreate(h).Call
	ctx := tasks.WithTask(context.Background(), "t1")
	args := map[string]any{"name": "Picnic", "members": []any{"Tomas", "Vera"}}

	if st, text := create(ctx, map[string]any{"name": "Picnic", "members": []any{"Tomas", "Ivo Marsh"}}); st != "refused" ||
		!strings.Contains(text, "Ivo Marsh isn't in any of my groups") || len(judged) != 0 || len(held) != 0 {
		t.Fatalf("CONTROL: a name outside her groups: %s %q judged %v", st, text, judged)
	}
	st, text := create(ctx, args)
	if st != "pending" || len(held) != 1 || len(ch.created) != 0 || len(judged) != 1 || judged[0] != "chat chat_group_create add group" {
		t.Fatalf("asked: %s %q held %d created %v judged %v", st, text, len(held), ch.created, judged)
	}
	x := held[0]
	if x.Requested || x.Deed != "add" || x.Class != "group" ||
		x.What != `make the group "Picnic" with Tomas Brand (…2222, in Studio), Vera Lindqvist (…3333, in Studio)` {
		t.Errorf("her card: %+v", x)
	}
	if res, _ := x.Answer(core.ConfirmNo); res != "not made" || len(ch.created) != 0 {
		t.Errorf("CONTROL: on no: %q %v", res, ch.created)
	}
	res, err := x.Answer("yes")
	if err != nil || len(ch.created) != 1 || ch.created[0] != "Picnic: 491510002222@s.whatsapp.net 491510003333@s.whatsapp.net" {
		t.Fatalf("on yes: %q %v %v", res, err, ch.created)
	}
	want := `The group "Picnic" is made with Tomas Brand. Vera Lindqvist couldn't be added (their privacy settings); its invite link for them: https://chat.whatsapp.com/INVg9 (I can send it to them if the person asks). I'll answer there too; you can turn that off in her chats settings.`
	if res != want {
		t.Errorf("what she says:\n got %q\nwant %q", res, want)
	}
	if tg, err := h.To(context.Background(), "", "Picnic"); err != nil || tg.Chat != "g9" {
		t.Errorf("the group made is not one of hers: %+v %v", tg, err)
	}

	refuse, held = "Her rules hold it.", nil
	if st, _ := create(ctx, args); st != "refused" || len(held) != 0 || len(ch.created) != 1 {
		t.Errorf("CONTROL: her rules refusing: %s, asked %d, made %v", st, len(held), ch.created)
	}
}
