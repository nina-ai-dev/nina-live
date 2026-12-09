package app

import (
	"reflect"
	"testing"
)

// The voice's PLAY: its words are the kind when it named none; with neither it is SOMETHING (plagiator, 2026-12-09:
// "play the radio" came as PLAY alone and the mapper refused it, "no genre given"). CONTROLS: a genre stays; another
// tool is not touched.
func TestAPlayWithNoKindIsSomething(t *testing.T) {
	for _, c := range []struct {
		tool       string
		args, want map[string]any
	}{
		{"home_music", map[string]any{"intent": "PLAY"}, map[string]any{"intent": "SOMETHING"}},
		{"home_music", map[string]any{"intent": "PLAY", "words": " "}, map[string]any{"intent": "SOMETHING", "words": " "}},
		{"home_music", map[string]any{"intent": "PLAY", "words": "calm"}, map[string]any{"intent": "PLAY", "words": "calm", "genre": "calm"}},
		{"home_music", map[string]any{"intent": "PLAY", "genre": "jazz"}, map[string]any{"intent": "PLAY", "genre": "jazz"}},
		{"home_lights", map[string]any{"intent": "PLAY"}, map[string]any{"intent": "PLAY"}},
	} {
		musicWords(c.tool, c.args)
		if !reflect.DeepEqual(c.args, c.want) {
			t.Errorf("%s: %v, want %v", c.tool, c.args, c.want)
		}
	}
}
