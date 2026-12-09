package weather

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMetNoInHomeAssistantsWords(t *testing.T) {
	loc := time.Local
	start := time.Date(2026, 11, 28, 0, 0, 0, 0, loc)
	var ts []string
	for h := 0; h < 48; h++ { // two days, hourly: today rain in the morning, cloudy at noon; tomorrow sunny
		at := start.Add(time.Duration(h) * time.Hour)
		sym, rain, temp := "cloudy", 0.0, 2.0+float64(h%24)/4
		if h < 9 {
			sym, rain = "lightrain", 0.5
		}
		if h >= 24 {
			sym = "clearsky_day"
		}
		ts = append(ts, fmt.Sprintf(`{"time":%q,"data":{"instant":{"details":{"air_temperature":%.1f}},"next_1_hours":{"summary":{"symbol_code":%q},"details":{"precipitation_amount":%.1f}}}}`,
			at.UTC().Format(time.RFC3339), temp, sym, rain))
	}
	body := `{"properties":{"timeseries":[` + strings.Join(ts, ",") + `]}}`
	agent := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.Header.Get("User-Agent")
		w.Write([]byte(body))
	}))
	defer srv.Close()
	s := &Source{Lat: 59.91, Lon: 10.75, URL: srv.URL, Now: func() time.Time { return start.Add(8 * time.Hour) }}
	f, err := s.Forecast(context.Background(), "daily", 5)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(f, "today cloudy 2/8 °C 4.5 mm, ") || !strings.Contains(f, " sunny 2/8 °C") {
		t.Fatalf("daily: %s", f)
	}
	l, _ := s.Line(context.Background())
	if l != "weather (here): rainy, 4 °C" {
		t.Fatalf("now: %s", l)
	}
	if !strings.Contains(agent, "nina-live") {
		t.Fatalf("user agent: %q", agent)
	}
	for sym, want := range map[string]string{"clearsky_night": "clear-night", "fair_day": "partlycloudy", "heavyrain": "pouring",
		"rainshowersandthunder_day": "lightning-rainy", "lightsleet": "snowy-rainy", "snow": "snowy", "fog": "fog"} {
		if got := Condition(sym); got != want {
			t.Errorf("%s: %s, want %s", sym, got, want)
		}
	}
}

// the complete forecast as her weather card's series: hours then six-hour steps, what Met.no leaves out absent,
// and no request before its Expires (then If-Modified-Since, a 304 keeping what she has)
func TestSeriesExpiresAndFeelsLike(t *testing.T) {
	start := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	body := `{"properties":{"timeseries":[` +
		`{"time":"2026-11-29T10:00:00Z","data":{"instant":{"details":{"air_temperature":2,"relative_humidity":80,"wind_speed":5,"wind_from_direction":270,"cloud_area_fraction":90,"cloud_area_fraction_low":60,"air_pressure_at_sea_level":1021}},"next_1_hours":{"summary":{"symbol_code":"cloudy"},"details":{"precipitation_amount":0.4}}}},` +
		`{"time":"2026-12-02T12:00:00Z","data":{"instant":{"details":{"air_temperature":-3}},"next_6_hours":{"summary":{"symbol_code":"snow"},"details":{"precipitation_amount":3}}}}]}}`
	calls, ims := 0, ""
	expires := start.Add(2 * time.Hour)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		ims = r.Header.Get("If-Modified-Since")
		w.Header().Set("Expires", expires.Format(http.TimeFormat))
		w.Header().Set("Last-Modified", start.Format(http.TimeFormat))
		if ims != "" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()
	now := start
	s := &Source{URL: srv.URL, Now: func() time.Time { return now }}
	hs, err := s.Series(context.Background())
	if err != nil || len(hs) != 2 {
		t.Fatalf("series: %v %v", hs, err)
	}
	h := hs[0]
	if h.Hours != 1 || *h.Rain != 0.4 || *h.Hum != 80 || *h.Low != 60 || *h.Pres != 1021 || h.Sym != "cloudy" || h.Mid != nil {
		t.Fatalf("an hour: %+v", h)
	}
	if h.Feels >= h.Temp { // 2 °C in 18 km/h of wind: colder than it reads
		t.Fatalf("feels like %.1f at %.1f °C", h.Feels, h.Temp)
	}
	if d := hs[1]; d.Hours != 6 || *d.Rain != 3 || d.Hum != nil || d.Wind != nil || d.Feels != d.Temp {
		t.Fatalf("a six-hour step: %+v", d)
	}
	now = start.Add(time.Hour) // before Met.no's Expires: no request
	s.Series(context.Background())
	if calls != 1 {
		t.Fatalf("asked again before its Expires: %d", calls)
	}
	now = start.Add(3 * time.Hour) // after: asked with If-Modified-Since; a 304 keeps the forecast
	if hs, err := s.Series(context.Background()); err != nil || calls != 2 || ims == "" {
		t.Fatalf("after Expires: calls %d, If-Modified-Since %q, %v", calls, ims, err)
	} else if len(hs) != 1 { // from this hour on: the 10:00 hour is past
		t.Fatalf("from now on: %d", len(hs))
	}
	if f := FeelsLike(32, ptr(70), nil); f < 36 { // hot and humid: the heat index
		t.Fatalf("heat index: %.1f", f)
	}
}

func ptr(v float64) *float64 { return &v }

// Open-Meteo fills what Met.no leaves out: the chance of precipitation (Met.no's kept where it gives one) and
// snowfall, each Met.no step taking Open-Meteo's hours inside it (its values are for the hour before their time).
// Open-Meteo failing leaves them out, never the forecast.
func TestOpenMeteoFillsTheChanceAndTheSnow(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	met := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"properties":{"timeseries":[` +
			`{"time":"2026-12-02T10:00:00Z","data":{"instant":{"details":{"air_temperature":1}},"next_1_hours":{"summary":{"symbol_code":"snow"},"details":{"precipitation_amount":0.5}}}},` +
			`{"time":"2026-12-02T11:00:00Z","data":{"instant":{"details":{"air_temperature":1}},"next_1_hours":{"summary":{"symbol_code":"rain"},"details":{"precipitation_amount":0.2,"probability_of_precipitation":40}}}},` +
			`{"time":"2026-12-03T00:00:00Z","data":{"instant":{"details":{"air_temperature":-2}},"next_6_hours":{"summary":{"symbol_code":"snow"},"details":{"precipitation_amount":3}}}},` +
			`{"time":"2026-12-12T00:00:00Z","data":{"instant":{"details":{"air_temperature":-2}},"next_6_hours":{"summary":{"symbol_code":"cloudy"},"details":{"precipitation_amount":0}}}}]}}`))
	}))
	defer met.Close()
	fail, asked := false, 0
	om := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if fail {
			w.WriteHeader(503)
			return
		}
		q := r.URL.Query()
		if q.Get("timeformat") != "unixtime" || q.Get("latitude") != "45.7500" || !strings.Contains(q.Get("hourly"), "precipitation_probability") {
			t.Errorf("the request: %s", r.URL.RawQuery)
		}
		var ts, pop, snow []string
		for i := 0; i <= 24; i++ { // 10:00 … next day 10:00: hour i's values are for the hour before it
			ts = append(ts, fmt.Sprint(t0.Add(time.Duration(i)*time.Hour).Unix()))
			pop = append(pop, fmt.Sprint(i*3))
			snow = append(snow, "0.1")
		}
		fmt.Fprintf(w, `{"hourly":{"time":[%s],"precipitation_probability":[%s],"snowfall":[%s]}}`, strings.Join(ts, ","), strings.Join(pop, ","), strings.Join(snow, ","))
	}))
	defer om.Close()
	now := t0
	s := &Source{URL: met.URL, OpenMeteo: om.URL, Lat: 45.75, Lon: 21.23, Now: func() time.Time { return now }}
	hs, err := s.Series(context.Background())
	if err != nil || len(hs) != 4 {
		t.Fatalf("series: %d %v", len(hs), err)
	}
	near := func(p *float64, v float64) bool { return p != nil && math.Abs(*p-v) < 1e-9 }
	if !near(hs[0].PoP, 3) || !near(hs[0].Snow, 0.1) { // 10:00 for an hour: Open-Meteo's 11:00 (i=1)
		t.Errorf("an hour: pop %v snow %v", hs[0].PoP, hs[0].Snow)
	}
	if !near(hs[1].PoP, 40) { // Met.no's own chance kept
		t.Errorf("Met.no's chance replaced: %v", *hs[1].PoP)
	}
	if !near(hs[2].PoP, 60) || !near(hs[2].Snow, 0.6) { // 00:00 for six hours: 01:00 … 06:00 (i=15…20): the highest, the sum
		t.Errorf("a six-hour step: pop %v snow %v", hs[2].PoP, hs[2].Snow)
	}
	if hs[3].PoP != nil || hs[3].Snow != nil { // past Open-Meteo's hours: absent, not zero
		t.Errorf("no hours from Open-Meteo, yet %v %v", hs[3].PoP, hs[3].Snow)
	}
	s.Series(context.Background())
	if asked != 1 {
		t.Errorf("asked %d times within the hour", asked)
	}
	// Open-Meteo failing: the forecast as Met.no gives it, nothing made up
	fail, now = true, t0.Add(2*time.Hour)
	s2 := &Source{URL: met.URL, OpenMeteo: om.URL, Now: func() time.Time { return t0 }}
	hs, err = s2.Series(context.Background())
	if err != nil || len(hs) != 4 || hs[0].PoP != nil || hs[0].Snow != nil || !near(hs[1].PoP, 40) {
		t.Fatalf("with Open-Meteo down: %v %+v", err, hs)
	}
	// none named: never asked
	asked = 0
	(&Source{URL: met.URL, Now: func() time.Time { return t0 }}).Series(context.Background())
	if asked != 0 {
		t.Errorf("asked with no Open-Meteo named")
	}
}

// Her place set while she runs (the user, 2026-12-09: her place typed in her setup, no restart): no forecast before a
// place; a new place asked for at once, what was kept for the one before dropped.
func TestAPlaceSetWhileSheRuns(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RawQuery)
		w.Header().Set("Expires", now.Add(time.Hour).Format(http.TimeFormat))
		fmt.Fprintf(w, `{"properties":{"timeseries":[{"time":%q,"data":{"instant":{"details":{"air_temperature":5}},"next_1_hours":{"summary":{"symbol_code":"cloudy"},"details":{"precipitation_amount":0}}}}]}}`,
			now.Format(time.RFC3339))
	}))
	defer srv.Close()
	s := &Source{URL: srv.URL, Unset: true, Now: func() time.Time { return now }}
	ctx := context.Background()
	if _, err := s.Line(ctx); !errors.Is(err, ErrNoPlace) || len(asked) != 0 {
		t.Fatalf("no place: %v, asked %v", err, asked)
	}
	s.SetPlace(45.75, 21.23)
	if _, err := s.Line(ctx); err != nil {
		t.Fatal(err)
	}
	s.Line(ctx) // kept: not asked again
	s.SetPlace(48.85, 2.35)
	if _, err := s.Line(ctx); err != nil {
		t.Fatal(err)
	}
	if want := []string{"lat=45.7500&lon=21.2300", "lat=48.8500&lon=2.3500"}; strings.Join(asked, " ") != strings.Join(want, " ") {
		t.Fatalf("asked %v, want %v", asked, want)
	}
	if lat, lon, ok := s.At(); !ok || lat != 48.85 || lon != 2.35 {
		t.Fatalf("at %v %v %v", lat, lon, ok)
	}
}
