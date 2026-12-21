// nina is Nina's persona alone: no plugin's Go part is linked in, and no home. Plugins are installed later, from her
// Plugins card or with nina-plugin (the user, 2026-12-01: "docker is nina persona. plugins can be installed later").
// A deployment with a home has a program of its own (nina-ha-integration's cmd/nina).
package main

import (
	"context"
	"flag"
	stdlog "log"
	"os"
	"os/signal"
	"syscall"

	"github.com/nina-ai-dev/nina-live/app"
	"gopkg.in/yaml.v3"
)

func main() {
	path := flag.String("config", "~/.config/nina/nina.yaml", "nina.yaml")
	sim := flag.Bool("simulated-clock", false, "a harness's start only (scripts/harness/office.sh DESK=fake): her clock is set and moved by the invented desk's world; never in a deployed start")
	web := flag.String("web", "", "her panel's HTTP address over the config's (host:port; port 0: a free one picked at her start, shown in her settings)")
	grpcAt := flag.String("grpc", "", "her panel's gRPC address over the config's (host:port, or unix:/path: an app's own socket, no port seen from outside)")
	flag.Parse()
	var c app.Config
	b, err := os.ReadFile(app.Expand(*path))
	if err != nil {
		stdlog.Fatal(err)
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		stdlog.Fatalf("%s: %v", *path, err)
	}
	c.Path = *path // a plugin's old section is read there
	c.SimClock = *sim
	c.Panel = app.PanelAt{Web: *web, Grpc: *grpcAt}
	if err := c.ResolvePanel(); err != nil {
		stdlog.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	backs, err := app.WithHome(ctx, c, app.Backends{Has: []string{"machine"}, Target: "host"}) // a home only if an installed plugin brings one
	if app.Stopped(ctx, err) {                                                                 // stopped during her start (the service restarted): a stop, exit 0
		stdlog.Printf("stopped during her start: %v", err)
		return
	}
	if err != nil {
		stdlog.Fatal(err)
	}
	if backs.Device == nil {
		backs.Device = app.NoDevice{}
	}
	if err := app.Run(ctx, c, backs); app.Stopped(ctx, err) {
		stdlog.Printf("stopped: %v", err)
	} else if err != nil {
		stdlog.Fatal(err)
	}
}
