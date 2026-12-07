package wasmplug

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"math"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero/api"
)

// The owner's phone near (docs/design/near-phone.md; the maintainer, 2026-12-07): a Nina Pocket paired with this
// place advertises a code over Bluetooth LE; a plugin matches it against its keys. A module has no Bluetooth, so the
// machine scans here, and a plugin sees only advertisements of NearUUID: their code, RSSI and age. Never an address,
// a name, or anybody else's device: those stay in this process (an address is only a key of a map for a minute).
// The scan is BlueZ's, through bluetoothctl (a client of its D-Bus, allowed to the user on a Pi; no module to add):
// started at the first near() and kept while Nina runs.

// NearUUID: the service whose data a paired phone advertises.
const NearUUID = "2d07c32c-f665-4345-aae8-1494b8abeaf2"

// nearKeep: how long a sighting is given after the phone was last heard.
const nearKeep = 120 * time.Second

// Sighting: one paired phone's code as heard here.
type Sighting struct {
	Code string  `json:"code"` // hex, the advertised data (8 bytes)
	RSSI int     `json:"rssi"` // dBm, the last heard (0: not heard yet)
	Age  float64 `json:"age"`  // seconds since it was heard
}

type sighting struct {
	rssi int
	at   time.Time
}

type nearScanner struct {
	mu      sync.Mutex
	started bool
	seen    map[string]sighting // code → last heard
	err     string              // why the scan does not run ("" while it runs)
	now     func() time.Time
	command func(ctx context.Context) *exec.Cmd
}

var nearScan = &nearScanner{seen: map[string]sighting{}, now: time.Now, command: bluetoothctl}

// bluetoothctl: BlueZ's client, LE only, every advertisement reported (duplicate data on), until its input ends.
func bluetoothctl(ctx context.Context) *exec.Cmd {
	c := exec.CommandContext(ctx, "bluetoothctl")
	// its input is kept open: bluetoothctl 5.64 (Ubuntu 22.04) ends when its input does, and the scan with it
	// (Pascal, 2026-12-07: "the Bluetooth scan stopped" every 30 s, the phone never heard)
	pr, pw := io.Pipe()
	go pw.Write([]byte("menu scan\ntransport le\nduplicate-data on\nback\nscan on\n"))
	c.Stdin = pr
	return c
}

// Sightings: the paired phones' codes heard in the last two minutes, the nearest first. The scan starts at the
// first call; while it cannot run, its reason.
func (n *nearScanner) Sightings() ([]Sighting, string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.started {
		n.started = true
		go n.run()
	}
	now := n.now()
	out := []Sighting{}
	for code, s := range n.seen {
		age := now.Sub(s.at)
		if age > nearKeep {
			delete(n.seen, code)
			continue
		}
		out = append(out, Sighting{code, s.rssi, math.Round(age.Seconds()*10) / 10})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RSSI > out[j].RSSI })
	return out, n.err
}

// run keeps the scan going: bluetoothctl again 30 s after it ends (BlueZ restarted, the adapter back).
func (n *nearScanner) run() {
	for {
		cmd := n.command(context.Background())
		out, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			n.fail("no Bluetooth scan here: " + err.Error())
		} else {
			n.fail("")
			parseNear(out, n.heard)
			err = cmd.Wait()
			n.fail("the Bluetooth scan stopped" + func() string {
				if err != nil {
					return ": " + err.Error()
				}
				return ""
			}())
		}
		log.Printf("wasmplug: near: %s; again in 30 s", n.err)
		time.Sleep(30 * time.Second)
	}
}

func (n *nearScanner) fail(why string) {
	n.mu.Lock()
	n.err = why
	n.mu.Unlock()
}

func (n *nearScanner) heard(code string, rssi int) {
	n.mu.Lock()
	n.seen[code] = sighting{rssi, n.now()}
	n.mu.Unlock()
}

var (
	nearANSI   = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]|[\x01\x02]`) // colours, 5.64's erase-line, readline's marks
	nearPrompt = regexp.MustCompile(`^\[[^\]]*\][#>] `)                 // 5.64 puts its prompt before each line
	nearEvent  = regexp.MustCompile(`^\[(?:CHG|NEW)\] Device ((?:[0-9A-F]{2}:){5}[0-9A-F]{2}) ([^\s:]+):?\s*(.*)$`)
	nearHex    = regexp.MustCompile(`^ {2}((?:[0-9a-f]{2} )+)`)
	nearRSSI   = regexp.MustCompile(`\((-?\d+)\)`)
)

// parseNear reads bluetoothctl's lines and calls heard for each advertisement of NearUUID: its data (hex) and the
// device's last RSSI. A value is a hex dump on the lines after "ServiceData.Value:", for the key named just before.
func parseNear(r io.Reader, heard func(code string, rssi int)) {
	rssi := map[string]int{}  // address → last RSSI (a minute's state of this process, never given out)
	ours := map[string]bool{} // address → its last ServiceData.Key was ours
	var dumping string        // the address whose value's hex dump is being read ("" none)
	var data []byte
	flush := func() {
		if dumping != "" && len(data) > 0 {
			heard(hex.EncodeToString(data), rssi[dumping])
		}
		dumping, data = "", nil
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.LastIndexByte(line, '\r'); i >= 0 {
			line = line[i+1:]
		}
		line = nearANSI.ReplaceAllString(line, "")
		line = nearPrompt.ReplaceAllString(line, "")
		if dumping != "" {
			if m := nearHex.FindStringSubmatch(line); m != nil {
				b, err := hex.DecodeString(strings.ReplaceAll(m[1], " ", ""))
				if err == nil {
					data = append(data, b...)
				}
				continue
			}
			flush()
		}
		m := nearEvent.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		addr, field, rest := m[1], m[2], m[3]
		if field == "ServiceData" { // bluetoothctl 5.64 (Ubuntu 22.04): "ServiceData Key: UUID", "ServiceData Value:"
			if k, v, ok := strings.Cut(rest, ":"); ok {
				field, rest = "ServiceData."+strings.TrimSpace(k), strings.TrimSpace(v)
			}
		}
		switch field {
		case "RSSI":
			if r := nearRSSI.FindStringSubmatch(rest); r != nil {
				rssi[addr], _ = strconv.Atoi(r[1])
			} else if v, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil { // 5.64: "RSSI: -69"
				rssi[addr] = v
			}
		case "ServiceData.Key":
			ours[addr] = strings.EqualFold(strings.TrimSpace(rest), NearUUID)
		case "ServiceData.Value":
			if ours[addr] {
				dumping, data = addr, nil
			}
		}
		if len(rssi) > 4096 { // a crowded street: forget, the next advertisement says it again
			rssi, ours = map[string]int{}, map[string]bool{}
		}
	}
	flush()
}

// fNear: near(query, out) → n. query "" or "sightings": {"sightings": [{code, rssi, age}], "error": why it does not
// scan}.
func (p *Plugin) fNear(_ context.Context, m api.Module, st []uint64) {
	q := strings.TrimSpace(string(view(m, st[0], st[1])))
	if q != "" && q != "sightings" {
		i32res(st, refuse(m, st[2], st[3], "near: it answers sightings"))
		return
	}
	s, why := nearScan.Sightings()
	v := map[string]any{"sightings": s}
	if why != "" {
		v["error"] = why
	}
	b, _ := json.Marshal(v)
	i32res(st, give(m, st[2], st[3], b))
}
