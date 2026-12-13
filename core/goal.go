package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// A person's goal for a room's air ("make it 21 in the bedroom") is the comfort card's AIM. Its rules say whether
// (a known room with a thermometer; the agency, who may); the degree is the call's own and no rule's, so it is kept
// here, in the semantic world beside the reading, as the person's word (metis-worlds World.Aim). The room's cold
// and warm are then measured from it, and comfort's advice follows by itself. UNAIM takes it back.

// goalAsked: is this the comfort card's AIM or UNAIM, and which.
func goalAsked(tool string, args map[string]any) string {
	if tool != "home_comfort" {
		return ""
	}
	in, _ := args["intent"].(string)
	if in = strings.ToUpper(strings.TrimSpace(in)); in == "AIM" || in == "UNAIM" {
		return in
	}
	return ""
}

// goalValue: the number an AIM names.
func goalValue(args map[string]any) (float64, bool) {
	switch v := args["value"].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil
	}
	return 0, false
}

// goalMissing: an AIM with no number has nothing to keep; said before the rules are asked.
func goalMissing(tool string, args map[string]any) (metishome.Outcome, bool) {
	if goalAsked(tool, args) != "AIM" {
		return metishome.Outcome{}, false
	}
	if _, ok := goalValue(args); ok {
		return metishome.Outcome{}, false
	}
	return metishome.Outcome{Status: "refused", Text: "A goal needs a number. What should it be?"}, true
}

// keepGoal writes the goal the rules took (their row since FROM names the room they bound) to the world.
func (k *Core) keepGoal(ctx context.Context, from int64, args map[string]any) error {
	which := goalAsked("home_comfort", args)
	room := ""
	_ = k.Log.Read(ctx, from, func(e nlog.Event) error { // the events after from (Read takes seq > from)
		var row struct{ Rule string }
		if json.Unmarshal(e.Data, &row) == nil && strings.HasPrefix(row.Rule, strings.ToLower(which)+"[") {
			for _, b := range strings.Split(strings.TrimSuffix(row.Rule[strings.Index(row.Rule, "[")+1:], "]"), ",") {
				if v, ok := strings.CutPrefix(b, "R="); ok {
					room = v
				}
			}
		}
		return nil
	}, "reasoning")
	if room == "" {
		return fmt.Errorf("the rules took a goal and named no room")
	}
	quality, _ := args["quality"].(string)
	if quality = strings.ToLower(strings.TrimSpace(quality)); quality == "" {
		quality = "temperature"
	}
	ev := semhome.Event{At: k.Cfg.Now(), Kind: "aim", Person: "the person", ID: room, Var: quality, Ref: k.lastSaid(ctx)}
	if which == "AIM" {
		z, _ := goalValue(args)
		ev.Value = strconv.FormatFloat(z, 'f', -1, 64)
	}
	_, err := k.World.Apply(ev)
	return err
}
