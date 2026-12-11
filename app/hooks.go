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
	// turns: the words of a known person's direct message behind a task (chat.TurnOf), by the task's id: their own
	// request, for her registry of held calls (confirm.go). A group's message is never one.
	turns sync.Map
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
		t := k.Tasks.Delegate(goal, tasks.Quiet)
		if tr, ok := chat.TurnOf(ctx); ok && tr.Via == "direct" {
			h.turns.Store(t.ID, tr.Words)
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
