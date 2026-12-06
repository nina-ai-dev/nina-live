package music

import "context"

// Backend plays the music: the far end of the package's host (the redesign's Google services and the
// tablet, s-b478fe59: the rules and the host are the same whichever player it is).
type Backend interface {
	Play(ctx context.Context, url string) error // a station's stream, now
	Stop(ctx context.Context) error
	Volume(ctx context.Context, v float64) error // the player's own volume, 0..1
}

// Sounder is a player that can say whether the station is still heard (MPD's status): her host's watch asks it every
// few seconds while a station should play, and a silence of two readings is a station gone quiet.
type Sounder interface {
	Sounding(ctx context.Context) (ok bool, why string, err error)
}

// StationErrors is a player whose station failures are StationErrors (MPD): any other error of its is the player's own
// (not reachable), which sets no station aside.
type StationErrors interface{ TypedStationErrors() }
