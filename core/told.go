package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	semhome "github.com/metis-lang-dev/metis-worlds/libs/semantic-world/go/home"

	"github.com/nina-ai-dev/nina-live/internal/display"
)

// What a person tells her about somebody ("I'm Ana", "I am the administrator", "Ana is away") is the told card's
// KEEP. Its rules say which relations there are, and the agency whether the turn asked and who may; whom it is
// about and the value are the call's own and no rule's, so they are kept here, in the semantic world, as the
// person's word with the turn it was said in (metis-worlds World.Tell). FORGET takes a statement back.
//
// "Me" is the person here now. Nothing tells her who that is from one conversation to the next (no voice is known,
// and the place is shared), so what is said of "me" holds for this conversation: it ends when the radar sees them
// leave, and at the latest after HereSpan. What is said of somebody by name stays until it is taken back.

// Here is the world's entry for whoever is talking to her now; HereSpan, how long a statement about them stands
// when nothing ends it sooner.
const (
	Here     = "person_here"
	HereSpan = 30 * 60.0
)

// toldAsked: is this the told card's KEEP or FORGET, and which.
func toldAsked(tool string, args map[string]any) string {
	if tool != "home_told" {
		return ""
	}
	in, _ := args["intent"].(string)
	if in = strings.ToUpper(strings.TrimSpace(in)); in == "KEEP" || in == "FORGET" || in == "UNLINK" {
		return in
	}
	return ""
}

func argText(args map[string]any, key string) string {
	s, _ := args[key].(string)
	return strings.TrimSpace(s)
}

// toldAbout: the world's entry a statement is about, and how to say it. "me" (and nothing) is the person here.
func toldAbout(args map[string]any) (id, words string) {
	about := argText(args, "about")
	switch strings.ToLower(about) {
	case "", "me", "myself", "i":
		return Here, "the person here"
	}
	var b strings.Builder
	for _, r := range strings.ToLower(about) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	return "person_" + strings.TrimSuffix(b.String(), "_"), about
}

// toldMissing: what cannot be kept or forgotten whatever the rules say, said before they are asked: a statement
// with no value, and the forgetting of one that does not stand.
//
// words: the person's own words in the turn (empty: not known). A name or a part none of whose words they said is not
// theirs to keep (Pascal, 2026-12-13: "send her a mail: case ten", a contact before them, was kept as "the person here
// is Mara L.").
func (k *Core) toldMissing(tool string, args map[string]any, words string) (metishome.Outcome, bool) {
	which := toldAsked(tool, args)
	if which == "" || k.World == nil {
		return metishome.Outcome{}, false
	}
	relation := strings.ToLower(argText(args, "relation"))
	if which == "KEEP" && argText(args, "value") == "" {
		return metishome.Outcome{Status: "refused", Text: "What should I note about them?"}, true
	}
	if which == "KEEP" && (relation == "named" || relation == "part") && strings.TrimSpace(words) != "" && !saidAny(words, argText(args, "value")) {
		return metishome.Outcome{Status: "refused", Text: "Not noted: the person's words did not say " + argText(args, "value") +
			". Note only what they say of themselves or of somebody; ask them if you need to know."}, true
	}
	if which == "KEEP" && relation == "named" && strings.TrimSpace(words) != "" && !namesSomebody(words, argText(args, "value")) {
		return metishome.Outcome{Status: "refused", Text: "Not noted as a name: the person's words name nobody. What they ask " +
			"you to remember is for the memory tool (KEEP), not a name."}, true
	}
	if which == "UNLINK" || strings.EqualFold(relation, "device") {
		return metishome.Outcome{}, false // a device is linked or unlinked by keepDevice, not a statement about them
	}
	if which == "FORGET" {
		id, words := toldAbout(args)
		k.World.Home.W.Lock()
		_, stands := k.World.Home.W.Told(id, relation, k.Cfg.Now())
		k.World.Home.W.Unlock()
		if !stands {
			return metishome.Outcome{Status: "refused", Text: fmt.Sprintf("I was told nothing of that kind about %s.", words)}, true
		}
	}
	return metishome.Outcome{}, false
}

// keepTold writes the statement the rules took to the world, or takes it back.
func (k *Core) keepTold(ctx context.Context, args map[string]any) error {
	id, _ := toldAbout(args)
	now := k.Cfg.Now()
	if which := toldAsked("home_told", args); which == "UNLINK" || strings.EqualFold(argText(args, "relation"), "device") { // "you may know me by my phone" (seen.go)
		return k.keepDevice(ctx, id, toldAsked("home_told", args) == "KEEP")
	}
	ev := semhome.Event{At: now, Kind: "tell", Person: "the person", ID: id, Var: strings.ToLower(argText(args, "relation")), Ref: k.lastSaid(ctx)}
	if toldAsked("home_told", args) == "KEEP" {
		ev.Value = argText(args, "value")
		if m := number(args["minutes"]); m > 0 {
			ev.Until = now + m*60
		} else if id == Here {
			ev.Until = now + HereSpan
		}
	}
	if _, err := k.World.Apply(ev); err != nil {
		return err
	}
	k.toldContext()
	return nil
}

// keepDone: what the world keeps of a call her rules let go (a goal, a statement): done at once (Call), or held and
// released by a yes (yes.go). Released by a yes it was kept by nobody: the administrator's yes to a member's removal
// said "Forgotten" and the note stood (2026-12-12). → the outcome to give instead when keeping it failed.
func (k *Core) keepDone(ctx context.Context, from int64, tool string, args map[string]any) (metishome.Outcome, bool) {
	if goalAsked(tool, args) != "" { // the rules took it: the world keeps it
		if err := k.keepGoal(ctx, from, args); err != nil {
			k.Log.Diagnostic(k.Cfg.Now(), "core", tool, err.Error())
			return metishome.Outcome{Status: "error", Text: display.Failed}, true
		}
	}
	if toldAsked(tool, args) != "" { // the rules took it: the world keeps it
		if err := k.keepTold(ctx, args); err != nil {
			var said errNotSaid
			if errors.As(err, &said) {
				return metishome.Outcome{Status: "refused", Text: string(said)}, true
			}
			k.Log.Diagnostic(k.Cfg.Now(), "core", tool, err.Error())
			return metishome.Outcome{Status: "error", Text: display.Failed}, true
		}
	}
	return metishome.Outcome{}, false
}

// ToldLines is what she was told that stands now, in words (for her voice and her tasks).
func (k *Core) ToldLines() []string {
	if k.World == nil {
		return nil
	}
	now := k.Cfg.Now()
	k.World.Home.W.Lock()
	all := k.World.Home.W.Tolds(now)
	k.World.Home.W.Unlock()
	var out []string
	for _, s := range all {
		if s.About == Place {
			continue // what was said of the place is her rules' reading (loop.go), not a line about somebody
		}
		if s.About == Attention {
			// what is before them is her rules' (attention.go) and her host's to fill "it" with; its line is itLine,
			// unnamed (Pascal, 2026-12-13, case 10: her task took the contact's id from this one and sent to it)
			continue
		}
		whom := strings.ReplaceAll(strings.TrimPrefix(s.About, "person_"), "_", " ")
		if s.About == Here {
			whom = "the person here now"
		}
		line := ""
		switch s.Relation {
		case "named":
			line = fmt.Sprintf("%s is %s", whom, s.Value)
		case "part":
			line = fmt.Sprintf("%s said they are the %s here", whom, s.Value)
		case "away":
			line = fmt.Sprintf("%s is away (%s)", whom, s.Value)
		default:
			line = fmt.Sprintf("%s: %s %s", whom, s.Relation, s.Value)
		}
		out = append(out, line+", told "+time.Unix(int64(s.At), 0).Format("Mon 15:04"))
	}
	return out
}

// toldContext gives her voice what she was told, as it stands.
func (k *Core) toldContext() {
	lines := k.ToldLines()
	if len(lines) == 0 {
		k.Observe("told", "told: nothing stands of what I was told about who is here")
		return
	}
	k.Observe("told", "told: "+strings.Join(lines, "; "))
}

// leftHere: the person here left (the radar): what was said of "me" is over.
func (k *Core) leftHere() {
	if k.World == nil {
		return
	}
	now := k.Cfg.Now()
	k.World.Home.W.Lock()
	var mine []string
	for _, s := range k.World.Home.W.Tolds(now) {
		if s.About == Here {
			mine = append(mine, s.Relation)
		}
	}
	k.World.Home.W.Unlock()
	for _, rel := range mine {
		k.World.Apply(semhome.Event{At: now, Kind: "tell", Person: "the person", ID: Here, Var: rel})
	}
	if len(mine) > 0 {
		k.toldContext()
	}
}

// toldHost is the told card's host: its rules need nothing from the world each beat and their firing does nothing
// by itself (the core writes the world when the call comes back done).
type toldHost struct{}

func (toldHost) Tick(map[string]int) []string             { return nil }
func (toldHost) OnEvent(string, []string, map[string]any) {}

// Administrator is the part a person may say they have here ("I am the administrator", "I am root").
const Administrator = "administrator"

// asksAs: the role a person's request is asked as. Where nothing says who is speaking, it is the premises' role for
// everybody (Cfg.Everybody; the home's: owner). These places are on trust (the user, 2026-12-06): a person who said
// they are the administrator asks as the owner, for as long as that statement stands (this conversation: told.go).
// The statement is the world's, with the turn it was said in; the role each request was asked as is in the journal.
func (k *Core) asksAs(owner string) string {
	role := k.Cfg.Everybody
	if role == "" {
		role = owner
	}
	if k.Cfg.Trusted == "" || k.Cfg.Trusted == role || k.World == nil {
		return role
	}
	k.World.Home.W.Lock()
	s, ok := k.World.Home.W.Told(Here, "part", k.Cfg.Now())
	k.World.Home.W.Unlock()
	if ok && strings.EqualFold(s.Value, Administrator) {
		return k.Cfg.Trusted
	}
	return role
}

// keepDevice: the person here opts in (KEEP) or out of being known by a device they carry. It is linked to them by
// name: the person here must have said who they are; the person named, not "whoever is here", is who it means.
func (k *Core) keepDevice(ctx context.Context, id string, keep bool) error {
	person := id
	if id == Here {
		k.World.Home.W.Lock()
		s, ok := k.World.Home.W.Told(Here, "named", k.Cfg.Now())
		k.World.Home.W.Unlock()
		if !ok {
			return errNotSaid("Tell me your name first; then I can know you by your phone.")
		}
		person, _ = toldAbout(map[string]any{"about": s.Value})
	}
	if !keep {
		k.unlinkAll(person, k.lastSaid(ctx))
		return nil
	}
	if err := k.linkHere(person, k.lastSaid(ctx)); err != nil {
		return errNotSaid("I cannot tell your phone apart from the others here just now: " + err.Error() + ".")
	}
	return nil
}

// errNotSaid is a refusal she says as it is (not a failure of hers).
type errNotSaid string

func (e errNotSaid) Error() string { return string(e) }

// AsksAs: the role the person here asks in now (the place's everybody, the owner where none is set, the trusted
// person recognised): who answers an open choice.
func (k *Core) AsksAs() string { return k.asksAs(Owner) }

// namesSomebody: whether the person's words name somebody: a way of saying who one is ("I'm", "my name", "call me",
// "this is"), or a word of the name written as a name is, with a capital (Pascal's harness, 2026-12-19: "Remember that
// the spare key is under the blue pot." was kept as "the person here now is the person who knows the spare key is
// under the blue pot", and her context then led each later "remember" to it). Its words said (saidAny) are not
// enough: a note says its own words too.
func namesSomebody(words, value string) bool {
	low := " " + strings.Join(strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(words, "’", "'")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	}), " ") + " "
	for _, p := range []string{" i'm ", " i am ", " im ", " my name ", " name is ", " call me ", " this is ", " it's ", " is called ", " named "} {
		if strings.Contains(low, p) {
			return true
		}
	}
	name := strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, w := range strings.FieldsFunc(words, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if r := []rune(w); unicode.IsUpper(r[0]) && slices.Contains(name, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

// saidAny: whether the person's words hold any word of value (of three letters or more; all of a shorter value).
func saidAny(words, value string) bool {
	split := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	said := split(words)
	vs := split(value)
	for _, v := range vs {
		if (len([]rune(v)) >= 3 || len(vs) == 1) && slices.Contains(said, v) {
			return true
		}
	}
	return false
}
