package dialoguegate

import (
	"context"
	"strings"
)

// MemoryWriteSource carries a direct turn into the memory tool. Questions and
// requests whose condition is still unresolved cannot authorize a write.
func MemoryWriteSource(ctx context.Context) string {
	source := PersonWords(ctx)
	unquoted := quotation.ReplaceAllString(source, " ")
	if strings.TrimSpace(source) == "" || deviceTurnRefusal(unquoted) != "" ||
		sceneCondition.MatchString(strings.Join(tokens(unquoted), " ")) {
		return ""
	}
	return source
}
