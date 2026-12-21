// nina-local is Nina Pocket's persona on a desktop, for testing her keyless setup in a desktop browser before the
// phone (PROTOTYPE s-5621d2ba; the maintainer, 2026-12-05). The same Go package as the app (nina-live mobile/: her
// Google Services plugin registered as on the phone, Google Play services' sign-in unavailable here, so her setup uses
// the browser's loopback sign-in with Nina's Desktop client), the phone's nina.yaml, a desktop dialogue.yaml (no
// microphone, no sound: run.sh writes it), everything under -home (HOME is set to it: her keys, her Google token, her
// log, her catalog). Nothing of the machine's own Nina is read or written. Her setup's Restart starts this program again.
//
//	nina-local -home DIR [-web 127.0.0.1:0] [-grpc unix:/path]      (run.sh prepare DIR first)
//
// Her Qt app's profiles (the user, 2026-12-21: a data profile per account, like a browser's) are such DIRs: the app
// starts her with -home its profile's DIR, its own socket and a random port.
package main

import (
	"context"
	"flag"
	stdlog "log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"

	"github.com/nina-ai-dev/nina-live/app"
	"github.com/nina-ai-dev/nina-live/mobile" // as in the app: her Google plugin (and its platform sign-in, unavailable here), the HA plugin, her place
)

func main() {
	home := flag.String("home", "", "her files (HOME for her: run.sh prepare made them)")
	web := flag.String("web", "", "her panel's HTTP address over the config's (host:port; port 0: a free one picked at her start)")
	grpcAt := flag.String("grpc", "", "her panel's gRPC address over the config's (host:port, or unix:/path: the Qt app's own socket)")
	flag.Parse()
	if *home == "" {
		stdlog.Fatal("nina-local: -home DIR")
	}
	h, err := filepath.Abs(*home)
	if err != nil {
		stdlog.Fatal(err)
	}
	os.Setenv("HOME", h) // every ~ of her config, her setup's paths and her plugins': under DIR
	raw, err := os.ReadFile(filepath.Join(h, "nina", "nina.yaml"))
	if err != nil {
		stdlog.Fatalf("her config: %v", err)
	}
	var c app.Config
	if err := app.LoadConfig(raw, &c); err != nil {
		stdlog.Fatalf("her config: %v", err)
	}
	// started by her Qt app for one of its profiles (this DIR, the user 2026-12-21: a profile per account): its socket
	// and a random port; her setup's restart (below) starts her again with the same, a new port picked
	c.Panel = app.PanelAt{Web: *web, Grpc: *grpcAt}
	if err := c.ResolvePanel(); err != nil {
		stdlog.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var again atomic.Bool
	b := app.Backends{Device: app.NoDevice{}, // an empty house, as on the phone before the home-assistant plugin
		Restart: func() { again.Store(true); stop() }, // her setup's Restart: this program again (below)
		Has:     []string{"desktop-local"},            // no Target: the phone's code on a desktop, for development, offered every plugin
		Weather: nina.Weather(h)}                      // her place for the weather, as the phone keeps it
	b.Setup = nina.Setup(h, b.Weather) // the phone's own steps: her place for the weather (set at once)
	if b, err = app.WithHome(ctx, c, b); err != nil {
		stdlog.Fatalf("the home: %v", err)
	}
	err = app.Run(ctx, c, b)
	stop()
	if again.Load() {
		self, _ := os.Executable()
		stdlog.Printf("nina-local: her setup's restart: %s again", self)
		stdlog.Fatal(syscall.Exec(self, withWeb(os.Args, c.Panel.Web), os.Environ()))
	}
	if err != nil {
		stdlog.Fatal(err)
	}
}

// withWeb: her start's arguments with -web the address her panel bound (port 0 resolved at her first start), so her
// setup's restart comes back where her setup's page waits for her (the user, 2026-12-21: after her setup's restart,
// "Back to Nina" went to a port no longer hers). No -web given: none added (the config's).
func withWeb(args []string, web string) []string {
	out := append([]string(nil), args...)
	for i := 1; i < len(out); i++ {
		switch a := out[i]; {
		case (a == "-web" || a == "--web") && i+1 < len(out):
			out[i+1] = web
			return out
		case strings.HasPrefix(a, "-web=") || strings.HasPrefix(a, "--web="):
			out[i] = a[:strings.Index(a, "=")+1] + web
			return out
		}
	}
	return out
}
