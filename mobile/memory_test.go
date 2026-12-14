package nina

import (
	"os"
	"path/filepath"
	"runtime/metrics"
	"testing"
	"time"
)

// The limit is a quarter of the device's memory, between 96 and 512 MB: the Fire 7's 912 MB gives 222 MB (an eighth,
// 111 MB, was under what is live there: v0.1.107 collected without end).
// CONTROLS: an unknown size sets none; a small device still gets 96 MB, a large one no more than 512 MB.
func TestTheLimitFollowsTheDevicesMemory(t *testing.T) {
	p := filepath.Join(t.TempDir(), "meminfo")
	os.WriteFile(p, []byte("MemTotal:         912408 kB\nMemFree:           25556 kB\n"), 0o644)
	total := memTotal(p)
	if total != 912408<<10 || limitFor(total)>>20 != 222 {
		t.Errorf("Fire 7: %d → %d MB", total, limitFor(total)>>20)
	}
	if memTotal(filepath.Join(t.TempDir(), "none")) != 0 || limitFor(0) != 0 {
		t.Error("CONTROL: an unknown size set a limit")
	}
	if limitFor(256<<20) != 96<<20 || limitFor(16<<30) != 512<<20 {
		t.Errorf("CONTROL: bounds %d %d", limitFor(256<<20)>>20, limitFor(16<<30)>>20)
	}
}

// A small device (under 2 GB: the Fire 7) gets no planner. CONTROLS: a phone with 4 GB keeps it; an unknown size
// is not taken for a small one.
func TestASmallDeviceIsKnownByItsMemory(t *testing.T) {
	if !small(912408 << 10) {
		t.Error("the Fire 7 is not a small device")
	}
	if small(4<<30) || small(0) {
		t.Errorf("CONTROL: 4 GB small %v, unknown small %v", small(4<<30), small(0))
	}
}

// A small device's Go collects at 30 % over what is live. CONTROLS: a phone with 4 GB and an unknown size keep Go's 100.
func TestASmallDeviceCollectsSooner(t *testing.T) {
	if p := gcPercent(912408 << 10); p != 30 {
		t.Errorf("Fire 7: %d", p)
	}
	if gcPercent(4<<30) != 100 || gcPercent(0) != 100 {
		t.Errorf("CONTROL: 4 GB %d, unknown %d", gcPercent(4<<30), gcPercent(0))
	}
}

// Android's warnings come in a row: one is answered, the next in the same 20 s is not. CONTROL: the one after them is.
func TestLowMemoryIsAnsweredOnceInAWhile(t *testing.T) {
	lowMemoryAt.Store(0)
	at := time.Unix(1000, 0)
	if !lowMemoryDue(at) || lowMemoryDue(at.Add(5*time.Second)) {
		t.Error("not one answer for two warnings")
	}
	if !lowMemoryDue(at.Add(lowMemoryEvery)) {
		t.Error("CONTROL: a later warning was not answered")
	}
}

// LowMemory gives back what Go holds and does not use.
func TestLowMemoryGivesBack(t *testing.T) {
	lowMemoryAt.Store(0)
	b := make([]byte, 64<<20)
	for i := range b {
		b[i] = 1
	}
	b = nil
	held := func() uint64 {
		metrics.Read(memSamples2)
		return memSamples2[0].Value.Uint64() - memSamples2[1].Value.Uint64()
	}
	was := held()
	LowMemory(15)
	if now := held(); was < now+(48<<20) {
		t.Errorf("held %d MB, holds %d MB", was>>20, now>>20)
	}
}
