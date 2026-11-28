package app

import (
	"context"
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
