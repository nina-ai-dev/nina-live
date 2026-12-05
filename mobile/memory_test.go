package nina

import (
	"os"
	"path/filepath"
	"testing"
)

// The limit is an eighth of the device's memory, between 96 and 512 MB: the Fire 7's 912 MB gives 111 MB.
// CONTROLS: an unknown size sets none; a small device still gets 96 MB, a large one no more than 512 MB.
func TestTheLimitFollowsTheDevicesMemory(t *testing.T) {
	p := filepath.Join(t.TempDir(), "meminfo")
	os.WriteFile(p, []byte("MemTotal:         912408 kB\nMemFree:           25556 kB\n"), 0o644)
	total := memTotal(p)
	if total != 912408<<10 || limitFor(total)>>20 != 111 {
		t.Errorf("Fire 7: %d → %d MB", total, limitFor(total)>>20)
	}
	if memTotal(filepath.Join(t.TempDir(), "none")) != 0 || limitFor(0) != 0 {
		t.Error("CONTROL: an unknown size set a limit")
	}
	if limitFor(512<<20) != 96<<20 || limitFor(16<<30) != 512<<20 {
		t.Errorf("CONTROL: bounds %d %d", limitFor(512<<20)>>20, limitFor(16<<30)>>20)
	}
}
