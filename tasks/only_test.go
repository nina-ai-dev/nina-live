package tasks

import (
	"context"
	"testing"
)

// A task bounded to one tool (WithOnly: a deed her host gives one of her tasks, whose route is a plugin's tool) is
// given that one: a call of another tool does not go out. Its calls that worked are counted, with when the first did
// (CONTROL: the same task unbounded makes both calls).
func TestATaskBoundToOneToolCallsThatOne(t *testing.T) {
	for _, bound := range []bool{true, false} {
		g := newLimitRig(t, "faux-only", 6, call("lookup"), call("hold"), say("Held."))
		ctx := context.Background()
		if bound {
			ctx = WithOnly(ctx, "hold")
		}
		task := g.r.DelegateContext(ctx, "hold the next train", "important")
		<-task.Done
		want := 2
		if bound {
			want = 1
		}
		if task.Calls != want || task.Worked != want {
			t.Errorf("bound %v: %d calls, %d worked (want %d)", bound, task.Calls, task.Worked, want)
		}
		if task.WorkedAt == 0 {
			t.Errorf("bound %v: no time for the call that worked", bound)
		}
	}
}

// A bounded task whose one call is refused made a call, and none worked.
func TestATaskBoundToOneToolRefusedDidNothing(t *testing.T) {
	g := newLimitRig(t, "faux-only-refused", 6, call("nope"), say("It was refused."))
	task := g.r.DelegateContext(WithOnly(context.Background(), "nope"), "do it", "important")
	<-task.Done
	if task.Calls != 1 || task.Worked != 0 || task.WorkedAt != 0 {
		t.Errorf("%d calls, %d worked at %v (want 1, 0, 0)", task.Calls, task.Worked, task.WorkedAt)
	}
}
