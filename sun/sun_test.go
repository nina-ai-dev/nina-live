package sun

import (
	"math"
	"testing"
	"time"
)

func at(s string) float64 {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return float64(t.Unix())
}

// Known days, to a few minutes (almanac values, rounded).
func TestKnownDays(t *testing.T) {
	for _, c := range []struct {
		name      string
		lat, lon  float64
		day       string
		rise, set string
	}{
		{"Greenwich, midsummer", 51.4779, 0, "2026-06-21T12:00:00Z", "2026-06-21T03:43:00Z", "2026-06-21T20:21:00Z"},
		{"Greenwich, midwinter", 51.4779, 0, "2026-12-21T12:00:00Z", "2026-12-21T08:04:00Z", "2026-12-21T15:53:00Z"},
		{"the equator, the equinox", 0, 0, "2026-03-20T12:00:00Z", "2026-03-20T06:04:00Z", "2026-03-20T18:11:00Z"},
		{"Sydney, midsummer there", -33.8688, 151.2093, "2026-12-21T02:00:00Z", "2026-12-20T18:41:00Z", "2026-12-21T09:05:00Z"},
	} {
		rise, set, ok := Day(c.lat, c.lon, at(c.day))
		if !ok || math.Abs(rise-at(c.rise)) > 300 || math.Abs(set-at(c.set)) > 300 {
			t.Errorf("%s: rise %s set %s (ok %v), wanted %s and %s", c.name,
				time.Unix(int64(rise), 0).UTC().Format(time.RFC3339), time.Unix(int64(set), 0).UTC().Format(time.RFC3339), ok, c.rise, c.set)
		}
	}
}

func TestNextIsAfterAndTheSunMayNotSet(t *testing.T) {
	now := at("2026-06-21T21:00:00Z") // after Greenwich's sunset: the next is tomorrow's
	set, ok := Next(51.4779, 0, now, "sunset")
	if !ok || set <= now || set-now > 86400 {
		t.Fatalf("the next sunset: %v %v", set-now, ok)
	}
	rise, ok := Next(51.4779, 0, now, "sunrise")
	if !ok || rise <= now || rise > set {
		t.Fatalf("the next sunrise: %v %v", rise-now, ok)
	}
	if _, _, ok := Day(78.2, 15.6, at("2026-06-21T12:00:00Z")); ok { // Svalbard, the midnight sun
		t.Fatal("a polar day has a sunset")
	}
	if _, ok := Next(51.4779, 0, now, "noon"); ok {
		t.Fatal("another word")
	}
}
