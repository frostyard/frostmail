package compose

import (
	"unicode"
	"unicode/utf16"
)

const (
	// zeroWidthJoiner joins the characters on both sides of it into one,
	// as in 👩‍💻.
	zeroWidthJoiner = '\u200d'
	// Leaf is what an inline leaf of the message text, such as an image or
	// a line break, stands for in its block's text: 1 position, which no
	// character joins.
	Leaf = "\ufffc"
	leaf = '\ufffc'
)

// RuneBefore is the rune of text that ends at offset, or that holds it,
// from start to end in UTF-16 code units: what Backspace deletes in the
// message text. The rich editor counts its positions in UTF-16 code units.
// At the start of text, start and end are both 0.
//
// Backspace takes 1 rune, not a whole character, because NSGo's rich
// editor also sends it once for each rune that an input method takes back
// from the text it typed: a character of several runes would delete more
// than the input method took.
func RuneBefore(text string, offset int) (start, end int) {
	at := 0
	for _, r := range text {
		width := units(r)
		if offset <= at+width {
			if offset <= at {
				break
			}
			return at, at + width
		}
		at += width
	}
	return min(offset, at), min(offset, at)
}

// CharAt is the character of text that holds offset, from start to end in
// UTF-16 code units: what Delete deletes in the message text. A character
// is a rune with the marks, variation selectors, skin tones and tag runes
// that follow it, the runes a zero width joiner joins to it, or a flag's 2
// regional indicators; a Leaf is a character alone. The characters are
// counted from the start of text, so an offset inside a character, which
// the caret can reach, gives the whole of it. At or past the end of text,
// start and end are both offset.
func CharAt(text string, offset int) (start, end int) {
	runes := []rune(text)
	at := 0
	for i := 0; i < len(runes); {
		n := charLen(runes[i:])
		width := 0
		for _, r := range runes[i : i+n] {
			width += units(r)
		}
		if offset < at+width {
			return at, at + width
		}
		at += width
		i += n
	}
	return offset, offset
}

// charLen is the number of runes of the first character of runes, which
// is not empty.
func charLen(runes []rune) int {
	if runes[0] == leaf {
		return 1
	}
	end := 1
	if len(runes) > 1 && regional(runes[0]) && regional(runes[1]) {
		end = 2
	}
	for end < len(runes) && runes[end] != leaf && (extends(runes[end]) || runes[end-1] == zeroWidthJoiner) {
		end++
	}
	return end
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

// units is r's length in UTF-16 code units. A rune UTF-16 cannot hold,
// which a Go string never decodes to, counts 1.
func units(r rune) int { return max(utf16.RuneLen(r), 1) }
