package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

type fakePhotos struct {
	mu     sync.Mutex
	polls  int
	copied string
}

func (f *fakePhotos) NewPicking(context.Context) (registry.PickerSession, error) {
	return registry.PickerSession{ID: "s1", URI: "https://photos.google.com/picker/s1"}, nil
}
func (f *fakePhotos) Picking(context.Context, string) (registry.PickerSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls++
	return registry.PickerSession{ID: "s1", Done: f.polls >= 1}, nil
}
func (f *fakePhotos) CopyPicked(_ context.Context, id, album string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.copied = id + " → " + album
	return 3, nil
}

// TestAddPhotosShowsTheCodeThenSaysHowMany: the QR code on her screens at once, the copy after Done, the note.
func TestAddPhotosShowsTheCodeThenSaysHowMany(t *testing.T) {
	f := &fakePhotos{}
	var mu sync.Mutex
	var states []string
	var noted string
	tool, _ := pickTool(f, func(kind string, d map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		if kind != "photos_pick" {
			return
		}
		states = append(states, d["state"].(string))
		if d["state"] == "open" && !strings.HasPrefix(d["png"].(string), "data:image/png;base64,") {
			t.Errorf("no QR code: %v", d)
		}
	}, func(_, text string) { mu.Lock(); noted = text; mu.Unlock() })
	st, text := tool.Call(context.Background(), map[string]any{})
	if st != "done" || !strings.Contains(text, "Nina's gallery") {
		t.Fatalf("%s %s", st, text)
	}
	for i := 0; i < 80; i++ {
		mu.Lock()
		n := noted
		mu.Unlock()
		if n != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(states, ",") != "open,copying,done" || noted != "I added 3 photos to Nina's gallery." || f.copied != "s1 → Nina's gallery" {
		t.Fatalf("states %v, noted %q, copied %q", states, noted, f.copied)
	}
}

type stuckPhotos struct {
	fakePhotos
	err error
}

func (f *stuckPhotos) Picking(context.Context, string) (registry.PickerSession, error) {
	return registry.PickerSession{ID: "s1"}, f.err
}

// TestAPickerThatCannotBeFollowedEndsOnHerScreen: polls that fail are in her log and end the picking (it stayed
// on her screen for half an hour with nothing logged, 2026-12-07); her screen's × closes one still waiting.
func TestAPickerThatCannotBeFollowedEndsOnHerScreen(t *testing.T) {
	was, wasF := pickPoll, pickFails
	pickPoll, pickFails = 10*time.Millisecond, 3
	defer func() { pickPoll, pickFails = was, wasF }()
	run := func(f Photos, cancelAfter time.Duration) (states []string, polls int) {
		var mu sync.Mutex
		tool, cancel := pickTool(f, func(kind string, d map[string]any) {
			mu.Lock()
			defer mu.Unlock()
			if kind == "photos_pick_poll" {
				polls++
			} else {
				states = append(states, d["state"].(string))
			}
		}, func(_, _ string) {})
		if st, _ := tool.Call(context.Background(), map[string]any{}); st != "done" {
			t.Fatal(st)
		}
		if cancelAfter > 0 {
			time.Sleep(cancelAfter)
			if !cancel() {
				t.Error("nothing to cancel")
			}
		}
		for i := 0; i < 100; i++ {
			mu.Lock()
			n := len(states)
			mu.Unlock()
			if n >= 2 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), states...), polls
	}
	if s, polls := run(&stuckPhotos{err: errors.New("401 Unauthorized")}, 0); strings.Join(s, ",") != "open,failed" || polls != 3 {
		t.Errorf("failing polls: %v, %d logged", s, polls)
	}
	if s, _ := run(&stuckPhotos{}, 50*time.Millisecond); strings.Join(s, ",") != "open,cancelled" {
		t.Errorf("cancelled: %v", s)
	}
}

// manyPhotos: each picking a new session (s1, s2, …), none ever Done.
type manyPhotos struct {
	fakePhotos
	n int
}

func (f *manyPhotos) NewPicking(context.Context) (registry.PickerSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	id := fmt.Sprintf("s%d", f.n)
	return registry.PickerSession{ID: id, URI: "https://photos.google.com/picker/" + id}, nil
}
func (f *manyPhotos) Picking(_ context.Context, id string) (registry.PickerSession, error) {
	return registry.PickerSession{ID: id}, nil
}

// TestAReplacedPickingsEndNamesItself: Add photos again while a picking waits: the old one's "cancelled" comes after
// the new one's "open" (Pascal, 2026-12-19, R10 S4) and names the old session, so her screen keeps the new QR.
// CONTROL: the open of each names its own session.
func TestAReplacedPickingsEndNamesItself(t *testing.T) {
	f := &manyPhotos{}
	var mu sync.Mutex
	var evs []string
	tool, cancel := pickTool(f, func(kind string, d map[string]any) {
		if kind != "photos_pick" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		id, _ := d["id"].(string)
		evs = append(evs, d["state"].(string)+" "+id)
	}, func(_, _ string) {})
	defer cancel()
	tool.Call(context.Background(), map[string]any{})
	tool.Call(context.Background(), map[string]any{})
	for i := 0; i < 50; i++ {
		mu.Lock()
		n := len(evs)
		mu.Unlock()
		if n >= 3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(evs, ",") != "open s1,open s2,cancelled s1" {
		t.Fatalf("her screen was told %v; want the replaced picking's end to name s1", evs)
	}
}
