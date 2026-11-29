package app

import (
	"context"
	"strings"
	"testing"
	"time"

	registry "github.com/nina-ai-dev/nina-live/plugin"
)

type baseReader struct{}

func (baseReader) Lists() []Named { return []Named{{ID: "todo.shopping_list", Name: "Shopping list"}} }
func (baseReader) Items(context.Context, string, string) ([]string, error) {
	return []string{"Milk"}, nil
}
func (baseReader) Calendars() []Named { return []Named{{ID: "calendar.nina", Name: "Nina"}} }
func (baseReader) Events(context.Context, string, time.Duration, int) ([]string, error) {
	return nil, nil
}
func (baseReader) Weathers() []Named { return []Named{{ID: "weather.home", Name: "Home"}} }
func (baseReader) Forecast(context.Context, string, string, int) (string, error) {
	return "today cloudy", nil
}

// TestServicesAreSwitchesPartByPart: no services, the deployment's backends as given; the weather on
// Met.no leaves the lists and calendars to the deployment's reader; the agenda on Google needs a token.
func TestServicesAreSwitchesPartByPart(t *testing.T) {
	b := Backends{Reader: baseReader{}}
	got, err := Direct(Config{}, b, registry.Wiring{})
	if err != nil || got.Reader != b.Reader || got.Observed != nil {
		t.Fatalf("no services: %v %v", got, err)
	}
	var c Config
	c.Services.Weather = &struct {
		Lat float64 `yaml:"lat"`
		Lon float64 `yaml:"lon"`
		URL string  `yaml:"url"`
	}{45.75, 21.23, ""}
	got, err = Direct(c, b, registry.Wiring{})
	if err != nil {
		t.Fatal(err)
	}
	if w := got.Reader.Weathers(); len(w) != 1 || w[0].ID != "metno" {
		t.Fatalf("weathers: %v", w)
	}
	if l := got.Reader.Lists(); len(l) != 1 || l[0].ID != "todo.shopping_list" {
		t.Fatalf("lists: %v", l)
	}
	gl := googleLists{}
	got, err = Direct(c, b, registry.Wiring{Lists: gl, Lines: []func(context.Context) []registry.Line{gl.lines}})
	if err != nil {
		t.Fatal(err)
	}
	if l := got.Reader.Lists(); len(l) != 1 || l[0].ID != "g1" {
		t.Fatalf("a plugin's lists over the deployment's: %v", l)
	}
	if w := got.Reader.Weathers(); len(w) != 1 || w[0].ID != "metno" {
		t.Fatalf("the weather stays: %v", w)
	}
}

type googleLists struct{}

func (googleLists) Lists() []Named { return []Named{{ID: "g1", Name: "My Tasks"}} }
func (googleLists) Items(context.Context, string, string) ([]string, error) {
	return nil, nil
}
func (googleLists) Calendars() []Named { return []Named{{ID: "primary", Name: "your calendar"}} }
func (googleLists) Events(context.Context, string, time.Duration, int) ([]string, error) {
	return nil, nil
}
func (googleLists) lines(context.Context) []registry.Line {
	return []registry.Line{{Key: "list:g1", Text: "My Tasks: empty"}}
}

type recAgenda struct {
	who  string
	adds *[]string
}

func (r recAgenda) CreateEvent(_ context.Context, id, summary, _, _, _ string) error {
	*r.adds = append(*r.adds, r.who+" event "+id+" "+summary)
	return nil
}
func (r recAgenda) AddItem(_ context.Context, id, summary, _, _ string) error {
	*r.adds = append(*r.adds, r.who+" add "+id+" "+summary)
	return nil
}
func (r recAgenda) RemoveItem(_ context.Context, id, item string) error {
	*r.adds = append(*r.adds, r.who+" remove "+id+" "+item)
	return nil
}
func (r recAgenda) Items(context.Context, string) ([]string, error) { return nil, nil }

// TestTheShoppingListStaysTheHouseholds: with Google's agenda by the person's choice, the shopping list is still the
// deployment's (Home Assistant's), written there and read there beside Google's lists; the tasks and calendar Google's.
func TestTheShoppingListStaysTheHouseholds(t *testing.T) {
	var adds []string
	ents, be := keepShopping(map[string]string{"my_tasks": "@default", "shopping": "Shopping list", "nina_cal": "primary"},
		recAgenda{"google", &adds}, recAgenda{"home", &adds})
	if ents["shopping"] != "todo.shopping_list" || ents["my_tasks"] != "@default" {
		t.Fatalf("handles: %v", ents)
	}
	ctx := context.Background()
	be.AddItem(ctx, ents["shopping"], "milk", "", "")
	be.AddItem(ctx, ents["my_tasks"], "call the plumber", "", "")
	be.CreateEvent(ctx, ents["nina_cal"], "dinner", "", "", "")
	if strings.Join(adds, "; ") != "home add todo.shopping_list milk; google add @default call the plumber; google event primary dinner" {
		t.Fatalf("writes: %v", adds)
	}
	got, err := Direct(Config{}, Backends{Reader: baseReader{}}, registry.Wiring{Lists: googleLists{}})
	if err != nil {
		t.Fatal(err)
	}
	got.Reader.(*mixed).keep(baseReader{}, "todo.shopping_list")
	if l := got.Reader.Lists(); len(l) != 2 || l[0].ID != "g1" || l[1].ID != "todo.shopping_list" {
		t.Fatalf("lists: Google's and the household's: %v", l)
	}
}
