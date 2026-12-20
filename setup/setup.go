// Package setup is Nina's guided setup (the user, 2026-11-28): her keys, her Google account and her
// channels, added from her settings page one integration at a time, the way Home Assistant adds
// integrations, so a long setup is a few short ones. No coding agent drives a browser for the person:
// Nina guides them herself, in a loop over each integration's steps:
//
//   - the step's page opens in a new tab (where the person does it: Google Cloud's console, AI Studio, …);
//   - Nina says what to do there, word for word (her narration goes on while the person is in the other
//     tab); the screen shows only the step's short line, the narration in full when asked;
//   - the step's check proves it was done (the key answers, the sign-in gives the scopes, the device is
//     linked) before the next step; a failed check says why and what to try;
//   - no step is skipped (the maintainer, 2026-12-05): within a guide there is Back, Check and Next; a failed
//     check is tried again, and an integration not wanted is closed (it stays incomplete, the others go on).
//
// What a machine already has is found first: a key that is set and answers needs nothing but its check.
// A new key is checked before it is written, and the file it replaces is kept beside it (.prev): a key
// already allocated is never removed. Nothing secret reaches her screens or her log: only whether a key is
// set, and what its check found.
package setup

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Result is what a check found.
type Result struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"` // what was found (never a secret)
	Hint   string `json:"hint,omitempty"`   // what to do about it (said when it fails)
	Say    string `json:"-"`                // what she says of it, when the detail is too technical to read out
	// Parts: what each part answers (her Google services each, her keys): ready, not ready yet, refused
	Parts []Part `json:"parts,omitempty"`
	// Open, OpenTitle: a page where the person does what Hint asks (shown as a button with the result, opened in their
	// browser); Retry: the words of Check for it ("I accepted, go on"). Only with a failure the person fixes there.
	Open      string `json:"open,omitempty"`
	OpenTitle string `json:"open_title,omitempty"`
	Retry     string `json:"retry,omitempty"`
}

// Step is one thing the person does.
type Step struct {
	ID    string
	Title string
	Text  string // the screen's line
	Say   string // her narration, said word for word (the screen shows it when asked)
	URL   string // the page for it, opened in a new tab
	// Input is what the person gives here: "" (nothing: the check alone, or "done" when Check is nil),
	// "secret" (a key, pasted), "client" (an OAuth client's JSON, pasted, or a file found chosen),
	// "signin" (a sign-in, started here), "whatsapp" (her device linked by its QR), "text" (a value typed, not
	// secret: her place for the weather)
	Input string
	// Restart: what Save keeps is read only at her start (her Gemini and OpenRouter keys): she restarts once its
	// integration is finished. Every other value is used at once, no restart (the user, 2026-12-09: "one restart
	// when we introduce API key is must. But the rest seems redundant")
	Restart bool
	// Placeholder: the text input's example (Input "text")
	Placeholder string
	// Check proves the step (value: what the person gave; "" checks what is there now); nil: the person
	// says it is done
	Check func(ctx context.Context, s *Setup, value string) Result
	// Save keeps the value (a key's file), after its check passed
	Save func(s *Setup, value string) error
	// Shortcut: the words of a button that completes the integration here (the project made already:
	// the rest of its steps are for making one)
	Shortcut string
	// When: the step applies (nil: always): a step for what the person did not choose is passed by
	When func(s *Setup) bool
	// Page: the step's page made from the person's choices (nil: URL)
	Page func(s *Setup) string
	// Extra: what the step adds to the current step's view (the OAuth clients found, the sign-in's page),
	// called with the setup's lock held: it must not call back into the setup
	Extra func(s *Setup, a map[string]any)
}

// Integration is one thing added: a key, an account, a channel.
type Integration struct {
	ID, Title string
	Why       string   // what she does with it
	Needs     []string // the integrations it builds on (Google's project before its keys)
	Optional  bool
	Hidden    bool // not on her settings page (kept for a machine's own setup: the page shows Google and WhatsApp)
	Steps     []Step
	// Status: set and working now (nil: by its last step's check)
	Status func(ctx context.Context, s *Setup) Result
	// Act: the integration's own verbs (setup_VERB arg): handled false leaves them to the engine and the others.
	// An integration from a plugin brings its own (Google's: services, signout, signin)
	Act func(ctx context.Context, s *Setup, verb, arg string) (handled bool, err error)
	// View: what the integration adds to the setup's view (Google's: google_services, google), called with the
	// setup's lock held: it must not call back into the setup
	View func(s *Setup, v map[string]any)
	// Close: the guide closed (a sign-in server stopped)
	Close func(s *Setup)
	// Forget: what the integration was given taken away (her key's file, kept as .prev), for setup_forget; nil: it
	// cannot be (Google's has its own: signout)
	Forget func(s *Setup) error
}

// WhatsApp is her WhatsApp channel as the setup sees it.
type WhatsApp interface {
	Linked() bool
	StartLink(ctx context.Context) error
}

// Setup is the guided setup of one machine.
type Setup struct {
	P    Paths
	E    Endpoints
	HTTP *http.Client
	// Say: her narration, word for word (the app: to her screens, said by the page's browser speech; nil: none)
	Say func(text string)
	// Changed: the setup's view changed (her screens told: the settings event)
	Changed func()
	// WhatsApp: her channel (nil, or a nil result: not enabled in her config)
	WhatsApp func() WhatsApp
	// Restart: her process ended to start again (systemd's Restart), for the keys she reads at the start
	Restart func()
	// Log: what was done, for her log (no secrets)
	Log func(kind string, data map[string]any)
	// Sleep, Waits: how a step that depends on what Google just made waits before it tries again (settle.go; nil:
	// Sleep, Settle): a test's instant clock
	Sleep Sleeper
	Waits []time.Duration

	List []Integration
	// Only: she started without her keys (her setup mode): her screens open her setup's page at their start
	Only bool

	mu      sync.Mutex
	status  map[string]Result
	at      *session
	narrate bool
	restart bool // a key written: she reads it at her next start
	// restarting: she restarts by herself, her integration finished with something her start reads (PROTOTYPE
	// s-5621d2ba; the maintainer, 2026-12-05: no Restart button on her setup's card): her screens wait for her
	restarting bool
	said       map[string]bool // integrations done by the person's word (their steps have no check: a project made)
}

type session struct {
	ID     string
	Step   int
	Result *Result // the current step's last check
	Done   bool    // the integration's steps all passed (no step is skipped: the maintainer, 2026-12-05)
}

// New is the setup for these paths, with the integrations Nina knows.
func New(p Paths) *Setup {
	s := &Setup{P: p, E: Google(), HTTP: &http.Client{Timeout: 15 * time.Second},
		status: map[string]Result{}, narrate: true, said: map[string]bool{}}
	s.List = Integrations()
	return s
}

func (s *Setup) find(id string) (*Integration, bool) {
	for i := range s.List {
		if s.List[i].ID == id {
			return &s.List[i], true
		}
	}
	return nil, false
}

// Action is a panel action of the setup's (false: not the setup's).
func (s *Setup) Action(action, arg string) (bool, error) {
	if !strings.HasPrefix(action, "setup_") {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := s.act(ctx, strings.TrimPrefix(action, "setup_"), arg)
	s.changed()
	return true, err
}

func (s *Setup) act(ctx context.Context, verb, arg string) error {
	switch verb {
	case "status": // every integration checked again (what the machine has), and what can be put right, put right
		s.Refresh(WithAsked(ctx))
		return nil
	case "add": // an integration's guide, from its first step
		in, ok := s.find(strings.TrimSpace(arg))
		if !ok {
			return fmt.Errorf("setup: no integration %q", arg)
		}
		s.mu.Lock()
		s.at = &session{ID: in.ID}
		s.mu.Unlock()
		s.log("setup", map[string]any{"verb": "add", "integration": in.ID})
		s.enter(ctx)
		return nil
	case "narrate": // her narration on or off ("" toggles)
		s.mu.Lock()
		switch arg {
		case "on":
			s.narrate = true
		case "off":
			s.narrate = false
		default:
			s.narrate = !s.narrate
		}
		s.mu.Unlock()
		return nil
	case "close": // the guide closed, done or not (what was done is kept)
		s.mu.Lock()
		s.at = nil
		s.mu.Unlock()
		for i := range s.List {
			if c := s.List[i].Close; c != nil {
				c(s)
			}
		}
		return nil
	case "forget": // what an integration was given taken away (her key: the maintainer, 2026-12-07: "unsubscribe"); she
		// reads her keys at her start, so she restarts (into her setup mode, without her Gemini key)
		in, ok := s.find(strings.TrimSpace(arg))
		if !ok || in.Forget == nil {
			return fmt.Errorf("setup: nothing to forget for %q", arg)
		}
		if err := in.Forget(s); err != nil {
			return err
		}
		s.log("setup", map[string]any{"verb": "forget", "integration": in.ID})
		s.mu.Lock()
		s.status[in.ID] = Result{Detail: "removed"}
		s.restart = true
		s.restarting = s.Restart != nil
		s.mu.Unlock()
		if s.Restart != nil {
			go func() { time.Sleep(RestartAfter); s.Restart() }()
		}
		return nil
	case "restart":
		s.mu.Lock()
		need := s.restart
		s.mu.Unlock()
		if !need {
			return errors.New("setup: nothing to restart for")
		}
		if s.Restart == nil {
			return errors.New("setup: she cannot restart herself here; restart her service")
		}
		s.log("setup", map[string]any{"verb": "restart"})
		go func() { time.Sleep(time.Second); s.Restart() }()
		return nil
	}
	for i := range s.List { // an integration's own verbs (Google's services, signout, signin)
		if a := s.List[i].Act; a != nil {
			if ok, err := a(ctx, s, verb, arg); ok {
				return err
			}
		}
	}
	in, st, n, err := s.current()
	if err != nil {
		return err
	}
	switch verb {
	case "say": // the step's narration again
		s.say(in.Steps[n].Say)
	case "value": // what the person gives (a key, a client's JSON): checked, then kept
		return s.value(ctx, in, n, arg)
	case "check": // the step's check, with what is there now
		s.check(ctx, in, n, "")
	case "done": // the person says it is done (a step without a check), or the shortcut
		step := in.Steps[n]
		if step.Check != nil && step.Shortcut == "" {
			if r := s.check(ctx, in, n, ""); !r.OK {
				return fmt.Errorf("not yet: %s", r.Detail)
			}
		}
		if step.Shortcut != "" {
			s.finish(ctx, in, "shortcut")
			return nil
		}
		s.next(ctx, in)
	case "next": // on, once the step's check passed (a step without one: the person's word)
		s.mu.Lock()
		r := st.Result
		s.mu.Unlock()
		if in.Steps[n].Check != nil && (r == nil || !r.OK) {
			return errors.New("not yet: check it first")
		}
		s.next(ctx, in)
	case "back":
		s.mu.Lock()
		for st.Step > 0 {
			st.Step--
			if w := in.Steps[st.Step].When; w == nil || w(s) {
				break
			}
		}
		st.Result = nil
		s.mu.Unlock()
		s.enter(ctx)
	case "link": // her WhatsApp device: the QR on her screens
		w := s.whatsApp()
		if w == nil {
			return errors.New("whatsapp: off (install the communication plugin from her Plugins card)")
		}
		return w.StartLink(ctx)
	default:
		return fmt.Errorf("setup: no action %q", verb)
	}
	return nil
}

func (s *Setup) current() (*Integration, *session, int, error) {
	s.mu.Lock()
	st := s.at
	s.mu.Unlock()
	if st == nil {
		return nil, nil, 0, errors.New("setup: no integration being added")
	}
	in, _ := s.find(st.ID)
	if st.Done || st.Step >= len(in.Steps) {
		return nil, nil, 0, errors.New("setup: " + in.Title + " is done; close it or add another")
	}
	return in, st, st.Step, nil
}

// enter: the current step begun: said, and checked when it has nothing to give (what is there may
// already pass: the sunny day, a key the machine has)
func (s *Setup) enter(ctx context.Context) {
	in, _, n, err := s.current()
	if err != nil {
		return
	}
	step := in.Steps[n]
	if step.When != nil && !step.When(s) { // not for what the person chose: on to the next
		s.next(ctx, in)
		return
	}
	if step.Check != nil && step.Input != "signin" {
		// what is there checked first: when it works, that is what she says (the sunny day), not how to make it
		if r := s.check(ctx, in, n, ""); r.OK {
			next := "Press Next to keep it."
			if step.Input == "secret" || step.Input == "client" {
				next = "Press Next to keep it, or paste a new one to replace it."
			} else if step.Input == "text" {
				next = "Press Next to keep it, or type a new one to replace it."
			}
			said := r.Say
			if said == "" {
				said = sentence(r.Detail)
			}
			if strings.Contains(said, "press Next") { // the check says what to do first (claudia's test: a redirect to add)
				next = ""
			}
			s.say(strings.TrimSpace(said + " " + next))
			return
		}
	}
	s.say(step.Say)
}

// sentence: a check's detail said as a sentence
func sentence(d string) string {
	d = strings.TrimSpace(d)
	if d == "" {
		return ""
	}
	return strings.ToUpper(d[:1]) + d[1:] + "."
}

func (s *Setup) check(ctx context.Context, in *Integration, n int, value string) Result {
	step := in.Steps[n]
	r := Result{OK: true}
	if step.Check != nil {
		r = step.Check(ctx, s, value)
	}
	s.mu.Lock()
	if s.at != nil && s.at.ID == in.ID && s.at.Step == n {
		s.at.Result = &r
	}
	s.mu.Unlock()
	s.log("setup", map[string]any{"verb": "check", "integration": in.ID, "step": step.ID, "ok": r.OK, "detail": r.Detail})
	return r
}

func (s *Setup) value(ctx context.Context, in *Integration, n int, v string) error {
	step := in.Steps[n]
	v = strings.TrimSpace(v)
	if step.Input != "secret" && step.Input != "client" && step.Input != "text" {
		return fmt.Errorf("setup: %s takes nothing to paste", step.Title)
	}
	if v == "" {
		return errors.New("setup: nothing given")
	}
	r := s.check(ctx, in, n, v)
	if !r.OK {
		if r.Hint != "" {
			s.say(r.Hint)
		}
		return nil // the result is on her screen
	}
	if step.Save != nil {
		if err := step.Save(s, v); err != nil {
			r = Result{Detail: "it works, but it could not be kept: " + err.Error()}
			s.mu.Lock()
			s.at.Result = &r
			s.mu.Unlock()
			return err
		}
		if step.Restart { // read at her start only (her API keys)
			s.mu.Lock()
			s.restart = true
			s.mu.Unlock()
		}
		s.log("setup", map[string]any{"verb": "saved", "integration": in.ID, "step": step.ID})
	}
	return nil
}

func (s *Setup) next(ctx context.Context, in *Integration) {
	s.mu.Lock()
	st := s.at
	st.Step++
	st.Result = nil
	last := st.Step >= len(in.Steps)
	s.mu.Unlock()
	if last {
		s.finish(ctx, in, "steps")
		return
	}
	s.enter(ctx)
}

func (s *Setup) finish(ctx context.Context, in *Integration, how string) {
	s.mu.Lock()
	if manual(in) { // nothing to check: the person's word
		s.said[in.ID] = true
	}
	s.mu.Unlock()
	r := s.statusOf(ctx, in)
	s.mu.Lock()
	s.at.Done = true
	s.status[in.ID] = r
	restart := s.restart
	s.mu.Unlock()
	s.log("setup", map[string]any{"verb": "finished", "integration": in.ID, "how": how, "ok": r.OK})
	if restart && s.Restart != nil { // what her start reads was written: she restarts at once, no button
		s.mu.Lock()
		s.restarting = true
		s.mu.Unlock()
		switch {
		case r.OK:
			s.say(in.Title + " is set. I restart now with it; I am back in a few seconds.")
		default:
			s.say(in.Title + " is not complete yet: " + r.Detail + ". I restart now with what is kept; I am back in a few seconds.")
		}
		s.log("setup", map[string]any{"verb": "restart", "integration": in.ID, "how": "finished"})
		go func() { time.Sleep(RestartAfter); s.Restart() }()
		return
	}
	switch {
	case r.OK && restart:
		s.say(in.Title + " is set. I use it from my next start: restart me when you are ready.")
	case r.OK:
		s.say(in.Title + " is set and works.")
	default:
		s.say(in.Title + " does not work yet: " + r.Detail)
	}
}

// manual: no step of in has a check
func manual(in *Integration) bool {
	for _, st := range in.Steps {
		if st.Check != nil {
			return false
		}
	}
	return true
}

func (s *Setup) declared(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.said[id]
}

// statusOf: an integration set and working (its Status, or its steps' checks of what is there)
func (s *Setup) statusOf(ctx context.Context, in *Integration) Result {
	if in.Status != nil {
		return in.Status(ctx, s)
	}
	for i := len(in.Steps) - 1; i >= 0; i-- {
		if c := in.Steps[i].Check; c != nil {
			return c(ctx, s, "")
		}
	}
	return Result{Detail: "nothing to check"}
}

// Refresh checks every integration (at the start, and when the settings page asks).
// askedKey: a check the person asked for (her setup's "Check all again").
type askedKey struct{}

// WithAsked: ctx of a check the person asked for: an integration's status may then put right what it can (turn on
// what is off, make what is missing), never on a check of her own (her start, after a step).
func WithAsked(ctx context.Context) context.Context { return context.WithValue(ctx, askedKey{}, true) }

// Asked: the check is one the person asked for (WithAsked).
func Asked(ctx context.Context) bool { v, _ := ctx.Value(askedKey{}).(bool); return v }

// CheckLimit: how long one integration's check may take in all (the maintainer, 2026-12-20: "20 seconds limit, it's
// reasonable"): its keys' retries (Settle: 10 s of waits) and its services, checked side by side, fit in it.
var CheckLimit = 20 * time.Second

func (s *Setup) Refresh(ctx context.Context) {
	var wg sync.WaitGroup
	out := make([]Result, len(s.List))
	for i := range s.List {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, cancel := context.WithTimeout(ctx, CheckLimit)
			defer cancel()
			out[i] = s.statusOf(c, &s.List[i])
		}(i)
	}
	wg.Wait()
	s.mu.Lock()
	for i := range s.List {
		s.status[s.List[i].ID] = out[i]
	}
	s.mu.Unlock()
}

func (s *Setup) say(text string) {
	s.mu.Lock()
	on := s.narrate
	s.mu.Unlock()
	if text = strings.TrimSpace(text); text != "" && on && s.Say != nil {
		s.Say(text)
	}
}

func (s *Setup) changed() {
	if s.Changed != nil {
		s.Changed()
	}
}

func (s *Setup) log(kind string, data map[string]any) {
	if s.Log != nil {
		s.Log(kind, data)
	}
}

func (s *Setup) whatsApp() WhatsApp {
	if s.WhatsApp == nil {
		return nil
	}
	return s.WhatsApp()
}

// View is the setup as her screens show it (the settings event's setup): no secret in it.
func (s *Setup) View() map[string]any {
	ahead := s.pagesAhead() // before the lock: a step's When may ask the setup itself
	s.mu.Lock()
	defer s.mu.Unlock()
	var list []map[string]any
	keys := s.KeysGuide()
	for _, in := range s.List {
		if in.Hidden && in.ID != keys { // her keys' guide is always there: to run again, or to take her key away
			continue
		}
		pages := ahead[in.ID]
		e := map[string]any{"id": in.ID, "title": in.Title, "why": in.Why, "optional": in.Optional, "steps": len(in.Steps), "pages": pages}
		if in.Forget != nil {
			e["forget"] = true
		}
		if len(in.Needs) > 0 {
			e["needs"] = in.Needs
		}
		if r, ok := s.status[in.ID]; ok {
			e["status"] = r
		}
		list = append(list, e)
	}
	v := map[string]any{"integrations": list, "narrate": s.narrate, "restart": s.restart, "restarting": s.restarting, "keys": keys, "only": s.Only}
	for i := range s.List {
		if f := s.List[i].View; f != nil {
			f(s, v)
		}
	}
	if st := s.at; st != nil {
		in, _ := s.find(st.ID)
		a := map[string]any{"integration": in.ID, "title": in.Title, "step": st.Step, "of": len(in.Steps), "done": st.Done}
		if st.Done {
			a["status"] = s.status[in.ID]
		} else if st.Step < len(in.Steps) {
			step := in.Steps[st.Step]
			a["current"] = map[string]any{"id": step.ID, "title": step.Title, "text": step.Text, "say": step.Say,
				"url": s.page(step), "input": step.Input, "shortcut": step.Shortcut, "manual": step.Check == nil}
			if step.Placeholder != "" {
				a["current"].(map[string]any)["placeholder"] = step.Placeholder
			}
			if st.Result != nil {
				a["result"] = *st.Result
			}
			if step.Extra != nil {
				step.Extra(s, a)
			}
		}
		v["active"] = a
	}
	return v
}

// page: a step's page (made from the person's choices, or its URL); the caller may hold s.mu
// pagesAhead: per integration, each step's page as her screen opens it with the click that goes there: the page of
// the first step from there on that applies (When), since the engine passes over the others. A step that does not
// apply must not open its page: Google's personal setup opened after Nina's own sign-in, which makes it needless.
func (s *Setup) pagesAhead() map[string][]string {
	out := map[string][]string{}
	keys := s.KeysGuide()
	for _, in := range s.List {
		if in.Hidden && in.ID != keys {
			continue
		}
		pages := make([]string, len(in.Steps))
		next := ""
		for i := len(in.Steps) - 1; i >= 0; i-- {
			st := in.Steps[i]
			if st.When == nil || st.When(s) {
				next = s.page(st)
			}
			pages[i] = next
		}
		out[in.ID] = pages
	}
	return out
}

func (s *Setup) page(st Step) string {
	if st.Page != nil {
		return st.Page(s)
	}
	return st.URL
}

// The engine's helpers for an integration's own code (a plugin's: its Act, its checks, its sign-in).

// Narrate says text, when her narration is on.
func (s *Setup) Narrate(text string) { s.say(text) }

// Notify tells her screens the setup's view changed.
func (s *Setup) Notify() { s.changed() }

// Record puts what was done in her log (no secrets).
func (s *Setup) Record(kind string, data map[string]any) { s.log(kind, data) }

// SetStatus sets an integration's status (a sign-out: not working until signed in again).
func (s *Setup) SetStatus(id string, r Result) {
	s.mu.Lock()
	s.status[id] = r
	s.mu.Unlock()
}

// RestartAfter: her words said and her screens told before she restarts by herself (a finished integration).
var RestartAfter = 4 * time.Second

// WantRestart: something written she reads at her start (a key, a sign-in): she restarts once its integration is
// finished (Restart offered where she cannot).
func (s *Setup) WantRestart() {
	s.mu.Lock()
	s.restart = true
	s.mu.Unlock()
}

// StepResult puts r on the current step when its input is input (a sign-in's outcome, come back later).
func (s *Setup) StepResult(input string, r Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.at; st != nil {
		if in, ok := s.find(st.ID); ok && st.Step < len(in.Steps) && in.Steps[st.Step].Input == input {
			st.Result = &r
		}
	}
}

// Current is the integration being added and its current step's index (ok false: none).
func (s *Setup) Current() (in *Integration, step int, ok bool) {
	in, _, n, err := s.current()
	return in, n, err == nil
}

// Recheck checks the current step again when its input is input (the person's choice changed what it needs).
func (s *Setup) Recheck(ctx context.Context, input string) {
	if in, _, n, err := s.current(); err == nil && in.Steps[n].Input == input {
		s.check(ctx, in, n, "")
	}
}

// Declared: the person said the integration is done (its steps have no check).
func (s *Setup) Declared(id string) bool { return s.declared(id) }

// KeysGuide is the integration that gives her her Gemini keys: Google's (a plugin's: a sign-in, and her keys made in
// the person's own projects) where it is in her list, else her own Gemini key's (pasted from AI Studio). Her setup
// mode opens it at her start (PROTOTYPE s-5621d2ba).
func (s *Setup) KeysGuide() string {
	if _, ok := s.find("google"); ok {
		return "google"
	}
	return "gemini"
}
