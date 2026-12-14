package nina

import (
	"os"
	"path/filepath"
	"testing"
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
