package core

import (
	"context"
	"encoding/json"

	"github.com/nina-ai-dev/nina-live/agenda"
)

// The tests' backends for the agenda and the music: a service call's vocabulary (the home's, as the Home Assistant
// plugin's: nina-ha-plugin binding/services.go), so a test reads what was asked of the far end. The handles are a
// home's (the persona has none of its own).

var testHandles = map[string]string{
	"nina_cal": "calendar.nina", "nina_local": "calendar.nina_local", "person_cal": "calendar.person",
	"my_tasks": "todo.my_tasks", "nina_todo": "todo.nina_local", "shopping": "todo.shopping_list",
}

type haAgenda struct {
	Call     func(ctx context.Context, domain, service string, data map[string]any) error
	Response func(ctx context.Context, domain, service string, data map[string]any) (map[string]json.RawMessage, error)
}

func (a haAgenda) CreateEvent(ctx context.Context, id, summary, start, end, note string) error {
	return a.Call(ctx, "calendar", "create_event", map[string]any{"entity_id": id, "summary": summary,
		"start_date_time": start, "end_date_time": end, "description": note})
}

func (a haAgenda) AddItem(ctx context.Context, id, summary, due, note string) error {
	data := map[string]any{"entity_id": id, "item": summary, "description": note}
	if due != "" {
		data["due_date"] = due
	}
	return a.Call(ctx, "todo", "add_item", data)
}

func (a haAgenda) RemoveItem(ctx context.Context, id, item string) error {
	return a.Call(ctx, "todo", "remove_item", map[string]any{"entity_id": id, "item": item})
}

func (a haAgenda) Items(ctx context.Context, id string) ([]string, error) {
	if a.Response == nil {
		return nil, agenda.ErrNoItems
	}
	r, err := a.Response(ctx, "todo", "get_items", map[string]any{"entity_id": id})
	if err != nil {
		return nil, err
	}
	var l struct {
		Items []struct{ Summary string } `json:"items"`
	}
	if err := json.Unmarshal(r[id], &l); err != nil {
		return nil, err
	}
	var out []string
	for _, it := range l.Items {
		out = append(out, it.Summary)
	}
	return out, nil
}

type haMusic struct {
	Call func(ctx context.Context, domain, service string, data map[string]any) error
}

const testPlayer = "media_player.music_player_daemon"

func (a haMusic) Play(ctx context.Context, url string) error {
	return a.Call(ctx, "media_player", "play_media", map[string]any{"entity_id": testPlayer, "media_content_type": "music", "media_content_id": url})
}

func (a haMusic) Stop(ctx context.Context) error {
	return a.Call(ctx, "media_player", "media_stop", map[string]any{"entity_id": testPlayer})
}

func (haMusic) HushByStop() bool { return true } // as the home plugin's player (app/remotehome.go)

func (a haMusic) Volume(ctx context.Context, v float64) error {
	return a.Call(ctx, "media_player", "volume_set", map[string]any{"entity_id": testPlayer, "volume_level": v})
}
