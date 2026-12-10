package app

import (
	"errors"
	"testing"
	"time"
)

// Her home's plugin is started before her, on a procs that has none of her hooks yet (remotehome.go). What it tells
// then is refused in words, so it may tell again, never a nil call (pero, 2026-12-10: tuya's first tick panicked in
// her process and its readings were lost). When she takes the plugin over (adopt), its tells reach her, and its
// first ready, which nobody heard, is given to her. CONTROL: a plugin not ready at the takeover is not said ready.
func TestAPluginStartedBeforeHerTellsLaterAndIsSaidReady(t *testing.T) {
	early := &procs{logf: func(string, ...any) {}, tokens: map[string]string{"tok": "tuya"}, running: map[string]string{"tuya": ""},
		sups: map[string]*plugSup{"tuya": {name: "tuya", state: "ready"}, "slow": {name: "slow", state: "starting"}}}
	for _, s := range early.sups {
		s.pp.Store(early)
	}
	ok, err := early.Action("observe", `{"token":"tok","key":"air","line":"21 degrees"}`)
	if !ok || !errors.Is(err, errNotYet) {
		t.Fatalf("before her: %v %v", ok, err)
	}
	var lines []string
	ready := make(chan string, 4)
	hers := &procs{logf: func(string, ...any) {}, observe: func(key, line string) { lines = append(lines, key+": "+line) },
		ready: func(name string) { ready <- name }}
	hers.adopt(early)
	if ok, err := hers.Action("observe", `{"token":"tok","key":"air","line":"21 degrees"}`); !ok || err != nil || len(lines) != 1 || lines[0] != "plugin:air: 21 degrees" {
		t.Fatalf("after the takeover: %v %v %v", ok, err, lines)
	}
	if early.sups["tuya"].P() != hers {
		t.Error("its supervisor is not hers")
	}
	select {
	case n := <-ready:
		if n != "tuya" {
			t.Errorf("said ready: %s", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("its first ready was not given to her")
	}
	select {
	case n := <-ready:
		t.Errorf("CONTROL: %s said ready, and it is not", n)
	case <-time.After(200 * time.Millisecond):
	}
}
