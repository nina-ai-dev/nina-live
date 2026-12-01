package core

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/tasks"
)

// The persona alone: her own composition (NINA_PERSONA_ROOT: domains/ with its image built, and a map of an empty
// home), no plugin's package, no devices. She starts, has her own tools and no home's, and her timers work.
func TestThePersonaAlone(t *testing.T) {
	root := os.Getenv("NINA_PERSONA_ROOT")
	if root == "" {
		t.Skip("NINA_PERSONA_ROOT is not set")
	}
	old := rigRoot
	rigRoot = root
	defer func() { rigRoot = old }()
	t.Setenv("METIS_HOME_MAP", filepath.Join(root, "world", "home.map.json"))
	r := newRig(t, tasks.Mechanisms{})
	var got []string
	for _, x := range r.k.HomeTools() {
		got = append(got, strings.TrimPrefix(x.Name, "home_"))
	}
	sort.Strings(got)
	if s := strings.Join(got, " "); s != "habits music temperament timers" && s != "escalate habits music temperament timers" {
		t.Errorf("her tools: %s", s)
	}
	if o := r.k.Call(context.Background(), "home_timers", map[string]any{"intent": "SET", "minutes": 30.0}); o.Status != "done" {
		t.Errorf("a timer: %+v", o)
	}
	if o := r.k.Call(context.Background(), "home_lights", map[string]any{"intent": "ON"}); o.Status == "done" || o.Status == "pending" {
		t.Errorf("a light, with no such package: %+v", o)
	}
	if o := r.k.Call(context.Background(), "home_temperament", map[string]any{"intent": "YOURSELF"}); o.Status != "done" && o.Status != "refused" {
		t.Errorf("her temperament's rules do not answer: %+v", o)
	} else {
		t.Logf("temperament YOURSELF: %+v", o)
	}
}
