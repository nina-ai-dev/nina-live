package music

import "context"

// Backend plays the music: the far end of the package's host (the redesign's Google services and the
// tablet, s-b478fe59: the rules and the host are the same whichever player it is).
type Backend interface {
	Play(ctx context.Context, url string) error // a station's stream, now
	Stop(ctx context.Context) error
	Volume(ctx context.Context, v float64) error // the player's own volume, 0..1
}
