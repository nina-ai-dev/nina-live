package app

import (
	"fmt"
	"net"

	"github.com/nina-ai-dev/fsttm-live/pkg/dialogue"
	"gopkg.in/yaml.v3"
)

// PanelAt: where her panel is served, given at her start (cmd/nina -web, -grpc) over her dialogue config's web block:
// an app that starts her core itself (her Qt app, the user 2026-12-21) gives her its own Unix socket for gRPC
// ("unix:/run/user/…/nina-qt/<id>.sock": no port seen from outside, as many apps as wanted) and a random port for
// her web transport ("127.0.0.1:0"), which her settings show (her facts' panel, as bound). "" each: the config's.
type PanelAt struct {
	Web  string // host:port; port 0: one picked at her start (ResolvePanel), the same for her panel and her plugins
	Grpc string // host:port or unix:/path (fsttm-live web.Listen)
}

// ResolvePanel: a web address with port 0 given a free port now, once, so her panel binds it and her plugins'
// processes are told it (NINA_URL) alike. A port taken by another between this and her panel's start: her start fails
// and says so (the app that started her starts her again).
//
// A gRPC address given at her start (-grpc) to a build without gRPC is refused: the app that gives her its socket
// talks to her only there (her Qt app waited 30 s for a socket never opened; the user, 2026-12-21). A machine's config
// asking for gRPC is only logged (fsttm-live's web plugin): its HTTP panel serves on.
func (c *Config) ResolvePanel() error {
	if c.Panel.Grpc != "" && !grpcBuilt {
		return fmt.Errorf("-grpc %s: this build has no gRPC (go build -tags grpc)", c.Panel.Grpc)
	}
	host, port, err := net.SplitHostPort(c.Panel.Web)
	if c.Panel.Web == "" || (err == nil && port != "0") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("-web %q: %w", c.Panel.Web, err)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return fmt.Errorf("-web %q: %w", c.Panel.Web, err)
	}
	c.Panel.Web = ln.Addr().String()
	return ln.Close()
}

// applyPanel: her start's panel addresses over the dialogue config's web block (its addr, its grpc).
func applyPanel(p PanelAt, dcfg *dialogue.Config) error {
	if p.Web == "" && p.Grpc == "" {
		return nil
	}
	web := map[string]any{}
	if n, ok := dcfg.Plugins["web"]; ok {
		if err := n.Decode(&web); err != nil {
			return fmt.Errorf("the web panel's config: %w", err)
		}
		if web == nil {
			web = map[string]any{}
		}
	}
	if p.Web != "" {
		web["addr"] = p.Web
	}
	if p.Grpc != "" {
		web["grpc"] = p.Grpc
	}
	var out yaml.Node
	if err := out.Encode(web); err != nil {
		return err
	}
	if dcfg.Plugins == nil {
		dcfg.Plugins = map[string]yaml.Node{}
	}
	dcfg.Plugins["web"] = out
	return nil
}
