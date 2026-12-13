package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/tasks"
)

const zedAsk = `{"ask_person":{"what":"invite to Tea: zed@example.net (spelled: z e d, at example dot net), an address not in the person's contacts","confirm":"zed@example.net"}}`

// A plugin's own check that needs the person's yes (nina-google-plugin 0.16.0: an address its contact book does not
// know) is held in her registry: she asks, spelling it out, and only the person's yes makes the call again, with
// confirmed. CONTROLS: a confirmed the call itself carries (her model's) is taken away; a no makes no call; her rules
// releasing it with no question does not let it go; nothing to ask with, it does not go; any other answer passes as
// it is.
func TestAPluginsOwnCheckIsHeldForThePersonsYes(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte("tools:\n  invite: {deed: invite, class: person}\n  find: {read: person}\n"), 0o644)
	var seen []map[string]any
	invite := tasks.Tool{Name: "invite", Call: func(_ context.Context, a map[string]any) (string, string) {
		c := map[string]any{}
		for k, v := range a {
			c[k] = v
		}
		seen = append(seen, c)
		if a[confirmedArg] == "zed@example.net" {
			return "done", "invited to Tea: zed@example.net"
		}
		return "done", zedAsk
	}}
	find := tasks.Tool{Name: "find", Call: func(context.Context, map[string]any) (string, string) { return "done", "Ana Example, ana@example.org" }}
	var held []core.Held
	verdict := "asked"
	confirm := func(h core.Held) string { held = append(held, h); return verdict }
	ts := withPersonAsks("google", dir, []tasks.Tool{invite, find}, confirm)
	ctx := context.Background()

	st, text := ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "zed@example.net", "confirmed": "zed@example.net"})
	if st != "pending" || !strings.Contains(text, "spelled: z e d") || !strings.Contains(text, "only on their yes") {
		t.Fatalf("held: %s %q", st, text)
	}
	if _, ok := seen[0][confirmedArg]; ok {
		t.Errorf("CONTROL: the call's own confirmed reached the plugin: %v", seen[0])
	}
	h := held[0]
	if h.Demander != "plugin" || h.Plugin != "google" || h.Tool != "invite" || h.Deed != "invite" || h.Class != "person" || h.Requested ||
		!strings.Contains(h.What, "zed@example.net (spelled: z e d, at example dot net)") {
		t.Errorf("the held call: %+v", h)
	}
	if res, err := h.Answer(core.ConfirmYes); err != nil || res != "invited to Tea: zed@example.net" {
		t.Errorf("on the yes: %q %v", res, err)
	}
	if len(seen) != 2 || seen[1][confirmedArg] != "zed@example.net" || seen[1]["emails"] != "zed@example.net" {
		t.Errorf("the call again: %v", seen)
	}

	ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "zed@example.net"})
	if res, err := held[1].Answer(core.ConfirmNo); err != nil || !strings.Contains(res, "not done") || len(seen) != 3 {
		t.Errorf("CONTROL: on a no: %q %v, %d calls", res, err, len(seen))
	}
	verdict = "released"
	if st, text := ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "zed@example.net"}); st != "refused" || len(seen) != 4 {
		t.Errorf("CONTROL: released with no question: %s %q, %d calls", st, text, len(seen))
	}
	if st, _ := withPersonAsks("google", dir, []tasks.Tool{invite}, nil)[0].Call(ctx, map[string]any{"emails": "zed@example.net"}); st != "refused" {
		t.Errorf("CONTROL: nothing to ask with: %s", st)
	}
	if st, text := ts[1].Call(ctx, map[string]any{"words": "ana"}); st != "done" || text != "Ana Example, ana@example.org" {
		t.Errorf("CONTROL: another answer: %s %q", st, text)
	}
}

// Her mail tool's draft to an address the provider's book does not know is held the same way; on the yes it is
// drafted, with confirmed. CONTROL: a confirmed in the call's own arguments never reaches the provider.
func TestADraftToAnAddressNotInTheBookWaitsForTheYes(t *testing.T) {
	listed := plugins(t, "name: google-services\nmodule: {wasm: nina-google.wasm, mcp: true}\nprovides: {mail: [read, draft]}\n")
	srv, got := fakeMedia(t)
	var held []core.Held
	p := &procs{logf: t.Logf, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")},
		confirm: func(h core.Held) string { held = append(held, h); return "asked" }}
	mail := withMail(listed, func() *procs { return p })[0]
	st, text := mail.Call(context.Background(), map[string]any{"action": "draft", "to": "zed@example.net", "body": "Hi", "confirmed": "zed@example.net"})
	if st != "pending" || len(held) != 1 || held[0].Deed != "add" || held[0].Class != "record" || held[0].Requested {
		t.Fatalf("held: %s %q %+v", st, text, held)
	}
	if strings.Contains(got()[0], "confirmed") {
		t.Errorf("CONTROL: the call's own confirmed reached the provider: %s", got()[0])
	}
	if res, err := held[0].Answer(core.ConfirmYes); err != nil || res != "nina_mail_draft answered" {
		t.Errorf("on the yes: %q %v", res, err)
	}
	if calls := got(); len(calls) != 2 || !strings.Contains(calls[1], `"confirmed":"zed@example.net"`) {
		t.Errorf("the draft again: %v", calls)
	}
}
