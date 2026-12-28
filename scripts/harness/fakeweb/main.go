// fakeweb: the web's stand-ins for a harness that asks no web (office.sh FAKEWEB=1; the release check's R3, nina-testing:
// a series drawn and a station playing, with nothing fetched from the web):
//   - Met.no's complete forecast (her services.weather.url): hourly for two days, then six-hour steps to nine days,
//     every value Met.no gives (temperature, dew point, humidity, clouds by height, pressure, wind and gusts, fog, UV,
//     rain, symbols), invented and the same at every ask of an hour;
//   - a Radio Browser directory (her music.directory) with one invented station, Invented FM, for any genre and for its
//     own name;
//   - the station's stream: silence (8 kHz, mono, ten minutes), so the harness's mpd, whose output is null, plays it and
//     nothing is heard anywhere;
//   - a SearXNG's JSON answer (/search?format=json&q=…) for the search plugin's stand-in (scripts/harness/fakesearch,
//     office.sh STORE=1 FAKEWEB=1): three invented results naming the query, at invented sites (*.invented.test);
//   - recipe pages for the kitchen's kitchen_page: a search naming a recipe answers first a site that refuses programs
//     (/recipes/refused: 403, as most recipe sites do) and then an invented recipe page (/recipes/lemon-pancakes: a
//     schema.org Recipe in its JSON-LD), both on this fakeweb, so a task finds, reads and keeps one with no web asked;
//   - Gemini's model list as her setup's key check asks it (her services.gemini.endpoint, office.sh NOKEY=1; the
//     release check's R4): InventedKey lists one model, any other key is refused as Google refuses it.
//
// GET /fake/log: every request since the last read (its path, without its query; /search with its q), one per line.
//
//	go run ./scripts/harness/fakeweb -addr 127.0.0.1:18895
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	mu   sync.Mutex
	seen []string
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18895", "where it listens (localhost only)")
	flag.Parse()
	http.HandleFunc("/fake/log", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		out := strings.Join(seen, "\n")
		seen = nil
		mu.Unlock()
		fmt.Fprint(w, out)
	})
	http.HandleFunc("/weatherapi/locationforecast/2.0/complete", logged(forecast))
	http.HandleFunc("/json/stations/search", logged(stations(*addr)))
	http.HandleFunc("/invented.wav", logged(stream))
	http.HandleFunc("/v1beta/models", logged(geminiModels))
	http.HandleFunc("/search", searx(*addr))
	http.HandleFunc("/recipes/refused", logged(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "programs may not read this site", http.StatusForbidden)
	}))
	http.HandleFunc("/recipes/lemon-pancakes", logged(recipePage))
	log.Printf("fakeweb on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, nil))
}

func logged(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path)
		mu.Unlock()
		h(w, r)
	}
}

// forecast: Met.no's locationforecast/2.0/complete, from this hour on.
func forecast(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("lat") == "" || r.URL.Query().Get("lon") == "" {
		http.Error(w, "lat and lon", http.StatusBadRequest)
		return
	}
	start := time.Now().UTC().Truncate(time.Hour)
	var ts []map[string]any
	for h := 0; h < 9*24; {
		at := start.Add(time.Duration(h) * time.Hour)
		day := float64(at.Hour())
		temp := 6 + 5*math.Sin(2*math.Pi*(day-9)/24)
		hum := 70 - 15*math.Sin(2*math.Pi*(day-9)/24)
		cloud := 50 + 40*math.Sin(2*math.Pi*float64(h)/31)
		rain := math.Max(0, math.Sin(2*math.Pi*float64(h)/19)-0.6)
		sym := "partlycloudy_day"
		switch {
		case rain > 0:
			sym = "lightrain"
		case cloud > 75:
			sym = "cloudy"
		case at.Hour() < 7 || at.Hour() > 18:
			sym = "clearsky_night"
		}
		e := map[string]any{"time": at.Format(time.RFC3339), "data": map[string]any{
			"instant": map[string]any{"details": map[string]any{
				"air_temperature": round(temp), "dew_point_temperature": round(temp - (100-hum)/5), "relative_humidity": round(hum),
				"cloud_area_fraction": round(cloud), "cloud_area_fraction_low": round(cloud * 0.5), "cloud_area_fraction_medium": round(cloud * 0.3),
				"cloud_area_fraction_high": round(cloud * 0.2), "air_pressure_at_sea_level": round(1013 + 6*math.Sin(2*math.Pi*float64(h)/50)),
				"wind_speed": round(3 + 2*math.Sin(2*math.Pi*float64(h)/13)), "wind_speed_of_gust": round(6 + 3*math.Sin(2*math.Pi*float64(h)/13)),
				"wind_from_direction": round(math.Mod(200+float64(h)*7, 360)), "fog_area_fraction": 0.0,
				"ultraviolet_index_clear_sky": round(math.Max(0, 3*math.Sin(math.Pi*(day-6)/12)))}},
			"next_6_hours": map[string]any{"summary": map[string]any{"symbol_code": sym}, "details": map[string]any{"precipitation_amount": round(rain * 6)}},
		}}
		step := 6
		if h < 48 {
			e["data"].(map[string]any)["next_1_hours"] = map[string]any{"summary": map[string]any{"symbol_code": sym}, "details": map[string]any{"precipitation_amount": round(rain)}}
			step = 1
		}
		ts = append(ts, e)
		h += step
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Last-Modified", start.Format(http.TimeFormat))
	json.NewEncoder(w).Encode(map[string]any{"type": "Feature", "properties": map[string]any{"meta": map[string]any{"updated_at": start.Format(time.RFC3339)}, "timeseries": ts}})
}

func round(x float64) float64 { return math.Round(x*10) / 10 }

// stations: Radio Browser's search: Invented FM for any genre, and for its own name (none for another's).
// stations: the directory's one station, its stream named at the address it was asked on (the request's Host: a phone
// on an emulator asks at 10.0.2.2:PORT, this machine's 127.0.0.1 there, and could not reach a 127.0.0.1 of its own);
// at its listen address when none is given.
func stations(addr string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		at := addr
		if r.Host != "" {
			at = r.Host
		}
		q := r.URL.Query()
		out := []map[string]any{}
		if name := strings.ToLower(q.Get("name")); q.Get("tag") != "" || name == "" || strings.Contains("invented fm", name) {
			out = append(out, map[string]any{"stationuuid": "invented-fm", "name": "Invented FM", "url_resolved": "http://" + at + "/invented.wav",
				"tags": "invented,jazz,news,pop,rock,classical,ambient", "language": "english", "codec": "WAV", "hls": 0})
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	}
}

// stream: ten minutes of silence as WAV (8 kHz, 8-bit, mono), whole and seekable (mpd's WAV decoder seeks: a stream
// that cannot is "Seek failed: Not seekable", and the player stops)
func stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, "invented.wav", time.Time{}, bytes.NewReader(silence))
}

var silence = func() []byte {
	const rate, secs = 8000, 600
	n := uint32(rate * secs)
	b := make([]byte, 44+n)
	copy(b[0:], "RIFF")
	binary.LittleEndian.PutUint32(b[4:], 36+n)
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1) // PCM
	binary.LittleEndian.PutUint16(b[22:], 1) // mono
	binary.LittleEndian.PutUint32(b[24:], rate)
	binary.LittleEndian.PutUint32(b[28:], rate)
	binary.LittleEndian.PutUint16(b[32:], 1)
	binary.LittleEndian.PutUint16(b[34:], 8)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], n)
	for i := 44; i < len(b); i++ {
		b[i] = 0x80 // 8-bit PCM's silence
	}
	return b
}()

// InventedKey: the one Gemini key the fake takes (a harness's first-run setup types it; never a real key's shape)
const InventedKey = "invented-gemini-key-for-a-harness"

// geminiModels: Gemini's GET /v1beta/models as her key check reads it: 200 and a model for InventedKey (x-goog-api-key
// or ?key=), else Google's 400 for a key that is not valid.
func geminiModels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	k := r.Header.Get("x-goog-api-key")
	if k == "" {
		k = r.URL.Query().Get("key")
	}
	if k != InventedKey {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": 400,
			"message": "API key not valid. Please pass a valid API key.", "status": "INVALID_ARGUMENT"}})
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{{"name": "models/invented-flash",
		"displayName": "Invented Flash", "supportedGenerationMethods": []string{"generateContent"}}}})
}

// searx: SearXNG's JSON answer for q (format=json), as her web search reads it (nina-live websearch: results' title,
// url, content): three invented results naming the query, so a test sees which question reached the web. Logged with
// its q. No q, or another format: 400, as SearXNG refuses. A query naming a recipe: the two recipe pages first.
func searx(addr string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { searxAt(addr, w, r) }
}

func searxAt(addr string, w http.ResponseWriter, r *http.Request) {
	if r.Host != "" { // the pages named at the address it was asked on (an emulator's 10.0.2.2), as the station's stream
		addr = r.Host
	}
	q := r.URL.Query().Get("q")
	mu.Lock()
	seen = append(seen, "/search "+q)
	mu.Unlock()
	if q == "" || r.URL.Query().Get("format") != "json" {
		http.Error(w, "q and format=json", http.StatusBadRequest)
		return
	}
	type result struct {
		Title   string   `json:"title"`
		URL     string   `json:"url"`
		Content string   `json:"content"`
		Engines []string `json:"engines"`
		Score   float64  `json:"score"`
	}
	var out struct {
		Query   string   `json:"query"`
		Results []result `json:"results"`
		Unresp  []string `json:"unresponsive_engines"`
	}
	out.Query, out.Unresp = q, []string{}
	if strings.Contains(strings.ToLower(q), "recipe") {
		out.Results = append(out.Results,
			result{Title: "Lemon pancakes, a site that refuses programs (invented)", URL: "http://" + addr + "/recipes/refused",
				Content: "Lemon pancakes from an invented site that answers programs 403.", Engines: []string{"invented"}, Score: 5},
			result{Title: "Invented lemon pancakes", URL: "http://" + addr + "/recipes/lemon-pancakes",
				Content: "Light lemon pancakes for four, in 20 minutes: an invented recipe.", Engines: []string{"invented"}, Score: 4})
	}
	for i, site := range []string{"encyclopedia.invented.test", "news.invented.test", "guide.invented.test"} {
		out.Results = append(out.Results, result{Title: fmt.Sprintf("%s (invented result %d)", q, i+1),
			URL: fmt.Sprintf("https://%s/%d", site, i+1), Content: fmt.Sprintf("An invented page about %s, from the harness's fakeweb.", q),
			Engines: []string{"invented"}, Score: float64(3 - i)})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// recipePage: an invented recipe page, its recipe in schema.org JSON-LD as recipe sites carry it.
func recipePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!DOCTYPE html><html><head><title>Invented lemon pancakes</title>
<script type="application/ld+json">{"@context":"https://schema.org","@type":"Recipe","name":"Invented lemon pancakes",
"recipeYield":"4","totalTime":"PT20M","recipeCuisine":"American",
"recipeIngredient":["2 cups flour","2 tablespoons sugar","2 teaspoons baking powder","1 1/2 cups milk","2 eggs","2 lemons"],
"recipeInstructions":[{"@type":"HowToStep","text":"Whisk the flour, sugar and baking powder."},
{"@type":"HowToStep","text":"Stir in the milk, the eggs and the lemons' zest and juice."},
{"@type":"HowToStep","text":"Fry a ladle at a time until golden on both sides."}]}</script></head>
<body><h1>Invented lemon pancakes</h1><p>An invented recipe page of the harness's fakeweb.</p></body></html>`)
}
