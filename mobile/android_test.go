package nina

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// the android tool: only the intents it knows, each with only its own arguments
func TestAndroidIntents(t *testing.T) {
	tool := intentsTool()
	if st, _ := tool.Call(context.Background(), map[string]any{"intent": "call_now", "number": "112"}); st != "refused" {
		t.Fatalf("an intent it does not know: %s", st)
	}
	for k, keys := range intents {
		for _, a := range keys {
			if _, ok := tool.Parameters["properties"].(map[string]any)[a]; !ok {
				t.Errorf("%s: its argument %s is not in the tool's schema", k, a)
			}
		}
	}
	if _, ok := intents["dial"]; !ok || len(intents["dial"]) != 1 {
		t.Fatal("dial: the number only (it opens the dialer, never calls)")
	}
}

// the image's members point at the packages the app carries, not at the build machine's checkout
func TestRelocateImages(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "music"), 0o755)
	os.WriteFile(filepath.Join(d, "music", "domain.yaml"), []byte("name: music\n"), 0o644)
	img := filepath.Join(d, "build", "home.image.v-1")
	os.MkdirAll(img, 0o755)
	os.WriteFile(filepath.Join(img, "image.lock"), []byte(`{"image":"home","members":{"music":{"dir":{"path":"/home/x/music","hash":"h"}},"gone":{"dir":{"path":"/home/x/gone"}}}}`), 0o644)
	if err := relocateImages(d); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(img, "image.lock"))
	var l struct {
		Image   string
		Members map[string]struct{ Dir struct{ Path, Hash string } }
	}
	json.Unmarshal(b, &l)
	if l.Members["music"].Dir.Path != filepath.Join(d, "music") || l.Members["music"].Dir.Hash != "h" || l.Image != "home" {
		t.Fatalf("music: %+v", l)
	}
	if l.Members["gone"].Dir.Path != "/home/x/gone" {
		t.Fatalf("a package the app lacks: %+v", l.Members["gone"])
	}
}
