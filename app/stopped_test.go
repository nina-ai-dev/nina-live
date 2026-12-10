package app

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Her start stopped (a signal: the service restarted) while her home was dialled: said as a stop, and Stopped knows
// it, so her process exits 0. CONTROLS: a home that does not answer while she runs is said as before and is no stop;
// an error while she runs is no stop.
func TestAStopDuringHerStartIsAStop(t *testing.T) {
	was := homeTries
	homeTries = 2
	t.Cleanup(func() { homeTries = was })
	h := &remoteHome{name: "tuya", url: "http://tuya" + moduleHost + "/mcp"} // not loaded: no module of that name
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := h.ready(ctx)
	if err == nil || !strings.Contains(err.Error(), "tuya: her start stopped before its MCP server answered") || !Stopped(ctx, err) {
		t.Fatalf("stopped: %v (Stopped %v)", err, Stopped(ctx, err))
	}
	if strings.Contains(err.Error(), "did not answer") {
		t.Errorf("a stop said as a home that did not answer: %v", err)
	}
	live := context.Background()
	err = h.ready(live)
	if err == nil || !strings.Contains(err.Error(), "tuya: its MCP server did not answer") || Stopped(live, err) {
		t.Errorf("CONTROL running, not loaded: %v (Stopped %v)", err, Stopped(live, err))
	}
	if Stopped(live, errors.New("the world: no map")) || Stopped(ctx, errors.New("the world: no map")) || Stopped(ctx, nil) {
		t.Error("CONTROL: an error of her own, or none, is no stop")
	}
}
