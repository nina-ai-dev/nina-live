// nina-wasm loads a plugin's WASM module the way Nina does (wasmplug, on her contract: wasmplug/ABI.md) and exercises
// it outside Nina: one tool call, its card's state, its ticks for a while, and a reload (Close, then Load again). What
// it tells her (observe, plugin_event) is printed instead.
//
//	nina-wasm -wasm tuya.wasm -data DIR [-tool NAME -args JSON] [-wait 8s] [-cache DIR]
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/nina-ai-dev/nina-live/wasmplug"
	"github.com/tetratelabs/wazero"
)

func main() {
	file := flag.String("wasm", "", "the module")
	data := flag.String("data", "", "its data folder (its settings: the file config there)")
	tool := flag.String("tool", "", "a tool to call")
	args := flag.String("args", "{}", "its arguments (JSON)")
	ui := flag.String("ui", "/ui/state", "a card call (POST)")
	body := flag.String("body", "{}", "its body")
	wait := flag.Duration("wait", 8*time.Second, "how long it ticks before the reload")
	cache := flag.String("cache", "", "a folder for compiled modules (a reload, or Nina's next start, skips compiling)")
	flag.Parse()
	wasm, err := os.ReadFile(*file)
	if err != nil {
		log.Fatal(err)
	}
	cfg := wasmplug.Config{Name: "plugin", Data: *data, Log: prefixed{},
		Tell: func(action string, arg []byte) error {
			if len(arg) > 160 {
				arg = append(arg[:160:160], "…"...)
			}
			fmt.Printf("  → Nina %s %s\n", action, arg)
			return nil
		}}
	if *cache != "" {
		if cfg.Cache, err = wazero.NewCompilationCacheWithDir(*cache); err != nil {
			log.Fatal(err)
		}
	}
	ctx := context.Background()
	t0 := time.Now()
	p, err := wasmplug.Load(ctx, wasm, cfg)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("loaded in %v (%d KB)\n", time.Since(t0).Round(time.Millisecond), len(wasm)>>10)
	if *tool != "" {
		t := time.Now()
		b, err := p.Tool(ctx, []byte(*tool), []byte(*args))
		fmt.Printf("%s [%v]: %s %v\n", *tool, time.Since(t).Round(time.Microsecond), trim(b), err)
	}
	status, b, err := p.UI(ctx, []byte("POST"), []byte(*ui), []byte(*body))
	fmt.Printf("%s: ", *ui); fmt.Printf("%d %s %v\n", status, trim(b), err)
	fmt.Printf("its ticks for %v\n", *wait)
	time.Sleep(*wait)
	t0 = time.Now()
	p.Close(ctx)
	closed := time.Since(t0)
	t0 = time.Now()
	if p, err = wasmplug.Load(ctx, wasm, cfg); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("reload: closed in %v, loaded again in %v\n", closed.Round(time.Millisecond), time.Since(t0).Round(time.Millisecond))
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
