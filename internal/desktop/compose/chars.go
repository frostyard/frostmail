package compose

import (
	"strings"
	"unicode/utf16"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Leaf is what an inline leaf of the message text, such as an image or a
// line break, stands for in its block's text: 1 position, a character
// alone.
const Leaf = "\ufffc"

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
// is a grapheme cluster of Unicode's text segmentation (UAX #29), counted
// from the start of each run of text between Leafs, and a Leaf is a
// character alone. So an offset inside a character, which the caret can
// reach, gives the whole of it. At or past the end of text, start and end
// are both offset.
func CharAt(text string, offset int) (start, end int) {
	at := 0
	runs := strings.Split(text, Leaf)
	for i, run := range runs {
		chars := graphemes.FromString(run)
		for chars.Next() {
			width := units16(chars.Value())
			if offset < at+width {
				return at, at + width
			}
			at += width
		}
		if i < len(runs)-1 {
			if offset < at+1 {
				return at, at + 1
			}
			at++
		}
	}
	return offset, offset
}

// units16 is text's length in UTF-16 code units.
func units16(text string) int {
	n := 0
	for _, r := range text {
		n += units(r)
	}
	return n
}

// units is r's length in UTF-16 code units. A rune UTF-16 cannot hold,
// which a Go string never decodes to, counts 1.
func units(r rune) int { return max(utf16.RuneLen(r), 1) }
