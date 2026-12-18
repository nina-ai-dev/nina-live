package app

import (
	"testing"

	"github.com/nina-ai-dev/nina-live/setup"
)

// Her setup's key check goes where her config names a fake Gemini (services.gemini.endpoint: a harness with no key,
// office.sh NOKEY=1, R4), and the SITL's Google where it names one. CONTROL: with neither, Google's own, every one.
func TestHerSetupChecksAKeyWhereHerConfigSays(t *testing.T) {
	var c Config
	c.Services.Gemini.Endpoint = "http://127.0.0.1:18995/"
	e := setupEndpoints(c, setup.Google())
	if e.Gemini != "http://127.0.0.1:18995" {
		t.Fatalf("the Gemini check at %q", e.Gemini)
	}
	if e.GoogleToken != setup.Google().GoogleToken || e.YouTube != setup.Google().YouTube {
		t.Fatalf("a Gemini fake moved another: %+v", e)
	}
	c.Services.Google.Endpoint = "http://127.0.0.1:9/"
	if e := setupEndpoints(c, setup.Google()); e.GoogleToken != "http://127.0.0.1:9/token" || e.Google != "http://127.0.0.1:9" {
		t.Fatalf("the SITL's Google: %+v", e)
	}
	if e := setupEndpoints(Config{}, setup.Google()); e != setup.Google() {
		t.Fatalf("CONTROL: none named, Google's own: %+v", e)
	}
}
