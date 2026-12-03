package app

// A plugin's own process (the user, 2026-12-03: "a binary is a plugin, shipped separately and stored on the mounted
// volume"; the persona in Docker links no plugin). A plugin whose plugin.yaml has
//
//	process:
//	  exec: nina-google        # its binary: bin/<os>-<arch>/<exec> in its install (or bin/<exec>)
//	  mcp: true                # it serves MCP at /mcp: its tools go to her tasks (each call logged uncovered)
//
// is started by her from her plugin store, with its own data folder and an address, and started again when it
// stops. The boundary is HTTP both ways: she calls its /mcp; it posts to her panel (the observe action: lines into
// her world; the others her panel has). No Go code of a plugin is linked, so a plugin's licence is its own.
//
// Its environment: NINA_PLUGIN_NAME, NINA_PLUGIN_LISTEN (127.0.0.1:PORT, chosen here), NINA_PLUGIN_DATA (beside her
// log: plugins-data/<name>, made 0700), NINA_URL (her panel), and the plugin's settings from nina.yaml (plugins:
// config:) as NINA_PLUGIN_CONFIG (JSON).

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/nina-ai-dev/nina-live/mcp"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// Process is a plugin's process as its plugin.yaml declares it.
type Process struct {
	Exec string `yaml:"exec"`
	MCP  bool   `yaml:"mcp"`
}

// pluginProcess reads a plugin's process: and finds its binary for this machine; ok false when it declares none.
func pluginProcess(root string) (Process, string, bool, error) {
	b, err := os.ReadFile(filepath.Join(root, "plugin.yaml"))
	if err != nil {
		return Process{}, "", false, err
	}
	var m struct {
		Process *Process `yaml:"process"`
	}
	if err := yaml.Unmarshal(b, &m); err != nil {
		return Process{}, "", false, err
	}
	if m.Process == nil || m.Process.Exec == "" {
		return Process{}, "", false, nil
	}
	p := *m.Process
	if strings.ContainsAny(p.Exec, `/\`) || p.Exec == ".." {
		return p, "", true, fmt.Errorf("process exec %q: a file name in its bin/", p.Exec)
	}
	for _, c := range []string{filepath.Join(root, "bin", runtime.GOOS+"-"+runtime.GOARCH, p.Exec), filepath.Join(root, "bin", p.Exec)} {
		if st, err := os.Stat(c); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			return p, c, true, nil
		}
	}
	return p, "", true, fmt.Errorf("no %s for %s-%s in its bin/ (its release's binary)", p.Exec, runtime.GOOS, runtime.GOARCH)
}

// freePort: an address on loopback no one listens on now.
func freePort() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer l.Close()
	return l.Addr().String(), nil
}

// panelURL is her panel's address for a plugin on this machine (the web plugin's addr, on loopback).
func panelURL(addr string) string {
	if addr == "" {
		addr = ":8770"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		port = "8770"
	}
	return "http://127.0.0.1:" + port
}

// procs runs the plugins' processes.
type procs struct {
	logf  func(string, ...any)
	panel string // her panel (NINA_URL)
	data  string // where their data folders are (plugins-data)
	tool  func(tasks.Tool)

	mu      sync.Mutex
	running map[string]string // name → its address
}

// start starts every listed plugin that declares a process, each under its own supervisor, until ctx ends.
func (p *procs) start(ctx context.Context, listed []Plugin) {
	for _, pl := range listed {
		if pl.Path == "" {
			continue
		}
		proc, bin, ok, err := pluginProcess(expand(pl.Path))
		if !ok {
			continue
		}
		if err != nil {
			p.logf("plugin %s: %v (not started)", pl.Name, err)
			continue
		}
		addr, err := freePort()
		if err != nil {
			p.logf("plugin %s: %v (not started)", pl.Name, err)
			continue
		}
		data := filepath.Join(p.data, pl.Name)
		if err := os.MkdirAll(data, 0o700); err != nil {
			p.logf("plugin %s: its data folder: %v (not started)", pl.Name, err)
			continue
		}
		cfg, _ := json.Marshal(pl.Config)
		env := append(os.Environ(), "NINA_PLUGIN_NAME="+pl.Name, "NINA_PLUGIN_LISTEN="+addr, "NINA_PLUGIN_DATA="+data,
			"NINA_URL="+p.panel, "NINA_PLUGIN_CONFIG="+string(cfg))
		p.mu.Lock()
		if p.running == nil {
			p.running = map[string]string{}
		}
		p.running[pl.Name] = addr
		p.mu.Unlock()
		go p.supervise(ctx, pl.Name, bin, env)
		if proc.MCP {
			go p.dial(ctx, pl.Name, "http://"+addr+"/mcp")
		}
	}
}

// supervise runs the binary, and again after it stops (5 s, doubling to a minute while it keeps stopping early).
func (p *procs) supervise(ctx context.Context, name, bin string, env []string) {
	wait := 5 * time.Second
	for ctx.Err() == nil {
		cmd := exec.CommandContext(ctx, bin)
		cmd.Env, cmd.Dir = env, filepath.Dir(bin)
		w := &lineLog{prefix: "plugin " + name + ": ", logf: p.logf}
		cmd.Stdout, cmd.Stderr = w, w
		t0 := time.Now()
		p.logf("plugin %s: started (%s)", name, bin)
		err := cmd.Run()
		if ctx.Err() != nil {
			return
		}
		if time.Since(t0) > time.Minute {
			wait = 5 * time.Second
		}
		p.logf("plugin %s: stopped (%v): again in %v", name, err, wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, time.Minute)
	}
}

// dial gives her tasks the plugin's tools once its MCP server answers (tried for two minutes).
func (p *procs) dial(ctx context.Context, name, url string) {
	s := mcp.Server{Name: name, URL: url, Bare: true}
	for i := 0; i < 60 && ctx.Err() == nil; i++ {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		c, err := mcp.Dial(cctx, s)
		if err == nil {
			ts, terr := c.Tools(cctx)
			cancel()
			if terr == nil {
				for _, t := range ts {
					p.tool(t)
				}
				p.logf("plugin %s: %d tools for her tasks", name, len(ts))
				return
			}
			err = terr
		} else {
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
		if i == 59 {
			p.logf("plugin %s: its MCP server did not answer (%v): no tools", name, err)
		}
	}
}

// lineLog writes a process's output to her log, line by line, with its name.
type lineLog struct {
	prefix string
	logf   func(string, ...any)
	mu     sync.Mutex
	buf    []byte
}

func (l *lineLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, b...)
	for {
		i := strings.IndexByte(string(l.buf), '\n')
		if i < 0 {
			break
		}
		l.logf("%s%s", l.prefix, l.buf[:i])
		l.buf = l.buf[i+1:]
	}
	if len(l.buf) > 4096 {
		l.logf("%s%s", l.prefix, l.buf)
		l.buf = nil
	}
	return len(b), nil
}
