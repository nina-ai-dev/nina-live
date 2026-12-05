package app

// A plugin whose code is a WASM module (plugin.yaml module: {wasm: x.wasm}) runs in her own process (wasmplug), not
// as a process of its own (the maintainer, 2026-12-05: plugins in her process, reloadable). Its supervisor is the
// same as a process's (supervisor.go: its generations, stop, restart, upgrade, its tools for her tasks); only a
// generation's run differs: the module loaded, served at a host name of its own (NAME.plugin.nina, no port) through
// the transport every plugin call takes (pluginHTTP, her MCP clients), its posts to her panel's /api/do handed to her
// plugin actions directly (procs.Action, its token checked as a process's is), and closed when the generation ends.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nina-ai-dev/nina-live/mcp"
	"github.com/nina-ai-dev/nina-live/wasmplug"
	"github.com/tetratelabs/wazero"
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
	hostOnce sync.Once
	plugHost *wasmplug.Host // the one environment her plugins share (its compile cache in plugins-data/.modules)
	hostErr  error
)

// runModule is a module generation's run: loaded, served until the generation ends, closed.
func (s *plugSup) runModule(ctx context.Context, gen int, file string, env []string, done, exited chan struct{}) {
	defer close(done)
	p := s.P()
	w := &lineLog{prefix: "plugin " + s.name + ": ", logf: p.logf}
	t0 := time.Now()
	failed := func(err error) {
		close(exited)
		s.set("failed", err.Error())
		p.logf("plugin %s: %v", s.name, err)
		s.again(ctx, gen, t0)
	}
	wasm, err := os.ReadFile(file)
	if err != nil {
		failed(err)
		return
	}
	hostOnce.Do(func() {
		var cache wazero.CompilationCache
		if c, err := wazero.NewCompilationCacheWithDir(filepath.Join(p.data, ".modules")); err == nil {
			cache = c
		}
		plugHost, hostErr = wasmplug.NewHost(context.Background(), cache)
	})
	if hostErr != nil {
		failed(hostErr)
		return
	}
	own := map[string]string{} // only hers to give: NINA_* (never her own environment's keys)
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "NINA_PLUGIN_LISTEN", "NINA_PLUGIN_DATA", "NINA_URL": // a module has no port; its data at /data; her at http://nina
		default:
			if strings.HasPrefix(k, "NINA_PLUGIN_") {
				own[k] = v
			}
		}
	}
	m, err := plugHost.Load(ctx, wasm, wasmplug.Config{Name: s.name, Data: s.data, Env: own, Log: w,
		Nina: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { s.do(rw, r) })})
	if err != nil {
		failed(err)
		return
	}
	modules.set(s.addr, m)
	p.logf("plugin %s: loaded in her process (%s, %d KB, %v, generation %d)", s.name, filepath.Base(file), len(wasm)>>10,
		time.Since(t0).Round(time.Millisecond), gen)
	<-ctx.Done()
	modules.set(s.addr, nil)
	m.Close(context.Background())
	close(exited)
}

// do is a module's post to her panel (/api/do {"action", "arg"}): her plugin actions, as a process's post reaches them.
func (s *plugSup) do(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/do" {
		http.Error(w, "a module reaches her /api/do only", http.StatusNotFound)
		return
	}
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var a struct{ Action, Arg string }
	if err := json.NewDecoder(bytes.NewReader(b)).Decode(&a); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ok, err := s.P().Action(a.Action, a.Arg)
	switch {
	case !ok:
		http.Error(w, a.Action+": not a plugin's action", http.StatusNotFound)
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}
}
