package nina

import (
	"context"
	"testing"
)

// the android tool: only the intents it knows, each with only its own arguments
func TestAndroidIntents(t *testing.T) {
	tool := intentsTool()
	if st, _ := tool.Call(context.Background(), map[string]any{"intent": "call_now", "number": "112"}); st != "refused" {
		t.Fatalf("an intent it does not know: %s", st)
	}
	for k, keys := range intents {
		for _, a := range keys {
			if _, ok := tool.Parameters["properties"].(map[string]any)[a]; !ok {
				t.Errorf("%s: its argument %s is not in the tool's schema", k, a)
			}
		}
	}
	if _, ok := intents["dial"]; !ok || len(intents["dial"]) != 1 {
		t.Fatal("dial: the number only (it opens the dialer, never calls)")
	}
}
