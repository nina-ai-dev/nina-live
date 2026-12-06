package dialoguegate

import (
	"context"
	"strings"
)

// MemoryWriteSource carries a direct turn into the memory tool. Information
// questions and hypotheticals do not authorize a write.
func MemoryWriteSource(ctx context.Context) string {
	source := PersonWords(ctx)
	unquoted := quotation.ReplaceAllString(source, " ")
	if strings.TrimSpace(source) == "" || classifyDeviceTurn(unquoted) == informationTurn {
		return ""
	}
	return source
}
