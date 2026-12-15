// Package layout converts text typed on the wrong keyboard layout between the
// standard US English and Hebrew (SI-1452) layouts.
package layout

import "unicode"

const enKeys = "qwertyuiop[]asdfghjkl;'zxcvbnm,./`"
const heKeys = "/'קראטוןםפ][שדגכעיחלךף,זסבהנמצתץ.;"

var enToHe, heToEn map[rune]rune

func init() {
	e, h := []rune(enKeys), []rune(heKeys)
	enToHe = make(map[rune]rune, len(e))
	heToEn = make(map[rune]rune, len(e))
	for i := range e {
		enToHe[e[i]] = h[i]
		heToEn[h[i]] = e[i]
	}
}

func isHebrew(r rune) bool { return r >= 0x05D0 && r <= 0x05EA }

// Convert flips the text to the other layout. The direction is chosen
// automatically: if the text has more Hebrew letters than Latin letters it is
// converted to English keys, otherwise to Hebrew.
func Convert(s string) string {
	he, lat := 0, 0
	for _, r := range s {
		switch {
		case isHebrew(r):
			he++
		case r < 128 && unicode.IsLetter(r):
			lat++
		}
	}
	out := make([]rune, 0, len(s))
	if he > lat {
		for _, r := range s {
			if m, ok := heToEn[r]; ok {
				r = m
			}
			out = append(out, r)
		}
	} else {
		for _, r := range s {
			if m, ok := enToHe[unicode.ToLower(r)]; ok {
				r = m
			}
			out = append(out, r)
		}
	}
	return string(out)
}
