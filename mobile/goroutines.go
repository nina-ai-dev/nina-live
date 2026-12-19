package nina

import (
	"os"
	"runtime/pprof"
)

// Goroutines writes every goroutine's stack to path: her app's watchdog asks for it when her panel stops answering,
// before it starts her again, so a hang leaves what each goroutine waited on (the user, 2026-12-19, the Fire: she said
// "Night!" and stopped; her panel answered nothing, her face went on speaking, and nothing told where she was stuck).
// "" written, else why not. With the runtime itself stopped it does not return: the watchdog waits a while, no more.
func Goroutines(path string) string {
	f, err := os.Create(path)
	if err != nil {
		return err.Error()
	}
	werr := pprof.Lookup("goroutine").WriteTo(f, 2)
	cerr := f.Close()
	if werr != nil {
		return werr.Error()
	}
	if cerr != nil {
		return cerr.Error()
	}
	return ""
}
