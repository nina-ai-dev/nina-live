package dialoguegate

import "context"

type personWordsKey struct{}

// WithPersonWords keeps a tool call's original utterance separate from the model's arguments.
func WithPersonWords(ctx context.Context, words string) context.Context {
	return context.WithValue(ctx, personWordsKey{}, words)
}

// PersonWords returns the original turn carried by the dialogue transport.
func PersonWords(ctx context.Context) string {
	words, _ := ctx.Value(personWordsKey{}).(string)
	return words
}
