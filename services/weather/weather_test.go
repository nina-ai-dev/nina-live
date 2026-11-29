package weather

import (
	"context"
	"fmt"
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
	s := &Source{Lat: 45.75, Lon: 21.23, URL: srv.URL, Now: func() time.Time { return start.Add(8 * time.Hour) }}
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
