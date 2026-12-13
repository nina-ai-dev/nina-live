package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A group she makes (the user and nina-controller, 2026-12-13): one narrow, lasting deed (add, group in her rules),
// done only on the person's yes, with people of her book only (members of her groups: book.go). The group joins her
// groups (Settings.Show): she answers there, and its members are her book's. Nothing else: no member is added or
// removed later. Those the channel would not add (their privacy settings) are named, with the group's invite link;
// sending it to them is a message of hers like any other (chat_send), asked for on its own.

// GroupMaker: a channel that makes a group (nina-communication-plugin 0.5.0: /chat/group-create, /chat/group).
type GroupMaker interface {
	GroupCreate(ctx context.Context, subject string, members []string) (key string, err error)
	GroupState(ctx context.Context, key string) (GroupMade, error)
}

// GroupMade is a group being made, as the channel tells it.
type GroupMade struct {
	State   string   `json:"state"` // pending, made, failed
	Error   string   `json:"error"`
	Group   string   `json:"group"`
	Subject string   `json:"subject"`
	Added   []string `json:"added"`
	Refused []string `json:"refused"`
	Link    string   `json:"link"`
}

// Bounds of a group she makes.
const (
	MaxGroupMembers = 20
	MaxGroupName    = 100
)

// GroupWait: how long she waits for the channel to say the group is made; GroupPoll: how often she asks.
var (
	GroupWait = 30 * time.Second
	GroupPoll = 300 * time.Millisecond
)

// Members: the people of her book the words name, one each; all on one channel. Any name nobody answers to, or
// several do, is said (each such name's reason), and nobody is given.
func (h *Hub) Members(ctx context.Context, channel string, names []string) ([]Person, error) {
	var out []Person
	var whys []string
	several := false
	seen := map[string]bool{}
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			continue
		}
		p, err := h.person(ctx, channel, n)
		if err != nil {
			several = several || errors.Is(err, ErrSeveral)
			whys = append(whys, strings.TrimSuffix(strings.TrimSuffix(err.Error(), ": "+ErrUnknown.Error()), ": "+ErrSeveral.Error()))
			continue
		}
		if !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, p)
		}
	}
	switch {
	case len(whys) > 0 && several:
		return nil, fmt.Errorf("%s: %w", strings.Join(whys, "; "), ErrSeveral)
	case len(whys) > 0:
		return nil, fmt.Errorf("%s: %w", strings.Join(whys, "; "), ErrUnknown)
	case len(out) == 0:
		return nil, errors.New("members: the people of her groups to make it with")
	case len(out) > MaxGroupMembers:
		return nil, fmt.Errorf("members: at most %d", MaxGroupMembers)
	}
	for _, p := range out[1:] {
		if p.Channel != out[0].Channel {
			return nil, errors.New("members: all on one channel")
		}
	}
	return out, nil
}

// MakeGroup makes a group named name with people (Members'), on their channel, and makes it one of hers.
func (h *Hub) MakeGroup(ctx context.Context, name string, people []Person) (GroupMade, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > MaxGroupName {
		return GroupMade{}, fmt.Errorf("name: 1 to %d characters", MaxGroupName)
	}
	if len(people) == 0 || len(people) > MaxGroupMembers {
		return GroupMade{}, fmt.Errorf("members: 1 to %d", MaxGroupMembers)
	}
	c := h.channel(people[0].Channel)
	if c == nil {
		return GroupMade{}, fmt.Errorf("no channel %q", people[0].Channel)
	}
	gm, ok := c.send.(GroupMaker)
	if !ok {
		return GroupMade{}, fmt.Errorf("%s cannot make a group", firstOf(c.title, c.name))
	}
	var ids []string
	for _, p := range people {
		if p.Channel != c.name {
			return GroupMade{}, errors.New("members: all on one channel")
		}
		ids = append(ids, p.Chat)
	}
	key, err := gm.GroupCreate(ctx, name, ids)
	if err != nil {
		return GroupMade{}, err
	}
	deadline := time.Now().Add(GroupWait)
	for {
		made, err := gm.GroupState(ctx, key)
		if err != nil {
			return GroupMade{}, err
		}
		switch made.State {
		case "made":
			if made.Group == "" {
				return GroupMade{}, errors.New("made, but its id not told")
			}
			if err := h.st.named(c.name, made.Group, name, Group, h.h.Now()); err != nil {
				h.h.Logf("chat %s: the group made not kept by name: %v", c.name, err)
			}
			if err := h.Set(c.name, Change{Show: map[string]bool{made.Group: true}}); err != nil {
				return made, fmt.Errorf("made, but not made one of hers: %v", err)
			}
			return made, nil
		case "failed":
			return made, errors.New(firstOf(made.Error, "not made"))
		}
		if time.Now().After(deadline) {
			return made, fmt.Errorf("not told it was made within %s", GroupWait)
		}
		select {
		case <-ctx.Done():
			return made, ctx.Err()
		case <-time.After(GroupPoll):
		}
	}
}
