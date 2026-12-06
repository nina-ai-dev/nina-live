package dialoguegate

import (
	"context"
	"regexp"
	"strings"
)

var reminderAddress = regexp.MustCompile(`^(?:(?:hey )?nina )?(?:please )?(?:(?:can|could|would) you (?:please )?)?(?:mind )?(?:remind(?:ing)?|notify(?:ing)?|tell(?:ing)?) (.+)$`)

// PersonalReminderRefusal keeps requests to notify other people out of a tool
// that can only bring something up with the current speaker in a later conversation.
func PersonalReminderRefusal(ctx context.Context) string {
	source, _ := ctx.Value(personWordsKey{}).(string)
	words := strings.Join(tokens(quotation.ReplaceAllString(source, " ")), " ")
	match := reminderAddress.FindStringSubmatch(words)
	if match == nil {
		return ""
	}
	address, _, _ := strings.Cut(match[1], " ")
	if address == "me" && !strings.HasPrefix(match[1], "me and ") && !strings.HasPrefix(match[1], "me as well as ") {
		return ""
	}
	return "This reminder is for someone else or a group. Ask which channel should receive it and whether the recipients have agreed."
}
