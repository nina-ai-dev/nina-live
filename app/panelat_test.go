package app

import (
	"net"
	"strings"
	"testing"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"gopkg.in/yaml.v3"
)

// Her start's panel addresses: port 0 given a free port once (her panel and her plugins told the same); both over the
// config's web block, its other keys kept; none given: the config as it was.
func TestHerPanelWhereHerStartSays(t *testing.T) {
	c := Config{Panel: PanelAt{Web: "127.0.0.1:0"}}
	if err := c.ResolvePanel(); err != nil {
		t.Fatal(err)
	}
	c.Panel.Grpc = "unix:/run/x/a.sock" // resolved after: a build without gRPC refuses it there (grpc_off_test.go)
	_, port, _ := net.SplitHostPort(c.Panel.Web)
	if port == "0" || port == "" || !strings.HasPrefix(c.Panel.Web, "127.0.0.1:") {
		t.Fatalf("not picked: %q", c.Panel.Web)
	}
	if webAddr(c) != c.Panel.Web {
		t.Errorf("her plugins' panel: %q", webAddr(c))
	}
	var n yaml.Node
	n.Encode(map[string]any{"addr": ":8770", "title": "Nina"})
	d := &dialogue.Config{Plugins: map[string]yaml.Node{"web": n}}
	if err := applyPanel(c.Panel, d); err != nil {
		t.Fatal(err)
	}
	var web map[string]any
	w := d.Plugins["web"]
	w.Decode(&web)
	if web["addr"] != c.Panel.Web || web["grpc"] != "unix:/run/x/a.sock" || web["title"] != "Nina" {
		t.Fatalf("the web block: %v", web)
	}
	same := Config{Panel: PanelAt{Web: "127.0.0.1:9000"}}
	if same.ResolvePanel(); same.Panel.Web != "127.0.0.1:9000" {
		t.Errorf("a port given was changed: %q", same.Panel.Web)
	}
	d2 := &dialogue.Config{Plugins: map[string]yaml.Node{"web": n}}
	applyPanel(PanelAt{}, d2)
	w2 := d2.Plugins["web"]
	var web2 map[string]any
	w2.Decode(&web2)
	if web2["addr"] != ":8770" || web2["grpc"] != nil {
		t.Errorf("nothing given, changed: %v", web2)
	}
	if err := (&Config{Panel: PanelAt{Web: "nonsense"}}).ResolvePanel(); err == nil {
		t.Error("a web address without a port taken")
	}
}
