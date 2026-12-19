package core

import (
	"context"
	"github.com/nina-ai-dev/nina-live/internal/rigenv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/dialoguegate"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// liveCatalog is ../catalog with its domains the live workspace's (nina-narratives workspaces/live/domains: the
// devices and the cognition under one director, the redesign's W4), its image built; the test skips without it.
func liveCatalog(t *testing.T) string {
	live := os.Getenv("NINA_TEST_LIVE")
	if live == "" {
		live, _ = filepath.Abs("../../nina-narratives/workspaces/live/domains")
	}
	if _, err := os.Stat(filepath.Join(live, "composition.yaml")); err != nil {
		t.Skipf("no live workspace at %s", live)
	}
	rigenv.Metisc(t)
	cmd := exec.Command(os.Getenv("METISC"), "build", ".")
	cmd.Dir = live
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("metisc build (the live workspace): %v\n%s", err, out)
	}
	// the images it superseded go, as build.sh does: two in build/ and the composition does not open (a checkout
	// moved to a new pin keeps the old one: "no image.json, and 2 images in build/", 2026-12-11)
	if m := regexp.MustCompile(`(?m)^image \S+ (v-[0-9a-f]+)`).FindSubmatch(out); m != nil {
		olds, _ := filepath.Glob(filepath.Join(live, "build", "*.image.v-*"))
		for _, d := range olds {
			if !strings.HasSuffix(d, "."+string(m[1])) {
				os.RemoveAll(d)
			}
		}
	}
	cat, _ := filepath.Abs("../catalog")
	root := t.TempDir()
	for _, f := range []string{"character.yaml", "persona.yaml", "world"} {
		if err := os.Symlink(filepath.Join(cat, f), filepath.Join(root, f)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(live, filepath.Join(root, "domains")); err != nil {
		t.Fatal(err)
	}
	return root
}

func (v *voice) said(words string) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	n := 0
	for _, s := range v.notes {
		if strings.Contains(s, words) {
			n++
		}
	}
	return n
}

// The cognition inside real Nina: a thing the person hands her to keep is brought up once at the next
// conversation (commitments' due and offer, the director's route to attention, its speak on the floor), and
// forgotten when it is done.
func TestTheCognitionBringsUpWhatShesKeeping(t *testing.T) {
	rigRoot = liveCatalog(t)
	defer func() { rigRoot = "" }()
	r := newRig(t, tasks.Mechanisms{})
	k := r.k
	if k.Cognition == nil {
		t.Fatal("the live composition opened without its cognition")
	}
	rt := k.ReportTool()
	// a fact to remember said as a statement ("Keep in mind that Ana prefers tea.": K7, 2026-12-19) is memory's: this
	// card refuses it and names memory's KEEP (dialoguegate NotAsked), and keeps nothing
	told := dialoguegate.WithForce(context.Background(), "statement")
	if st, txt := rt.Call(told, map[string]any{"verb": "KEEP", "words": "Ana prefers tea"}); st != "refused" ||
		!strings.Contains(txt, "call memory with ask KEEP") {
		t.Fatalf("a fact to remember, said as a statement: %s %q", st, txt)
	}
	if st, txt := rt.Call(context.Background(), map[string]any{"verb": "KEEP", "words": "call the plumber"}); st != "done" {
		t.Fatalf("KEEP: %s %s", st, txt)
	}
	time.Sleep(600 * time.Millisecond) // due, offer, the director's forward, enqueue
	if n := r.v.said("call the plumber"); n != 0 {
		t.Fatalf("brought up before a conversation: %d", n)
	}
	k.Woke()
	deadline := time.Now().Add(3 * time.Second)
	for r.v.said("call the plumber") == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := r.v.said("call the plumber"); n != 1 {
		t.Fatalf("brought up %d times at the conversation's start (notes %q)", n, r.v.notes)
	}
	k.Woke() // spoken once: not again at the next floor
	time.Sleep(600 * time.Millisecond)
	if n := r.v.said("call the plumber"); n != 1 {
		t.Fatalf("brought up again unasked: %d", n)
	}
	if st, txt := rt.Call(context.Background(), map[string]any{"verb": "DONE", "words": "the plumber"}); st != "done" {
		t.Fatalf("DONE: %s %s", st, txt)
	}
	deadline = time.Now().Add(3 * time.Second)
	for len(k.Cognition.Kept()) != 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if kept := k.Cognition.Kept(); len(kept) != 0 {
		t.Fatalf("still kept after DONE: %v", kept)
	}
	// the slot again, clean: kept, brought up, done as the first time (no closed entry, no stale report)
	time.Sleep(600 * time.Millisecond)
	if st, txt := rt.Call(context.Background(), map[string]any{"verb": "KEEP", "words": "water the plants"}); st != "done" || !strings.Contains(txt, "water the plants") {
		t.Fatalf("KEEP again: %s %s", st, txt)
	}
	time.Sleep(600 * time.Millisecond)
	k.Woke()
	deadline = time.Now().Add(3 * time.Second)
	for r.v.said("water the plants") == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := r.v.said("water the plants"); n != 1 {
		t.Fatalf("the reused slot brought up %d times", n)
	}
}

// A kept thing is done (put off, asked again) only on the person's words that name it, or right after she brought it
// up: a greeting read as DONE (the office harness, 2026-12-19: "Nina, good morning." forgot "call the invented
// plumber") is refused and it stays kept. CONTROL: with no words of the person's (a task's call), as before.
func TestAKeptThingIsDoneOnlyOnWordsThatNameIt(t *testing.T) {
	rigRoot = liveCatalog(t)
	defer func() { rigRoot = "" }()
	r := newRig(t, tasks.Mechanisms{})
	k := r.k
	if k.Cognition == nil {
		t.Fatal("the live composition opened without its cognition")
	}
	rt := k.ReportTool()
	said := func(words string) context.Context {
		return dialoguegate.WithPersonWords(dialoguegate.WithForce(context.Background(), dialoguegate.Request), words)
	}
	kept := func(words string) bool {
		for _, ws := range k.Cognition.Kept() {
			if ws == words {
				return true
			}
		}
		return false
	}
	if st, txt := rt.Call(said("Remind me next time to call the invented plumber."), map[string]any{"verb": "KEEP", "words": "call the invented plumber"}); st != "done" {
		t.Fatalf("KEEP: %s %s", st, txt)
	}
	for _, verb := range []string{"DONE", "LATER", "AGAIN"} {
		st, txt := rt.Call(said("Nina, good morning."), map[string]any{"verb": verb, "words": "call the invented plumber"})
		if st != "refused" || !strings.Contains(txt, "did not name") {
			t.Fatalf("%s on a greeting: %s %s", verb, st, txt)
		}
	}
	if !kept("call the invented plumber") {
		t.Fatalf("a greeting took it away: %v", k.Cognition.Kept())
	}
	if st, txt := rt.Call(said("I called the plumber, you can drop it."), map[string]any{"verb": "DONE", "words": "the invented plumber"}); st != "done" {
		t.Fatalf("DONE named: %s %s", st, txt)
	}
	deadline := time.Now().Add(3 * time.Second)
	for kept("call the invented plumber") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if kept("call the invented plumber") {
		t.Fatalf("still kept after a DONE that named it: %v", k.Cognition.Kept())
	}
	// right after she brought it up, "drop it" names it by her words
	time.Sleep(600 * time.Millisecond)
	if st, txt := rt.Call(said("Remind me next time to water the plants."), map[string]any{"verb": "KEEP", "words": "water the plants"}); st != "done" {
		t.Fatalf("KEEP again: %s %s", st, txt)
	}
	k.Log.Append(k.Cfg.Now(), "dialog", "reply_done", "", "", map[string]any{"ev": "reply_done", "said": "Good morning. You asked me to remind you: water the plants."}, 1)
	if st, txt := rt.Call(said("Done, you can drop it."), map[string]any{"verb": "DONE", "words": "water the plants"}); st != "done" {
		t.Fatalf("DONE right after she brought it up: %s %s", st, txt)
	}
	// CONTROL: no words of the person's: the call is as before
	time.Sleep(600 * time.Millisecond)
	if st, txt := rt.Call(context.Background(), map[string]any{"verb": "KEEP", "words": "book the invented hall"}); st != "done" {
		t.Fatalf("KEEP (no words): %s %s", st, txt)
	}
	if st, txt := rt.Call(context.Background(), map[string]any{"verb": "DONE", "words": "the invented hall"}); st != "done" {
		t.Fatalf("CONTROL: DONE with no words of the person's: %s %s", st, txt)
	}
}
