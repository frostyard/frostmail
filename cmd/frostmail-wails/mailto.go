package main

import (
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/compose"
	"github.com/frostyard/frostmail/internal/desktop/opener"
)

// mailtoDraft interprets the fields the outgoing-link filter keeps. It
// decodes only their values, once; '+' is literal in a mailto URI.
func mailtoDraft(raw string) *api.DraftCreateParams {
	clean, err := opener.SanitizeMailto(raw)
	if err != nil {
		return nil
	}
	_, clean, _ = strings.Cut(clean, ":")
	address, query, _ := strings.Cut(clean, "?")
	if strings.HasPrefix(address, "//") {
		return nil // mailto has no authority
	}
	d := &api.DraftCreateParams{Kind: api.DraftKindNew}
	if !mailtoRecipients(&d.To, address) {
		return nil
	}
	for field := range strings.SplitSeq(query, "&") {
		name, value, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(name) {
		case "to":
			ok = mailtoRecipients(&d.To, value)
		case "cc":
			ok = mailtoRecipients(&d.Cc, value)
		case "bcc":
			ok = mailtoRecipients(&d.Bcc, value)
		case "subject":
			ok = mailtoText(&d.Subject, value, false)
		case "body":
			ok = mailtoText(&d.Body, value, true)
		}
		if !ok {
			return nil
		}
	}
	if len(d.To)+len(d.Cc)+len(d.Bcc) == 0 && d.Subject == nil && d.Body == nil {
		return nil
	}
	return d
}

func mailtoValue(raw string, multiline bool) (string, bool) {
	value, err := url.PathUnescape(raw)
	if err != nil || !utf8.ValidString(value) {
		return "", false
	}
	for _, r := range value {
		if multiline && (r == '\r' || r == '\n' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) || !multiline && (r == '\u2028' || r == '\u2029') {
			return "", false
		}
	}
	return value, true
}

func mailtoText(dst **string, raw string, multiline bool) bool {
	value, ok := mailtoValue(raw, multiline)
	if ok && *dst == nil {
		*dst = &value // a subject or a body has one value
	}
	return ok
}

func mailtoRecipients(dst *[]api.Address, raw string) bool {
	value, ok := mailtoValue(raw, false)
	if !ok || value == "" {
		return ok
	}
	addresses, err := mail.ParseAddressList(value)
	if err != nil {
		return false
	}
	for _, a := range addresses {
		// Show the actual address, not a name supplied by the link.
		if !compose.ValidAddress(compose.Address{Addr: a.Address}) || strings.ContainsFunc(a.Address, func(r rune) bool {
			return unicode.Is(unicode.Cf, r)
		}) {
			return false
		}
		addr := api.Address{Address: a.Address}
		if !slices.Contains(*dst, addr) {
			*dst = append(*dst, addr)
		}
	}
	return true
}
