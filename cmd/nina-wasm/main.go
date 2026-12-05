// nina-wasm loads a plugin's WASM module the way Nina does (wasmplug) and exercises it, outside Nina: its MCP tools,
// one tool call, its card's state, its own loop's first round, and a reload (Close, then Load again). What it would
// have told Nina (her panel's /api/do: observe, plugin_event) is printed instead.
//
//	nina-wasm -wasm tuya.wasm -data DIR [-tool NAME] [-wait 8s]
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/nina-ai-dev/nina-live/wasmplug"
	"github.com/tetratelabs/wazero"
)

func main() {
	file := flag.String("wasm", "", "the module")
	data := flag.String("data", "", "its data folder (mounted at /data)")
	tool := flag.String("tool", "", "an MCP tool to call")
	wait := flag.Duration("wait", 8*time.Second, "how long its loop runs before the reload")
	cache := flag.String("cache", "", "a folder for compiled modules (a reload, or Nina's next start, skips compiling)")
	flag.Parse()
	wasm, err := os.ReadFile(*file)
	if err != nil {
		log.Fatal(err)
	}
	nina := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var d struct{ Action, Arg string }
		json.Unmarshal(b, &d)
		arg := d.Arg
		if len(arg) > 160 {
			arg = arg[:160] + "…"
		}
		fmt.Printf("  → Nina %s %s %s\n", r.URL.Path, d.Action, arg)
		w.Write([]byte(`{"ok":true}`))
	})
	ctx := context.Background()
	cfg := wasmplug.Config{Name: "plugin", Data: *data, Nina: nina, Log: prefixed{}}
	if *cache != "" {
		c, err := wazero.NewCompilationCacheWithDir(*cache)
		if err != nil {
			log.Fatal(err)
		}
		cfg.Cache = c
	}
	t0 := time.Now()
	p, err := wasmplug.Load(ctx, wasm, cfg)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("loaded in %v (%d KB)\n", time.Since(t0).Round(time.Millisecond), len(wasm)>>10)
	hc := &http.Client{Transport: p}
	rpc := func(method string, params any) string {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		t := time.Now()
		resp, err := hc.Post("http://plugin/mcp", "application/json", bytes.NewReader(b))
		if err != nil {
			return "error: " + err.Error()
		}
		defer resp.Body.Close()
		a, _ := io.ReadAll(resp.Body)
		return fmt.Sprintf("%s [%v] %s", resp.Status, time.Since(t).Round(time.Microsecond), trim(a))
	}
	fmt.Println("initialize:", rpc("initialize", map[string]any{}))
	fmt.Println("tools/list:", rpc("tools/list", nil))
	if *tool != "" {
		fmt.Println("tools/call:", rpc("tools/call", map[string]any{"name": *tool, "arguments": map[string]any{}}))
	}
	resp, err := hc.Post("http://plugin/ui/state", "application/json", bytes.NewReader([]byte("{}")))
	if err == nil {
		fmt.Println("ui/state:", resp.Status)
		resp.Body.Close()
	} else {
		fmt.Println("ui/state:", err)
	}
	fmt.Printf("its loop for %v (Nina ticks it every second)\n", *wait)
	time.Sleep(*wait)
	t0 = time.Now()
	p.Close(ctx)
	closed := time.Since(t0)
	t0 = time.Now()
	if p, err = wasmplug.Load(ctx, wasm, cfg); err != nil {
		log.Fatal(err)
	}
	hc.Transport = p
	fmt.Printf("reload: closed in %v, loaded again in %v\n", closed.Round(time.Millisecond), time.Since(t0).Round(time.Millisecond))
	fmt.Println("tools/list again:", rpc("tools/list", nil)[:40])
	p.Close(ctx)
}

func trim(b []byte) string {
	if len(b) > 200 {
		return string(b[:200]) + "…"
	}
	return string(b)
}

type prefixed struct{}

func (prefixed) Write(b []byte) (int, error) { fmt.Printf("  [plugin] %s", b); return len(b), nil }
