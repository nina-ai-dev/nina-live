package core

import (
	"context"
	"time"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
)

// RadioStopped: the deployment's player stopped without her (its own stop button, person; else it failed), playing
// url. Her music rules are told, as by the Music card's stop; else they, and her voice through the host's OnAudible,
// believe it still plays, and she sleeps after each reply (the user's tablet, 2026-12-01). A newer station is left
// alone (false). It returns the rules' answer.
func (k *Core) RadioStopped(url string, person bool) (status string, told bool) {
	if k.Music == nil {
		return "", false
	}
	if !person && k.Music.FailedPick(url) { // the person's own station failed: warned, stopped, nothing in its place
		return k.RadioQuiet(url)
	}
	if !person && k.Music.Replace(url) { // failed while playing: the next station plays, nobody told
		return "", false
	}
	if !k.Music.Gone(url, person) {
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

// RadioQuiet: the person's own station gave no sound (url): her rules are told it stopped, and no other station is put
// on in its place (the user, 2026-12-06: she warns, the person picks the next). A newer station is left alone.
func (k *Core) RadioQuiet(url string) (status string, told bool) {
	if k.Music == nil || !k.Music.Gone(url, false) {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return k.Home.Call(metishome.WithRole(ctx, FromDevice), "home_music", map[string]any{"intent": "STOP"}).Status, true
}
