package core

// Nina's settings from her screens (the user, 2026-11-25: a Nina card in Home Assistant's full mode):
// the name she goes by, her persona (automatic, from her temperament, or one pinned), her temperament's
// tuning (the weights of temperament, hour and activity, how long a mood holds, the margin a new one
// needs). The panel's actions (dialogue.OnAction): name, persona, temperament; each is kept in the log
// (stream settings), applied again at the start, and told to her screens (the settings event).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	nlog "github.com/nina-ai-dev/nina-live/log"
	"github.com/nina-ai-dev/nina-live/persona"
)

type Settings struct {
	Name    string `json:"name"`    // "" Nina
	Persona string `json:"persona"` // "auto", or an artwork pinned
	// the temperament's tuning ("" / 0: as catalog/persona.yaml says)
	Weights   []float64 `json:"weights,omitempty"` // temperament, circadian, activity
	MinStay   string    `json:"min_stay,omitempty"`
	Advantage float64   `json:"advantage,omitempty"`
	// WhatsAppShow: the WhatsApp groups on her screen's card, by name (the first the card's own; nil:
	// her config's whatsapp.show; empty: none, saved with none ticked on the communication plugin's card, and kept so:
	// no omitempty, [] is not nil when read again)
	WhatsAppShow []string `json:"whatsapp_show"`
	// TaskModels: her tasks' models in order (provider/id, of her config's model and fallbacks; nil:
	// her config's chain)
	TaskModels []string `json:"task_models,omitempty"`
	// TaskThinking: how much her models think before answering (low, medium, high; "": her config's, else low)
	TaskThinking string `json:"task_thinking,omitempty"`
	// DND: do-not-disturb asked by the switch on her settings; DNDSpans: the times of day it is asked by itself
	// (core/dnd.go)
	DND      bool      `json:"dnd,omitempty"`
	DNDSpans []DNDSpan `json:"dnd_spans,omitempty"`
	// Still: her screens' face does not move while she is asleep (nil: her config's screen.still). A screen's own
	// setting, not her voice's: the user, 2026-12-08 (pero's Pi 4 runs hot; the screen saver blanks the rest)
	Still *bool `json:"still,omitempty"`
	// Greet: she greets whoever comes in after the place was empty, and may make one remark to somebody who stays
	// (core/greet.go); how far she goes is her mood's. nil: off, unless an installed plugin's day gives the times
	// (an older office plugin's arrivals)
	Greet *bool `json:"greet,omitempty"`
	// Attention: how much each kind of thing deserves to be before them, by how it was drawn ({"timer rang": 0.95});
	// over each plugin's weight (core/attention.go: w_attend)
	Attention map[string]float64 `json:"attention,omitempty"`
}

// stillArg reads the still action's argument: on or off, or "" for her config's.
func stillArg(arg string) (*bool, error) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "":
		return nil, nil
	case "on", "true", "1", "yes":
		on := true
		return &on, nil
	case "off", "false", "0", "no":
		off := false
		return &off, nil
	}
	return nil, fmt.Errorf("still: on, off, or empty for her config's (not %q)", arg)
}

// stillNow: her screens still while she sleeps? Her settings' choice, else her config's.
func (k *Core) stillNow(st Settings) bool {
	if st.Still != nil {
		return *st.Still
	}
	return k.Cfg.Still
}

// SetHere: who is here now, the name that wakes them (app/personas.go): the name her words and lines use.
func (k *Core) SetHere(f func() string) {
	k.mu.Lock()
	k.here = f
	k.mu.Unlock()
}

func (k *Core) wakeName() string {
	k.mu.Lock()
	here := k.here
	k.mu.Unlock()
	if here != nil {
		if n := here(); n != "" {
			return n
		}
	}
	if k.Cfg.WakeName != "" {
		return k.Cfg.WakeName
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.settings.Name != "" {
		return k.settings.Name
	}
	return "Nina"
}

// WhatsAppShows is her WhatsApp channel as her settings see it: the groups on her screen, its state,
// and linking from her screens (link, unlink, the groups read again).
type WhatsAppShows interface {
	SetShow([]string)
	Shown() []string
	Info() map[string]any
	StartLink(context.Context) error
	Unlink(context.Context) error
	RefreshGroups(context.Context)
}

// UseWhatsApp gives the core her WhatsApp channel (opened after it): the saved groups go to it.
func (k *Core) UseWhatsApp(w WhatsAppShows) {
	k.mu.Lock()
	k.WhatsApp = w
	st := k.settings
	k.mu.Unlock()
	if st.WhatsAppShow != nil {
		w.SetShow(st.WhatsAppShow)
	}
	k.settingsNow()
}

// WhatsAppChanged: her WhatsApp's device changed by itself (linked, its groups read), or a plugin's state did: her
// screens told. The changes that come while her settings are being drawn are one drawing after it, with the last of
// them in it: at her start every plugin changes several times at once.
func (k *Core) WhatsAppChanged() {
	k.redraw.Lock()
	if k.redrawing {
		k.redrawAgain = true
		k.redraw.Unlock()
		return
	}
	k.redrawing = true
	k.redraw.Unlock()
	k.settingsNow()
	if k.redrawnOnce() {
		go func() { // the changes since: not the caller's to wait for
			for more := true; more; more = k.redrawnOnce() {
				k.settingsNow()
			}
		}()
	}
}

// redrawnOnce: a drawing ended. True: changes came meanwhile, so one more is due.
func (k *Core) redrawnOnce() bool {
	k.redraw.Lock()
	defer k.redraw.Unlock()
	more := k.redrawAgain
	k.redrawAgain, k.redrawing = false, more
	return more
}

// Action is a panel action of Nina's own (false: not hers).
func (k *Core) Action(action, arg string) (bool, error) {
	if action == "task_models_refresh" { // the models her keys may use, read from their providers' lists: offered on her Settings
		if k.Tasks == nil {
			return true, fmt.Errorf("no task runner in her config")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := k.Tasks.Refresh(ctx)
		k.settingsNow()
		return true, err
	}
	switch action { // her WhatsApp's device: done, not kept as a setting
	case "whatsapp_link", "whatsapp_unlink", "whatsapp_refresh":
		k.mu.Lock()
		w := k.WhatsApp
		k.mu.Unlock()
		if w == nil {
			return true, fmt.Errorf("whatsapp: off (install the communication plugin from her Plugins card)")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		switch action {
		case "whatsapp_link":
			err = w.StartLink(ctx)
		case "whatsapp_unlink":
			err = w.Unlink(ctx)
		default:
			w.RefreshGroups(ctx)
		}
		k.settingsNow()
		return true, err
	}
	k.mu.Lock()
	st := k.settings
	k.mu.Unlock()
	switch action {
	case "name":
		st.Name = strings.TrimSpace(arg)
	case "persona", "look": // her look (an artwork pinned, or auto). "look" is its name on her Settings since
		// 2026-12-06: "persona" is also who is here (app/personas.go), which takes that action first
		st.Persona = strings.TrimSpace(arg)
	case "task_models": // "google/gemini-3.8-flash, openrouter/deepseek/deepseek-v4.1-flash"; "": her config's
		st.TaskModels = nil
		for _, m := range strings.Split(arg, ",") {
			if m = strings.TrimSpace(m); m != "" {
				st.TaskModels = append(st.TaskModels, m)
			}
		}
	case "task_thinking": // low, medium, high; "": her config's
		st.TaskThinking = strings.ToLower(strings.TrimSpace(arg))
		if k.Tasks != nil && st.TaskThinking != "" {
			if _, levels := k.Tasks.Thinking(); !slices.Contains(levels, st.TaskThinking) {
				return true, fmt.Errorf("thinking %q: one of %s", st.TaskThinking, strings.Join(levels, ", "))
			}
		}
	case "whatsapp_show": // "Office, Pero Theia"; "": none (not her config's: the person unticked them all)
		st.WhatsAppShow = []string{}
		for _, g := range strings.Split(arg, ",") {
			if g = strings.TrimSpace(g); g != "" {
				st.WhatsAppShow = append(st.WhatsAppShow, g)
			}
		}
	case "still": // her screens' face still while she sleeps: on, off, "" (her config's screen.still)
		v, err := stillArg(arg)
		if err != nil {
			return true, err
		}
		st.Still = v
	case "greet": // she greets whoever comes in, and may make a remark to somebody who stays: on, off, "" (off)
		v, err := stillArg(arg) // a switch's words, as still's
		if err != nil {
			return true, fmt.Errorf("greet: on, off, or empty for off (not %q)", arg)
		}
		st.Greet = v
	case "attention": // {"class draw": weight}: what deserves to be before them (core/attention.go); "": each plugin's
		m, err := attentionArg(arg)
		if err != nil {
			return true, err
		}
		st.Attention = m
	case "dnd_spans": // her do-not-disturb times: a JSON list of {name, from, to, days, off} (core/dnd.go)
		spans, err := dndSpans(arg)
		if err != nil {
			return true, err
		}
		st.DNDSpans = spans
	case "temperament":
		var t Settings
		if err := json.Unmarshal([]byte(arg), &t); err != nil {
			return true, fmt.Errorf("temperament: %w", err)
		}
		if len(t.Weights) != 0 && len(t.Weights) != 3 {
			return true, fmt.Errorf("temperament: three weights (temperament, circadian, activity)")
		}
		if t.MinStay != "" {
			if _, err := time.ParseDuration(t.MinStay); err != nil {
				return true, fmt.Errorf("temperament: min_stay: %w", err)
			}
		}
		st.Weights, st.MinStay, st.Advantage = t.Weights, t.MinStay, t.Advantage
	default:
		return false, nil
	}
	if err := k.applySettings(st); err != nil {
		return true, err
	}
	k.Log.Append(k.Cfg.Now(), "settings", "set", action, "", st, 1)
	if action == "dnd_spans" {
		return true, k.dndSync(true)
	}
	return true, nil
}

// applySettings puts the settings to work and tells her screens.
func (k *Core) applySettings(st Settings) error {
	prefs := st.Attention
	k.attendPrefs.Store(&prefs)
	if k.mood != nil {
		c := k.mood.C
		if st.Persona != "" && st.Persona != "auto" {
			mood := ""
			for m, d := range c.Moods {
				if d.Artwork == st.Persona {
					mood = m
				}
			}
			if mood == "" {
				return fmt.Errorf("persona: no %q (one of the moods' artworks, or auto)", st.Persona)
			}
			k.mood.Override(mood, time.Now().AddDate(100, 0, 0)) // pinned
		} else {
			k.mood.Override("", time.Now())
		}
		k.mood.Tune(func(c *persona.Config) {
			if k.base == nil { // the file's numbers, to go back to
				k.base = &Settings{Weights: []float64{c.Weights.Temperament, c.Weights.Circadian, c.Weights.Activity},
					MinStay: c.MinStay.String(), Advantage: c.Advantage}
			}
			w, ms, adv := st.Weights, st.MinStay, st.Advantage
			if len(w) != 3 {
				w = k.base.Weights
			}
			if ms == "" {
				ms = k.base.MinStay
			}
			if adv == 0 {
				adv = k.base.Advantage
			}
			c.Weights.Temperament, c.Weights.Circadian, c.Weights.Activity = w[0], w[1], w[2]
			c.MinStay, _ = time.ParseDuration(ms)
			c.Advantage = adv
		})
	}
	k.mu.Lock()
	k.settings = st
	k.moodAt = time.Time{} // her mood again at the next beat
	k.mu.Unlock()
	if k.WhatsApp != nil && st.WhatsAppShow != nil {
		k.WhatsApp.SetShow(st.WhatsAppShow)
	}
	if v := k.Voice(); v != nil {
		if st.Name != "" && !strings.EqualFold(st.Name, "nina") {
			v.Context("name", fmt.Sprintf("name: the people here call you %s now; answer to it and use it for yourself (the word that wakes you is still %q)", st.Name, k.wakeName()))
		} else {
			v.Context("name", "")
		}
	}
	var chainErr error
	if k.Tasks != nil { // last: a chain naming a model her config no longer has keeps the rest of her settings
		if chainErr = k.Tasks.SetChain(st.TaskModels); chainErr != nil {
			k.Tasks.SetChain(nil) // her config's chain
		}
		if err := k.Tasks.SetThinking(st.TaskThinking); err != nil { // a saved level no longer offered: her config's
			k.Tasks.SetThinking("")
			chainErr = errors.Join(chainErr, err)
		}
	}
	k.settingsNow()
	return chainErr
}

// settingsNow tells her screens the settings, with what they can choose from.
func (k *Core) settingsNow() {
	l, ok := k.Voice().(interface{ Log(string, map[string]any) })
	if !ok {
		return
	}
	k.mu.Lock()
	st := k.settings
	k.mu.Unlock()
	// greet: the switch as it stands (her mood's part is not the switch's)
	greet := st.Greet != nil && *st.Greet || st.Greet == nil && k.Cfg.GreetAfter > 0
	f := map[string]any{"name": st.Name, "persona": st.Persona, "dnd": k.dndView(), "still": k.stillNow(st), "greet": greet}
	if k.Tasks != nil {
		all, active := k.Tasks.Models()
		now, health := k.Tasks.Health()
		think, levels := k.Tasks.Thinking()
		f["task_models"] = map[string]any{"all": all, "active": active, "now": now, "health": health, "thinking": think, "levels": levels}
	}
	if k.WhatsApp != nil {
		f["whatsapp_show"] = k.WhatsApp.Shown()
		f["whatsapp"] = k.WhatsApp.Info()
	}
	if k.mood != nil {
		c := k.mood.C
		var arts []string
		for _, m := range c.MoodNames() {
			arts = append(arts, c.Moods[m].Artwork+":"+m)
		}
		f["personas"] = arts
		f["weights"] = []float64{c.Weights.Temperament, c.Weights.Circadian, c.Weights.Activity}
		f["min_stay"] = c.MinStay.String()
		f["advantage"] = c.Advantage
	}
	if k.SetupView != nil {
		f["setup"] = k.SetupView()
	}
	if k.MarketView != nil {
		if v := k.MarketView(); v != nil {
			f["market"] = v
		}
	}
	if k.PluginsView != nil {
		f["plugins"] = k.PluginsView()
	}
	if k.AccountView != nil {
		if a := k.AccountView(); a != "" {
			f["account"] = a
		}
	}
	if k.BackupsView != nil {
		f["backups"] = k.BackupsView()
	}
	l.Log("settings", f)
}

// SetupChanged: her guided setup changed (a step, a check): her screens told.
func (k *Core) SetupChanged() { k.settingsNow() }

// BackupsChanged: a backup made, or a restore asked for: her screens told.
func (k *Core) BackupsChanged() { k.settingsNow() }

// MarketChanged: a marketplace added or a plugin installed: her screens told.
func (k *Core) MarketChanged() { k.settingsNow() }

// loadSettings applies the last settings from the log (at the start).
func (k *Core) loadSettings(ctx context.Context) {
	var last *Settings
	k.Log.Read(ctx, 0, func(e nlog.Event) error {
		var st Settings
		if json.Unmarshal(e.Data, &st) == nil {
			last = &st
		}
		return nil
	}, "settings")
	if last != nil {
		k.applySettings(*last)
	} else {
		k.settingsNow()
	}
}
