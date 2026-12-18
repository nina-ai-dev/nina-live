package dialoguegate

import (
	"context"
	"testing"
)

// A withdrawal of what is done already is the request to undo it; one of what was never done stays a withdrawal, and
// no other force is touched, done or not.
func TestAWithdrawalOfWhatIsDoneIsTheRequestToUndoIt(t *testing.T) {
	ctx := context.Background()
	if f := Force(TakenBack(WithForce(ctx, Withdrawal), true)); f != Request {
		t.Fatalf("a withdrawal of what is done: %q", f)
	}
	if f := Force(TakenBack(WithForce(ctx, Withdrawal), false)); f != Withdrawal {
		t.Fatalf("CONTROL: a withdrawal of nothing done: %q", f)
	}
	for _, f := range Forces {
		if f == Withdrawal {
			continue
		}
		if got := Force(TakenBack(WithForce(ctx, f), true)); got != f {
			t.Fatalf("CONTROL: %s became %q", f, got)
		}
	}
}
