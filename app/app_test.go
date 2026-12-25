package app

import "testing"

// A tapped choice's answer is worded for the person who tapped it as her core words it (core/shown.go shownChosen).
// CONTROL: an answer that is not a choice's goes as it is.
func TestATappedChoicesAnswerIsWordedForThem(t *testing.T) {
	if got := chosenForThem("They chose Erin Vale. The document is shared."); got != "You chose Erin Vale. The document is shared." {
		t.Errorf("for the person: %q", got)
	}
	if got := chosenForThem("Nothing was done: the card is closed."); got != "Nothing was done: the card is closed." {
		t.Errorf("CONTROL: another answer changed: %q", got)
	}
}
