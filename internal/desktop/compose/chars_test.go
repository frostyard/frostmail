package compose_test

import (
	"testing"

	"github.com/frostyard/frostmail/internal/desktop/compose"
)

// TestRuneBefore checks what Backspace takes in the message text, in UTF-16
// code units: exactly 1 rune, a surrogate pair whole.
func TestRuneBefore(t *testing.T) {
	for _, c := range []struct {
		name       string
		text       string
		offset     int
		start, end int
	}{
		{"empty", "", 0, 0, 0},
		{"the start", "ab", 0, 0, 0},
		{"one letter", "a", 1, 0, 1},
		{"the second letter", "ab", 2, 1, 2},
		{"the first letter", "ab", 1, 0, 1},
		{"a leaf", "a" + compose.Leaf, 2, 1, 2},
		{"a combining accent alone, as an input method counts", "xe\u0301", 3, 2, 3},
		{"a surrogate pair", "x👍", 3, 1, 3},
		{"inside a surrogate pair", "x👍", 2, 1, 3},
		{"a skin tone alone", "👍🏽", 4, 2, 4},
		{"a regional indicator alone", "🇩🇪", 4, 2, 4},
		{"past the end", "ab", 5, 2, 2},
	} {
		start, end := compose.RuneBefore(c.text, c.offset)
		if start != c.start || end != c.end {
			t.Errorf("%s: RuneBefore(%q, %d) = %d, %d, want %d, %d", c.name, c.text, c.offset, start, end, c.start, c.end)
		}
	}
}

// TestCharAt checks what Delete takes in the message text, in UTF-16 code
// units: the whole grapheme cluster that holds the offset, never a part of
// one, and never a leaf with a character beside it.
func TestCharAt(t *testing.T) {
	for _, c := range []struct {
		name       string
		text       string
		offset     int
		start, end int
	}{
		{"empty", "", 0, 0, 0},
		{"the end", "ab", 2, 2, 2},
		{"past the end", "ab", 3, 3, 3},
		{"one letter", "a", 0, 0, 1},
		{"the second letter", "ab", 1, 1, 2},
		{"a leaf", "a" + compose.Leaf + "b", 1, 1, 2},
		{"a combining accent", "e\u0301x", 0, 0, 2},
		{"inside a combining accent", "e\u0301x", 1, 0, 2},
		{"a surrogate pair", "👍x", 0, 0, 2},
		{"inside a surrogate pair", "👍x", 1, 0, 2},
		{"a skin tone", "👍🏽x", 0, 0, 4},
		{"a variation selector", "❤\ufe0fx", 0, 0, 2},
		{"a joined emoji", "👩\u200d💻a", 0, 0, 5},
		{"inside a joined emoji", "👩\u200d💻a", 3, 0, 5},
		{"a trailing joiner", "a\u200d", 0, 0, 2},
		{"a letter after a joiner", "a\u200db", 2, 2, 3},
		{"an emoji and a joiner before a letter", "👩\u200dx", 0, 0, 3},
		{"a letter after an emoji and a joiner", "👩\u200dx", 3, 3, 4},
		{"a joined heart", "❤\ufe0f\u200d🔥x", 0, 0, 5},
		{"an emoji and a joiner before an arrow", "👩\u200d→", 0, 0, 3},
		{"an arrow after an emoji and a joiner", "👩\u200d→", 3, 3, 4},
		{"a spacing mark", "का", 0, 0, 2},
		{"inside a spacing mark", "काx", 1, 0, 2},
		{"a mark after a leaf", compose.Leaf + "\u0301", 0, 0, 1},
		{"the mark after a leaf", compose.Leaf + "\u0301", 1, 1, 2},
		{"a joiner before a leaf", "a\u200d" + compose.Leaf + "b", 0, 0, 2},
		{"the leaf after a joiner", "a\u200d" + compose.Leaf + "b", 2, 2, 3},
		{"a flag", "🇩🇪x", 0, 0, 4},
		{"inside a flag", "🇩🇪x", 2, 0, 4},
		{"the second of two flags", "🇩🇪🇫🇷", 4, 4, 8},
		{"inside the second of two flags", "🇩🇪🇫🇷", 6, 4, 8},
		{"a lone regional indicator after a flag", "🇩🇪🇫", 4, 4, 6},
		{"a subdivision flag", "🏴\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007fx", 0, 0, 14},
		{"a lone mark", "\u0301x", 0, 0, 1},
	} {
		start, end := compose.CharAt(c.text, c.offset)
		if start != c.start || end != c.end {
			t.Errorf("%s: CharAt(%q, %d) = %d, %d, want %d, %d", c.name, c.text, c.offset, start, end, c.start, c.end)
		}
	}
}
