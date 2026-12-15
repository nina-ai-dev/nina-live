package narration

// Narration through Google: Gemma with the person's own Gemini key, on the free tier (the user, 2026-12-01: no paid
// subscription; a person decides about billing later). Only what Remote lets out goes there; on the free tier Google
// may use it to improve its products, and her screens say that it leaves the device.
//
// Measured before it was chosen (2026-12-01, one evening, one key): 34 of 57 recorded calls were a 5xx, 6 of 29 cases
// were never answered, and 9 of 23 answers took over 10 s. So a call that fails is made again after a pause, and a
// chain with no answer at all is told as its own rows. The calls themselves are not slowed or limited here (the user,
// 2026-12-01: "add pause on retry on narration, but don't throttle narration from application side"): the limits are
// Google's, and what comes while a call is made or a pause lasts is told together, as with any provider.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-live/tasks"
)

var (
	googleTimeout = 60 * time.Second                                  // one try
	googlePauses  = []time.Duration{2 * time.Second, 5 * time.Second} // before the second try and the third, unless a 429 says how long
	googleWaitMax = time.Minute                                       // a 429 that says longer is not waited out for a chain
)

// googleKey is the person's Gemini key as its file has it now ("" none): one saved later works with no restart.
func (n *Narrator) googleKey() string {
	if n.Cfg.GoogleKey == "" {
		return ""
	}
	k, err := tasks.Key("google", n.Cfg.GoogleKey)
	if err != nil {
		return ""
	}
	return k
}

// refusal is why Google is not asked now ("" it may be): it refused this key, or the request. Another key, or the
// settings changed, and it is asked again.
func (n *Narrator) refusal() string {
	key := n.googleKey()
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.refused == "" || n.refused != key {
		return ""
	}
	return n.refusedWhy
}

// speakGoogle asks, and after a failure that may pass (a 5xx, a 429, a dropped line) pauses and asks again. sent:
// something left the device.
func (n *Narrator) speakGoogle(ctx context.Context, model, system, user string) (text string, sent bool, err error) {
	for try := 0; ; try++ {
		var s, again bool
		var wait time.Duration
		text, s, again, wait, err = n.askGoogle(ctx, model, system, user)
		sent = sent || s
		if err == nil || !again || try == len(googlePauses) || wait > googleWaitMax {
			return text, sent, err
		}
		t := time.NewTimer(max(wait, googlePauses[try]))
		select {
		case <-ctx.Done(): // narration switched off, or Nina stops
			t.Stop()
			return "", sent, errEnded
		case <-t.C:
		}
	}
}

var errEnded = errors.New("google: the call was ended")

// askGoogle is one generateContent call. again: it failed in a way that may pass, and wait is how long Google says
// that takes (0: it does not say). The key goes only in its header, and is taken out of an error's words; nothing of
// an error's body is kept.
func (n *Narrator) askGoogle(ctx context.Context, model, system, user string) (text string, sent, again bool, wait time.Duration, err error) {
	key := n.googleKey()
	if key == "" {
		return "", false, false, 0, errors.New("google: no Gemini key")
	}
	if n.refusal() != "" {
		return "", false, false, 0, errors.New("google: not asked: it refused the key or the request")
	}
	if !safeForKey(n.Cfg.GoogleURL) {
		return "", false, false, 0, errors.New("google: not asked: its address must be https")
	}
	part := func(s string) []map[string]string { return []map[string]string{{"text": s}} }
	body, _ := json.Marshal(map[string]any{
		"systemInstruction": map[string]any{"parts": part(system)},
		"contents":          []map[string]any{{"role": "user", "parts": part(user)}},
		"generationConfig": map[string]any{"temperature": 0.2, "maxOutputTokens": 512,
			"thinkingConfig": map[string]any{"thinkingLevel": "minimal"}},
	})
	c, cancel := context.WithTimeout(ctx, googleTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(c, "POST", strings.TrimRight(n.Cfg.GoogleURL, "/")+"/models/"+model+":generateContent", bytes.NewReader(body))
	if err != nil {
		n.diagnostic("google request", err.Error())
		return "", false, false, 0, errors.New("google: its address is not one")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", key)
	client := *n.HTTP // a copy: never a redirect, on any host. Go would send the key's header on to another one
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	var b []byte
	if err == nil {
		defer resp.Body.Close()
		b, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	}
	if err != nil && ctx.Err() == nil {
		n.diagnostic("google request", err.Error())
	} else if err == nil && resp.StatusCode != http.StatusOK {
		n.diagnostic("google HTTP", resp.Status+": "+string(b))
	}
	switch {
	case ctx.Err() != nil: // switched off, or Nina stops: nothing is wrong with Google
		return "", true, false, 0, errEnded
	case err != nil && c.Err() != nil:
		return "", true, false, 0, fmt.Errorf("google: no answer in %v", googleTimeout) // it has been waited for already
	case err != nil:
		return "", true, true, 0, errors.New("google: the model did not answer")
	case resp.StatusCode == http.StatusTooManyRequests:
		return "", true, true, retryDelay(b), fmt.Errorf("google: HTTP %d", resp.StatusCode)
	case resp.StatusCode/100 == 3:
		return "", true, false, 0, fmt.Errorf("google: a redirect (%d), not followed", resp.StatusCode)
	case resp.StatusCode == http.StatusRequestTimeout:
		return "", true, true, 0, fmt.Errorf("google: HTTP %d", resp.StatusCode)
	case !slices.Contains([]int{400, 401, 403, 404}, resp.StatusCode) && resp.StatusCode/100 == 4: // this request's (413: too big)
		return "", true, false, 0, fmt.Errorf("google: HTTP %d", resp.StatusCode)
	case resp.StatusCode/100 == 4: // the key's, or the model's: every request would end so
		n.mu.Lock()
		n.refused, n.refusedWhy = key, fmt.Sprintf("Google refused it (HTTP %d): check the Gemini key, then save these settings again", resp.StatusCode)
		n.mu.Unlock()
		n.check(context.Background()) // her screens say so, before its caller looks (a goroutine raced tell: the chain went untold)
		return "", true, false, 0, fmt.Errorf("google: HTTP %d", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return "", true, true, 0, fmt.Errorf("google: HTTP %d", resp.StatusCode)
	}
	text, err = geminiText(b)
	if err != nil {
		n.diagnostic("google response", string(b))
	}
	return text, true, false, 0, err
}

// safeForKey: the key may be sent there: https, or http on this machine (a test's).
func safeForKey(addr string) bool {
	u, err := url.Parse(addr)
	return err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http" && loopback(addr))
}

// beforeCall is a test's, just before a call is registered (nil: none).
var beforeCall func()

// retryDelay is how long a 429 says to wait (its RetryInfo); 0 when it does not say.
func retryDelay(b []byte) time.Duration {
	var e struct {
		Error struct {
			Details []struct {
				RetryDelay string `json:"retryDelay"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil {
		for _, d := range e.Error.Details {
			if t, err := time.ParseDuration(d.RetryDelay); err == nil && t > 0 {
				return t
			}
		}
	}
	return 0
}

// geminiText is the answer's text, without the model's thinking: a finished one, or an error.
func geminiText(b []byte) (string, error) {
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(b, &out); err != nil || len(out.Candidates) == 0 {
		return "", errors.New("google: no answer in what it sent")
	}
	c := out.Candidates[0]
	if c.FinishReason != "STOP" { // a cut or a refused answer is not told as a whole one
		return "", errors.New("google: the answer did not finish")
	}
	var t strings.Builder
	for _, p := range c.Content.Parts {
		if !p.Thought {
			t.WriteString(p.Text)
		}
	}
	if strings.TrimSpace(t.String()) == "" {
		return "", errors.New("google: an empty answer")
	}
	return t.String(), nil
}
