package tasks

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sky-valley/pi/ai"
)

// fakeGoogle redirects every request to another host, which records the key it is sent.
func fakeGoogle(t *testing.T, code int) (base string, got func() []string) {
	var mu sync.Mutex
	var seen []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, "key="+r.Header.Get("x-goog-api-key"))
		mu.Unlock()
		io.WriteString(w, "data: {}\n\n")
	}))
	t.Cleanup(other.Close)
	to := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, to+r.URL.Path, code)
	}))
	t.Cleanup(first.Close)
	return first.URL, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

// A Google model's request carries the key in x-goog-api-key, which Go would send on to another host: neither a task
// nor a one-shot Ask follows a redirect.
func TestTheGoogleKeyIsNotRedirected(t *testing.T) {
	const key = "made-up-gemini-key"
	ms := ai.GetModels("google")
	if len(ms) == 0 {
		t.Fatal("pi's catalog has no Google model")
	}
	for _, code := range []int{302, 307, 308} {
		base, got := fakeGoogle(t, code)
		m := *ms[0]
		m.BaseURL = base
		file := filepath.Join(t.TempDir(), "gemini.key")
		os.WriteFile(file, []byte(key), 0o600)
		r, err := New(Config{ModelValue: &m, KeyFile: file, System: "test", Timeout: 10 * time.Second, Idle: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, aerr := r.Ask(ctx, "test", "hello")
		cancel()
		task := r.Delegate("hello", "info")
		<-task.Done
		if g := got(); len(g) != 0 {
			t.Errorf("%d: the other host was called: %q", code, g)
		}
		if aerr == nil || task.Err == nil && task.Result != "" {
			t.Errorf("CONTROL, %d: a redirect is not an answer: ask %v, task %v %q", code, aerr, task.Err, task.Result)
		}
	}
}
