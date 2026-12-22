package pluginhost

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nina-ai-dev/nina-live/wasmplug"
)

var (
	guestOnce sync.Once
	guestWasm []byte
	guestErr  error
)

// guest is wasmplug's test module (echo, spin, pull, …).
func guest(t *testing.T) []byte {
	t.Helper()
	guestOnce.Do(func() {
		out := filepath.Join(os.TempDir(), "pluginhost-guest.wasm")
		cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, ".")
		cmd.Dir = "../wasmplug/testdata/guest"
		cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "GOWORK=off", "GOFLAGS=")
		if b, err := cmd.CombinedOutput(); err != nil {
			guestErr = err
			os.Stderr.Write(b)
			return
		}
		guestWasm, guestErr = os.ReadFile(out)
		os.Remove(out)
	})
	if guestErr != nil {
		t.Fatal(guestErr)
	}
	return guestWasm
}

// install writes a plugin folder: the guest as its module, its tools, the services it names.
func install(t *testing.T, services string) string {
	t.Helper()
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "guest.wasm"), guest(t), 0o644)
	os.WriteFile(filepath.Join(d, "plugin.yaml"), []byte("name: alpha\nmodule:\n  wasm: guest.wasm\n  limits: {memory_pages: 2048, call_ms: 300}\n  tools:\n"+
		"    - {name: echo, description: echo, input_schema: {type: object}}\n"+
		"    - {name: spin, description: spin, input_schema: {type: object}}\n"+
		"    - {name: pull, description: pull, input_schema: {type: object}}\n"+
		"system:\n  services: ["+services+"]\n"), 0o644)
	return d
}

type running struct {
	h       *Host
	mcp, ui *http.Client
	log     *bytes.Buffer
}

func socketDir(t *testing.T) string {
	d, err := os.MkdirTemp("/tmp", "nph") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func client(path string) *http.Client {
	return &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}}
}

func start(t *testing.T, dir string, table map[string]string) *running {
	t.Helper()
	sd := socketDir(t)
	var log bytes.Buffer
	var mu sync.Mutex
	o := Options{Dir: dir, Data: t.TempDir(), MCP: filepath.Join(sd, "mcp.sock"), UI: filepath.Join(sd, "ui.sock"),
		Services: table, Backoff: 10 * time.Millisecond, Log: lockedWriter{&mu, &log}}
	h, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(o.MCP); err == nil {
			t.Error("its MCP socket was left behind")
		}
	})
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(o.UI); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("its sockets never appeared")
		}
	}
	return &running{h: h, mcp: client(o.MCP), ui: client(o.UI), log: &log}
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

// callTool: tools/call over its MCP socket; its result's text, or the HTTP failure.
func (r *running) callTool(t *testing.T, name, args string) (string, int) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
	resp, err := r.mcp.Post("http://plugin/mcp", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return string(b), resp.StatusCode
	}
	var m struct {
		Result struct {
			Content []struct{ Text string }
		}
	}
	json.Unmarshal(b, &m)
	if len(m.Result.Content) == 0 {
		return string(b), resp.StatusCode
	}
	return m.Result.Content[0].Text, 200
}

// Its MCP socket answers /mcp and nothing else, its view's socket /ui/… and never /mcp: two doors, two kinds of
// access. Its tools are listed and called.
func TestTwoSocketsTwoDoors(t *testing.T) {
	r := start(t, install(t, ""), nil)
	resp, err := r.mcp.Post("http://plugin/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), `"echo"`) || !strings.Contains(string(b), `"spin"`) {
		t.Fatalf("tools/list: %s", b)
	}
	if got, code := r.callTool(t, "echo", `{"text":"hi"}`); code != 200 || got != "hi" {
		t.Fatalf("echo: %d %s", code, got)
	}
	if resp, _ := r.mcp.Get("http://plugin/ui/state"); resp == nil || resp.StatusCode != 404 {
		t.Fatalf("its MCP socket served /ui: %v", resp)
	}
	if resp, _ := r.ui.Post("http://plugin/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)); resp == nil || resp.StatusCode != 404 {
		t.Fatalf("its view's socket served /mcp: %v", resp)
	}
	resp, err = r.ui.Get("http://plugin/ui/x")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("its view's socket: %v %v", resp, err)
	}
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "/ui/x") {
		t.Fatalf("/ui/x answered %s", b)
	}
}

// A call past its deadline is a Fault: the call fails, the module is restarted after its backoff with the count told
// on its view's events and in its log, and it answers again. CONTROL: a call within its deadline does not restart it.
func TestAFaultRestartsItWithTheCountTold(t *testing.T) {
	r := start(t, install(t, ""), nil)
	events, err := r.ui.Get("http://plugin/ui/events")
	if err != nil {
		t.Fatal(err)
	}
	defer events.Body.Close()
	r.callTool(t, "echo", `{"text":"hi"}`)
	if r.h.Restarts() != 0 {
		t.Fatal("restarted for nothing")
	}
	if _, code := r.callTool(t, "spin", `{}`); code == 200 {
		t.Fatal("a spin past its deadline answered")
	}
	sc := bufio.NewScanner(events.Body)
	got := ""
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "data: ") {
			got = sc.Text()
			break
		}
	}
	if !strings.Contains(got, `"kind":"plugin_restarted"`) || !strings.Contains(got, `"count":1`) || !strings.Contains(got, "deadline of 300ms") { // its manifest's module.limits
		t.Fatalf("its view was told %q", got)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if txt, code := r.callTool(t, "echo", `{"text":"back"}`); code == 200 && txt == "back" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("it never answered again")
		}
	}
	if !strings.Contains(r.log.String(), "restart 1") {
		t.Fatalf("its log: %s", r.log.String())
	}
}

// It places only the services its plugin.yaml names: plugin alpha names mpd, the image's table has mpd and speech
// (another plugin's), and alpha's module cannot open speech; mpd it reaches. A name it names that the image does not
// place is said in its log.
func TestItCannotOpenAnotherPluginsService(t *testing.T) {
	sd := socketDir(t)
	mpd := filepath.Join(sd, "mpd.sock")
	speech := filepath.Join(sd, "speech.sock")
	for _, p := range []string{mpd, speech} {
		l, err := net.Listen("unix", p)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				c.Write([]byte("OK MPD 0.23.5\n"))
				c.Close()
			}
		}()
	}
	r := start(t, install(t, "{name: mpd}, {name: radar}"), map[string]string{"mpd": "unix://" + mpd, "speech": "unix://" + speech})
	pull := func(name string) string {
		spec, _ := json.Marshal("service://" + name + "\n\nFrame: line\nPull: yes\n")
		got, _ := r.callTool(t, "pull", `{"spec": `+string(spec)+`, "n": "2"}`)
		return got
	}
	if got := pull("speech"); !strings.Contains(got, "no service speech here") {
		t.Fatalf("alpha opened speech: %q", got)
	}
	if got := pull("mpd"); !strings.HasPrefix(got, "1 \n2 OK MPD") {
		t.Fatalf("alpha's own mpd: %q", got)
	}
	if !strings.Contains(r.log.String(), "its service radar is not placed here") {
		t.Fatalf("its log: %s", r.log.String())
	}
}

// What memory its module takes is told against its limit, at each growth and only then (module_memory), so a plugin's
// memory_pages can be set from a measurement. CONTROL: a call that grows nothing tells nothing more.
func TestItTellsTheModulesMemoryAsItGrows(t *testing.T) {
	r := start(t, install(t, ""), nil)
	grow := func(mib string) {
		if err := r.h.call(func(p *wasmplug.Plugin) error {
			_, err := p.Tool(context.Background(), []byte("grow"), []byte(mib))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	told := func() []string {
		var out []string
		for _, l := range strings.Split(r.log.String(), "\n") {
			if i := strings.Index(l, "module_memory "); i >= 0 {
				out = append(out, l[i:])
			}
		}
		return out
	}
	grow("1")
	first := told()
	if len(first) == 0 || !strings.HasSuffix(first[len(first)-1], fmt.Sprintf(" of %d", r.h.o.Pages)) {
		t.Fatalf("no growth told against its limit: %v", first)
	}
	r.callTool(t, "echo", `{"text":"hi"}`)
	if n := len(told()); n != len(first) {
		t.Fatalf("a call that grew nothing told it: %v", told())
	}
	grow("8")
	more := told()
	if len(more) <= len(first) || more[len(more)-1] == first[len(first)-1] {
		t.Fatalf("8 MiB more not told: %v", more)
	}
}
