package narration

// Where the narration runs, and the person's switch (the user, 2026-12-01): good narration needs a model of
// gpt-oss:20b's size, which only the host has (Ollama, about 13 GB of GPU memory); the tablet and the phone
// narrate through OpenRouter. The card's switch shows only when the chosen model is there (Ollama has it, or
// an OpenRouter key is set). Her settings choose: auto (local when the model is there, else OpenRouter),
// local, or openrouter, and each one's model. The choice and the switch are kept in her log (stream narration,
// kind settings) and applied again at her start.
//
// Through OpenRouter the trace leaves the device: the card and her settings say so. Each call then carries the
// rules that fired in the chain, not every script (13k tokens a call locally, where the model keeps them
// resident; 1-2k through OpenRouter, where every call is paid).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	Local      = "local"
	OpenRouter = "openrouter"
	Auto       = "auto"
	Google     = "google" // Gemma with the person's own Gemini key (google.go)
)

// Settings is the person's choice, from her settings (the panel's action "narration").
type Settings struct {
	On       bool   `json:"on"`
	Provider string `json:"provider"`               // local (default), openrouter, auto (local when there, else OpenRouter), google
	Local    string `json:"local_model,omitempty"`  // Ollama's model ("" the config's)
	Remote   string `json:"remote_model,omitempty"` // OpenRouter's ("" the config's)
}

// State is what her screens are told: what the person chose, and what is there.
type State struct {
	Settings
	Available      bool   `json:"available"`       // the chosen model is there: the switch shows
	Using          string `json:"using"`           // local, openrouter or google ("" none)
	Model          string `json:"model"`           // the model narrating ("" none)
	LocalThere     bool   `json:"local_there"`     // Ollama answers and has the local model
	RemoteThere    bool   `json:"remote_there"`    // an OpenRouter key is set
	LeavesDevice   bool   `json:"leaves_device"`   // the trace goes to OpenRouter or Google
	Why            string `json:"why,omitempty"`   // why it is not available
	DefaultLocal   string `json:"default_local"`   // the config's models
	DefaultRemote  string `json:"default_remote"`  //
	ResidentChars  int    `json:"resident_chars"`  // the local system prompt's size
	RemoteAllowed  bool   `json:"remote_allowed"`  // this device's config names OpenRouter (her settings may choose it)
	GoogleThere    bool   `json:"google_there"`    // a Gemini key is set
	GoogleAllowed  bool   `json:"google_allowed"`  // this device's config says google
	DefaultGoogle  string `json:"default_google"`  // the config's
	CheckedSeconds int    `json:"checked_seconds"` // how often the local model is looked for
}

func (n *Narrator) loadSettings(ctx context.Context) {
	s := Settings{Provider: n.Cfg.Provider, On: n.Cfg.On != nil && *n.Cfg.On} // off until the person switches it on
	if s.Provider == "" {
		s.Provider = Local // never OpenRouter unless this device's config names it
	}
	if e, ok, _ := n.Log.Latest(ctx, "narration", "settings"); ok {
		json.Unmarshal(e.Data, &s)
	}
	if !n.may(s.Provider) { // a choice kept from before, or a log copied from another device: not here
		if s.Provider = Local; n.googleAllowed() {
			// what this device's config says. Off: switched on for another provider (the phone's "auto" was OpenRouter's),
			// nobody has said yes to Google
			s.Provider, s.On = Google, false
		}
	}
	n.mu.Lock()
	n.set = s
	n.mu.Unlock()
}

// Action is the panel's action "narration": a JSON of Settings' fields; those given change.
func (n *Narrator) Action(arg string) error {
	var d map[string]json.RawMessage
	if err := json.Unmarshal([]byte(arg), &d); err != nil {
		return fmt.Errorf("narration: %w", err)
	}
	n.mu.Lock()
	s := n.set
	n.mu.Unlock()
	for k, v := range d {
		var err error
		switch k {
		case "on":
			err = json.Unmarshal(v, &s.On)
		case "provider":
			err = json.Unmarshal(v, &s.Provider)
			if s.Provider != Auto && s.Provider != Local && s.Provider != OpenRouter && s.Provider != Google {
				err = fmt.Errorf("provider: auto, local, openrouter or google")
			} else if !n.may(s.Provider) {
				err = fmt.Errorf("this device does not narrate through %s (its config does not name it)", s.Provider)
			}
		case "local_model":
			err = json.Unmarshal(v, &s.Local)
		case "remote_model":
			err = json.Unmarshal(v, &s.Remote)
		default:
			err = fmt.Errorf("unknown setting %q", k)
		}
		if err != nil {
			return fmt.Errorf("narration: %s: %w", k, err)
		}
	}
	n.mu.Lock()
	if n.call != nil && (!s.On || s.Provider != n.set.Provider) {
		n.call() // what is asked now is not wanted any more
	}
	n.set = s
	n.refused, n.refusedWhy = "", "" // the settings changed: Google may be asked again
	n.mu.Unlock()
	if n.Log != nil {
		n.Log.Append(float64(time.Now().UnixNano())/1e9, "narration", "settings", "", "", s, 1)
	}
	n.check(context.Background())
	return nil
}

// check looks for the models (Ollama's list; the key) and tells her screens what is there.
func (n *Narrator) check(ctx context.Context) {
	n.mu.Lock()
	s := n.set
	n.mu.Unlock()
	st := State{Settings: s, DefaultLocal: n.Cfg.Model, DefaultRemote: n.Cfg.RemoteModel, CheckedSeconds: 60, RemoteAllowed: n.remoteAllowed(),
		GoogleAllowed: n.googleAllowed(), DefaultGoogle: n.Cfg.GoogleModel}
	local := firstNonEmpty(s.Local, n.Cfg.Model)
	remote := firstNonEmpty(s.Remote, n.Cfg.RemoteModel)
	st.LocalThere = loopback(n.Cfg.URL) && n.ollamaHas(ctx, local)
	st.RemoteThere = n.remoteAllowed() && n.key != ""
	st.GoogleThere = n.googleAllowed() && n.googleKey() != ""
	switch {
	case s.Provider == Google && st.GoogleThere && n.refusal() != "":
		st.Why = n.refusal()
	case s.Provider == Google && st.GoogleThere:
		st.Available, st.Using, st.Model, st.LeavesDevice = true, Google, n.Cfg.GoogleModel, true
	case s.Provider == Google:
		st.Why = "no Gemini key yet"
	case (s.Provider == Local || s.Provider == Auto) && st.LocalThere:
		st.Available, st.Using, st.Model = true, Local, local
	case (s.Provider == OpenRouter || s.Provider == Auto) && st.RemoteThere:
		st.Available, st.Using, st.Model, st.LeavesDevice = true, OpenRouter, remote, true
	case s.Provider == Local && !loopback(n.Cfg.URL):
		st.Why = n.Cfg.URL + " is not this machine: the local model must be"
	case s.Provider == Local:
		st.Why = "the local model " + local + " is not on this device (Ollama)"
	case s.Provider == OpenRouter:
		st.Why = "no OpenRouter key in her config"
	case !n.remoteAllowed():
		st.Why = "the local model " + local + " is not on this device (Ollama)"
	default:
		st.Why = "neither the local model " + local + " (Ollama) nor an OpenRouter key is on this device"
	}
	if st.Using == Local {
		st.ResidentChars = len(n.systemPrompt())
	}
	n.mu.Lock()
	changed := n.state.Using != st.Using || n.state.Model != st.Model
	n.state = st
	n.mu.Unlock()
	if changed && st.Using == Local {
		go n.warm(context.Background())
	}
	n.emitState()
}

func (n *Narrator) active() (State, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.state, n.state.Available && n.set.On
}

// Status is her screens' copy of the narration's state (the card's switch, her settings).
func (n *Narrator) Status() State {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.state
}

func (n *Narrator) emitState() {
	if n.Emit == nil {
		return
	}
	n.mu.Lock()
	hist := append([]Told(nil), n.history...)
	st := n.state
	n.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"state": st, "history": hist, "model": st.Model, "resident_chars": st.ResidentChars})
	var m map[string]any
	json.Unmarshal(b, &m)
	n.Emit("narration", m)
}

// ollamaHas: Ollama answers and lists the model (a name without a tag is :latest).
func (n *Narrator) ollamaHas(ctx context.Context, model string) bool {
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(c, "GET", strings.TrimRight(n.Cfg.URL, "/")+"/api/tags", nil)
	resp, err := n.HTTP.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var tags struct {
		Models []struct{ Name string } `json:"models"`
	}
	if json.NewDecoder(resp.Body).Decode(&tags) != nil {
		return false
	}
	if !strings.Contains(model, ":") {
		model += ":latest"
	}
	for _, m := range tags.Models {
		if m.Name == model {
			return true
		}
	}
	return false
}

// speakRemote is one chat completion on OpenRouter: the instructions as the system message, the chain and the
// rules that fired as the user's (every script would be 13k tokens a call, each one paid).
func (n *Narrator) speakRemote(ctx context.Context, model, system, user string) (string, error) {
	body, _ := json.Marshal(map[string]any{"model": model, "max_tokens": 2000, "temperature": 0.2,
		"reasoning": map[string]any{"effort": "low"},
		"messages":  []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": user}}})
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(n.Cfg.RemoteURL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		n.diagnostic("openrouter request", err.Error())
		return "", fmt.Errorf("openrouter: the model did not answer")
	}
	req.Header.Set("Authorization", "Bearer "+n.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.HTTP.Do(req)
	if err != nil {
		n.diagnostic("openrouter request", err.Error())
		return "", fmt.Errorf("openrouter: the model did not answer")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		n.diagnostic("openrouter response", err.Error())
		return "", fmt.Errorf("openrouter: the answer could not be read")
	}
	if resp.StatusCode != 200 {
		n.diagnostic("openrouter HTTP", resp.Status+": "+string(b))
		return "", fmt.Errorf("openrouter: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(b, &out); err != nil || len(out.Choices) == 0 {
		n.diagnostic("openrouter response", string(b))
		return "", fmt.Errorf("openrouter: no answer in what it sent")
	}
	if fr := out.Choices[0].FinishReason; fr != "" && fr != "stop" { // a cut answer (length…) is not told as whole
		n.diagnostic("openrouter finish reason", fr)
		return "", fmt.Errorf("openrouter: the answer did not finish")
	}
	return out.Choices[0].Message.Content, nil
}

// googleAllowed: this device's own config says google.
func (n *Narrator) googleAllowed() bool { return n.Cfg.Provider == Google }

// may: the provider is one this device's config lets her settings choose.
func (n *Narrator) may(provider string) bool {
	switch provider {
	case Local:
		return true
	case Google:
		return n.googleAllowed()
	}
	return n.remoteAllowed()
}

// remoteAllowed: this device's own config names OpenRouter (provider auto or openrouter: the tablet's, the
// phone's). Nothing else does, not her settings: a config that names nothing is local only.
func (n *Narrator) remoteAllowed() bool {
	return n.Cfg.Provider == Auto || n.Cfg.Provider == OpenRouter
}
