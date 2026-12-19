package core

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/music"
	"github.com/nina-ai-dev/nina-live/tasks"
)

func TestTheRecallQueryIsTheKeyWords(t *testing.T) {
	for q, want := range map[string]string{
		"what's on Friday?":                     `"friday"`,
		"What did I tell you about the plumber": `"plumber"`,
		"dentist, Friday dentist":               `"dentist" OR "friday"`,
		"what was it?":                          ``,
	} {
		if got := ftsQuery(q); got != want {
			t.Errorf("ftsQuery(%q) = %s, want %s", q, got, want)
		}
	}
}

func memoryCall(t *testing.T, tl tasks.Tool, args map[string]any) string {
	t.Helper()
	st, text := tl.Call(context.Background(), args)
	if st != "done" {
		t.Fatalf("%s %v: %s %s", tl.Name, args, st, text)
	}
	return text
}

// TestMemoryAndRecall: what played last, what the person likes (kept, skipped, said) and what they said are the
// voice's to ask (the memory and recall tools), from the semantic world's taste and the log; and they are still
// there after a restart.
func TestMemoryAndRecall(t *testing.T) {
	var mu sync.Mutex
	var played []string
	rigMusic = &music.Host{KeepAfter: 500 * time.Millisecond, SkipWithin: 2 * time.Second, // kept, then left within the skip window
		Backend: haMusic{Call: func(_ context.Context, domain, service string, data map[string]any) error {
			mu.Lock()
			defer mu.Unlock()
			if service == "play_media" {
				played = append(played, data["media_content_id"].(string))
			}
			return nil
		}},
		Search: func(_ context.Context, tag, words string) ([]music.Station, error) {
			return []music.Station{{Name: strings.ToUpper(tag[:1]) + tag[1:] + " FM", URL: "http://radio/" + tag, Tags: []string{tag}}}, nil
		}}
	rigLog = filepath.Join(t.TempDir(), "nina.db")
	defer func() { rigMusic, rigLog = nil, "" }()
	nothing := func(r *rig) {
		if s := memoryCall(t, r.k.MemoryTool(), map[string]any{"ask": "LAST"}); !strings.Contains(s, "Nothing has played") {
			t.Fatalf("LAST before any music: %s", s)
		}
		if s := memoryCall(t, r.k.MemoryTool(), map[string]any{"ask": "LIKES"}); !strings.Contains(s, "not learned") {
			t.Fatalf("LIKES before any evidence: %s", s)
		}
	}

	r := newRig(t, tasks.All)
	nothing(r)
	// jazz, kept on (KeepAfter): liked
	homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": "jazz", "words": "some jazz"})
	waitHeard(t, r.v, "You kept jazz (Jazz FM) on")
	if s := memoryCall(t, r.k.MemoryTool(), map[string]any{"ask": "LAST"}); !strings.Contains(s, "Playing now: Jazz FM (jazz") {
		t.Fatalf("LAST while jazz plays: %s", s)
	}
	likeCtx := dialoguegate.WithPersonWords(context.Background(), "This is great, I love it")
	if status, reply := r.k.MemoryTool().Call(likeCtx, map[string]any{"ask": "TELL", "liked": true, "playing": true}); status != "done" {
		t.Fatalf("TELL: %s %s", status, reply)
	}
	// jazz kept, then left at once for rock: no skip (its evidence was in)
	// rock, and the person says they dislike it: TELL
	homeCall(t, r.k, "home_music", map[string]any{"intent": "PLAY", "genre": "rock", "words": "some rock"})
	time.Sleep(200 * time.Millisecond)
	tell := r.k.MemoryTool()
	if status, reply := tell.Call(dialoguegate.WithPersonWords(context.Background(), "I don’t like this station."), map[string]any{"ask": "TELL", "playing": true}); status != "refused" {
		t.Fatalf("TELL without a polarity: %s %s", status, reply)
	}
	// a liking of something that is not playing is not noted of what plays (voice-explore, book 1 ch. III: "I love
	// Nina Simone" was noted as a love of the classical station), nor one that does not say what it is of
	simone := dialoguegate.WithPersonWords(context.Background(), "I love Nina Simone. Could you play her instead?")
	if status, reply := tell.Call(simone, map[string]any{"ask": "TELL", "liked": true, "playing": false}); status != "refused" ||
		!strings.Contains(reply, "Nothing was noted") || !strings.Contains(reply, "Rock FM") {
		t.Fatalf("TELL of what is not playing: %s %s", status, reply)
	}
	if status, reply := tell.Call(simone, map[string]any{"ask": "TELL", "liked": true}); status != "refused" {
		t.Fatalf("TELL not saying whether it is of what plays: %s %s", status, reply)
	}
	tellCtx := dialoguegate.WithPersonWords(context.Background(), "I don’t like this station.")
	if status, reply := tell.Call(tellCtx, map[string]any{"ask": "TELL", "liked": false, "playing": true}); status != "done" || !strings.Contains(reply, "does not like Rock FM") {
		t.Fatalf("TELL: %s %s", status, reply)
	}
	homeCall(t, r.k, "home_music", map[string]any{"intent": "STOP"})
	time.Sleep(200 * time.Millisecond)
	if st, s := r.k.MemoryTool().Call(context.Background(), map[string]any{"ask": "TELL", "liked": true, "playing": true}); st != "refused" {
		t.Fatalf("TELL with nothing playing: %s %s", st, s)
	}
	last := memoryCall(t, r.k.MemoryTool(), map[string]any{"ask": "LAST"})
	if strings.Contains(last, "Playing now") || !strings.Contains(last, "Rock FM") || !strings.Contains(last, "Jazz FM") ||
		strings.Index(last, "Rock FM") > strings.Index(last, "Jazz FM") {
		t.Fatalf("LAST after the music stopped (rock, then jazz): %s", last)
	}
	likes := memoryCall(t, r.k.MemoryTool(), map[string]any{"ask": "LIKES", "kind": "music"})
	liked, disliked, _ := strings.Cut(likes, "Not liked")
	if !strings.Contains(liked, "Jazz FM") || !strings.Contains(disliked, "Rock FM") || strings.Contains(likes, "Unsure") {
		t.Fatalf("LIKES: %s", likes)
	}
	// what was said, and what played, for recall; the question itself is no answer
	say := func(text string) {
		ev, _ := r.k.Log.Append(r.k.Cfg.Now(), "dialog", "typed", "", "", map[string]any{"text": text}, 1)
		r.k.Log.Episode(ev, text)
		r.k.Log.Append(r.k.Cfg.Now(), "dialog", "turn", "", "", map[string]any{"text": text}, 1)
	}
	say("I have the dentist on Friday at ten.")
	say("What did I tell you about Friday?")
	got := memoryCall(t, r.k.Recall(), map[string]any{"query": "What did I tell you about Friday?"})
	if !strings.Contains(got, "dentist on Friday") || strings.Contains(got, "What did I tell you") {
		t.Fatalf("recall Friday: %s", got)
	}
	if got := memoryCall(t, r.k.Recall(), map[string]any{"query": "jazz"}); !strings.Contains(got, "played Jazz FM") {
		t.Fatalf("recall jazz (what played): %s", got)
	}

	// a fact to keep: recall finds it
	keepCtx := dialoguegate.WithPersonWords(context.Background(), "Remember that my sister's birthday is on March 3rd.")
	if status, reply := r.k.MemoryTool().Call(keepCtx, map[string]any{"ask": "KEEP", "fact": "my sister's birthday is on March 3rd"}); status != "done" {
		t.Fatalf("KEEP: %s %s", status, reply)
	}
	if got := memoryCall(t, r.k.Recall(), map[string]any{"query": "when is my sister's birthday?"}); !strings.Contains(got, "March 3rd") {
		t.Fatalf("recall a kept fact: %s", got)
	}

	// a restart: the same log, the same memory
	r.stop()
	time.Sleep(300 * time.Millisecond)
	r.k.Log.Close()
	r2 := newRig(t, tasks.All)
	if s := memoryCall(t, r2.k.MemoryTool(), map[string]any{"ask": "LAST"}); s != last {
		t.Fatalf("LAST after a restart:\n%s\nwas:\n%s", s, last)
	}
	if s := memoryCall(t, r2.k.MemoryTool(), map[string]any{"ask": "LIKES"}); s != likes {
		t.Fatalf("LIKES after a restart:\n%s\nwas:\n%s", s, likes)
	}
	if got := memoryCall(t, r2.k.Recall(), map[string]any{"query": "dentist"}); !strings.Contains(got, "dentist on Friday") {
		t.Fatalf("recall after a restart: %s", got)
	}
}

// TestMemoryKeepsNoNames: who somebody is is told's (home_told), a note is memory's; memory's KEEP offering "a name" led
// her voice to note "the spare key is under the blue pot" with told, as the person's name (Pascal's harness,
// 2026-12-19). Its description sends names to told and keeps the note's own example.
func TestMemoryKeepsNoNames(t *testing.T) {
	d := (&Core{}).memoryTool(false).Description
	if strings.Contains(d, "a name,") || !strings.Contains(d, "not who somebody is (home_told)") {
		t.Errorf("memory's KEEP still takes names: %s", d)
	}
	if !strings.Contains(d, "spare key") { // CONTROL: a note of where a thing is stays memory's
		t.Errorf("memory's KEEP lost its note: %s", d)
	}
}
