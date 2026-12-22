// Package display handles failure text shown or spoken to the person.
package display

import (
	"regexp"
	"strings"
)

const Failed = "I couldn't complete that request."

// diagnostics recognizes legacy transport and filesystem diagnostics.
var diagnostics = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://|` +
	`(?:^|[\s"'=:(\[])(?:[a-z]:[\\/]|~?/\S)|` +
	`\b(?:dial (?:tcp|udp|unix)|connection refused|connection reset by peer|broken pipe|unexpected eof|no such host|no such file or directory)\b|` +
	`\b(?:authorization|x-goog-api-key)\s*:|\b(?:api_key|access_token)\s*=|\bbearer\s+\S`)

func Diagnostics(text string) bool { return diagnostics.MatchString(text) }

func AdapterFailure(status string) bool { return status == "error" || status == "failed" }

func Unsuccessful(status string) bool { return status == "refused" || AdapterFailure(status) }

func Failure(text string) string {
	if strings.TrimSpace(text) == "" || Diagnostics(text) {
		return Failed
	}
	return text
}

func Result(status, text string) string {
	if AdapterFailure(status) {
		return Failure(text)
	}
	return text
}
