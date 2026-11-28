package plugin

import (
	"context"
	"errors"
	"testing"

	"github.com/nina-ai-dev/nina-live/setup"
	"github.com/nina-ai-dev/nina-live/tasks"
)

type fake struct {
	name  string
	tools []string
	steps []string
	err   error
	got   *Env
}

func (f *fake) Name() string { return f.name }
func (f *fake) Wire(ctx context.Context, env Env, w *Wiring) error {
	if f.got != nil {
		*f.got = env
	}
	for _, t := range f.tools {
		w.Tools = append(w.Tools, tasks.Tool{Name: t})
	}
	w.Albums = func(context.Context) ([]string, error) { return []string{f.name}, nil }
	return f.err
}
func (f *fake) Integrations() []setup.Integration {
	var out []setup.Integration
	for _, s := range f.steps {
		out = append(out, setup.Integration{ID: s})
	}
	return out
}

type nameOnly struct{ n string }

func (p nameOnly) Name() string { return p.n }

// A registered plugin is active only when the deployment lists it, in the list's order; it fills what the
// deployment left empty (the first wins) and adds its tools and its setup steps; one's error leaves the rest.
func TestTheRegistryWiresTheListedPlugins(t *testing.T) {
	var env Env
	Register(&fake{name: "t-google", tools: []string{"photos_pick"}, steps: []string{"google"}, got: &env})
	Register(&fake{name: "t-ha", tools: []string{"ha_find"}, steps: []string{"home_assistant"}})
	Register(&fake{name: "t-broken", err: errors.New("no token")})
	Register(nameOnly{"t-cards-only"})
	list := []Listed{
		{Name: "t-ha", Dir: "/repo/nina-ha-plugin"},
		{Name: "t-not-linked"}, // listed, no Go part in this binary: its cards only
		{Name: "t-google", Dir: "/repo/g", Config: map[string]any{"calendar": "primary"}},
		{Name: "t-broken"},
		{Name: "t-cards-only"},
		{Name: "t-ha"}, // twice: once
	}
	act := Activate(list, func(s string) string { return s }, t.Logf)
	if len(act) != 4 || act[0].Name() != "t-ha" || act[1].Name() != "t-google" {
		t.Fatalf("active: %v", act)
	}
	w := Wiring{}
	errs := Wire(context.Background(), act, &w)
	if len(errs) != 1 {
		t.Fatalf("errors: %v", errs)
	}
	if len(w.Tools) != 2 || w.Tools[0].Name != "ha_find" || w.Tools[1].Name != "photos_pick" {
		t.Fatalf("tools: %v", w.Tools)
	}
	if a, _ := w.Albums(context.Background()); a[0] != "t-ha" {
		t.Fatalf("the first fills an empty part: %v", a)
	}
	if env.Dir != "/repo/g" || env.Config["calendar"] != "primary" || env.Name != "t-google" {
		t.Fatalf("its env: %+v", env)
	}
	ints := SetupIntegrations(act)
	if len(ints) != 2 || ints[0].ID != "home_assistant" || ints[1].ID != "google" {
		t.Fatalf("setup: %v", ints)
	}
	have := func(context.Context) ([]string, error) { return []string{"the deployment's"}, nil }
	w2 := Wiring{Albums: have}
	Wire(context.Background(), act, &w2)
	if a, _ := w2.Albums(context.Background()); a[0] != "the deployment's" {
		t.Fatal("the deployment's part stays the deployment's")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a name registered twice panics")
		}
	}()
	Register(nameOnly{"t-ha"})
}
