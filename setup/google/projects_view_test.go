package googlesetup

import (
	"net/url"
	"strings"
	"testing"
)

// The person's own projects on her setup card (the user, 2026-12-18): with her setup done, both projects, each with its
// billing and dashboard pages in Google Cloud as the signed-in account; with no project kept, nothing. CONTROL: no
// project of another role, none invented.
func TestThePersonsProjectsWithTheirBillingPages(t *testing.T) {
	ps := projectLinks("someone@example.com", map[string]string{"voice": "nina-voice-ab12", "tasks": "nina-tasks-cd34", "x": "other"})
	if len(ps) != 2 || ps[0]["title"] != "Nina voice" || ps[0]["id"] != "nina-voice-ab12" || ps[1]["title"] != "Nina tasks" || ps[1]["id"] != "nina-tasks-cd34" {
		t.Fatalf("projects: %v", ps)
	}
	for _, p := range ps {
		for _, k := range []string{"billing", "dashboard"} {
			u, err := url.Parse(p[k])
			if err != nil || u.Host != "console.cloud.google.com" || u.Query().Get("project") != p["id"] || u.Query().Get("authuser") != "someone@example.com" {
				t.Errorf("%s %s: %s", p["id"], k, p[k])
			}
		}
		if !strings.Contains(p["billing"], "/billing/linkedaccount?") || !strings.Contains(p["dashboard"], "/home/dashboard?") {
			t.Errorf("pages: %v", p)
		}
	}
	if ps := projectLinks("someone@example.com", nil); len(ps) != 0 {
		t.Errorf("no projects kept: %v", ps)
	}
	if ps := projectLinks("", map[string]string{"tasks": "nina-tasks-cd34"}); len(ps) != 1 || strings.Contains(ps[0]["billing"], "authuser") {
		t.Errorf("CONTROL: no account known, no authuser: %v", ps)
	}
	if !strings.HasPrefix(Pricing, "https://ai.google.dev/") || strings.Contains(strings.ToLower(ProjectsNote), "data") {
		t.Error("pricing and data terms are Google's page, no claim of hers")
	}
}
