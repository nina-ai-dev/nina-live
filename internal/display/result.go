// Package display handles failure text shown or spoken to the person.
package display

import (
	"regexp"
	"strings"
)

const Failed = "I couldn't complete that request."

// Diagnostics checks legacy strings and free-text host results for details that
// belong in diagnostics, including endpoints, file paths and credential fields.
var diagnostics = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://|` +
	`(?:^|[\s"'=:(\[])(?:[a-z]:[\\/]|\\{2}|(?:\.{1,2}|~)?/\S|[a-z0-9_.-]+[\\/]\S)|` +
	`\b(?:dial (?:tcp|udp|unix)|connection refused|connection reset by peer|broken pipe|unexpected eof|no such file or directory)\b|` +
	`\b(?:authorization|x-goog-api-key|(?:api|access)[_ -]?(?:key|token)|token|password)\s*[:=]|\bbearer\s+\S`)

func Diagnostics(text string) bool { return diagnostics.MatchString(text) }

func Unsuccessful(status string) bool {
	return status == "error" || status == "failed" || status == "refused"
}

func Failure(text string) string {
	if strings.TrimSpace(text) == "" || Diagnostics(text) {
		return Failed
	}
	return text
}

func Result(status, text string) string {
	if Unsuccessful(status) {
		return Failure(text)
	}
	return text
}
