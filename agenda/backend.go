package agenda

import (
	"context"
		"errors"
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

// ErrNoItems: the backend cannot list a list's items.
var ErrNoItems = errors.New("the list's items are not known")
