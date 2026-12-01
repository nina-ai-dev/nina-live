package core

import (
	"context"
	"time"

	"github.com/metis-lang-dev/metis-agent/go/pkg/metishome"
)

// RadioStopped: the deployment's player stopped without her (its own stop button, person; else it failed), playing
// url. Her music rules are told, as by the Music card's stop; else they, and her voice through the host's OnAudible,
// believe it still plays, and she sleeps after each reply (the user's tablet, 2026-12-01). A newer station is left
// alone (false). It returns the rules' answer.
func (k *Core) RadioStopped(url string, person bool) (status string, told bool) {
	if k.Music == nil || !k.Music.Gone(url, person) {
		return "", false
	}
	from := FromDevice
	if person {
		from = FromPanel
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return k.Home.Call(metishome.WithRole(ctx, from), "home_music", map[string]any{"intent": "STOP"}).Status, true
}
