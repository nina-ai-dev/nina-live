// Package safehttp is the HTTP client for requests that carry an API key in a header of its own (Google's
// x-goog-api-key): it follows no redirect. Go strips only Authorization and cookies when a redirect goes to another
// host, so a custom key header would be sent on to wherever the redirect points.
package safehttp

import (
	"net/http"
	"sync"
	"time"
)

// NoRedirect is a CheckRedirect that hands the redirect's own response back, unfollowed.
func NoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

var (
	mu      sync.Mutex
	clients = map[time.Duration]*http.Client{}
)

// Client follows no redirect and waits at most headers for a response's headers (0: no limit of its own; the request's
// context bounds it). One client per limit, so their connections are reused.
func Client(headers time.Duration) *http.Client {
	mu.Lock()
	defer mu.Unlock()
	if c, ok := clients[headers]; ok {
		return c
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = headers
	c := &http.Client{Transport: tr, CheckRedirect: NoRedirect}
	clients[headers] = c
	return c
}
