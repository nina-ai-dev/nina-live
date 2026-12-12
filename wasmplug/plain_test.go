package wasmplug

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A facility's failure never says the request's URL: a module's URL may carry its secret (Tuya's renewal carries the
// refresh token), and the failure reaches her log and a card. The cause is still said, and still found in the error.
func TestAFailedRequestIsToldWithoutItsURL(t *testing.T) {
	const secret = "refresh-token-made-up-for-this-test"
	// nothing listens on port 1: the request fails with the URL in Go's own error
	r, err := request(context.Background(), []byte("GET http://127.0.0.1:1/v1.0/token/"+secret+"?refresh_token="+secret+"\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = (&http.Client{Timeout: 5 * time.Second}).Do(r)
	if err == nil {
		t.Fatal("the request to a closed port answered")
	}
	if !strings.Contains(err.Error(), secret) {
		t.Fatalf("the control: Go's own error no longer carries the URL (%v): this test proves nothing", err)
	}
	said := plain(err)
	if strings.Contains(said, secret) || strings.Contains(said, "127.0.0.1:1/") {
		t.Fatalf("the failure says the URL: %s", said)
	}
	if !strings.HasPrefix(said, "Get: ") || !strings.Contains(said, "connection refused") {
		t.Fatalf("the failure does not say its cause: %s", said)
	}
	if !errors.Is(plainErr(err), syscall.ECONNREFUSED) {
		t.Fatalf("the cause is no longer in the error: %v", plainErr(err))
	}
	// a URL that does not parse: the same
	_, err = request(context.Background(), []byte("GET http://[::1/"+secret+"\n\n"))
	if err == nil {
		t.Fatal("a malformed URL made a request")
	}
	if !strings.Contains(err.Error(), secret) {
		t.Fatalf("the control: Go's own error no longer carries the URL (%v)", err)
	}
	if said := plain(err); strings.Contains(said, secret) {
		t.Fatalf("the failure says the URL: %s", said)
	}
	// an error that is no URL's stays as it is
	if got := plain(errors.New("the request's first line is METHOD URL")); got != "the request's first line is METHOD URL" {
		t.Fatal(got)
	}
}
