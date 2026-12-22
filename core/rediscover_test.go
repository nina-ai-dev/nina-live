package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	"github.com/nina-ai-dev/nina-live/homedomain"
	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/world"
)

// The home discovered again (HOME-MODEL.md step 6): at the person's word (home_find) the providers are asked anew and
// the world says what changed; a provider's ask (Home Assistant back) does the same unasked; nothing changed is said
// so. Each provider's home is its own: one that is not reached is left as the world last had it.
func TestTheHomeIsDiscoveredAgainOnAsk(t *testing.T) {
	l, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	w, _, err := world.Open(context.Background(), l, world.Config{Map: "../world/testdata/home.wired.map.json", Params: homedomain.Params(), New: homedomain.Of("../world/testdata/home.wired.map.json"), Code: "test", Every: 2})
	if err != nil {
		t.Fatal(err)
	}
	onoff := map[string]map[string]string{"power": {"off": "off", "*": "on"}}
	lights := []semhome.DDevice{{UID: "d1", Name: "Desk lamp", Room: "a1", Kind: "light", Entity: "light.desk", Can: []string{"power"}, Read: onoff}}
	var fresh []bool
	asks := make(chan string, 1)
	k := &Core{World: w, Cfg: Config{Rediscover: asks, Discovered: homedomain.Discovering(func(_ context.Context, f bool) []*semhome.Discovered {
		fresh = append(fresh, f)
		return []*semhome.Discovered{{Source: "ha", Rooms: []semhome.DRoom{{UID: "a1", Name: "Study"}}, Devices: append([]semhome.DDevice(nil), lights...)}}
	})}}
	if a, _, _, _, n := k.discovered(context.Background(), false); n != 1 || len(a) != 2 {
		t.Fatalf("her start: %d providers, new %v", n, a)
	}
	k.subjectHome = true
	find := k.homeFindTool().Call // among her tools when a subject package is served (HomeToolsFrom)
	if st, txt := find(context.Background(), nil); st != "done" || txt != "The home is as it was: nothing new, nothing gone." {
		t.Fatalf("nothing changed: %s %q", st, txt)
	}
	lights = append(lights, semhome.DDevice{UID: "d2", Name: "Shelf light", Room: "a1", Kind: "light", Entity: "light.shelf", Can: []string{"power"}, Read: onoff})
	if st, txt := find(context.Background(), nil); st != "done" || !strings.Contains(txt, "New: study shelf light.") {
		t.Fatalf("a light added: %s %q", st, txt)
	}
	lights = lights[1:]
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go k.rediscoveries(ctx)
	asks <- "ha"
	for i := 0; i < 200; i++ { // her rediscovery, unasked by the person
		k.rediscoverMu.Lock()
		n := len(fresh)
		k.rediscoverMu.Unlock()
		if n >= 4 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	k.rediscoverMu.Lock()
	defer k.rediscoverMu.Unlock()
	if len(fresh) < 4 || fresh[0] || !fresh[1] || !fresh[3] {
		t.Fatalf("discoveries asked %v (her start's from the last, the others anew)", fresh)
	}
}

func TestWhatADiscoveryChangedInWords(t *testing.T) {
	got := foundWords([]string{"ground_hall_lamp"}, []string{"study_desk_lamp"}, [][2]string{{"hall_light", "foyer_light"}}, []string{"two rooms are called Hall"})
	want := "New: ground hall lamp. Gone: study desk lamp. Renamed: hall light is now foyer light. To tell apart: two rooms are called Hall."
	if got != want {
		t.Fatalf("%q\nwant %q", got, want)
	}
}
