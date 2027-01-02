package app

// A plugin's code is a WASM module (plugin.yaml module: {wasm: x.wasm}) run in her own process (wasmplug; the
// maintainer, 2026-12-05: plugins in her process, reloadable; since 2026-12-09 the only form). Its supervisor
// (supervisor.go: its generations, stop, restart, upgrade, its tools for her tasks) runs each generation here: the
// module loaded, served at a host name of its own (NAME.plugin.nina, no port) through
// the transport every plugin call takes (pluginHTTP, her MCP clients), its posts to her panel's /api/do handed to her
// plugin actions through tell (procs.Action, its token added and checked as a process's), and closed when the generation ends.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nina-ai-dev/nina-core/taste"
	"github.com/nina-ai-dev/nina-live/mcp"
	"github.com/nina-ai-dev/nina-live/wasmplug"
	"github.com/tetratelabs/wazero"
	"gopkg.in/yaml.v3"
)

// moduleHost ends a module plugin's address: tuya.plugin.nina.
const moduleHost = ".plugin.nina"

// moduleRouter carries her calls to plugins: a module's host to the module, anything else on.
type moduleRouter struct {
	mu   sync.RWMutex
	m    map[string]http.RoundTripper
	next http.RoundTripper
}

var modules = &moduleRouter{m: map[string]http.RoundTripper{}, next: http.DefaultTransport}

func init() {
	pluginHTTP.Transport = modules
	mcp.Transport = modules
}

func (r *moduleRouter) set(host string, t http.RoundTripper) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t == nil {
		delete(r.m, host)
	} else {
		r.m[host] = t
	}
}

func (r *moduleRouter) has(host string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.m[host] != nil
}

func (r *moduleRouter) RoundTrip(q *http.Request) (*http.Response, error) {
	if strings.HasSuffix(q.URL.Host, moduleHost) {
		r.mu.RLock()
		t := r.m[q.URL.Host]
		r.mu.RUnlock()
		if t == nil {
			return nil, fmt.Errorf("plugin %s is not loaded", strings.TrimSuffix(q.URL.Host, moduleHost))
		}
		return t.RoundTrip(q)
	}
	return r.next.RoundTrip(q)
}

var (
	cacheOnce   sync.Once
	moduleCache wazero.CompilationCache // compiled modules, kept across her runs (a start skips compiling)
)

// runModule is a module generation's run: loaded, served until the generation ends, closed.
func (s *plugSup) runModule(ctx context.Context, gen int, file string, env []string, done, exited chan struct{}) {
	defer close(done)
	p := s.P()
	w := &lineLog{prefix: "plugin " + s.name + ": ", logf: p.logf}
	t0 := time.Now()
	failed := func(err error) {
		s.set("failed", err.Error()) // before exited: a start waiting on it reads why (CI 12-15: "not ready (starting)")
		close(exited)
		p.logf("plugin %s: %v", s.name, err)
		s.again(ctx, gen, t0)
	}
	wasm, err := os.ReadFile(file)
	if err != nil {
		failed(err)
		return
	}
	cacheOnce.Do(func() {
		if c, err := wazero.NewCompilationCacheWithDir(filepath.Join(p.data, ".modules")); err == nil {
			moduleCache = c
		}
	})
	own, token := map[string]string{}, "" // only hers to give: NINA_PLUGIN_* (never her own environment's keys)
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		switch {
		case k == "NINA_PLUGIN_TOKEN":
			token = v // Nina's, for its tells: the module never sees it
		case k == "NINA_PLUGIN_LISTEN", k == "NINA_PLUGIN_DATA": // a module has no port; its settings through her
		case strings.HasPrefix(k, "NINA_PLUGIN_"):
			own[k] = v
		}
	}
	routes := []string{"/nina/answer"} // her quiet task's answer (plugin_task), as a process gets it
	var chatIn func(string) (string, error)
	if ch := s.proc.Channel; ch != "" && strings.Trim(ch, "abcdefghijklmnopqrstuvwxyz0123456789-") == "" {
		routes = append(routes, "/"+s.proc.Channel+"/") // her settings' calls to her channel (remoteWhatsApp: /whatsapp/…)
		routes = append(routes, "/chat/")               // her channel layer's: /chat/send, /chat/typing (channels.go)
		name := s.name
		chatIn = func(msg string) (string, error) { return s.P().chatIn(name, msg) }
	}
	var loaded atomic.Pointer[wasmplug.Plugin] // for its confirmations' answers (confirm.go), once loaded
	m, err := wasmplug.Load(ctx, wasm, wasmplug.Config{Name: s.name, Data: s.data, Shown: shownDir(s.data), Env: own, Log: w, Cache: moduleCache,
		Confirm: s.P().confirmFor(s.name, loaded.Load),
		Tools:   s.proc.Tools, Routes: routes, Chat: chatIn, Tell: func(action string, arg []byte) error { return s.tell(token, action, arg) },
		Home:  func(q string) ([]byte, error) { return s.P().askHome(q) },
		Taste: func() taste.Client { return s.P().tasteNow() }, SignIns: s.proc.SignIn, Token: signInToken, Project: signInProject, Models: signInModels,
		Now: s.P().moduleClock(), Services: placedServices(serviceNames(s.proc.dir))})
	if err != nil {
		failed(err)
		return
	}
	loaded.Store(m)
	modules.set(s.addr, m)
	p.logf("plugin %s: loaded in her process (%s, %d KB, %v, generation %d)", s.name, filepath.Base(file), len(wasm)>>10,
		time.Since(t0).Round(time.Millisecond), gen)
	<-ctx.Done()
	modules.set(s.addr, nil)
	m.Close(context.Background())
	close(exited)
}

// tell is a module's post to her plugin actions (observe, plugin_event, …): its arg with its generation's token, so
// her actions check it as a process's post is checked.
func (s *plugSup) tell(token, action string, arg []byte) error {
	var a map[string]any
	if err := json.Unmarshal(arg, &a); err != nil || a == nil {
		return fmt.Errorf("%s: its arg is not a JSON object", action)
	}
	a["token"] = token
	b, _ := json.Marshal(a)
	ok, err := s.P().Action(action, string(b))
	if !ok {
		return fmt.Errorf("%s: not a plugin's action", action)
	}
	return err
}

// tasteNow is her taste for a module's taste facility once her world is open (nil before: the module's own, in memory,
// as a plugin's process had).
func (p *procs) tasteNow() taste.Client {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	t := p.taste
	p.mu.Unlock()
	if t == nil || t.W == nil {
		return nil
	}
	return t
}

// shownDir: her screens' folder of plugins' pictures, beside plugins-data (plugins-shown, served at /plugin-shown/).
func shownDir(data string) string {
	if data == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(filepath.Dir(data)), "plugins-shown")
}

// serviceNames: the services a plugin's plugin.yaml names (system.services), none when it names none. On her they are
// placed on the app's streams (wasmplug appstream.go: Nina Pocket's USB accessory of that name), never an address.
func serviceNames(dir string) []string {
	if dir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "plugin.yaml"))
	if err != nil {
		return nil
	}
	var m struct {
		System struct {
			Services []struct {
				Name string `yaml:"name"`
			} `yaml:"services"`
		} `yaml:"system"`
	}
	if yaml.Unmarshal(b, &m) != nil {
		return nil
	}
	var names []string
	for _, sv := range m.System.Services {
		if sv.Name != "" {
			names = append(names, sv.Name)
		}
	}
	return names
}

// placedServices: a plugin's services on the app's streams (app://NAME), unless this device's table places one
// elsewhere: ~/.config/nina/services.yaml, name → tcp://host:port or unix:///path (a developer's, e.g. the chair's
// link over adb reverse: chair: tcp://127.0.0.1:7600). Only names the plugin declares; read at each start.
func placedServices(names []string) map[string]string {
	m := wasmplug.AppServices(names)
	b, err := os.ReadFile(expand("~/.config/nina/services.yaml"))
	if err != nil {
		return m
	}
	var table map[string]string
	if yaml.Unmarshal(b, &table) != nil {
		return m
	}
	for n := range m {
		if where := strings.TrimSpace(table[n]); where != "" {
			m[n] = where
		}
	}
	return m
}
