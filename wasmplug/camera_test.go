package wasmplug

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCameraQueries(t *testing.T) {
	d := t.TempDir()
	p := &Plugin{c: Config{Name: "camera", Data: d}}
	CameraState, CameraShot = nil, nil
	if b, err := p.camera(""); err != nil || string(b) != `{"here":false}` {
		t.Fatalf("no camera: %s %v", b, err)
	}
	if _, err := p.camera("shot a.jpg"); err == nil {
		t.Fatal("a shot with no camera was taken")
	}
	CameraState = func() (bool, int64, int64) { return true, 2000, 1000 }
	CameraShot = func(path string) (int, int, int64, error) {
		return 640, 480, 3, os.WriteFile(path, []byte("jpg"), 0o600)
	}
	defer func() { CameraState, CameraShot = nil, nil }()
	b, _ := p.camera("")
	var st map[string]any
	json.Unmarshal(b, &st)
	if st["here"] != true || st["present"] != true || st["seen_at"] != 2000.0 {
		t.Fatalf("state: %s", b)
	}
	b, err := p.camera("shot album-friends-1.jpg")
	if err != nil || !strings.Contains(string(b), `"file":"album-friends-1.jpg"`) || strings.Contains(string(b), d) {
		t.Fatalf("shot: %s %v", b, err) // its folder never in the answer
	}
	if got, _ := os.ReadFile(filepath.Join(d, "album-friends-1.jpg")); string(got) != "jpg" {
		t.Fatalf("the still: %q", got)
	}
	if b, err := p.camera("keep album-friends-1.jpg friends__a.jpg"); err != nil || string(b) != `{"file":"friends__a.jpg"}` {
		t.Fatalf("keep: %s %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(d, "friends__a.jpg")); err != nil {
		t.Fatal("not renamed")
	}
	if _, err := p.camera("drop friends__a.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d, "friends__a.jpg")); err == nil {
		t.Fatal("not removed")
	}
	for _, bad := range []string{"keep x.jpg ../y.jpg", "drop ../config", "shot ../x.jpg", "shot .hidden", "shot wire.db", "zoom"} {
		if _, err := p.camera(bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
}

func TestBodyFile(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "s.jpg"), []byte{0xff, 0xd8, 1, 2}, 0o600)
	p := &Plugin{c: Config{Name: "camera", Data: d}}
	r, _ := request(context.Background(), []byte("POST https://example.invalid/x\nNina-Body-File: s.jpg\nContent-Type: application/json\n\n{\"data\": \"{{file}}\"}"))
	if err := p.bodyFile(r); err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r.Body)
	want := `{"data": "` + base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 1, 2}) + `"}`
	if string(body) != want || r.ContentLength != int64(len(want)) || r.Header.Get("Nina-Body-File") != "" {
		t.Fatalf("body %q (len %d), header %q", body, r.ContentLength, r.Header.Get("Nina-Body-File"))
	}
	r, _ = request(context.Background(), []byte("PUT https://example.invalid/y\nNina-Body-File: s.jpg\n\n"))
	p.bodyFile(r)
	if body, _ = io.ReadAll(r.Body); !bytes.Equal(body, []byte{0xff, 0xd8, 1, 2}) {
		t.Fatalf("whole file as body: %v", body)
	}
	r, _ = request(context.Background(), []byte("POST https://example.invalid/z\nNina-Body-File: none.jpg\n\n{{file}}"))
	if err := p.bodyFile(r); err == nil || strings.Contains(err.Error(), d) {
		t.Fatalf("a missing file: %v", err)
	}
	_ = http.MethodPost
}

func TestNinaTimeout(t *testing.T) {
	r, _ := request(context.Background(), []byte("GET https://example.invalid/\nNina-Timeout: 7\n\n"))
	r2, cancel := shorter(r)
	if cancel == nil || r2.Header.Get("Nina-Timeout") != "" {
		t.Fatal("no timeout taken")
	}
	defer cancel()
	if d, ok := r2.Context().Deadline(); !ok || time.Until(d) > 7*time.Second {
		t.Fatalf("deadline %v %v", d, ok)
	}
	if _, c := shorter(r2); c != nil {
		t.Fatal("a timeout with no header")
	}
}

// The photo just taken is shown on her screens (the user, 2026-12-31: "shown in the camera card"): copied as the one
// picture the plugin shows, under her shown folder; none named, taken away. CONTROLS: with no shown folder nothing is
// shown; a name leading out of its data folder is refused.
func TestCameraShow(t *testing.T) {
	d, shown := t.TempDir(), filepath.Join(t.TempDir(), "plugins-shown")
	os.WriteFile(filepath.Join(d, "me.jpg"), []byte("jpg"), 0o600)
	if _, err := (&Plugin{c: Config{Name: "camera", Data: d}}).camera("show me.jpg"); err == nil {
		t.Fatal("shown with no shown folder")
	}
	p := &Plugin{c: Config{Name: "camera", Data: d, Shown: shown}}
	b, err := p.camera("show me.jpg")
	if err != nil || !strings.Contains(string(b), `"/plugin-shown/camera.jpg"`) {
		t.Fatalf("show: %s %v", b, err)
	}
	if got, _ := os.ReadFile(filepath.Join(shown, "camera.jpg")); string(got) != "jpg" {
		t.Fatalf("shown: %q", got)
	}
	if _, err := p.camera("show ../x.jpg"); err == nil {
		t.Fatal("a file out of its folder shown")
	}
	if _, err := p.camera("show"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(shown, "camera.jpg")); !os.IsNotExist(err) {
		t.Fatalf("still shown: %v", err)
	}
}
