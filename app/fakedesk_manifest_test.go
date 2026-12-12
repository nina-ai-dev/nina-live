package app

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The harness's invented desk answers her own mail and agenda calls (nina_mail_*, nina_agenda_*), as the Google plugin
// does; a plugin reaches her mail skill and her agenda only by saying it provides them (plugin.yaml provides:), so a
// desk that lists those tools without saying so leaves her tasks with no mail tool (the Gaia2 run of 2026-12-13: 99
// reference drafts out of her reach). CONTROL: the same manifest without its provides fails.
func TestTheInventedDeskProvidesTheMailAndAgendaItAnswers(t *testing.T) {
	b, err := os.ReadFile("../scripts/harness/fakedesk/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if bad := undeclared(t, b); bad != "" {
		t.Fatal(bad)
	}
	cut := string(b)[:strings.Index(string(b), "\nprovides:")+1]
	if undeclared(t, []byte(cut)) == "" {
		t.Fatal("CONTROL: a desk listing nina_mail_* and nina_agenda_* without provides passed")
	}
}

// undeclared: what a manifest's own nina_* tools need it to say it provides and it does not ("" none).
func undeclared(t *testing.T, b []byte) string {
	var m struct {
		Provides Provides `yaml:"provides"`
		Module   struct {
			Tools []struct{ Name string } `yaml:"tools"`
		} `yaml:"module"`
	}
	if err := yaml.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var mail, agenda bool
	for _, tl := range m.Module.Tools {
		mail = mail || strings.HasPrefix(tl.Name, "nina_mail_")
		agenda = agenda || strings.HasPrefix(tl.Name, "nina_agenda_")
	}
	if len(m.Module.Tools) == 0 {
		return "no tools read from the manifest"
	}
	var bad []string
	if mail && !(slicesHas(m.Provides.Mail, "read") && slicesHas(m.Provides.Mail, "draft")) {
		bad = append(bad, "nina_mail_* listed, provides.mail not [read, draft]")
	}
	if agenda && (m.Provides.Agenda == nil || m.Provides.Agenda.Handles["nina_cal"] == "") {
		bad = append(bad, "nina_agenda_* listed, no provides.agenda with nina_cal")
	}
	return strings.Join(bad, "; ")
}

func slicesHas(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
