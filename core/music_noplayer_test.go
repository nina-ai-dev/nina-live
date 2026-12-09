package core

import (
	"context"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	"github.com/nina-ai-dev/nina-live/music"
)

type takesAll struct{}

func (takesAll) Play(context.Context, string) error { return nil }
func (takesAll) Stop(context.Context) error         { return nil }
func (takesAll) Volume(context.Context, float64) error {
	return nil
}

// No player on this machine: her music card says so, and no station is named over silence (nina-home, 2026-12-09:
// "I switch to jazz (Anon.FM)", nothing played). CONTROL: a host with a player is one (HasPlayer).
func TestMusicWithoutAPlayerSaysSo(t *testing.T) {
	k := &Core{Home: &metishome.Service{}, Music: &music.Host{}, Cfg: Config{Composed: true, Now: func() float64 { return 100 }}}
	for _, args := range []map[string]any{{"intent": "SOMETHING"}, {"intent": "PLAY", "genre": "jazz"}, {"intent": "LOUDER"}} {
		if o := k.Call(context.Background(), "home_music", args); o.Status != "refused" || o.Text != music.NoPlayer {
			t.Fatalf("%v without a player: %+v", args, o)
		}
	}
	if (&music.Host{}).HasPlayer() || !(&music.Host{Backend: takesAll{}}).HasPlayer() || (*music.Host)(nil).HasPlayer() {
		t.Fatal("HasPlayer: a player is a Backend")
	}
}
