package dialoguegate

import (
	"context"
	"strings"
)

// MemoryWriteSource is the person's turn a note may be written from: theirs, and a request or a statement ("I'm
// vegetarian" tells her so: what a statement gives is itself, to take note of, as the agency's heed has it for the
// home's cards). "" otherwise: a question or a supposition writes nothing.
func MemoryWriteSource(ctx context.Context) string {
	source := PersonWords(ctx)
	if strings.TrimSpace(source) == "" || !Asked(ctx) && Force(ctx) != "statement" {
		return ""
	}
	return source
}
