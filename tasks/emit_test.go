package tasks

import (
	"context"
	"sync"
	"testing"
)

// Each tool call of a task is an event on her stream, task_tool {task, name, args, error, result}, so that what a
// plugin answered her task is seen live (nina-testing's sunny-day calls, 2026-12-19: her tasks' calls were in her log
// only). CONTROL: with no Emit, the task runs the same.
func TestATasksToolCallsAreOnHerStream(t *testing.T) {
	for _, emit := range []bool{true, false} {
		g := newLimitRig(t, "faux-emit", 6, call("lookup"), call("nope"), say("Done."))
		var mu sync.Mutex
		var evs []map[string]any
		if emit {
			g.r.cfg.Emit = func(kind string, data map[string]any) {
				mu.Lock()
				defer mu.Unlock()
				if kind == "task_tool" {
					evs = append(evs, data)
				}
			}
		}
		task := g.r.DelegateContext(context.Background(), "find the train", "important")
		<-task.Done
		if task.Calls != 2 {
			t.Fatalf("emit %v: %d calls (want 2)", emit, task.Calls)
		}
		mu.Lock()
		got := evs
		mu.Unlock()
		if !emit {
			if len(got) != 0 {
				t.Fatalf("CONTROL: %v", got)
			}
			continue
		}
		if len(got) != 2 || got[0]["name"] != "lookup" || got[1]["name"] != "nope" || got[0]["task"] != task.ID {
			t.Fatalf("events: %v", got)
		}
		if r, _ := got[0]["result"].(string); r == "" {
			t.Fatalf("lookup's result not carried: %v", got[0])
		}
	}
}
