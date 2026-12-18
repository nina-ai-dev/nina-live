package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-live/core"
	"github.com/nina-ai-dev/nina-live/tasks"
)

// A plugin's own check may need the person's yes before its call goes (nina-google-plugin 0.16.0: an address its
// contact book does not know, spelled back before an invitation, a share or a draft; the user and nina-controller,
// 2026-12-13, after an invite went to two misheard addresses). The plugin answers instead of acting:
//
//	{"ask_person": {"what": "invite to Dentist: zed@example.net (spelled: z e d, at example dot net), …", "confirm": "zed@example.net"}}
//
// and her host holds the call in her registry (core/confirm.go): she asks the person, every screen shows the card,
// and only a person's answer settles it. On their yes her host calls the tool again with confirmed: the addresses
// confirmed. A call's own confirmed is always taken away first: only her host gives it, so her model cannot.
// Never the person's own request: the words that were misheard are the turn's, so the check is never released by
// them.

// confirmedArg: the argument only her host gives, on a person's yes.
const confirmedArg = "confirmed"

// personAsk: a plugin's ask_person answer.
type personAsk struct {
	What    string `json:"what"`
	Confirm string `json:"confirm"`
}

// askOf: a tool's answer as an ask_person one (false: any other answer).
func askOf(text string) (personAsk, bool) {
	t := strings.TrimSpace(text)
	if !strings.HasPrefix(t, `{"ask_person"`) {
		return personAsk{}, false
	}
	var a struct {
		Ask *personAsk `json:"ask_person"`
	}
	if json.Unmarshal([]byte(t), &a) != nil || a.Ask == nil || strings.TrimSpace(a.Ask.What) == "" || strings.TrimSpace(a.Ask.Confirm) == "" {
		return personAsk{}, false
	}
	return *a.Ask, true
}

// holdAsk: an ask_person answer held for the person's yes: again(confirmed) makes the call again with what they
// confirmed. → the task's status and words.
func holdAsk(confirm func(core.Held) string, plugin, tool, deed, class string, ask personAsk, again func(confirmed string) (string, error)) (string, string) {
	if confirm == nil {
		return "refused", "Not done: " + ask.What + ". Nothing can ask the person here; say so."
	}
	if deed == "" || class == "" {
		return "refused", "Not done: " + ask.What + ". It names no deed her rules know, so it cannot be held; say so."
	}
	h := core.Held{ID: fmt.Sprintf("ask-%d", time.Now().UnixNano()), Demander: "plugin", Plugin: plugin, Tool: tool,
		Deed: deed, Class: class, What: ask.What,
		Answer: func(choice string) (string, error) {
			if choice == core.ConfirmNo {
				return "not done: the person said no", nil
			}
			return again(ask.Confirm)
		}}
	switch confirm(h) {
	case "asked":
		return "pending", "Not done yet: she asks the person now, spelling it out: " + ask.What + ". It goes only on their yes; " +
			"do not call it again for it."
	case "released": // her rules let it go with no question: never for an address the book does not know
		return "refused", "Not done: " + ask.What + ". Her rules gave no question to ask; say so."
	}
	return "refused", "Not done: her rules hold it (" + ask.What + ")."
}

// A plugin's tool that finds several for what the person said answers instead of acting (core/which.go):
//
//	{"choose": {"what": "which address for kit", "options": [{"id": "g-1", "label": "Kit Ora", "detail": "kit.ora@example.org",
//	   "args": {"emails": "kit.ora@example.org"}}, …]}}
//
// and her host opens the card: on the person's choice it calls the tool again with the call's own arguments and that
// option's args over them. Each option's args are the plugin's, never the model's: the person chooses among what the
// plugin offered, and the call made again is judged by her rules as the first one was.

// personChoose: a plugin's choose answer.
type personChoose struct {
	What     string `json:"what"`
	Multiple bool   `json:"multiple"` // several may be chosen (choice-cards 7b): the call made again once per option chosen
	// Pick: the options are an agent's contact points for a word on a channel, none named in the call (a mail to
	// Erin, who has two addresses): her rules decide whether it is asked (core/pick.go). With it, one option or
	// none is an answer too: one is taken without asking, none is said.
	Pick *struct {
		Channel string `json:"channel"` // by_mail, by_phone
		Subject string `json:"subject"` // the agent's class: person
	} `json:"pick"`
	Options []struct {
		ID     string         `json:"id"`
		Label  string         `json:"label"`
		Detail string         `json:"detail"`
		Args   map[string]any `json:"args"`
	} `json:"options"`
}

// chooseOf: a tool's answer as a choose one (false: any other answer).
func chooseOf(text string) (personChoose, bool) {
	t := strings.TrimSpace(text)
	if !strings.HasPrefix(t, `{"choose"`) {
		return personChoose{}, false
	}
	var a struct {
		C *personChoose `json:"choose"`
	}
	if json.Unmarshal([]byte(t), &a) != nil || a.C == nil || strings.TrimSpace(a.C.What) == "" || len(a.C.Options) == 0 && a.C.Pick == nil {
		return personChoose{}, false
	}
	for _, o := range a.C.Options {
		if o.ID == "" || o.Label == "" || len(o.Args) == 0 {
			return personChoose{}, false
		}
	}
	return *a.C, true
}

// offerChoose: a choose answer as a card for the person (which: core.OfferWhich); again(args) makes the call again with
// the first call's arguments and the chosen option's over them. → the task's status and words.
func offerChoose(which func(core.Which) bool, tool string, c personChoose, args map[string]any, again func(map[string]any) (string, error)) (string, string) {
	var opts []core.WhichOption
	var shown []core.CardOption
	for _, o := range c.Options {
		opts = append(opts, core.WhichOption{ID: o.ID, Label: o.Label, Detail: o.Detail, Args: o.Args})
		shown = append(shown, core.CardOption{ID: o.ID, Label: o.Label, Detail: o.Detail})
	}
	spoken := core.SpokenForms(shown) // the words the card is heard by (the dialogue gate): one source
	var pick *core.Pick
	if c.Pick != nil {
		pick = &core.Pick{Channel: c.Pick.Channel, Class: c.Pick.Subject}
	}
	w := core.Which{What: c.What, Tool: tool, Options: opts, Multiple: c.Multiple, Pick: pick, Again: func(chosen map[string]any) (string, error) {
		merged := make(map[string]any, len(args)+len(chosen))
		for k, v := range args {
			merged[k] = v
		}
		for k, v := range chosen {
			merged[k] = v
		}
		return again(merged)
	}}
	// what her voice is to say: each by name, with only what tells them apart by ear (the maintainer, 2026-12-13: the
	// card may not be in view, over headphones with the screen off): of a mail address what comes before the @, of a
	// number its last four digits; never a whole address or number (read aloud, an address was mangled, Pascal
	// 2026-12-13). One option is asked as whether they mean it, never an either-or with what they said.
	ask := "ask the person which one: " + strings.Join(spoken, ", or ") + "?"
	if c.Multiple && len(spoken) > 1 { // several may be chosen: each named is ticked, then their go
		ask = "ask the person which of these: " + strings.Join(spoken, ", ") + " (several may be chosen; tick each they name with choose, then done when they say to go ahead)?"
	}
	if len(spoken) == 1 {
		ask = "ask the person whether they mean " + spoken[0] + "; what they said is not in the book and cannot be used"
	}
	const byEar = ". Say each in these words (a name; where two share it, what tells them apart by ear); never a whole address or number"
	offered := which != nil && which(w)
	if pick != nil && !offered { // her rules decided it without a card (core/pick.go)
		switch pick.Outcome {
		case core.PickSole: // one point: taken without asking, the call made again with it
			res, err := w.Again(opts[0].Args)
			if err != nil {
				return "error", err.Error()
			}
			return "done", res
		case core.PickNone:
			return "refused", "Not done: " + c.What + ": there is no address of that kind for them in the book. Tell the person so, in a sentence; nothing was sent."
		}
	}
	if len(opts) == 0 {
		return "refused", "Not done: " + c.What + ": there is nothing to choose from. Tell the person so, in a sentence; nothing was sent."
	}
	if !offered {
		return "refused", "Not done: " + c.What + ": nothing can show the choice here; " + ask + byEar + ". Then call it again with the one they choose."
	}
	return "pending", "Not done yet: " + c.What + "? Her screens show the choice, but the person may not see it (headphones, the screen off); " +
		ask + byEar + ". It goes only with the one they choose (a touch, or choose with their words); do not call it again for it."
}

// withPersonAsks: a plugin's tools for her tasks (tied: judged first), each call's confirmed taken away, an
// ask_person answer held for the person's yes, and a choose answer offered as a card (which).
func withPersonAsks(plugin, dir string, ts []tasks.Tool, confirm func(core.Held) string, which func(core.Which) bool) []tasks.Tool {
	ties, _ := readAdapter(dir)
	out := make([]tasks.Tool, len(ts))
	for k, t := range ts {
		call, name := t.Call, t.Name
		t.Call = func(ctx context.Context, args map[string]any) (string, string) {
			if args != nil {
				delete(args, confirmedArg)
			}
			status, text := call(ctx, args)
			if c, ok := chooseOf(text); ok {
				first := context.WithoutCancel(ctx)
				var again func(map[string]any) (string, error)
				again = func(a map[string]any) (string, error) {
					st, res := call(first, a)
					if c2, more := chooseOf(res); more { // one chosen, another still several: the next card
						st, res = offerChoose(which, name, c2, a, again)
					}
					if st == "error" || st == "refused" {
						return "", fmt.Errorf("%s", res)
					}
					return res, nil
				}
				return offerChoose(which, name, c, args, again)
			}
			ask, ok := askOf(text)
			if !ok {
				return status, text
			}
			deed, class := ties[name].deed(args)
			return holdAsk(confirm, plugin, name, deed, class, ask, func(confirmed string) (string, error) {
				again := make(map[string]any, len(args)+1)
				for k, v := range args {
					again[k] = v
				}
				again[confirmedArg] = confirmed
				st, res := call(context.WithoutCancel(ctx), again)
				if st == "error" || st == "refused" {
					return "", fmt.Errorf("%s", res)
				}
				if _, still := askOf(res); still {
					return "", fmt.Errorf("%s asked again after the person's yes", name)
				}
				return res, nil
			})
		}
		out[k] = t
	}
	return out
}
