package app

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/nina-ai-dev/nina-live/chat"
	"github.com/nina-ai-dev/nina-live/core"
	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// pluginHooks is what her plugins call back once she runs (registry.Env's Task, Event, Changed, Strain): her plugins
// are wired before her core opens and before her screens listen, so each is given here as it comes (a channel's
// answer before her task runner, or its event before her screens: an error, or dropped).
type pluginHooks struct {
	mu      sync.RWMutex
	task    func(ctx context.Context, goal string) (string, error)
	event   func(kind string, data map[string]any)
	changed func()
	turns   sync.Map // a task's id → the turn of a known person's direct message, or a group's, behind it (turnOf)
}

// give puts the hooks into each active plugin's Env.
func (h *pluginHooks) give(active []registry.Active) {
	for i := range active {
		active[i].Env.Task = h.Task
		active[i].Env.Event = h.Event
		active[i].Env.Changed = h.Changed
		active[i].Env.Strain = strainOf
	}
}

// turnOf: the turn of a known person's direct message, or a group's, behind a task (chat.TurnOf), by the task's id:
// where its answer goes back to (chat.Turn.Answers).
func (h *pluginHooks) turnOf(task string) (chat.Turn, bool) {
	t, ok := h.turns.Load(task)
	if !ok {
		return chat.Turn{}, false
	}
	return t.(chat.Turn), true
}

func (h *pluginHooks) Task(ctx context.Context, goal string) (string, error) {
	h.mu.RLock()
	t := h.task
	h.mu.RUnlock()
	if t == nil {
		return "", errors.New("no task runner (her config's tasks:)")
	}
	return t(ctx, goal)
}

func (h *pluginHooks) Event(kind string, data map[string]any) {
	h.mu.RLock()
	e := h.event
	h.mu.RUnlock()
	if e != nil {
		e(kind, data)
	}
}

func (h *pluginHooks) Changed() {
	h.mu.RLock()
	c := h.changed
	h.mu.RUnlock()
	if c != nil {
		c()
	}
}

// useCore: her task runner (a plugin's goal as a quiet task: its result is the plugin's, no NOTE) and her settings.
func (h *pluginHooks) useCore(k *core.Core) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.changed = k.WhatsAppChanged
	if k.Tasks == nil {
		return
	}
	h.task = func(ctx context.Context, goal string) (string, error) {
		tctx, tr, chatTurn := taskContext(ctx)
		t := k.Tasks.DelegateContext(tctx, goal, tasks.Quiet)
		if chatTurn && tr.Via != "" { // a known person's or a group's: a stranger's is none
			h.turns.Store(t.ID, tr)
			defer h.turns.Delete(t.ID)
		}
		select {
		case <-t.Done:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if t.Err != nil {
			return "", t.Err
		}
		return strings.TrimSpace(t.Result), nil
	}
}

// taskContext: what a plugin's task carries into its calls: a chat message's turn and its reading (chat.Turn.Reading:
// heard only for the owner's own words), else nothing (a plugin's own task, as before).
func taskContext(ctx context.Context) (context.Context, chat.Turn, bool) {
	tr, ok := chat.TurnOf(ctx)
	if !ok {
		return context.Background(), chat.Turn{}, false
	}
	return tr.Reading(ctx), tr, true
}

func (h *pluginHooks) setEvent(e func(kind string, data map[string]any)) {
	h.mu.Lock()
	h.event = e
	h.mu.Unlock()
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
