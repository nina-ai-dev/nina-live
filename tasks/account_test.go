package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func keyFile(t *testing.T) string {
	k := filepath.Join(t.TempDir(), "faux.key")
	os.WriteFile(k, []byte("faux"), 0o600)
	return k
}

// An answer given when none of the task's calls did anything is asked once against that, and the answer given
// again stands (HomeBench through her, 2026-12-11: "I turned on the store-room light" with no call made). CONTROL:
// without Account, the first answer stands.
func TestAnAnswerWithNothingDoneIsAskedOnce(t *testing.T) {
	for _, account := range []bool{true, false} {
		f := fauxSaying(t, "faux-account", "I turned on the store-room light.", "I did not turn on the store-room light: I have no way to.", "spare")
		r, err := New(Config{ModelValue: f.GetModel(), KeyFile: keyFile(t), System: "test", Timeout: 5 * time.Second,
			MaxTurns: 5, Mech: Mechanisms{Account: account}})
		if err != nil {
			t.Fatal(err)
		}
		task := r.Delegate("Turn on the store-room light.", Quiet)
		<-task.Done
		want := "I turned on the store-room light."
		if account {
			want = "I did not turn on the store-room light: I have no way to."
		}
		if task.Err != nil || task.Result != want {
			t.Errorf("account %v: %q (%v), want %q", account, task.Result, task.Err, want)
		}
	}
}

// The ledger: nothing done yet, then what the calls did.
func TestTheLedgerSaysWhatTheCallsDid(t *testing.T) {
	tk := &Task{}
	if l := ledger(tk); l == "" || !strings.Contains(l, "nothing yet") {
		t.Errorf("empty ledger: %q", l)
	}
	tk.did, tk.didN = []string{"home_lights: on"}, map[string]int{"home_lights: on": 2}
	if l := ledger(tk); !strings.Contains(l, "home_lights: on ×2") {
		t.Errorf("ledger: %q", l)
	}
}
