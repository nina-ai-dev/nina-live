package nina

import (
	"math"
	"testing"
)

// mpdVolume is music.MPDVolume (this module does not build against the persona's packages in a plain go test).
func mpdVolume(db float64) float64 {
	return math.Max(0, math.Min(1, math.Log(1+(math.Exp(4)-1)*math.Pow(10, db/20))/4))
}

// The app's player takes the music host's volume through MPD's law: the gain is the inverse of music.MPDVolume, so a
// volume means the same loudness as on a host, and a step of 0.1 is the same few dB wherever it is taken.
func TestTheRadioVolumeIsCountedAsOnAHost(t *testing.T) {
	for _, v := range []float64{0.05, 0.12, 0.25, 0.45, 0.8, 1} {
		db := 20 * math.Log10(playerGain(v))
		if back := mpdVolume(db); math.Abs(back-v) > 1e-6 {
			t.Errorf("volume %v: gain %.4f (%.1f dB) is volume %v on a host", v, playerGain(v), db, back)
		}
	}
	if playerGain(0) != 0 || playerGain(1) != 1 || playerGain(2) != 1 {
		t.Error("the ends: 0 is silence, 1 full scale, nothing above it")
	}
	a, b := 20*math.Log10(playerGain(0.5)/playerGain(0.4)), 20*math.Log10(playerGain(0.9)/playerGain(0.8))
	if a < 3 || a > 5 || b < 3 || b > 5 {
		t.Errorf("a step of 0.1: %.1f dB at 0.4, %.1f dB at 0.8; want about 3.5 dB at both", a, b)
	}
}
