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
// them (Requested false).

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

// withPersonAsks: a plugin's tools for her tasks (tied: judged first), each call's confirmed taken away, and an
// ask_person answer held for the person's yes.
func withPersonAsks(plugin, dir string, ts []tasks.Tool, confirm func(core.Held) string) []tasks.Tool {
	ties, _ := readAdapter(dir)
	out := make([]tasks.Tool, len(ts))
	for k, t := range ts {
		call, name := t.Call, t.Name
		t.Call = func(ctx context.Context, args map[string]any) (string, string) {
			if args != nil {
				delete(args, confirmedArg)
			}
			status, text := call(ctx, args)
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
