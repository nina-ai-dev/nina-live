// nina-plugin-host: one plugin module in a process of its own (pluginhost), as the car's supervisor starts it at IVI
// Core's request (IVX-PLT-002 §4). It makes its own sockets; nothing is socket-activated.
//
//	nina-plugin-host -plugin DIR -data DIR -mcp PATH -ui PATH [-services FILE] [-audio PATH]
//
// -services: the image's table of services, a YAML map name → where (unix:///run/mpd/socket); the module gets only
// the names its plugin.yaml names. -audio: the car's audio service's socket (/run/ivx/audio.sock). -audio-hello NAME
// only against ivx-audiod-fixture, which runs outside a supervisor.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-live/pluginhost"
)

func main() {
	var o pluginhost.Options
	services := flag.String("services", "", "the image's table of services (YAML: name: where)")
	flag.StringVar(&o.Dir, "plugin", "", "the installed plugin's folder")
	flag.StringVar(&o.Data, "data", "", "its data folder")
	flag.StringVar(&o.MCP, "mcp", "", "its MCP socket's path")
	flag.StringVar(&o.UI, "ui", "", "its view's socket's path")
	flag.StringVar(&o.Audio, "audio", "", "the car's audio service's socket")
	flag.StringVar(&o.AudioHello, "audio-hello", "", "only for ivx-audiod-fixture: the plugin's name said first")
	pages := flag.Uint("pages", 0, "its memory limit, in 64 KiB pages (0: its manifest's module.limits, else 1024)")
	flag.DurationVar(&o.Deadline, "deadline", 0, "each call's deadline (0: its manifest's module.limits, else 5s)")
	flag.Parse()
	o.Pages = uint32(*pages)
	if o.Dir == "" || o.Data == "" || o.MCP == "" || o.UI == "" {
		log.Fatal("nina-plugin-host: -plugin, -data, -mcp and -ui are needed")
	}
	if *services != "" {
		b, err := os.ReadFile(*services)
		if err != nil {
			log.Fatal(err)
		}
		if err := yaml.Unmarshal(b, &o.Services); err != nil {
			log.Fatalf("nina-plugin-host: %s: %v", *services, err)
		}
	}
	if err := os.MkdirAll(o.Data, 0o700); err != nil {
		log.Fatal(err)
	}
	h, err := pluginhost.New(o)
	if err != nil {
		log.Fatalf("nina-plugin-host: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := h.Run(ctx); err != nil {
		log.Fatalf("nina-plugin-host: %v", err)
	}
}
