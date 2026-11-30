package compose

import (
	"unicode"
	"unicode/utf16"
)

// zeroWidthJoiner joins the characters on both sides of it into one, as
// in 👩‍💻.
const zeroWidthJoiner = '\u200d'

// CharBefore is the length, in UTF-16 code units, of the last character of
// text: what Backspace deletes in the message text. A character is a rune
// with the marks, variation selectors, skin tones and tag runes that follow
// it, the runes a zero width joiner joins to it, or a flag's 2 regional
// indicators. The rich editor counts its positions in UTF-16 code units.
func CharBefore(text string) int {
	runes := []rune(text)
	start := len(runes) - 1
	if start < 0 {
		return 0
	}
	for start > 0 && (extends(runes[start]) || runes[start-1] == zeroWidthJoiner) {
		start--
	}
	if regional(runes[start]) {
		// Flags pair from the start of a run of regional indicators.
		run := 0
		for i := start; i >= 0 && regional(runes[i]); i-- {
			run++
		}
		if run%2 == 0 {
			start--
		}
	}
	return units(runes[start:])
}

// CharAfter is the length, in UTF-16 code units, of the first character of
// text, as CharBefore says a character is: what Delete deletes in the
// message text.
func CharAfter(text string) int {
	runes := []rune(text)
	if len(runes) == 0 {
		return 0
	}
	end := 1
	if len(runes) > 1 && regional(runes[0]) && regional(runes[1]) {
		end = 2
	}
	for end < len(runes) && (extends(runes[end]) || runes[end-1] == zeroWidthJoiner) {
		end++
	}
	return units(runes[:end])
}

// extends reports whether r belongs to the character before it.
func extends(r rune) bool {
	switch {
	case r == zeroWidthJoiner, unicode.In(r, unicode.Mn, unicode.Me):
		return true
	case r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef: // variation selectors
		return true
	case r >= 0x1f3fb && r <= 0x1f3ff: // skin tones
		return true
	case r >= 0xe0020 && r <= 0xe007f: // tags, as in a subdivision's flag
		return true
	}
	return false
}

func regional(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }

// units is the runes' length in UTF-16 code units. A rune UTF-16 cannot
// hold, which a Go string never decodes to, counts 1.
func units(runes []rune) int {
	n := 0
	for _, r := range runes {
		n += max(utf16.RuneLen(r), 1)
	}
	return n
}
