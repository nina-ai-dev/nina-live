package nina

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// pocketTable is the Android plugin's table the app carries (nina-pocket plugin/intents.json: the app's data, beside
// this nina-live, or NINA_POCKET); its tests skip without it.
func pocketTable(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("NINA_POCKET")
	if dir == "" {
		dir = "../../nina-pocket"
	}
	p := filepath.Join(dir, "plugin", "intents.json")
	if _, err := os.Stat(p); err != nil {
		t.Skipf("no nina-pocket beside nina-live (NINA_POCKET): %v", err)
	}
	return p
}

// the android tool from its table (plugin/intents.json, the one the app carries): each intent's request to the app's
// action set, its fallback, and only its own arguments; a table for a newer action set is refused
func TestAndroidIntents(t *testing.T) {
	tb, err := readTable(pocketTable(t))
	if err != nil {
		t.Fatal(err)
	}
	var asked []map[string]any
	var acts []string
	fail := map[string]bool{}
	tool := tb.tool(func(kind string, req map[string]any) (map[string]any, error) {
		acts, asked = append(acts, kind), append(asked, req)
		if fail[fmt.Sprint(req["action"])] {
			return map[string]any{"status": "error", "error": "no app"}, nil
		}
		return map[string]any{"status": "done"}, nil
	})
	call := func(a map[string]any) (string, string, map[string]any) {
		asked = nil
		st, text := tool.Call(context.Background(), a)
		var last map[string]any
		if len(asked) > 0 {
			last = asked[len(asked)-1]
		}
		return st, text, last
	}
	if st, _, _ := call(map[string]any{"intent": "call_now", "number": "112"}); st != "refused" {
		t.Fatalf("an intent it does not know: %s", st)
	}
	_, text, r := call(map[string]any{"intent": "dial", "number": "0256 123 456", "text": "ignored"})
	if r["action"] != "android.intent.action.DIAL" || r["uri"] != "tel:0256%20123%20456" || r["extras"] != nil || !strings.Contains(text, "the dialer with 0256 123 456") {
		t.Fatalf("dial: %v %s", r, text)
	}
	_, _, r = call(map[string]any{"intent": "clock_alarm", "hour": 8.0, "minute": 5.0})
	ex, _ := r["extras"].(map[string]any)
	if ex["android.intent.extra.alarm.HOUR"] != 8 || ex["android.intent.extra.alarm.MINUTES"] != 5 || ex["android.intent.extra.alarm.MESSAGE"] != "Nina" {
		t.Fatalf("clock_alarm: %v", ex)
	}
	_, _, r = call(map[string]any{"intent": "clock_timer", "minutes": 2.5})
	if ex, _ := r["extras"].(map[string]any); ex["android.intent.extra.alarm.LENGTH"] != 150 {
		t.Fatalf("clock_timer: %v", r)
	}
	if _, _, r = call(map[string]any{"intent": "settings", "which": "WiFi"}); r["action"] != "android.settings.WIFI_SETTINGS" {
		t.Fatalf("settings: %v", r)
	}
	if st, _, _ := call(map[string]any{"intent": "settings", "which": "root"}); st != "error" {
		t.Fatal("settings: a screen not in its choices")
	}
	if _, _, r = call(map[string]any{"intent": "open_url", "url": "example.com"}); r["uri"] != "https://example.com" {
		t.Fatalf("open_url: %v", r)
	}
	call(map[string]any{"intent": "open_app", "name": "Spotify"})
	if acts[len(acts)-1] != "app.open" {
		t.Fatalf("open_app: %v", acts)
	}
	fail["android.intent.action.WEB_SEARCH"] = true // no app for a web search: its fallback, the browser
	if st, _, r := call(map[string]any{"intent": "web_search", "query": "Timisoara weather"}); st != "done" || r["uri"] != "https://www.google.com/search?q=Timisoara%20weather" {
		t.Fatalf("web_search's fallback: %s %v", st, r)
	}
	// a table for a newer action set than this app's
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "intents.json"), []byte(`{"format":"nina-android-intents/1","actions":`+strconv.Itoa(actionsLevel+1)+`,"intents":{"x":{}}}`), 0o644)
	if _, err := readTable(filepath.Join(d, "intents.json")); err == nil {
		t.Fatalf("a table for action set %d taken by an app of set %d", actionsLevel+1, actionsLevel)
	}
}

// the installed copy first (the marketplace's), else the app's own
func TestTheInstalledTableFirst(t *testing.T) {
	files := t.TempDir()
	own := filepath.Join(files, "plugins", "nina-android")
	os.MkdirAll(own, 0o755)
	b, _ := os.ReadFile(pocketTable(t))
	os.WriteFile(filepath.Join(own, "intents.json"), b, 0o644)
	if tb, err := loadTable(files); err != nil || tb.from != filepath.Join(own, "intents.json") {
		t.Fatalf("the app's own: %v %v", tb, err)
	}
	inst := filepath.Join(files, ".local/share/nina/plugins/cache/nina-plugins/nina-android")
	os.MkdirAll(inst, 0o755)
	os.WriteFile(filepath.Join(inst, "intents.json"), []byte(strings.Replace(string(b), `"name": "android"`, `"name": "android"`, 1)), 0o644)
	os.WriteFile(filepath.Join(files, ".local/share/nina/plugins/installed_plugins.json"), []byte(`{"nina-android":{"path":"`+inst+`"}}`), 0o644)
	if tb, err := loadTable(files); err != nil || tb.from != filepath.Join(inst, "intents.json") {
		t.Fatalf("the installed copy: %v %v", tb, err)
	}
	os.WriteFile(filepath.Join(inst, "intents.json"), []byte(`{"format":"nina-android-intents/1","actions":9,"intents":{"x":{}}}`), 0o644)
	if tb, err := loadTable(files); err != nil || tb.from != filepath.Join(own, "intents.json") {
		t.Fatalf("an installed copy too new: the app's own expected: %v %v", tb, err)
	}
}

// her place: "lat, lon" from the app's files, anything else no forecast (never a guess)
func TestPlace(t *testing.T) {
	d := t.TempDir()
	for in, want := range map[string]string{"48.85, 2.35\n": "{lat: 48.8500, lon: 2.3500}", "-33.9 18.4": "{lat: -33.9000, lon: 18.4000}",
		"48.85": "", "north": "", "95, 2": "", "": ""} {
		p := filepath.Join(d, "place")
		os.WriteFile(p, []byte(in), 0o600)
		got, ok := place(p)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
	if _, ok := place(filepath.Join(d, "none")); ok {
		t.Error("no file: a place")
	}
}
