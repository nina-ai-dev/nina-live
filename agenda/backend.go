package agenda

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Backend keeps the agenda's calendars and lists: the far end of the package's host (the redesign's
// Google services, s-b478fe59: the rules and the host are the same whichever keeps them). An id is
// the Host's Entities value for a target: a Home Assistant entity, a Google calendar or task list.
type Backend interface {
	// CreateEvent puts an event in a calendar; start and end in local time, "2006-01-02 15:04:05"
	CreateEvent(ctx context.Context, id, summary, start, end, note string) error
	// AddItem puts an item on a list; due "2006-01-02" or ""
	AddItem(ctx context.Context, id, summary, due, note string) error
	// RemoveItem takes an item off a list, by its own name on it
	RemoveItem(ctx context.Context, id, item string) error
	// Items are a list's open items (ErrNoItems: not known; an item is then removed by its name as said)
	Items(ctx context.Context, id string) ([]string, error)
}

// EventRemover is a backend that can take one of her own events off a calendar (the agenda's remove_cal, as her
// task's google_calendar_remove does; nina-controller, 2026-12-12): the one event within the next 60 days whose
// title has the words (on day, "2006-01-02", when one is given), and only if it carries her mark and has nobody
// invited. Anything else is left, and the Removal says why. A backend without it takes nothing off a calendar. scope
// is the person's word on a repeating event (ScopeOne, ScopeAll, "" not said: then it is left, LeftRepeating).
type EventRemover interface {
	RemoveHerEvent(ctx context.Context, id, words, day, scope, mark string) (Removal, error)
}

// EventChecker is a backend that can say what RemoveHerEvent would do, doing nothing: the same event found by the
// same rule, and the same reason it would be left. Optional: a backend without it is not asked, and a removal of the
// person's own event is then refused only when it is tried (after her consent's question, where one is asked).
type EventChecker interface {
	CheckHerEvent(ctx context.Context, id, words, day, scope, mark string) (Removal, error)
}

// CheckHerEvent: b's own check (EventChecker), or ok false: b cannot say before it tries. A wrapper of backends keeps
// what it wraps can do by calling this.
func CheckHerEvent(ctx context.Context, b Backend, id, words, day, scope, mark string) (r Removal, ok bool, err error) {
	c, ok := b.(EventChecker)
	if !ok {
		return Removal{}, false, nil
	}
	r, err = c.CheckHerEvent(ctx, id, words, day, scope, mark)
	return r, true, err
}

// Removal is what RemoveHerEvent did: Left empty, the event was taken off; else why it was left.
type Removal struct {
	Left  Left   `json:"left,omitempty"`  // LeftTheirs, LeftShared, LeftUnclear, LeftRepeating, LeftReadonly
	Event string `json:"event,omitempty"` // the event ("Water the plants (2026-12-08 09:00)"), or the several
	Scope string `json:"scope,omitempty"` // a repeating event's: ScopeOne (that occurrence) or ScopeAll (every one)
}

// Left: why an event was left on the calendar, a constant of the agenda card's closed type left_why (its rules'
// left_event(left_why, target)): the same five, which TestTheReasonsAreTheCardsLeftWhy holds to the card.
type Left string

const (
	LeftTheirs    Left = "theirs"    // the person's own: it does not carry her mark
	LeftShared    Left = "shared"    // people are invited to it
	LeftUnclear   Left = "unclear"   // no event has the words, or several have
	LeftRepeating Left = "repeating" // it repeats, and the person said neither one occurrence nor all of them
	LeftReadonly  Left = "readonly"  // that calendar is one she may only read
)

// Lefts: every reason, as the card's left_why has them.
var Lefts = []Left{LeftTheirs, LeftShared, LeftUnclear, LeftRepeating, LeftReadonly}

// Known: the reason, or unclear when a backend said one the card has not (nothing taken off, and she asks its day).
func (l Left) Known() Left {
	if slices.Contains(Lefts, l) {
		return l
	}
	return LeftUnclear
}

// Atom: the host's line for the agenda's rules, left_event(REASON, TARGET), asserted.
func (l Left) Atom(target string) string {
	return fmt.Sprintf("+left_event(%s,%s)", l, target)
}

// A repeating event's scope, as the person said it (the agenda's scope slot).
const (
	ScopeOne = "one" // just this occurrence (its day)
	ScopeAll = "all" // every occurrence
)

// ErrNoItems: the backend cannot list a list's items.
var ErrNoItems = errors.New("the list's items are not known")
