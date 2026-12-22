package googlesetup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-core/agenda"
)

// fake is Google's three endpoints as the client uses them: the token, one calendar, two task lists.
type fake struct {
	mu      sync.Mutex
	tokens  int
	events  []map[string]any
	tasks   map[string][]map[string]string
	deleted []string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	switch {
	case p == "/token":
		r.ParseForm()
		if r.Form.Get("refresh_token") != "R" || r.Form.Get("grant_type") != "refresh_token" {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		f.tokens++
		json.NewEncoder(w).Encode(map[string]any{"access_token": "A", "expires_in": 3600})
		return
	}
	if r.Header.Get("Authorization") != "Bearer A" {
		http.Error(w, `{"error":{"message":"no"}}`, 401)
		return
	}
	switch {
	case p == "/cal/calendars/nina@group/events" && r.Method == "POST":
		var e map[string]any
		json.NewDecoder(r.Body).Decode(&e)
		f.events = append(f.events, e)
		w.Write([]byte(`{}`))
	case p == "/cal/calendars/nina@group/events" && r.Method == "GET":
		w.Write([]byte(`{"items":[{"summary":"Dentist","start":{"dateTime":"2026-11-30T10:00:00+02:00"}},{"summary":"Holiday","start":{"date":"2026-12-01"}}]}`))
	case p == "/tasks/users/@me/lists":
		w.Write([]byte(`{"items":[{"id":"L1","title":"My Tasks"},{"id":"L2","title":"Shopping"}]}`))
	case strings.HasPrefix(p, "/tasks/lists/"):
		parts := strings.Split(strings.TrimPrefix(p, "/tasks/lists/"), "/")
		switch {
		case r.Method == "POST":
			var t map[string]string
			json.NewDecoder(r.Body).Decode(&t)
			t["id"] = "t" + t["title"]
			f.tasks[parts[0]] = append(f.tasks[parts[0]], t)
			w.Write([]byte(`{}`))
		case r.Method == "GET":
			json.NewEncoder(w).Encode(map[string]any{"items": f.tasks[parts[0]]})
		case r.Method == "DELETE":
			f.deleted = append(f.deleted, parts[0]+"/"+parts[2])
			w.WriteHeader(204)
		}
	default:
		http.Error(w, `{"error":{"message":"not found `+p+`"}}`, 404)
	}
}

func TestTheAgendaOnGoogle(t *testing.T) {
	f := &fake{tasks: map[string][]map[string]string{"L2": {{"id": "tBread", "title": "Bread"}}}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := NewClient(Token{ClientID: "C", ClientSecret: "S", RefreshToken: "R"})
	c.TokenURL, c.CalendarURL, c.TasksURL = srv.URL+"/token", srv.URL+"/cal", srv.URL+"/tasks"
	ctx := context.Background()
	if err := c.CreateEvent(ctx, "nina@group", "Dentist", "2026-11-30 10:00:00", "2026-11-30 10:30:00", "(set by Nina)"); err != nil {
		t.Fatal(err)
	}
	if st := f.events[0]["start"].(map[string]any)["dateTime"].(string); !strings.HasPrefix(st, "2026-11-30T10:00:00") {
		t.Fatalf("the start: %v", f.events[0])
	}
	if err := c.AddItem(ctx, "Shopping", "Milk", "", "(set by Nina)"); err != nil { // a list by its title
		t.Fatal(err)
	}
	if err := c.AddItem(ctx, "L1", "Call the plumber", "2026-12-02", ""); err != nil { // by its id
		t.Fatal(err)
	}
	if f.tasks["L1"][0]["due"] != "2026-12-02T00:00:00.000Z" {
		t.Fatalf("the due date: %v", f.tasks["L1"])
	}
	items, err := c.Items(ctx, "Shopping")
	if err != nil || strings.Join(items, ",") != "Bread,Milk" {
		t.Fatalf("items: %v %v", items, err)
	}
	if err := c.RemoveItem(ctx, "Shopping", "Bread"); err != nil || f.deleted[0] != "L2/tBread" {
		t.Fatalf("removed: %v %v", f.deleted, err)
	}
	if err := c.RemoveItem(ctx, "Shopping", "Cheese"); err == nil {
		t.Fatal("removed what is not on it")
	}
	if err := c.AddItem(ctx, "Groceries", "Eggs", "", ""); err == nil {
		t.Fatal("a list there is not")
	}
	evs, err := c.Events(ctx, "nina@group", 7*24*time.Hour, 10)
	if err != nil || len(evs) != 2 || !strings.HasSuffix(evs[0], "Dentist") || !strings.Contains(evs[1], "(all day) Holiday") {
		t.Fatalf("events: %v %v", evs, err)
	}
	if f.tokens != 1 {
		t.Fatalf("tokens fetched: %d (one, until it expires)", f.tokens)
	}
}

type source struct{ n int }

func (s *source) AccessToken(context.Context) (string, error) { s.n++; return "from-source", nil }

// TestTheTokenFromItsSource: a client from a source (creds.Store, the one holder of her credential) asks
// it for each request's token and refreshes nothing itself (the file and its mode: creds' tests)
func TestTheTokenFromItsSource(t *testing.T) {
	var auth string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.Write([]byte(`{"items":[]}`))
	}))
	defer api.Close()
	src := &source{}
	c := FromSource(src)
	c.TasksURL, c.TokenURL = api.URL, "http://127.0.0.1:1/never"
	if _, err := c.TaskLists(context.Background()); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer from-source" || src.n != 1 {
		t.Fatalf("auth %q, asked %d", auth, src.n)
	}
}

func writeFile(p string, b []byte, mode uint32) error {
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return err
	}
	return os.Chmod(p, os.FileMode(mode))
}

// TestHerPhotoAlbums: the albums she made, an album's photos (images only), and an upload into an album
// made for it.
func TestHerPhotoAlbums(t *testing.T) {
	var made []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			w.Write([]byte(`{"access_token":"A","expires_in":3600}`))
		case r.URL.Path == "/ph/albums" && r.Method == "GET":
			w.Write([]byte(`{"albums":[{"id":"a1","title":"Nina's gallery","mediaItemsCount":"2"}]}`))
		case r.URL.Path == "/ph/albums" && r.Method == "POST":
			made = append(made, "album")
			w.Write([]byte(`{"id":"a2"}`))
		case r.URL.Path == "/ph/mediaItems:search":
			w.Write([]byte(`{"mediaItems":[{"id":"m1","filename":"a.jpg","baseUrl":"https://lh3/x","mimeType":"image/jpeg"},{"id":"m2","filename":"v.mp4","baseUrl":"https://lh3/v","mimeType":"video/mp4"}]}`))
		case r.URL.Path == "/ph/uploads":
			if r.Header.Get("X-Goog-Upload-Protocol") != "raw" {
				http.Error(w, "raw", 400)
				return
			}
			made = append(made, "upload")
			w.Write([]byte(`UPTOKEN`))
		case r.URL.Path == "/ph/mediaItems:batchCreate":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			if b["albumId"] != "a2" {
				http.Error(w, "album", 400)
				return
			}
			made = append(made, "item")
			w.Write([]byte(`{}`))
		default:
			http.Error(w, r.URL.Path, 404)
		}
	}))
	defer srv.Close()
	c := NewClient(Token{ClientID: "C", ClientSecret: "S", RefreshToken: "R"})
	c.TokenURL, c.PhotosURL = srv.URL+"/token", srv.URL+"/ph"
	ctx := context.Background()
	if ts, err := c.AlbumTitles(ctx); err != nil || len(ts) != 1 || ts[0] != "Nina's gallery" {
		t.Fatalf("albums: %v %v", ts, err)
	}
	if ps, err := c.Photos(ctx, "a1", 10); err != nil || len(ps) != 1 || ps[0].URL != "https://lh3/x" {
		t.Fatalf("photos: %v %v", ps, err)
	}
	if err := c.Upload(ctx, "Kitchen", "k.jpg", []byte("jpeg")); err != nil || strings.Join(made, ",") != "album,upload,item" {
		t.Fatalf("upload: %v %v", made, err)
	}
}

// TestSheTakesOnlyHerOwnEventOffTheCalendarOnGoogle: her agenda's remove_cal on Google directly deletes the one event
// whose title has the words when it carries her mark and nobody is invited, mailing no one. CONTROLS: the person's own
// event, one with people invited, several with the words and none: each is left (nothing deleted) and said why.
func TestSheTakesOnlyHerOwnEventOffTheCalendarOnGoogle(t *testing.T) {
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			json.NewEncoder(w).Encode(map[string]any{"access_token": "A", "expires_in": 3600})
		case r.Method == "GET" && r.URL.Path == "/cal/calendars/primary/events":
			w.Write([]byte(`{"items":[
			 {"id":"e1","summary":"Dentist","start":{"dateTime":"2026-12-07T10:00:00+02:00"}},
			 {"id":"e3","summary":"Water the plants","description":"(set by Nina)","start":{"dateTime":"2026-12-08T09:00:00+02:00"}},
			 {"id":"e4","summary":"Water the garden","description":"hose (set by Nina)","start":{"dateTime":"2026-12-09T09:00:00+02:00"}},
			 {"id":"e5","summary":"Team lunch","description":"(set by Nina)","start":{"dateTime":"2026-12-10T12:00:00+02:00"},"attendees":[{"email":"ana@example.org"}]}]}`))
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/cal/calendars/primary/events/"):
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/cal/calendars/primary/events/")+"?"+r.URL.RawQuery)
			w.WriteHeader(204)
		default:
			http.Error(w, "not found", 404)
		}
	}))
	defer srv.Close()
	c := NewClient(Token{ClientID: "C", ClientSecret: "S", RefreshToken: "R"})
	c.TokenURL, c.CalendarURL = srv.URL+"/token", srv.URL+"/cal"
	zone := time.FixedZone("EET", 2*3600)
	c.Now = func() time.Time { return time.Date(2026, 12, 6, 8, 0, 0, 0, zone) }
	for _, k := range []struct {
		words, day string
		left       agenda.Left
		event      string
	}{
		{"plants", "", "", "Water the plants (2026-12-08 09:00)"},
		{"water", "2026-12-09", "", "Water the garden (2026-12-09 09:00)"},
		{"dentist", "", agenda.LeftTheirs, "Dentist (2026-12-07 10:00)"},                                              // CONTROL: the person's own
		{"lunch", "", agenda.LeftShared, "Team lunch (2026-12-10 12:00)"},                                             // CONTROL: people invited
		{"water", "", agenda.LeftUnclear, "Water the plants (2026-12-08 09:00); Water the garden (2026-12-09 09:00)"}, // CONTROL: several
		{"yoga", "", agenda.LeftUnclear, ""},                                                                          // CONTROL: none
	} {
		// its check first (agenda.EventChecker): the same answer, and nothing deleted by it
		ch, err := c.CheckHerEvent(context.Background(), "primary", k.words, k.day, "", "(set by Nina)")
		if err != nil || ch.Left != k.left || ch.Event != k.event {
			t.Errorf("check %s %s: %+v %v, want left %q %q", k.words, k.day, ch, err, k.left, k.event)
		}
		before := len(deleted)
		r, err := c.RemoveHerEvent(context.Background(), "primary", k.words, k.day, "", "(set by Nina)")
		if err != nil || r.Left != k.left || r.Event != k.event {
			t.Errorf("%s %s: %+v %v, want left %q %q", k.words, k.day, r, err, k.left, k.event)
		}
		if k.left != "" && len(deleted) != before {
			t.Errorf("%s: deleted though left", k.words)
		}
	}
	if strings.Join(deleted, ",") != "e3?sendUpdates=none,e4?sendUpdates=none" {
		t.Fatalf("deleted %v: only her own two, no one mailed", deleted)
	}
}

// The REST remover follows the plugin's rule (google-services 0.15.4): a repeating event is left as repeating unless
// the person said one (its day) or all (the series, by its own id); the person and a room on an event are no guests;
// every page is read; a calendar she may only read is left untouched; an event deleted already (410) is done.
// CONTROLS: the ask, the read-only calendar and the event with a real guest delete nothing.
func TestTheRESTRemoverTakesRepeatingEventsAsThePersonSaid(t *testing.T) {
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			json.NewEncoder(w).Encode(map[string]any{"access_token": "A", "expires_in": 3600})
		case r.URL.Path == "/cal/users/me/calendarList/team@group.calendar.google.com":
			w.Write([]byte(`{"id":"team@group.calendar.google.com","accessRole":"reader"}`))
		case r.Method == "GET" && r.URL.Path == "/cal/calendars/primary/events" && r.URL.Query().Get("pageToken") == "":
			w.Write([]byte(`{"items":[
			 {"id":"y1_a","summary":"Yoga","description":"(set by Nina)","recurringEventId":"y1","start":{"dateTime":"2026-12-08T09:00:00+02:00"}},
			 {"id":"y1_b","summary":"Yoga","description":"(set by Nina)","recurringEventId":"y1","start":{"dateTime":"2026-12-15T09:00:00+02:00"}},
			 {"id":"r1","summary":"Read with Ana","description":"(set by Nina)","start":{"dateTime":"2026-12-09T09:00:00+02:00"},
			  "attendees":[{"email":"me@example.org","self":true},{"email":"room@resource.example.org","resource":true}]},
			 {"id":"c1","summary":"Call Bo","description":"(set by Nina)","start":{"dateTime":"2026-12-09T11:00:00+02:00"},
			  "attendees":[{"email":"me@example.org","self":true},{"email":"bo@example.org"}]},
			 {"id":"g1","summary":"Gone already","description":"(set by Nina)","start":{"dateTime":"2026-12-10T09:00:00+02:00"}}],
			 "nextPageToken":"p2"}`))
		case r.Method == "GET" && r.URL.Path == "/cal/calendars/primary/events":
			w.Write([]byte(`{"items":[{"id":"late","summary":"Pay the rent","description":"(set by Nina)","start":{"dateTime":"2027-01-20T09:00:00+02:00"}}]}`))
		case r.Method == "DELETE" && r.URL.Path == "/cal/calendars/primary/events/g1":
			deleted = append(deleted, "g1")
			http.Error(w, `{"error":{"code":410,"message":"Resource has been deleted"}}`, 410)
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/cal/calendars/primary/events/"):
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/cal/calendars/primary/events/"))
			w.WriteHeader(204)
		default:
			http.Error(w, "not found", 404)
		}
	}))
	defer srv.Close()
	c := NewClient(Token{ClientID: "C", ClientSecret: "S", RefreshToken: "R"})
	c.TokenURL, c.CalendarURL = srv.URL+"/token", srv.URL+"/cal"
	c.Now = func() time.Time { return time.Date(2026, 12, 6, 8, 0, 0, 0, time.FixedZone("EET", 2*3600)) }
	for _, k := range []struct {
		cal, words, day, scope string
		left                   agenda.Left
		done                   string
	}{
		{"primary", "yoga", "", "", agenda.LeftRepeating, ""},                          // CONTROL: not said: asked
		{"primary", "yoga", "2026-12-15", "one", "", agenda.ScopeOne},                  // that one
		{"primary", "yoga", "", "all", "", agenda.ScopeAll},                            // the series
		{"primary", "read with ana", "", "", "", ""},                                   // the person and a room: no guests
		{"primary", "call bo", "", "", agenda.LeftShared, ""},                          // CONTROL: a guest
		{"primary", "gone already", "", "", "", ""},                                    // 410: done
		{"primary", "rent", "", "", "", ""},                                            // on the second page
		{"team@group.calendar.google.com", "standup", "", "", agenda.LeftReadonly, ""}, // CONTROL: read only
	} {
		r, err := c.RemoveHerEvent(context.Background(), k.cal, k.words, k.day, k.scope, "(set by Nina)")
		if err != nil || r.Left != k.left || r.Scope != k.done {
			t.Errorf("%s %s %s: %+v %v, want left %q scope %q", k.words, k.day, k.scope, r, err, k.left, k.done)
		}
	}
	if got := strings.Join(deleted, ","); got != "y1_b,y1,r1,g1,late" {
		t.Fatalf("deleted %s, want y1_b,y1,r1,g1,late", got)
	}
}
