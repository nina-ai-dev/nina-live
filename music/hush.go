package music

import (
	"context"
	"log"
	"time"
)

// The radio while the person and she talk (the maintainer, 2026-12-05: "When we detect the wake word, we just stop
// output sound from any source. Then we can call continue playing, and it will continue if needed"). The host is a
// husher of her dialogue (fsttm-live dialogue.Husher, registered with OnHush): Hush when her name is heard or, awake,
// words meant for her open; Continue when she sleeps again, or the person asks to go on. This replaced the duck (the
// music turned down under the person's voice and hers).

// Pauser is a player that pauses what it plays and resumes it (MPD): the stream goes on where it was.
type Pauser interface {
	// Pause pauses the player if it plays: what identifies what played ("" when nothing did: nothing paused).
	Pause(ctx context.Context) (what string, err error)
	// Resume plays what again, only if the player is still paused on it (false: it was stopped or changed since).
	Resume(ctx context.Context, what string) (bool, error)
}

// HushByStop is a player that cannot pause but whose station the host may stop at Hush and play again, live, at
// Continue (the home plugin's player, app/remotehome.go). A player that is neither (the phone's app: its speaker is a
// husher of its own, fsttm-live pkg/mobile) is left be.
type HushByStop interface {
	HushByStop() bool
}

// held is what Hush stopped: the station, and the player's own pause (what) when it paused rather than stopped.
type held struct {
	url    string
	what   string // the Pauser's id of what it paused ("": stopped, played again live at Continue)
	paused bool
	gen    int // h.changed at Hush: anything the person or her rules changed since, and Continue resumes nothing
}

// Hush stops the radio, remembering what played (idempotent: a second Hush before Continue does nothing). A player
// that pauses is paused (whatever plays on it, hers or not); one that is to be stopped (HushByStop): her station, if
// one is heard; any other player is left to hush itself.
func (h *Host) Hush() {
	h.mu.Lock()
	if h.holding {
		h.mu.Unlock()
		return
	}
	h.holding = true
	_, pauses := h.Backend.(Pauser)
	if s, ok := h.Backend.(HushByStop); !pauses && !(ok && s.HushByStop()) {
		h.mu.Unlock()
		return
	}
	gen, cur, video := h.changed, h.cur, h.hushed
	h.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if p, ok := h.Backend.(Pauser); ok {
		what, err := p.Pause(ctx)
		if err != nil {
			log.Printf("music: hush: %v", err)
			return
		}
		if what == "" { // nothing played
			return
		}
		h.mu.Lock()
		url := ""
		if h.cur != nil {
			url = h.cur.station.URL
		}
		if h.holding && gen == h.changed {
			h.held = &held{url: url, what: what, paused: true, gen: gen}
		}
		h.mu.Unlock()
		return
	}
	if cur == nil || video { // nothing of hers heard (a video's pause already holds the radio)
		return
	}
	h.mu.Lock()
	h.held = &held{url: cur.station.URL, gen: gen}
	h.mu.Unlock()
	h.call("stop", 0, "") // a live stream: played again live at Continue
}

// Continue resumes what Hush stopped, only that, and only if nothing changed it since: a station chosen, the radio
// off, a video over it (whose end brings it back). Idempotent: with nothing held, nothing. No timer of its own: the
// radio stays stopped until Continue.
func (h *Host) Continue() {
	h.mu.Lock()
	hd := h.held
	h.held, h.holding = nil, false
	if hd == nil || hd.gen != h.changed || h.hushed || h.cur == nil && !hd.paused || h.cur != nil && h.cur.station.URL != hd.url {
		h.mu.Unlock()
		return
	}
	h.mu.Unlock()
	if !hd.paused {
		h.call("play", 0, hd.url)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := h.Backend.(Pauser).Resume(ctx, hd.what); err != nil {
		log.Printf("music: continue: %v", err)
	}
}

// Holding: the radio is stopped for the person and her (between Hush and Continue).
func (h *Host) Holding() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.holding
}
