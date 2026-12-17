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
	ts := withPersonAsks("google", dir, []tasks.Tool{invite, find}, confirm, nil)
	ctx := context.Background()

	st, text := ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "zed@example.net", "confirmed": "zed@example.net"})
	if st != "pending" || !strings.Contains(text, "spelled: z e d") || !strings.Contains(text, "only on their yes") {
		t.Fatalf("held: %s %q", st, text)
	}
	if _, ok := seen[0][confirmedArg]; ok {
		t.Errorf("CONTROL: the call's own confirmed reached the plugin: %v", seen[0])
	}
	h := held[0]
	if h.Demander != "plugin" || h.Plugin != "google" || h.Tool != "invite" || h.Deed != "invite" || h.Class != "person" ||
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
	if st, _ := withPersonAsks("google", dir, []tasks.Tool{invite}, nil, nil)[0].Call(ctx, map[string]any{"emails": "zed@example.net"}); st != "refused" {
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
	_ = listed
	runs(p, "google-services", strings.TrimPrefix(srv.URL, "http://"), Provides{Mail: []string{"read", "draft"}})
	mail := withMail(func() *procs { return p })[0]
	st, text := mail.Call(context.Background(), map[string]any{"action": "draft", "to": "zed@example.net", "body": "Hi", "confirmed": "zed@example.net"})
	if st != "pending" || len(held) != 1 || held[0].Deed != "add" || held[0].Class != "record" {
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

// A plugin's tool that finds several answers choose (core/which.go): her host offers its options as a card, and the
// person's choice calls the tool again with the call's own arguments and the option's args over them, through the
// same judged call. CONTROLS: a malformed choose (an option with no args) passes as words; nothing to show it with,
// the several are refused in words, naming each; the call again answering choose again opens the next card.
func TestAPluginsSeveralAreACardAndTheChoiceCallsAgain(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte("tools:\n  invite: {deed: invite, class: person}\n"), 0o644)
	var seen []map[string]any
	answer := `{"choose":{"what":"which address for kit","options":[` +
		`{"id":"g-1","label":"Kit Ora","detail":"kit.ora@example.org","args":{"emails":"kit.ora@example.org"}},` +
		`{"id":"g-2","label":"Kit Orav","detail":"kit.orav@example.org","args":{"emails":"kit.orav@example.org"}}]}}`
	invite := tasks.Tool{Name: "invite", Call: func(_ context.Context, a map[string]any) (string, string) {
		seen = append(seen, a)
		switch a["emails"] {
		case "kit.ora@example.org":
			return "done", "invited to Tea: kit.ora@example.org"
		case "broken":
			return "done", `{"choose":{"what":"which","options":[{"id":"g-1","label":"Kit Ora"}]}}`
		}
		return "done", answer
	}}
	var offered []core.Which
	ts := withPersonAsks("google", dir, []tasks.Tool{invite}, nil, func(w core.Which) bool { offered = append(offered, w); return true })
	ctx := context.Background()
	st, text := ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "kitoraf77b@example.org"})
	if st != "pending" || len(offered) != 1 || !strings.Contains(text, "which one: Kit Ora (kit.ora), or Kit Orav (kit.orav)?") || strings.Contains(text, "@example") {
		t.Fatalf("several: %s %q %d", st, text, len(offered))
	}
	w := offered[0]
	if w.Tool != "invite" || w.What != "which address for kit" || len(w.Options) != 2 || w.Options[0].Detail != "kit.ora@example.org" {
		t.Fatalf("the card: %+v", w)
	}
	res, err := w.Again(w.Options[0].Args)
	if err != nil || res != "invited to Tea: kit.ora@example.org" || len(seen) != 2 || seen[1]["event"] != "tea" || seen[1]["emails"] != "kit.ora@example.org" {
		t.Fatalf("the call again: %q %v %v", res, err, seen)
	}
	if _, err := w.Again(map[string]any{"emails": "kit.zed@example.org"}); err != nil || len(offered) != 2 {
		t.Errorf("CONTROL: the call again several again: %v, %d cards", err, len(offered))
	}
	if st, text := ts[0].Call(ctx, map[string]any{"event": "tea", "emails": "broken"}); st != "done" || !strings.HasPrefix(text, `{"choose"`) {
		t.Errorf("CONTROL: a malformed choose: %s %q", st, text)
	}
	none := withPersonAsks("google", dir, []tasks.Tool{invite}, nil, nil)
	if st, text := none[0].Call(ctx, map[string]any{"event": "tea", "emails": "kitoraf77b@example.org"}); st != "refused" ||
		!strings.Contains(text, "nothing can show the choice here") || !strings.Contains(text, "Kit Orav (kit.orav)") || strings.Contains(text, "@example") {
		t.Errorf("CONTROL: nothing to show it with: %s %q", st, text)
	}
}

// Her mail tool's draft to an address close to a contact is the person's to choose too: the card, and on the choice the
// draft again with the contact's address, the call's own body kept.
func TestADraftCloseToAContactIsTheirChoice(t *testing.T) {
	listed := plugins(t, "name: google-services\nmodule: {wasm: nina-google.wasm, mcp: true}\nprovides: {mail: [read, draft]}\n")
	srv, got := fakeMedia(t)
	var offered []core.Which
	p := &procs{logf: t.Logf, running: map[string]string{"google-services": strings.TrimPrefix(srv.URL, "http://")},
		which: func(w core.Which) bool { offered = append(offered, w); return true }}
	_ = listed
	runs(p, "google-services", strings.TrimPrefix(srv.URL, "http://"), Provides{Mail: []string{"read", "draft"}})
	mail := withMail(func() *procs { return p })[0]
	st, text := mail.Call(context.Background(), map[string]any{"action": "draft", "to": "aaroncooper@example.net", "body": "Hi"})
	if st != "pending" || len(offered) != 1 || offered[0].Options[0].Label != "Erin Cooper" {
		t.Fatalf("close to a contact: %s %q %d", st, text, len(offered))
	}
	// her voice asks whether they mean the one contact, by name: no either-or with what was misheard, no address to
	// read aloud (Pascal 2026-12-13: "Mara L., or <the address spoken without its dots>?")
	if !strings.Contains(text, "whether they mean Erin Cooper (erin.cooper)") || strings.Contains(text, "example.net") || strings.Contains(text, "Erin Cooper, or") ||
		strings.Contains(text, "which one") {
		t.Errorf("the voice's ask: %q", text)
	}
	if res, err := offered[0].Again(offered[0].Options[0].Args); err != nil || res != "nina_mail_draft answered" {
		t.Fatalf("on the choice: %q %v", res, err)
	}
	if calls := got(); len(calls) != 2 || !strings.Contains(calls[1], `"to":"erin.cooper@example.net"`) || !strings.Contains(calls[1], `"body":"Hi"`) {
		t.Errorf("the draft again: %v", calls)
	}
}

// What her voice may say of an option to tell it apart by ear (the maintainer, 2026-12-13: the card may not be in view,
// over headphones): a mail address without its domain, a number by its last four digits; the rest as it is.
func TestAnOptionIsToldApartByEarWithoutItsWholeAddressOrNumber(t *testing.T) {
	for in, want := range map[string]string{
		"erin.cooper@example.net":               "erin.cooper",
		"…2222, in Studio":                      "ending 2222, in Studio",
		"+49 151 0002222":                       "ending 2222",
		"ana@example.org, ana.work@example.com": "ana, ana.work",
		"in Choir":                              "in Choir", // CONTROL: a group's name stays
		"":                                      "",
	} {
		if got := spokenDetail(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
