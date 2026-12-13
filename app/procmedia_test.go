package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeMedia: a plugin's process with her nina_videos_ and nina_photos_ tools, keeping what it was asked.
func fakeMedia(t *testing.T) (*httptest.Server, func() []string) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string         `json:"name"`
				Args map[string]any `json:"arguments"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&q)
		if len(q.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		text := func(v any) map[string]any {
			b, _ := json.Marshal(v)
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(b)}}}
		}
		var res any = map[string]any{}
		switch q.Method {
		case "initialize":
			res = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}}
		case "tools/call":
			a, _ := json.Marshal(q.Params.Args)
			mu.Lock()
			got = append(got, q.Params.Name+" "+string(a))
			mu.Unlock()
			switch q.Params.Name {
			case "nina_videos_search":
				res = text(map[string]any{"videos": []any{map[string]any{"id": "v1", "title": "Jazz", "channel": "C"}}})
			case "nina_videos_playlist":
				res = text(map[string]any{"id": "PL1", "title": "Claudia"})
			case "nina_photos_new":
				res = text(map[string]any{"ID": "s1", "URI": "https://photos.google.com/pick/s1"})
			case "nina_photos_copy":
				res = text(map[string]any{"copied": 3})
			case "nina_photos_album":
				res = text(map[string]any{"album": "Nina's gallery", "photos": []any{"https://lh3/g1=w1600-h1600"}})
			case "nina_agenda_names": // skills_test.go: her agenda from a provider
				res = text(map[string]any{"Lists": []any{map[string]any{"ID": "@default", "Name": "My Tasks"}},
					"Calendars": []any{map[string]any{"ID": "primary", "Name": "Ana"}}})
			case "nina_agenda_items":
				res = text(map[string]any{"Items": []any{"milk", "bread"}})
			case "nina_agenda_events":
				res = text(map[string]any{"Events": []any{"Mon 10:00 dentist"}})
			case "nina_agenda_unevent":
				res = text(map[string]any{"left": "theirs", "event": "Dentist (2026-12-07 10:00)"})
			case "nina_agenda_add", "nina_agenda_remove", "nina_agenda_event":
				res = text(map[string]any{})
			case "nina_news_headlines": // newsvoice_test.go: her news, in words (nina-feeds-plugin 0.2.0)
				res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "The headlines of the news feeds the person follows, newest first.\n- Testville Herald: Bridge reopens\n- A Test Blog: Why feeds matter"}}}
			case "nina_mail_draft":
				if to, _ := q.Params.Args["to"].(string); strings.Contains(to, "zed@") && q.Params.Args["confirmed"] == nil {
					// askperson_test.go: an address its book does not know (nina-google-plugin 0.16.0)
					res = map[string]any{"content": []any{map[string]any{"type": "text", "text": `{"ask_person":{"what":"draft a mail to: zed@example.net (spelled: z e d, at example dot net)","confirm":"zed@example.net"}}`}}}
					break
				}
				if to, _ := q.Params.Args["to"].(string); to != "" && !strings.Contains(to, "@") { // skills_test.go: a name, or "me" unresolved (nina-google-plugin: no address)
					res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "nina_mail_draft: " + strconv.Quote(to) + " is not an address (a name's address: google_contacts_find)"}}, "isError": true}
					break
				}
				if to, _ := q.Params.Args["to"].(string); to == "aaroncooper@example.net" { // askperson_test.go: close to a contact (0.17.0)
					res = map[string]any{"content": []any{map[string]any{"type": "text", "text": `{"choose":{"what":"whom the mail is for","options":[` +
						`{"id":"g-1","label":"Erin Cooper","detail":"erin.cooper@example.net","args":{"to":"erin.cooper@example.net"}}]}}`}}}
					break
				}
				res = map[string]any{"content": []any{map[string]any{"type": "text", "text": q.Params.Name + " answered"}}}
			case "nina_mail_search", "nina_mail_read": // her mail: the provider answers in words
				res = map[string]any{"content": []any{map[string]any{"type": "text", "text": q.Params.Name + " answered"}}}
			default:
				res = map[string]any{"content": []any{map[string]any{"type": "text", "text": "no such tool"}}, "isError": true}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": res})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

// Her screen's videos and her albums' picker from a plugin's module: the plugin that says module: media: is
// found; each call reaches its nina_ tools at the address it runs at then. CONTROLS: a plugin that says nothing of
// media is not taken; before its process runs, a call is an error (and asks nothing); its refusal is an error.
func TestHerVideosAndPhotosFromAPluginsProcess(t *testing.T) {
	dir := t.TempDir()
	for name, y := range map[string]string{"google-services": "name: google-services\nmodule: {wasm: nina-google.wasm, mcp: true, media: [videos, photos]}\n",
		"tuya": "name: tuya\nmodule: {wasm: nina-tuya.wasm, mcp: true}\n"} {
		os.MkdirAll(filepath.Join(dir, name), 0o755)
		os.WriteFile(filepath.Join(dir, name, "plugin.yaml"), []byte(y), 0o644)
	}
	listed := []Plugin{{Name: "tuya", Path: filepath.Join(dir, "tuya")}, {Name: "google-services", Path: filepath.Join(dir, "google-services")}}
	if n := mediaPlugin(listed, "videos"); n != "google-services" {
		t.Fatalf("videos from %q", n)
	}
	if n := mediaPlugin(listed[:1], "photos"); n != "" {
		t.Errorf("CONTROL: a plugin without media taken: %q", n)
	}

	srv, got := fakeMedia(t)
	p := &procs{logf: t.Logf}
	m := &procMedia{procSkill{name: "google-services", procs: func() *procs { return p }}}
	ctx := context.Background()
	if _, err := m.Search(ctx, "jazz", 10); err == nil || len(got()) != 0 {
		t.Errorf("CONTROL: before its process runs: %v, %v", err, got())
	}
	p.running = map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")}
	vs, err := m.Search(ctx, "jazz", 10)
	if err != nil || len(vs) != 1 || vs[0].ID != "v1" || vs[0].Title != "Jazz" {
		t.Fatalf("search %+v %v", vs, err)
	}
	if id, title, err := m.Playlist(ctx, "Claudia"); err != nil || id != "PL1" || title != "Claudia" {
		t.Errorf("playlist %s %s %v", id, title, err)
	}
	if s, err := m.NewPicking(ctx); err != nil || s.ID != "s1" || !strings.HasPrefix(s.URI, "https://photos.google.com/") {
		t.Errorf("picking %+v %v", s, err)
	}
	if n, err := m.CopyPicked(ctx, "s1", "Nina's gallery"); err != nil || n != 3 {
		t.Errorf("copied %d %v", n, err)
	}
	if title, urls, err := m.AlbumPhotos(ctx, ""); err != nil || title != "Nina's gallery" || len(urls) != 1 {
		t.Errorf("album %q %v %v", title, urls, err)
	}
	if _, err := m.Picking(ctx, "s1"); err == nil {
		t.Error("CONTROL: its refusal taken")
	}
	calls := strings.Join(got(), "\n")
	for _, w := range []string{`nina_videos_search {"n":10,"words":"jazz"}`, `nina_videos_playlist {"name":"Claudia"}`,
		`nina_photos_copy {"album":"Nina's gallery","id":"s1"}`} {
		if !strings.Contains(calls, w) {
			t.Errorf("not asked %s:\n%s", w, calls)
		}
	}
}
