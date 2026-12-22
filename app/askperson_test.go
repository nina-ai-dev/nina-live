package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nina-ai-dev/nina-core/core"
	"github.com/nina-ai-dev/nina-core/tasks"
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
	if st != "pending" || len(offered) != 1 || !strings.Contains(text, "which one: Kit Ora, or Kit Orav?") || strings.Contains(text, "@example") {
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
		!strings.Contains(text, "nothing can show the choice here") || !strings.Contains(text, "Kit Ora, or Kit Orav?") || strings.Contains(text, "@example") {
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
	// her voice asks whether they mean the one contact, by name (core.SpokenForms: a label alone where it is the only
	// one): no either-or with what was misheard, no address to read aloud (Pascal 2026-12-13: "Mara L., or <the address
	// spoken without its dots>?")
	if !strings.Contains(text, "whether they mean Erin Cooper;") || strings.Contains(text, "example.net") || strings.Contains(text, "Erin Cooper, or") ||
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

// A provider's choose that says pick (an agent's contact points for a word on a channel, none named) is her rules'
// to decide (core/pick.go, here as her host's which says they did): several, the card; one, taken without asking,
// the call made again with it; none, refused in words, nothing sent. CONTROLS: the pick's channel and subject reach
// her rules; a choose with no options and no pick is no choose (it passes as words).
func TestAProvidersPickIsDecidedByHerRules(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ontology.yaml"), []byte("tools:\n  send: {deed: tell, class: person}\n"), 0o644)
	opt := func(id, addr string) string {
		return `{"id":"` + id + `","label":"Erin Cooper","detail":"` + addr + `","args":{"to":"` + addr + `"}}`
	}
	answers := map[string]string{
		"erin":  `{"choose":{"what":"which address for Erin","pick":{"channel":"by_mail","subject":"person"},"options":[` + opt("a", "erin@work.example") + `,` + opt("b", "erin@home.example") + `]}}`,
		"one":   `{"choose":{"what":"which address for One","pick":{"channel":"by_mail","subject":"person"},"options":[` + opt("a", "one@example.org") + `]}}`,
		"none":  `{"choose":{"what":"which number for Nobody","pick":{"channel":"by_phone","subject":"person"},"options":[]}}`,
		"plain": `{"choose":{"what":"which","options":[]}}`,
	}
	var sent []string
	send := tasks.Tool{Name: "send", Call: func(_ context.Context, a map[string]any) (string, string) {
		if to, _ := a["to"].(string); strings.Contains(to, "@") {
			sent = append(sent, to)
			return "done", "sent to " + to
		}
		return "done", answers[a["to"].(string)]
	}}
	var asked []core.Pick
	which := func(w core.Which) bool { // her rules, as core.OfferWhich asks them
		if w.Pick == nil {
			return true
		}
		asked = append(asked, *w.Pick)
		switch len(w.Options) {
		case 0:
			w.Pick.Outcome = core.PickNone
		case 1:
			w.Pick.Outcome = core.PickSole
		default:
			w.Pick.Outcome = core.PickAsk
			return true
		}
		return false
	}
	ts := withPersonAsks("google", dir, []tasks.Tool{send}, nil, which)
	ctx := context.Background()
	if st, text := ts[0].Call(ctx, map[string]any{"to": "erin"}); st != "pending" || len(sent) != 0 || !strings.Contains(text, "which address for Erin") {
		t.Errorf("several: %s %q, sent %v", st, text, sent)
	}
	if st, text := ts[0].Call(ctx, map[string]any{"to": "one"}); st != "done" || text != "sent to one@example.org" || len(sent) != 1 {
		t.Errorf("one: %s %q, sent %v", st, text, sent)
	}
	if st, text := ts[0].Call(ctx, map[string]any{"to": "none"}); st != "refused" || !strings.Contains(text, "no address of that kind") || len(sent) != 1 {
		t.Errorf("none: %s %q, sent %v", st, text, sent)
	}
	if len(asked) != 3 || asked[0].Channel != "by_mail" || asked[0].Class != "person" || asked[2].Channel != "by_phone" {
		t.Errorf("CONTROL: what her rules were asked: %+v", asked)
	}
	if st, text := ts[0].Call(ctx, map[string]any{"to": "plain"}); st != "done" || !strings.HasPrefix(text, `{"choose"`) {
		t.Errorf("CONTROL: a choose of nothing with no pick: %s %q", st, text)
	}
}
