package serversearch

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
)

// parseQuery is deliberately stricter than local search: unknown operators
// are errors, not words. Quoting an entire word/phrase makes it literal.
func parseQuery(query string) ([]imapx.ArchiveTerm, error) {
	if len(query) > 4096 || !utf8.ValidString(query) {
		return nil, api.InvalidParams("server search needs valid text of at most 4096 bytes")
	}
	var terms []imapx.ArchiveTerm
	for rest := strings.TrimSpace(query); rest != ""; rest = strings.TrimSpace(rest) {
		if len(terms) == 32 {
			return nil, api.InvalidParams("server search accepts at most 32 terms")
		}
		var field, label string
		negative := rest[0] == '-'
		name, after := splitField(strings.TrimPrefix(rest, "-"))
		if name != "" {
			field = strings.ToLower(name)
			label = field + ":"
			if negative {
				label = "-" + label
			}
			if negative || (field != "from" && field != "subject") {
				return nil, localOnly(label)
			}
			rest = after
		} else if negative {
			return nil, api.InvalidParams("negation with - works only in mail on this computer")
		}
		text, tail, ok := termValue(rest)
		if !ok {
			if field != "" {
				return nil, localOnly(label)
			}
			return nil, api.InvalidParams("server search needs a word or a complete quoted phrase")
		}
		terms = append(terms, imapx.ArchiveTerm{Field: field, Text: text})
		rest = tail
	}
	if len(terms) == 0 {
		return nil, api.InvalidParams("server search needs at least one term")
	}
	return terms, nil
}

func splitField(s string) (string, string) {
	for i, r := range s {
		if r == ':' && i > 0 {
			return s[:i], s[i+1:]
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			break
		}
	}
	return "", s
}

func termValue(s string) (value, tail string, ok bool) {
	if strings.HasPrefix(s, `"`) {
		var closed bool
		value, tail, closed = strings.Cut(s[1:], `"`)
		r, _ := utf8.DecodeRuneInString(tail)
		if !closed || (tail != "" && !unicode.IsSpace(r)) {
			return "", "", false
		}
	} else if i := strings.IndexFunc(s, unicode.IsSpace); i >= 0 {
		value, tail = s[:i], s[i:]
	} else {
		value = s
	}
	return value, tail, strings.TrimSpace(value) != "" && strings.IndexFunc(value, unicode.IsControl) < 0
}

func localOnly(label string) error {
	return api.InvalidParams("%s works only in mail on this computer", label)
}
