package chat

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// maker is a channel that lists members and makes groups (nina-communication-plugin 0.5.0).
type maker struct {
	*listing
	created [][]string // subject, then members
	polls   int
	fail    string
	refuse  string // a member the channel will not add
}

func (m *maker) GroupCreate(_ context.Context, subject string, members []string) (string, error) {
	m.created = append(m.created, append([]string{subject}, members...))
	return "k1", nil
}

func (m *maker) GroupState(_ context.Context, key string) (GroupMade, error) {
	if key != "k1" {
		return GroupMade{}, errors.New("no such key")
	}
	if m.polls++; m.polls < 3 {
		return GroupMade{State: "pending"}, nil
	}
	if m.fail != "" {
		return GroupMade{State: "failed", Error: m.fail}, nil
	}
	made := GroupMade{State: "made", Group: "-900", Subject: m.created[0][0]}
	for _, id := range m.created[0][1:] {
		if id == m.refuse {
			made.Refused = append(made.Refused, id)
			continue
		}
		made.Added = append(made.Added, id)
		m.members["-900"] = append(m.members["-900"], Member{ID: id})
	}
	if len(made.Refused) > 0 {
		made.Link = "https://chat.whatsapp.com/INV900"
	}
	return made, nil
}

func makerRig(t *testing.T) (*rig, *maker) {
	t.Helper()
	r, l := bookRig(t)
	r.h.Detach("telegram")
	m := &maker{listing: l, refuse: "491510004444@s.whatsapp.net"}
	if err := r.h.Attach("telegram", "", "telegram", m); err != nil {
		t.Fatal(err)
	}
	old := GroupPoll
	GroupPoll = time.Millisecond
	t.Cleanup(func() { GroupPoll = old })
	return r, m
}

// The people of a group she makes are her book's, each named once: a name nobody answers to, or several do, gives
// nobody. Then the group is made with them on their channel, asked after until made; it is one of her groups at once
// (her screens, her answers, her book: its members are found), by its name. CONTROLS: a channel that fails says why
// and no group becomes hers; a name outside her groups is never sent to the channel.
func TestAGroupSheMakesIsOfHerBook(t *testing.T) {
	r, m := makerRig(t)
	ctx := context.Background()
	if _, err := r.h.Members(ctx, "", []string{"Vera", "Ivo Marsh"}); !errors.Is(err, ErrUnknown) || !strings.Contains(err.Error(), "Ivo Marsh isn't in any of my groups") {
		t.Errorf("a name outside her groups: %v", err)
	}
	if _, err := r.h.Members(ctx, "", []string{"Vera", "Tomas"}); !errors.Is(err, ErrSeveral) || !strings.Contains(err.Error(), "Tomas Okafor (…3333") {
		t.Errorf("a name two answer to: %v", err)
	}
	people, err := r.h.Members(ctx, "", []string{"Vera", "Jonathan", "vera lindqvist", "Tomas Okafor"})
	if err != nil || len(people) != 3 {
		t.Fatalf("her book's people: %+v %v", people, err)
	}
	made, err := r.h.MakeGroup(ctx, "Picnic", people)
	if err != nil || made.Group != "-900" || len(made.Added) != 2 || len(made.Refused) != 1 || made.Link == "" || m.polls != 3 {
		t.Fatalf("made: %+v %v (polls %d)", made, err, m.polls)
	}
	if len(m.created) != 1 || strings.Join(m.created[0], " ") != "Picnic 491510001111@s.whatsapp.net 491510004444@s.whatsapp.net 491510003333@s.whatsapp.net" {
		t.Errorf("asked of the channel: %v", m.created)
	}
	if !has(r.h.st.settings("telegram").Show, "-900") {
		t.Error("the group made is not one of hers")
	}
	if c, ok := r.h.st.chat("telegram", "-900"); !ok || c.Name != "Picnic" || c.Kind != Group {
		t.Errorf("the group made, by its name: %+v %v", c, ok)
	}
	if tg, err := r.h.To(ctx, "", "picnic"); err != nil || tg.Chat != "-900" || tg.Kind != Group {
		t.Errorf("a message to the group made: %+v %v", tg, err)
	}
	for _, p := range r.h.Book(ctx, "") {
		if p.Chat == "491510003333@s.whatsapp.net" && !strings.Contains(p.Words(), "Picnic") {
			t.Errorf("a member of the group made, not of it in her book: %s", p.Words())
		}
	}

	r2, m2 := makerRig(t)
	m2.fail = "error 500 internal"
	p2, _ := r2.h.Members(ctx, "", []string{"Vera"})
	if _, err := r2.h.MakeGroup(ctx, "Picnic", p2); err == nil || !strings.Contains(err.Error(), "error 500") {
		t.Errorf("CONTROL: a channel that fails: %v", err)
	}
	if has(r2.h.st.settings("telegram").Show, "-900") {
		t.Error("CONTROL: a group not made became hers")
	}
	if _, err := r2.h.MakeGroup(ctx, "", p2); err == nil {
		t.Error("CONTROL: a group with no name")
	}
}

// A channel that cannot make groups says so.
func TestAChannelThatCannotMakeGroups(t *testing.T) {
	r, _ := bookRig(t)
	people, _ := r.h.Members(context.Background(), "", []string{"Vera"})
	if _, err := r.h.MakeGroup(context.Background(), "Picnic", people); err == nil || !strings.Contains(err.Error(), "cannot make a group") {
		t.Errorf("a channel without groups: %v", err)
	}
}
