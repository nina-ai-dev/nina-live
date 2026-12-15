package nina

import "testing"

// The page the app opens is her setup's guide while she starts without her keys, else her face (moved from
// fsttm-live's pkg/mobile panel_test: fsttm-live shows the one page set). CONTROL: with her keys, never the guide.
func TestThePanelIsHerSetupGuideOnlyWithoutHerKeys(t *testing.T) {
	if got := panelFor(true); got != setupPanel {
		t.Errorf("her setup mode: %q", got)
	}
	if got := panelFor(false); got != facePanel || got == setupPanel {
		t.Errorf("CONTROL, with her keys: %q", got)
	}
}
