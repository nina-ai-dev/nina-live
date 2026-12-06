package dialoguegate

import (
	"context"
	"strings"
)

// MemoryWriteSource is the person's turn a note may be written from: theirs, and a request ("" otherwise: a
// question or a supposition writes nothing).
func MemoryWriteSource(ctx context.Context) string {
	source := PersonWords(ctx)
	if strings.TrimSpace(source) == "" || !Asked(ctx) {
		return ""
	}
	return source
}
