package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	registry "github.com/nina-ai-dev/nina-live/plugin"
	"github.com/nina-ai-dev/nina-live/tasks"
	"github.com/skip2/go-qrcode"
)

// Photos is her photo albums on Google Photos with the Picker (services/google): the person picks photos from
// the whole library, and she copies them into her own album, hers for good (the user, 2026-11-28: "we scan the
// code, give the picker, and Nina relocates photos to her own album").
type Photos = registry.Photos

// pickTool: add_photos. It opens a picking and puts its link on her screens as a QR code (event photos_pick),
// answers at once, waits in the background for the person's Done (or the session's end), copies the picked
// photos into the album and says how many as a note. → the tool, and cancel: the picking open now is closed
// (her screen's ×; true if one was open).
//
// Every poll is in her log (photos_pick_poll: Done or the error), and errors end the picking on her screen:
// opened from her screen's button there is no task's diagnostics to report into, and a picker whose polls all
// failed stayed on her screen for half an hour with nothing logged (the user, 2026-12-07: "it's not added, and
// no way to go from the picker except reloading the page").
func pickTool(p Photos, show func(kind string, d map[string]any), note func(level, text string)) (tasks.Tool, func() bool) {
	var mu sync.Mutex
	var stop context.CancelFunc // the waiting picking's
	cancel := func() bool {
		mu.Lock()
		defer mu.Unlock()
		if stop == nil {
			return false
		}
		stop()
		stop = nil
		return true
	}
	return tasks.Tool{Name: "add_photos", Domain: "photos",
		Description: "Add photos to one of Nina's albums from the person's Google Photos: shows a QR code (and its link) " +
			"on her screen; the person scans it, picks photos and presses Done; she copies them into the album and says how many. " +
			"Photos a friend shared as an album with Nina's Google account are picked the same way (accepted first in Google " +
			"Photos; the copies stay when the friend stops sharing). Only when the person asks to add, bring or pick new photos: never to show them (seeing the photos is your screen " +
			"tool's alone; a picker's QR over them hides them).",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"album": map[string]any{"type": "string", "description": "the album's name (default Nina's gallery)"}}},
		Call: func(ctx context.Context, a map[string]any) (string, string) {
			album, _ := a["album"].(string)
			if album == "" {
				album = "Nina's gallery"
			}
			s, err := p.NewPicking(ctx)
			if err != nil {
				nlog.ReportDiagnostic(ctx, "photos", "open picker", err.Error())
				show("photos_pick_poll", map[string]any{"album": album, "step": "open", "error": err.Error()})
				return "error", "I couldn't open the photo picker."
			}
			png, err := qrcode.Encode(s.URI, qrcode.Medium, 320)
			if err != nil {
				nlog.ReportDiagnostic(ctx, "photos", "encode picker code", err.Error())
				return "error", "I couldn't make a code for the photo picker."
			}
			cancel() // one picking at a time: a new one replaces the one waiting
			wctx, wstop := context.WithCancel(context.WithoutCancel(ctx))
			mu.Lock()
			stop = wstop
			mu.Unlock()
			show("photos_pick", map[string]any{"state": "open", "album": album, "uri": s.URI, "id": s.ID,
				"expires": s.Expires.Format(time.RFC3339),
				"png":     "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
			go func() {
				waitPicking(wctx, p, s, album, show, note)
				mu.Lock()
				if wctx.Err() == nil {
					stop = nil
				}
				mu.Unlock()
				wstop()
			}()
			return "done", fmt.Sprintf("The QR code for adding photos to %s is on my screen (the link: %s). Scan it, pick the photos and press Done; I'll copy them and say when.", album, s.URI)
		}}, cancel
}

// Every state of a picking names its id (as its open does): a picking replaced by a new one says "cancelled" after the
// new one's "open" (its wait ends on its own goroutine), and her screen closes only the picking it shows (Pascal,
// 2026-12-19, R10 S4: the replaced one's id-less "cancelled" closed the new QR at once).
//
// pickPoll: how often a picking is asked whether the person is done; pickFails: polls failing in a row that end it.
var pickPoll, pickFails = 5 * time.Second, 6

func waitPicking(ctx context.Context, p Photos, s registry.PickerSession, album string, show func(string, map[string]any), note func(string, string)) {
	end := s.Expires
	if end.IsZero() || time.Until(end) > 30*time.Minute {
		end = time.Now().Add(30 * time.Minute)
	}
	polls, fails := 0, 0
	for time.Now().Before(end) {
		select {
		case <-ctx.Done():
			show("photos_pick", map[string]any{"id": s.ID, "state": "cancelled", "album": album})
			return
		case <-time.After(pickPoll):
		}
		poll, cancel := context.WithTimeout(ctx, 20*time.Second)
		cur, err := p.Picking(poll, s.ID)
		cancel()
		polls++
		if ctx.Err() != nil {
			continue // cancelled while asking: the select says so
		}
		if err != nil {
			fails++
			nlog.ReportDiagnostic(ctx, "photos", "poll picker", err.Error())
			show("photos_pick_poll", map[string]any{"album": album, "id": s.ID, "poll": polls, "error": err.Error()})
			if fails >= pickFails {
				show("photos_pick", map[string]any{"id": s.ID, "state": "failed", "album": album, "error": "The photo service did not answer: " + err.Error()})
				note("important", "I couldn't follow the photo picker: the photo service did not answer.")
				return
			}
			continue
		}
		if fails > 0 || polls == 1 || cur.Done || polls%12 == 0 { // the first, each minute, after errors, and Done
			show("photos_pick_poll", map[string]any{"album": album, "id": s.ID, "poll": polls, "done": cur.Done})
		}
		fails = 0
		if !cur.Done {
			continue
		}
		show("photos_pick", map[string]any{"id": s.ID, "state": "copying", "album": album})
		copyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Minute)
		n, err := p.CopyPicked(copyCtx, s.ID, album)
		cancel()
		if err != nil {
			nlog.ReportDiagnostic(ctx, "photos", "copy selection", err.Error())
			show("photos_pick_poll", map[string]any{"album": album, "id": s.ID, "step": "copy", "copied": n, "error": err.Error()})
			show("photos_pick", map[string]any{"id": s.ID, "state": "failed", "album": album, "copied": n, "error": "The photo service couldn't copy all the photos."})
			note("important", fmt.Sprintf("I copied %d of the photos into %s before the photo service stopped.", n, album))
			return
		}
		show("photos_pick", map[string]any{"id": s.ID, "state": "done", "album": album, "copied": n})
		if n == 0 {
			note("important", fmt.Sprintf("The picker came back with no photos: nothing was added to %s.", album))
			return
		}
		note("important", fmt.Sprintf("I added %d photos to %s.", n, album))
		return
	}
	show("photos_pick", map[string]any{"id": s.ID, "state": "expired", "album": album})
}
