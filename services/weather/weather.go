// Package weather is the forecast without Home Assistant: Met.no's locationforecast (the source Home
// Assistant's own met integration reads), its symbols named with Home Assistant's conditions so the lines
// are the same words (the redesign's Google services, s-b478fe59). No key; Met.no asks for an identifying
// User-Agent (a generic one: no personal data). The complete forecast (2026-11-29, her weather card's meteogram):
// the clouds by height, humidity, dew point, pressure, wind; one request serves her lines and the graph, kept
// until Met.no's Expires (its terms: no identical request before that) and then asked again with If-Modified-Since.
package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Source is one place's forecast. Its place may change while she runs (SetPlace: her setup's place, kept at once);
// Unset: no place yet (no forecast until SetPlace).
type Source struct {
	Lat, Lon float64 // read through At once she runs (SetPlace writes them under its lock)
	Unset    bool
	URL      string // default Met.no's complete locationforecast 2.0
	HTTP     *http.Client
	Now      func() time.Time
	Agent    string // the User-Agent
	Name     string // the place's name in her lines ("weather (Timișoara): …"); "" here
	// OpenMeteo: Open-Meteo's forecast API (CC BY 4.0, no key), read for what Met.no leaves out: the chance of
	// precipitation (Met.no gives it only in the Nordic area) and snowfall. "" none; a failure there leaves them out,
	// never the forecast.
	OpenMeteo string

	om      map[int64]omHour // Open-Meteo's hours by unix time (its values: the hour before that time)
	omUntil time.Time        // asked again after this (an hour: it updates hourly)

	mu    sync.Mutex
	gen   int // SetPlace's count: a forecast asked for the place before is not kept
	cache *forecast
	until time.Time // Met.no's Expires (at least 30 minutes): no request before
	mod   string    // its Last-Modified, for If-Modified-Since
}

type point struct {
	Time time.Time
	Temp float64
	Sym  string  // the next hours' symbol
	Rain float64 // the next hour's precipitation (mm)
	hour Hour    // everything Met.no gave for this time (Series)
}

// Hour is one time of the forecast as her weather card draws it (Series). Met.no gives hours for the next two
// or three days, then six-hour steps: Hours says which (the precipitation's period), and what Met.no does not
// give for a place or a step is absent, never zero.
type Hour struct {
	Time  time.Time `json:"t"`
	Temp  float64   `json:"temp"`            // °C
	Feels float64   `json:"feels"`           // °C: the wind chill when cold and windy, the heat index when hot and humid
	Dew   *float64  `json:"dew,omitempty"`   // °C
	Hum   *float64  `json:"hum,omitempty"`   // %
	Cloud *float64  `json:"cloud,omitempty"` // %: all, and by height (low, medium, high)
	Low   *float64  `json:"low,omitempty"`
	Mid   *float64  `json:"mid,omitempty"`
	High  *float64  `json:"high,omitempty"`
	Pres  *float64  `json:"pres,omitempty"` // hPa at sea level
	Wind  *float64  `json:"wind,omitempty"` // m/s
	Gust  *float64  `json:"gust,omitempty"` // m/s
	Dir   *float64  `json:"dir,omitempty"`  // degrees, where the wind comes from
	Fog   *float64  `json:"fog,omitempty"`  // %
	UV    *float64  `json:"uv,omitempty"`   // the clear sky's UV index
	Rain  *float64  `json:"rain,omitempty"` // mm over the next Hours hours
	PoP   *float64  `json:"pop,omitempty"`  // % chance of precipitation over the next Hours hours (Met.no's where it gives it, else Open-Meteo's highest hour)
	Snow  *float64  `json:"snow,omitempty"` // cm of snowfall over the next Hours hours (Open-Meteo's)
	Hours int       `json:"h,omitempty"`    // 1 or 6: the step this time's symbol and precipitation cover
	Sym   string    `json:"sym,omitempty"`  // Met.no's symbol_code
}

type forecast struct{ points []point }

// ErrNoPlace: no place for the forecast yet (an Unset source).
var ErrNoPlace = errors.New("weather: no place for the forecast yet")

// SetPlace: the forecast for this place from now (what was kept for the one before is dropped).
func (s *Source) SetPlace(lat, lon float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Lat, s.Lon, s.Unset = lat, lon, false
	s.gen++
	s.cache, s.until, s.mod, s.om, s.omUntil = nil, time.Time{}, "", nil, time.Time{}
}

// At is the place now; false when there is none yet.
func (s *Source) At() (lat, lon float64, ok bool) {
	lat, lon, ok, _ = s.at()
	return
}

func (s *Source) at() (lat, lon float64, ok bool, gen int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Lat, s.Lon, !s.Unset, s.gen
}

func (s *Source) get(ctx context.Context) (*forecast, error) {
	now := s.now()
	lat, lon, ok, gen := s.at()
	if !ok {
		return nil, ErrNoPlace
	}
	s.mu.Lock()
	if s.cache != nil && now.Before(s.until) {
		c := s.cache
		s.mu.Unlock()
		return c, nil
	}
	mod := s.mod
	s.mu.Unlock()
	u := s.URL
	if u == "" {
		u = "https://api.met.no/weatherapi/locationforecast/2.0/complete"
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s?lat=%.4f&lon=%.4f", u, lat, lon), nil)
	if mod != "" && s.cache != nil {
		req.Header.Set("If-Modified-Since", mod)
	}
	ag := s.Agent
	if ag == "" {
		ag = "nina-live/1 github.com/nina-ai-dev/nina-live"
	}
	req.Header.Set("User-Agent", ag)
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("weather: %w", err)
	}
	defer resp.Body.Close()
	keep := func() time.Time { // Met.no's Expires, at least half an hour from now
		u := now.Add(30 * time.Minute)
		if e, err := http.ParseTime(resp.Header.Get("Expires")); err == nil && e.After(u) {
			u = e
		}
		return u
	}
	if resp.StatusCode == http.StatusNotModified {
		s.mu.Lock()
		c := s.cache
		if s.gen == gen {
			s.until = keep()
		}
		s.mu.Unlock()
		if c != nil {
			return c, nil
		}
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("weather: Met.no %s", resp.Status)
	}
	var r struct {
		Properties struct {
			Timeseries []struct {
				Time time.Time
				Data struct {
					Instant struct {
						Details struct {
							Temp  float64  `json:"air_temperature"`
							Dew   *float64 `json:"dew_point_temperature"`
							Hum   *float64 `json:"relative_humidity"`
							Cloud *float64 `json:"cloud_area_fraction"`
							Low   *float64 `json:"cloud_area_fraction_low"`
							Mid   *float64 `json:"cloud_area_fraction_medium"`
							High  *float64 `json:"cloud_area_fraction_high"`
							Pres  *float64 `json:"air_pressure_at_sea_level"`
							Wind  *float64 `json:"wind_speed"`
							Gust  *float64 `json:"wind_speed_of_gust"`
							Dir   *float64 `json:"wind_from_direction"`
							Fog   *float64 `json:"fog_area_fraction"`
							UV    *float64 `json:"ultraviolet_index_clear_sky"`
						}
					}
					Next1 *next `json:"next_1_hours"`
					Next6 *next `json:"next_6_hours"`
				}
			}
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, fmt.Errorf("weather: %w", err)
	}
	f := &forecast{}
	for _, t := range r.Properties.Timeseries {
		d := t.Data.Instant.Details
		p := point{Time: t.Time, Temp: d.Temp}
		h := Hour{Time: t.Time, Temp: d.Temp, Dew: d.Dew, Hum: d.Hum, Cloud: d.Cloud, Low: d.Low, Mid: d.Mid, High: d.High,
			Pres: d.Pres, Wind: d.Wind, Gust: d.Gust, Dir: d.Dir, Fog: d.Fog, UV: d.UV}
		switch {
		case t.Data.Next1 != nil:
			p.Sym, p.Rain = t.Data.Next1.Summary.Symbol, t.Data.Next1.Details.Rain
			h.Hours, h.Rain, h.PoP = 1, &t.Data.Next1.Details.Rain, t.Data.Next1.Details.PoP
		case t.Data.Next6 != nil:
			p.Sym, p.Rain = t.Data.Next6.Summary.Symbol, t.Data.Next6.Details.Rain/6
			h.Hours, h.Rain, h.PoP = 6, &t.Data.Next6.Details.Rain, t.Data.Next6.Details.PoP
		}
		h.Sym = p.Sym
		h.Feels = FeelsLike(d.Temp, d.Hum, d.Wind)
		p.hour = h
		f.points = append(f.points, p)
	}
	if len(f.points) == 0 {
		return nil, fmt.Errorf("weather: Met.no gave no forecast")
	}
	s.mu.Lock()
	if s.gen == gen { // the place unchanged meanwhile
		s.cache, s.until, s.mod = f, keep(), resp.Header.Get("Last-Modified")
	}
	s.mu.Unlock()
	return f, nil
}

type omHour struct{ pop, snow *float64 }

// openMeteo is Open-Meteo's hourly chance of precipitation and snowfall, kept for an hour; nil when it is not named
// or did not answer (the forecast goes on without them).
func (s *Source) openMeteo(ctx context.Context) map[int64]omHour {
	lat, lon, ok, gen := s.at()
	if s.OpenMeteo == "" || !ok {
		return nil
	}
	now := s.now()
	s.mu.Lock()
	if s.om != nil && now.Before(s.omUntil) {
		om := s.om
		s.mu.Unlock()
		return om
	}
	s.mu.Unlock()
	u := fmt.Sprintf("%s?latitude=%.4f&longitude=%.4f&hourly=precipitation_probability,snowfall&timeformat=unixtime&timezone=GMT&forecast_days=11",
		s.OpenMeteo, lat, lon)
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	var r struct {
		Hourly struct {
			Time []int64    `json:"time"`
			PoP  []*float64 `json:"precipitation_probability"`
			Snow []*float64 `json:"snowfall"`
		}
	}
	resp, err := hc.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == 200 {
			err = json.NewDecoder(resp.Body).Decode(&r)
		} else {
			err = fmt.Errorf("%s", resp.Status)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen != gen { // another place meanwhile: nothing of this one kept
		return nil
	}
	if err != nil || len(r.Hourly.Time) == 0 {
		s.omUntil = now.Add(10 * time.Minute) // not asked at every series meanwhile
		return s.om                           // what it gave before, if anything
	}
	om := map[int64]omHour{}
	for i, t := range r.Hourly.Time {
		var h omHour
		if i < len(r.Hourly.PoP) {
			h.pop = r.Hourly.PoP[i]
		}
		if i < len(r.Hourly.Snow) {
			h.snow = r.Hourly.Snow[i]
		}
		om[t] = h
	}
	s.om, s.omUntil = om, now.Add(time.Hour)
	return om
}

// withOpenMeteo fills a step's chance of precipitation (where Met.no gives none) and its snowfall from Open-Meteo's
// hours inside it: its values are each for the hour before their time, so Met.no's step from t over h hours takes
// t+1h … t+h; the highest chance, the snowfall summed. A step Open-Meteo has no hour for is left as it was.
func withOpenMeteo(h Hour, om map[int64]omHour) Hour {
	if om == nil || h.Hours == 0 {
		return h
	}
	var pop, snow *float64
	for i := 1; i <= h.Hours; i++ {
		o, ok := om[h.Time.Add(time.Duration(i)*time.Hour).Unix()]
		if !ok {
			continue
		}
		if o.pop != nil && (pop == nil || *o.pop > *pop) {
			v := *o.pop
			pop = &v
		}
		if o.snow != nil {
			if snow == nil {
				snow = new(float64)
			}
			*snow += *o.snow
		}
	}
	if h.PoP == nil {
		h.PoP = pop
	}
	h.Snow = snow
	return h
}

// next is a step's summary and precipitation (next_1_hours, next_6_hours).
type next struct {
	Summary struct {
		Symbol string `json:"symbol_code"`
	}
	Details struct {
		Rain float64  `json:"precipitation_amount"`
		PoP  *float64 `json:"probability_of_precipitation"`
	}
}

// Series is the forecast from this hour on, every time Met.no gives (hours, then six-hour steps): her weather
// card's meteogram.
func (s *Source) Series(ctx context.Context) ([]Hour, error) {
	f, err := s.get(ctx)
	if err != nil {
		return nil, err
	}
	from := s.now().Truncate(time.Hour)
	om := s.openMeteo(ctx)
	var out []Hour
	for _, p := range f.points {
		if !p.Time.Before(from) {
			out = append(out, withOpenMeteo(p.hour, om))
		}
	}
	return out, nil
}

// FeelsLike is the temperature as it feels: the wind chill (Environment Canada's) at 10 °C and under with wind
// over 4.8 km/h, the heat index (Rothfusz's) at 27 °C and over, else the temperature.
func FeelsLike(temp float64, hum, wind *float64) float64 {
	if wind != nil {
		if v := *wind * 3.6; temp <= 10 && v > 4.8 {
			p := math.Pow(v, 0.16)
			return 13.12 + 0.6215*temp - 11.37*p + 0.3965*temp*p
		}
	}
	if hum != nil && temp >= 27 {
		t, r := temp*9/5+32, *hum
		hi := -42.379 + 2.04901523*t + 10.14333127*r - 0.22475541*t*r - 0.00683783*t*t - 0.05481717*r*r +
			0.00122874*t*t*r + 0.00085282*t*r*r - 0.00000199*t*t*r*r
		return (hi - 32) * 5 / 9
	}
	return temp
}

// place is the place's name in her lines: Name, else "here".
func (s *Source) place() string {
	if s.Name != "" {
		return s.Name
	}
	return "here"
}

// Place is the place's name in her lines and lists (Name, else "here").
func (s *Source) Place() string { return s.place() }

func (s *Source) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Condition is Home Assistant's name for a Met.no symbol (its met integration's table).
func Condition(sym string) string {
	base := sym
	night := strings.HasSuffix(sym, "_night")
	if i := strings.IndexByte(sym, '_'); i > 0 {
		base = sym[:i]
	}
	switch {
	case base == "clearsky" && night:
		return "clear-night"
	case base == "clearsky":
		return "sunny"
	case base == "fair" || base == "partlycloudy":
		return "partlycloudy"
	case base == "cloudy":
		return "cloudy"
	case base == "fog":
		return "fog"
	case strings.Contains(base, "thunder"):
		return "lightning-rainy"
	case strings.Contains(base, "sleet"):
		return "snowy-rainy"
	case strings.Contains(base, "snow"):
		return "snowy"
	case base == "heavyrain" || base == "heavyrainshowers":
		return "pouring"
	case strings.Contains(base, "rain"):
		return "rainy"
	}
	return base
}

// Now is the weather now, as a line for her silent context ("the weather: cloudy, 6 °C").
func (s *Source) Line(ctx context.Context) (string, error) {
	f, err := s.get(ctx)
	if err != nil {
		return "", err
	}
	now := s.now()
	p := f.points[0]
	for _, q := range f.points {
		if !q.Time.After(now) {
			p = q
		}
	}
	return fmt.Sprintf("weather (%s): %s, %.0f °C", s.place(), strings.ReplaceAll(Condition(p.Sym), "-", " "), p.Temp), nil
}

// Forecast is the next days (kind daily) or hours (hourly), in the words of Home Assistant's forecast
// lines (nina-ha-plugin's hass Observer.Forecast): "today cloudy 2/7 °C, Sat rainy 3/8 °C 4.2 mm".
func (s *Source) Forecast(ctx context.Context, kind string, n int) (string, error) {
	f, err := s.get(ctx)
	if err != nil {
		return "", err
	}
	now := s.now()
	if kind == "hourly" {
		var parts []string
		for _, p := range f.points {
			if p.Time.Before(now.Truncate(time.Hour)) {
				continue
			}
			if len(parts) == n {
				break
			}
			parts = append(parts, fmt.Sprintf("%s %s %.0f °C", p.Time.Local().Format("15:04"), strings.ReplaceAll(Condition(p.Sym), "-", " "), p.Temp))
		}
		return strings.Join(parts, ", "), nil
	}
	type day struct {
		lo, hi, rain float64
		syms         map[string]int
		noon         string
	}
	days := map[string]*day{}
	var order []string
	for _, p := range f.points {
		k := p.Time.Local().Format("2006-01-02")
		if k < now.Local().Format("2006-01-02") {
			continue
		}
		d := days[k]
		if d == nil {
			d = &day{lo: math.Inf(1), hi: math.Inf(-1), syms: map[string]int{}}
			days[k] = d
			order = append(order, k)
		}
		d.lo, d.hi, d.rain = math.Min(d.lo, p.Temp), math.Max(d.hi, p.Temp), d.rain+p.Rain
		if p.Sym != "" {
			d.syms[Condition(p.Sym)]++
			if h := p.Time.Local().Hour(); h >= 11 && h <= 13 {
				d.noon = Condition(p.Sym)
			}
		}
	}
	sort.Strings(order)
	var parts []string
	for i, k := range order {
		if i >= n {
			break
		}
		d := days[k]
		cond := d.noon
		if cond == "" { // the day's most frequent condition
			best := 0
			for c, m := range d.syms {
				if m > best || (m == best && c < cond) {
					cond, best = c, m
				}
			}
		}
		t, _ := time.ParseInLocation("2006-01-02", k, time.Local)
		name := t.Format("Mon")
		if i == 0 && k == now.Local().Format("2006-01-02") {
			name = "today"
		}
		s := fmt.Sprintf("%s %s %.0f/%.0f °C", name, strings.ReplaceAll(cond, "-", " "), d.lo, d.hi)
		if d.rain > 0.05 {
			s += fmt.Sprintf(" %.1f mm", d.rain)
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", "), nil
}
