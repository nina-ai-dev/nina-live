package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"github.com/nina-ai-dev/nina-live/agenda"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/services/weather"
	"gopkg.in/yaml.v3"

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
	if err := yaml.Unmarshal([]byte("services: {weather: {lat: 59.91, lon: 10.75}}"), &c); err != nil || c.Services.Weather == nil {
		t.Fatal(err)
	}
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

// recRemover is a recorded agenda that takes her own events off (agenda.EventRemover).
type recRemover struct{ recAgenda }

func (r recRemover) RemoveHerEvent(_ context.Context, id, words, _, scope, _ string) (agenda.Removal, error) {
	*r.adds = append(*r.adds, r.who+" unevent "+id+" "+words+" "+scope)
	return agenda.Removal{Event: words}, nil
}

// TestAWrapperKeepsWhatItsAgendaCanDo: the agenda's wrappers (the shopping list's routing, the observer's poke) pass
// an event's removal to the backend that can do it. CONTROL: routed to one that cannot (the household's), it is an
// error, and nothing is asked of the other.
func TestAWrapperKeepsWhatItsAgendaCanDo(t *testing.T) {
	var adds []string
	_, be := keepShopping(map[string]string{"nina_cal": "primary"}, recRemover{recAgenda{"google", &adds}}, recAgenda{"home", &adds},
		map[string]string{"nina_cal": "calendar.nina"})
	o := &observer{poke: make(chan struct{}, 1)}
	ctx := context.Background()
	for _, b := range []agenda.Backend{be, poked{be, o}} {
		er, ok := b.(agenda.EventRemover)
		if !ok {
			t.Fatalf("%T hides what its agenda can do", b)
		}
		if r, err := er.RemoveHerEvent(ctx, "primary", "plants", "", agenda.ScopeAll, agenda.Mark); err != nil || r.Event != "plants" {
			t.Errorf("%T: %+v %v", b, r, err)
		}
		if _, err := er.RemoveHerEvent(ctx, "calendar.nina", "plants", "", "", agenda.Mark); err == nil {
			t.Errorf("CONTROL %T: the household's calendar took an event off", b)
		}
	}
	if strings.Join(adds, "; ") != "google unevent primary plants all; google unevent primary plants all" { // the scope passed on
		t.Fatalf("asked: %v", adds)
	}
	select {
	case <-o.poke:
	default:
		t.Error("a removal did not poke the observer")
	}
}

// TestTheShoppingListStaysTheHouseholds: with Google's agenda by the person's choice, the shopping list is still the
// deployment's (Home Assistant's), written there and read there beside Google's lists; the tasks and calendar Google's.
func TestTheShoppingListStaysTheHouseholds(t *testing.T) {
	var adds []string
	ents, be := keepShopping(map[string]string{"my_tasks": "@default", "shopping": "Shopping list", "nina_cal": "primary"},
		recAgenda{"google", &adds}, recAgenda{"home", &adds}, map[string]string{"shopping": "todo.shopping_list", "nina_cal": "calendar.nina"})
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

// Open-Meteo is read beside Met.no's own (the chance of precipitation, snowfall); with another Met.no (the SITL's
// fake) not unless named, so no test or SITL reaches the real one; "off" never.
func TestOpenMeteoBesideMetNo(t *testing.T) {
	for conf, want := range map[string]string{
		"{lat: 1, lon: 2}": "https://api.open-meteo.com/v1/forecast",
		"{lat: 1, lon: 2, url: http://127.0.0.1:9/met}":                "",
		"{lat: 1, lon: 2, url: http://f/met, open_meteo: http://f/om}": "http://f/om",
		"{lat: 1, lon: 2, open_meteo: off}":                            "",
	} {
		var c Config
		if err := yaml.Unmarshal([]byte("services: {weather: "+conf+"}"), &c); err != nil {
			t.Fatal(err)
		}
		got, err := Direct(c, Backends{Reader: baseReader{}}, registry.Wiring{})
		if err != nil || got.Weather == nil || got.Weather.OpenMeteo != want {
			t.Errorf("%s: Open-Meteo %q, not %q (%v)", conf, got.Weather.OpenMeteo, want, err)
		}
	}
}

// Her own weather (Met.no direct) is the one weather line, named for her place: the integration's weather entities
// (the same forecast under another name) are left out of her context and her screens; its other lines stay.
func TestOneWeatherLineForOnePlace(t *testing.T) {
	var c Config
	if err := yaml.Unmarshal([]byte("services: {weather: {lat: 45.75, lon: 21.23, name: Timișoara, url: http://127.0.0.1:9/met}}"), &c); err != nil {
		t.Fatal(err)
	}
	b := Backends{Reader: baseReader{},
		Observed: func() []string { return []string{"weather (Timișoara): partlycloudy, -4 °C", "Kitchen light: on"} },
		Watch: func(ctx context.Context, _ func(semhome.Event) (semhome.Out, error), line func(key, text string)) {
			line("weather.forecast_home", "weather (Timișoara): partlycloudy, -4 °C")
			line("light.kitchen", "Kitchen light: on")
		}}
	got, err := Direct(c, b, registry.Wiring{})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range got.Observed() {
		if strings.HasPrefix(l, "weather (") {
			t.Errorf("the integration's weather line in her context: %q", l)
		}
	}
	if ls := got.Observed(); len(ls) != 1 || ls[0] != "Kitchen light: on" {
		t.Errorf("CONTROL: the integration's other lines: %q", ls)
	}
	var keys []string
	ctx, cancel := context.WithCancel(context.Background())
	got.Watch(ctx, nil, func(key, _ string) { keys = append(keys, key) })
	cancel()
	for _, k := range keys {
		if strings.HasPrefix(k, "weather.") {
			t.Errorf("the integration's weather entity on her screens: %q", k)
		}
	}
	if len(keys) == 0 || keys[len(keys)-1] != "light.kitchen" {
		t.Errorf("CONTROL: the integration's other entities: %q", keys)
	}
	if w := got.Reader.Weathers(); len(w) != 1 || w[0].Name != "Timișoara" {
		t.Errorf("her weather's name: %v", w)
	}
	if got.Weather.Place() != "Timișoara" || (&weather.Source{}).Place() != "here" {
		t.Errorf("the place: %q", got.Weather.Place())
	}
}

type failedReader struct{ baseReader }

func (failedReader) Items(context.Context, string, string) ([]string, error) {
	return nil, errors.New("fixture internal list response")
}

func (failedReader) Events(context.Context, string, time.Duration, int) ([]string, error) {
	return nil, errors.New("fixture internal calendar response")
}

func (failedReader) Forecast(context.Context, string, string, int) (string, error) {
	return "", errors.New("fixture internal weather response")
}

func TestReadToolsKeepProviderDiagnosticsOffTheTurn(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	live := L.Subscribe(8)
	tools := dialogue.Tools{Funcs: map[string]dialogue.ToolFunc{}}
	for _, tool := range readTools(failedReader{}) {
		tools.Funcs[tool.Name] = func(ctx context.Context, args map[string]any) map[string]any {
			status, text := tool.Call(ctx, args)
			return map[string]any{"status": status, "text": text}
		}
	}
	ctx := context.Background()
	for name, call := range withToolDiagnostics(tools, L, func() float64 { return 100 }).Funcs {
		result := call(ctx, nil)
		text, _ := result["text"].(string)
		if result["status"] != "error" || text == "" || strings.Contains(text, "fixture internal") {
			t.Errorf("%s did not give a display-safe failure", name)
		}
	}
	var entries int
	if err := L.Read(ctx, 0, func(ev nlog.Event) error {
		if ev.Key != "reader" || !strings.Contains(string(ev.Data), "fixture internal") {
			t.Error("the raw provider error was missing")
		}
		entries++
		return nil
	}, nlog.DiagnosticStream); err != nil || entries != 3 {
		t.Fatalf("read private diagnostics: %v, %d entries", err, entries)
	}
	select {
	case <-live:
		t.Error("a diagnostic went to live log subscribers")
	default:
	}
}
