package nina

import (
	"bufio"
	"log"
	"os"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"time"
)

// Her Go memory on a phone or tablet (the user, 2026-12-05: GOMEMLIMIT on Android). Go keeps about twice what is
// live before it collects (GOGC=100), which a desktop does not notice; on the Fire 7 (912 MB, swap full) Go held
// 129 MB of the app's 365 MB. A soft limit makes Go collect sooner as it nears it, its heap's headroom traded for a
// little CPU; past it Go spends at most about half the CPU collecting (its limiter), never stops her.
//
// The limit: a quarter of the device's memory, between 96 MB and 512 MB (Fire 7: 222 MB; live there with all its
// plugins and her planner 173 MB, measured 2026-12-14: an eighth, 111 MB, was under what was live, and Go collected
// without end on all four cores); GOMEMLIMIT in the environment wins. Every ten minutes her log says what is live, Go's total, and the share of CPU spent collecting,
// so the limit can be read against what she needs.

const (
	minLimit = 96 << 20
	maxLimit = 512 << 20
)

// limitFor is the limit for a device with total bytes of memory (0: unknown).
func limitFor(total int64) int64 {
	if total <= 0 {
		return 0
	}
	return min(max(total/4, minLimit), maxLimit)
}

// smallBelow: a device with less memory than this is a small one (the Fire 7: 912 MB). What is loaded whole at her
// start and is not needed to answer stays off there (her planner: app Config.Plan); the maintainer, 2026-12-07: the
// 32-bit tablet stays without anything that slows it.
const smallBelow = 2 << 30

// small: the device is known to be a small one (an unknown size is not).
func small(total int64) bool { return total > 0 && total < smallBelow }

// memTotal reads MemTotal from /proc/meminfo (0 when it cannot).
func memTotal(path string) int64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(sc.Text(), "MemTotal:"); ok {
			kb, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(rest), " kB"), 10, 64)
			if err != nil {
				return 0
			}
			return kb << 10
		}
	}
	return 0
}

// limitMemory sets the limit (unless GOMEMLIMIT is set) and logs her heap every ten minutes.
func limitMemory() {
	if os.Getenv("GOMEMLIMIT") == "" {
		if l := limitFor(memTotal("/proc/meminfo")); l > 0 {
			debug.SetMemoryLimit(l)
		}
	}
	log.Printf("her Go memory: limit %d MB", debug.SetMemoryLimit(-1)>>20)
	go func() {
		time.Sleep(time.Minute)
		for {
			logMemory()
			time.Sleep(10 * time.Minute)
		}
	}()
}

var memSamples = []metrics.Sample{{Name: "/gc/heap/live:bytes"}, {Name: "/memory/classes/total:bytes"},
	{Name: "/memory/classes/heap/released:bytes"}, {Name: "/gc/cycles/total:gc-cycles"},
	{Name: "/cpu/classes/gc/total:cpu-seconds"}, {Name: "/cpu/classes/total:cpu-seconds"}}

func logMemory() {
	metrics.Read(memSamples)
	u := func(i int) uint64 {
		if memSamples[i].Value.Kind() == metrics.KindUint64 {
			return memSamples[i].Value.Uint64()
		}
		return 0
	}
	f := func(i int) float64 {
		if memSamples[i].Value.Kind() == metrics.KindFloat64 {
			return memSamples[i].Value.Float64()
		}
		return 0
	}
	gcShare := 0.0
	if t := f(5); t > 0 {
		gcShare = 100 * f(4) / t
	}
	log.Printf("her Go memory: live %d MB, Go holds %d MB (limit %d MB), %d collections, %.1f%% of her CPU collecting",
		u(0)>>20, (u(1)-u(2))>>20, debug.SetMemoryLimit(-1)>>20, u(3), gcShare)
}
