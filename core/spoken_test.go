package core

import (
	"path/filepath"
	"testing"

	"github.com/metis-lang-dev/metis-runtime/pkg/metishome"
	nlog "github.com/nina-ai-dev/nina-live/log"
)

// A card's options as her voice says them and the dialogue gate hears them (SpokenForms; choice-cards explore run 1):
// unique labels are said alone, never with an address; where labels repeat within the card, each with what tells it
// apart by ear. CONTROL: the two entries of one name are told apart by their details, never said as the same words.
func TestAnOptionIsSaidByItsLabelAndItsDetailOnlyWhereLabelsRepeat(t *testing.T) {
	unique := []CardOption{{ID: "g-1", Label: "Kit Ora", Detail: "kit.ora@example.org"}, {ID: "g-2", Label: "Kit Orr", Detail: "kit.orr@example.org"}}
	if got := SpokenForms(unique); got[0] != "Kit Ora" || got[1] != "Kit Orr" {
		t.Errorf("unique labels: %q", got)
	}
	same := []CardOption{{ID: "g-1", Label: "Erin Cooper", Detail: "erin.cooper@example.org"},
		{ID: "g-2", Label: "erin cooper", Detail: "erin@cooper-studio.example"}, {ID: "g-3", Label: "Erin Shaw", Detail: "erin@shaw.example"}}
	got := SpokenForms(same)
	if got[0] != "Erin Cooper, erin.cooper" || got[1] != "erin cooper, erin" || got[2] != "Erin Shaw" {
		t.Errorf("CONTROL, repeated labels: %q", got)
	}
	if got := SpokenForms([]CardOption{{ID: "a", Label: "Ana"}, {ID: "b", Label: "Ana"}}); got[0] != "Ana" {
		t.Errorf("repeated with no detail: %q", got)
	}
}

// A which card's options reach her voice and the gate as said (the meaning), whatever kind asks: the label alone.
func TestAWhichCardIsHeardByItsLabels(t *testing.T) {
	L, err := nlog.Open(filepath.Join(t.TempDir(), "nina.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer L.Close()
	k := &Core{Log: L, Cfg: Config{Now: func() float64 { return 1000 }}}
	var voice [][]metishome.ChoiceCard
	k.Cfg.OnChoiceCards = func(c []metishome.ChoiceCard) { voice = append(voice, c) }
	ok := k.OfferWhich(Which{What: "whom the mail is for", Tool: "nina_mail_draft", Role: "owner", Options: []WhichOption{
		{ID: "g-1", Label: "Kit Ora", Detail: "kit.ora@example.org"}, {ID: "g-2", Label: "Kit Orr", Detail: "kit.orr@example.org"}},
		Again: func(map[string]any) (string, error) { return "", nil }})
	if !ok || len(voice) == 0 {
		t.Fatal("not offered")
	}
	c := voice[len(voice)-1][0]
	if c.Options[0].Meaning != "Kit Ora" || c.Options[1].Meaning != "Kit Orr" {
		t.Errorf("meanings: %+v", c.Options)
	}
}

// What her voice may say of an option to tell it apart by ear (the maintainer, 2026-12-13: the card may not be in view,
// over headphones): a mail address without its domain, a number by its last four digits; the rest as it is.
func TestAnOptionIsToldApartByEarWithoutItsWholeAddressOrNumber(t *testing.T) {
	for in, want := range map[string]string{
		"erin.cooper@example.net":               "erin.cooper",
		"…2222, in Studio":                      "ending 2222, in Studio",
		"+49 151 0002222":                       "ending 2222",
		"ana@example.org, ana.work@example.com": "ana, ana.work",
		"in Choir":                              "in Choir", // CONTROL: a group's name stays
		"":                                      "",
	} {
		if got := SpokenDetail(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
