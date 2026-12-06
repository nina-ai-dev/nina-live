package dialoguegate

import (
	"context"
	"encoding/json"
	"testing"

	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"
)

// TestASweepsExceptionIsAPlaceOfTheHome: the scene's exception is the interpreter's, and is only looked up in the
// home's map: a room or a light it names is kept, one the map does not know is asked about. The person's words are
// not read here.
func TestASweepsExceptionIsAPlaceOfTheHome(t *testing.T) {
	var home semhome.Map
	if err := json.Unmarshal([]byte(`{"rooms":{"r1":{"name":"bedroom"},"r2":{"name":"living room"}}}`), &home); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		intent, except, role string
		asked                bool
	}{
		{"NIGHT", "", "", false},
		{"NIGHT", "living room", "r2", false},
		{"AWAY", "the bedroom", "r1", false},
		{"NIGHT", "the patio", "", true},
		{"MOOD", "the patio", "", false},
		{"", "", "", true},
	} {
		role, question := CheckSceneSweep(context.Background(), map[string]any{"intent": tt.intent, "except": tt.except}, &home)
		if role != tt.role || (question != "") != tt.asked {
			t.Errorf("%s except %q: role %q, question %q", tt.intent, tt.except, role, question)
		}
	}
}
