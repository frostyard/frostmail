package compose_test

import (
	"testing"

	"github.com/frostyard/frostmail/internal/desktop/compose"
)

// TestCharBeforeAndAfter checks what Backspace and Delete take in the
// message text, in UTF-16 code units: 1 rune, or 1 character of several
// runes, never part of one.
func TestCharBeforeAndAfter(t *testing.T) {
	for _, c := range []struct {
		name          string
		text          string
		before, after int
	}{
		{"empty", "", 0, 0},
		{"one letter", "a", 1, 1},
		{"two letters", "ab", 1, 1},
		{"an inline image's placeholder", "a\ufffc", 1, 1},
		{"a combining accent", "e\u0301", 2, 2},
		{"a letter and an accented letter", "ae\u0301", 2, 1},
		{"a surrogate pair", "x👍", 2, 1},
		{"a skin tone", "👍🏽", 4, 4},
		{"a variation selector", "❤\ufe0f", 2, 2},
		{"a joined emoji", "a👩\u200d💻", 5, 1},
		{"a joined emoji first", "👩\u200d💻a", 1, 5},
		{"a trailing joiner", "a\u200d", 2, 2},
		{"a flag", "🇩🇪", 4, 4},
		{"two flags", "🇩🇪🇫🇷", 4, 4},
		{"a lone regional indicator after a flag", "🇩🇪🇫", 2, 4},
		{"a subdivision flag", "🏴\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f", 14, 14},
		{"a lone mark", "\u0301", 1, 1},
	} {
		if got := compose.CharBefore(c.text); got != c.before {
			t.Errorf("%s: CharBefore(%q) = %d, want %d", c.name, c.text, got, c.before)
		}
		if got := compose.CharAfter(c.text); got != c.after {
			t.Errorf("%s: CharAfter(%q) = %d, want %d", c.name, c.text, got, c.after)
		}
	}
}
