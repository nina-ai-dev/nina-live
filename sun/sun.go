// Package sun tells when the sun rises and sets at a place (the sunrise equation; a minute or two of error, which is
// what a routine "at sunset" needs). No clock is read here and nothing is fetched: a time in, a time out.
package sun

import "math"

const (
	rad      = math.Pi / 180
	unixJD   = 2440587.5 // the Julian date of 1970-01-01T00:00Z
	j2000    = 2451545.0
	altitude = -0.833 // the sun's centre below the horizon when its upper edge shows (refraction and its disc)
)

// Day gives the rise and the set (unix seconds) of the solar day whose noon is nearest to at. ok is false where the
// sun does neither that day (polar day or night).
func Day(lat, lon, at float64) (rise, set float64, ok bool) {
	n := math.Round(at/86400 + unixJD - j2000 + lon/360)
	js := n - lon/360 // mean solar noon
	m := math.Mod(357.5291+0.98560028*js, 360)
	c := 1.9148*math.Sin(m*rad) + 0.02*math.Sin(2*m*rad) + 0.0003*math.Sin(3*m*rad)
	l := math.Mod(m+c+180+102.9372, 360)
	transit := j2000 + js + 0.0053*math.Sin(m*rad) - 0.0069*math.Sin(2*l*rad)
	sinD := math.Sin(l*rad) * math.Sin(23.4397*rad)
	cosD := math.Cos(math.Asin(sinD))
	cosW := (math.Sin(altitude*rad) - math.Sin(lat*rad)*sinD) / (math.Cos(lat*rad) * cosD)
	if cosW < -1 || cosW > 1 {
		return 0, 0, false
	}
	w := math.Acos(cosW) / rad / 360
	return (transit - w - unixJD) * 86400, (transit + w - unixJD) * 86400, true
}

// Next is the first rise (what "sunrise") or set ("sunset") after the time after, within the next days. ok is false
// for another word, or where the sun does not do it in that time.
func Next(lat, lon, after float64, what string) (float64, bool) {
	if what != "sunrise" && what != "sunset" {
		return 0, false
	}
	for d := -1.0; d <= 3; d++ {
		rise, set, ok := Day(lat, lon, after+d*86400)
		if !ok {
			continue
		}
		t := rise
		if what == "sunset" {
			t = set
		}
		if t > after {
			return t, true
		}
	}
	return 0, false
}
