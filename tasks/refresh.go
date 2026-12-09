package tasks

// Refresh: the models her keys may use, read from each provider's own list (Google's models.list: no model is
// asked anything), so the person can choose among them on her Settings (the maintainer, 2026-12-09: "the user can
// add some credits to use another model"). Only the ones that answer text tasks are kept (not speech, images,
// music, embeddings, live voice or robotics). The list says what the key may call, not what its quota allows: a
// model refused for its quota rests (health.go) and the next one answers.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/nina-ai-dev/nina-live/safehttp"
)

// notForTasks: words in a model's name that say it is not a text model for her tasks.
var notForTasks = []string{"tts", "image", "banana", "transcribe", "live", "audio", "embedding", "robotics",
	"computer-use", "lyria", "veo", "imagen", "aqa", "decision", "research", "antigravity", "customtools", "genie"}

// Refresh reads the models each provider with a key lists (Google's for now) and keeps those for tasks.
func (r *Runner) Refresh(ctx context.Context) ([]string, error) {
	seen := map[string]bool{}
	var found []string
	var errs []string
	for _, a := range append(r.configured(), r.chosen()...) {
		prov := string(a.model.Provider)
		if seen[prov] || a.model.Api != "google-generative-ai" {
			continue
		}
		seen[prov] = true
		key := r.keyOf(prov)
		if key == "" {
			continue
		}
		ids, err := googleModels(ctx, a.model.BaseURL, key)
		if err != nil {
			errs = append(errs, prov+": "+err.Error())
			continue
		}
		for _, id := range ids {
			found = append(found, prov+"/"+id)
		}
	}
	if len(found) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("tasks: models not read: %s", strings.Join(errs, "; "))
	}
	slices.Sort(found)
	r.health.setFound(found)
	return found, nil
}

func googleModels(ctx context.Context, base, key string) ([]string, error) {
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	c := safehttp.Client(15 * time.Second) // no redirect: the key's header stays with Google
	var ids []string
	page := ""
	for range 10 {
		u := strings.TrimRight(base, "/") + "/models?pageSize=1000"
		if page != "" {
			u += "&pageToken=" + page
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-goog-api-key", key)
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		var d struct {
			Models []struct {
				Name    string   `json:"name"`
				Methods []string `json:"supportedGenerationMethods"`
			} `json:"models"`
			Next  string `json:"nextPageToken"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		err = json.NewDecoder(resp.Body).Decode(&d)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != 200 {
			if d.Error != nil {
				return nil, fmt.Errorf("%d: %s", resp.StatusCode, firstLine(d.Error.Message))
			}
			return nil, fmt.Errorf("%d", resp.StatusCode)
		}
		for _, m := range d.Models {
			id := strings.TrimPrefix(m.Name, "models/")
			if forTasks(id, m.Methods) {
				ids = append(ids, id)
			}
		}
		if page = d.Next; page == "" {
			break
		}
	}
	return ids, nil
}

// forTasks: a text model that answers generateContent (Gemini or Gemma), not one for speech, images and the rest.
func forTasks(id string, methods []string) bool {
	if !slices.Contains(methods, "generateContent") || !(strings.HasPrefix(id, "gemini-") || strings.HasPrefix(id, "gemma-")) {
		return false
	}
	for _, w := range notForTasks {
		if strings.Contains(id, w) {
			return false
		}
	}
	return true
}
