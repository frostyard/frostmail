package mimex

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// knownText is what a reader must see of these messages: the seed messages
// and the inline shapes below. TestBodyGivesWhatTheWrappersGive also checks
// that Body agrees with BodyText and BodyHTML on every shape.
var knownText = map[string]string{
	"../../dev/incus/seed/01-welcome.eml":         "Hello! This mailbox is reset from the `clean` snapshot before integration runs.\nUnicode check: naïve café, 日本語, emoji 📬.",
	"../../dev/incus/seed/04-html-newsletter.eml": "October deals: up to 40% off. View in a browser: https://shop.mailtest.test/oct",
	"../../dev/incus/seed/05-attachment.eml":      "Numbers attached.",
	"plain":                                       "Hello there.\nSecond line.",
	"html only":                                   "Hello world",
}

// TestBodyGivesWhatTheWrappersGive: the single parse Body gives the text,
// HTML and HTML flag the wrappers give, and the text a reader expects.
func TestBodyGivesWhatTheWrappersGive(t *testing.T) {
	files, err := filepath.Glob("../../dev/incus/seed/*.eml")
	if err != nil || len(files) == 0 {
		t.Fatalf("seed messages = %v, %d found", err, len(files))
	}
	raws := map[string][]byte{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		raws[f] = raw
	}
	raws["plain"] = crlf("Subject: hi\nContent-Type: text/plain; charset=utf-8\n\nHello there.\nSecond line.\n")
	raws["html only"] = crlf("Content-Type: text/html; charset=utf-8\n\n<p>Hello <b>world</b></p>\n")
	raws["alternative"] = crlf(`Content-Type: multipart/alternative; boundary="b"

--b
Content-Type: text/plain

Plain version.
--b
Content-Type: text/html

<p>HTML version.</p>
--b--
`)
	raws["html with a cid image"] = crlf(`Content-Type: multipart/related; boundary="r"

--r
Content-Type: text/html

<p><img src="cid:logo@x"></p>
--r
Content-Type: image/png
Content-Transfer-Encoding: base64
Content-ID: <logo@x>

iVBORw0KGgo=
--r--
`)
	for name, raw := range raws {
		text, html, hasHTML, err := Body(raw)
		if err != nil {
			t.Errorf("%s: Body = %v", name, err)
			continue
		}
		wantText, wantHasHTML, err := BodyText(raw)
		if err != nil {
			t.Errorf("%s: BodyText = %v", name, err)
			continue
		}
		wantHTML, err := BodyHTML(raw)
		if err != nil {
			t.Errorf("%s: BodyHTML = %v", name, err)
			continue
		}
		if text != wantText || hasHTML != wantHasHTML || !slices.Equal(html, wantHTML) {
			t.Errorf("%s: Body = (%q, %q, %v); BodyText = (%q, %v), BodyHTML = %q",
				name, text, html, hasHTML, wantText, wantHasHTML, wantHTML)
		}
		if want, ok := knownText[name]; ok && text != want {
			t.Errorf("%s: Body text = %q, want %q", name, text, want)
		}
	}
	if _, _, hasHTML, err := Body(raws["html only"]); err != nil || !hasHTML {
		t.Errorf("an HTML-only message: hasHTML = %v, %v; want true", hasHTML, err)
	}
	if _, _, hasHTML, err := Body(raws["plain"]); err != nil || hasHTML {
		t.Errorf("a plain message: hasHTML = %v, %v; want false", hasHTML, err)
	}
}

// TestBodyParseErrorMatches: a message Body cannot parse is the parse error
// the wrappers report too (mimex.ErrParse).
func TestBodyParseErrorMatches(t *testing.T) {
	raw := []byte("this is not a header\x00\n")
	_, _, _, bodyErr := Body(raw)
	_, _, textErr := BodyText(raw)
	_, htmlErr := BodyHTML(raw)
	for name, err := range map[string]error{"Body": bodyErr, "BodyText": textErr, "BodyHTML": htmlErr} {
		if !errors.Is(err, ErrParse) {
			t.Errorf("%s = %v, want ErrParse", name, err)
		}
	}
}

// mixed is a multipart/mixed message of parts.
func mixed(parts ...string) []byte {
	return []byte("MIME-Version: 1.0\r\n" + multipart("mixed", "m", parts...))
}

// TestBodyShowsEveryPartOfAMixed: text after a file of a multipart/mixed is
// part of the body, in order, in the text and in the HTML. A
// multipart/alternative still gives one form.
func TestBodyShowsEveryPartOfAMixed(t *testing.T) {
	plain := func(s string) string { return part("text/plain; charset=utf-8", "quoted-printable", []byte(s)) }
	rich := func(s string) string { return part("text/html; charset=utf-8", "quoted-printable", []byte(s)) }
	alternative := func(parts ...string) string { return multipart("alternative", "a", parts...) }
	pre := func(s string) string { return `<div style="white-space:pre-wrap">` + s + `</div>` }
	pdf := part("application/pdf", "base64", pdfData, `Content-Disposition: inline; filename="plan.pdf"`)
	photo := part("image/jpeg", "base64", pngData, `Content-Disposition: inline; filename="photo.jpg"`)
	for _, tc := range []struct {
		name    string
		raw     []byte
		text    string
		html    []string
		hasHTML bool
	}{
		{"text around a file", mixed(plain("Before."), pdf, plain("After.")), "Before.\n\nAfter.", nil, false},
		{"text around photos", mixed(plain("One.\r\n\r\n"), photo, plain("\r\n\r\nTwo."), photo, plain("Three.")),
			"One.\n\nTwo.\n\nThree.", nil, false},
		{"blank text around a file", mixed(plain("\r\n"), pdf, plain("After."), pdf, plain(" \r\n")), "After.", nil, false},
		{"HTML around a file", mixed(rich("<p>Before.</p>"), pdf, rich("<p>After.</p>")),
			"Before.\n\nAfter.", []string{"<p>Before.</p>", "<p>After.</p>"}, true},
		{"text, then HTML", mixed(plain("a <b>  c\r\nd"), pdf, rich("<p>After.</p>")),
			"a <b>  c\nd\n\nAfter.", []string{pre("a &lt;b&gt;  c<br>d"), "<p>After.</p>"}, true},
		{"text, then blank HTML", mixed(plain("Before."), pdf, rich(" \r\n")), "Before.", nil, true},
		{"alternative with a mixed inside", []byte(alternative(plain("Before. After."),
			multipart("mixed", "m", rich("<p>Before.</p>"), pdf, rich("<p>After.</p>")))),
			"Before. After.", []string{"<p>Before.</p>", "<p>After.</p>"}, true},
		{"alternative, then a list's footer", mixed(alternative(plain("Hello."), rich("<p>Hello!</p>")), plain("Footer.")),
			"Hello.\n\nFooter.", []string{"<p>Hello!</p>", pre("Footer.")}, true},
		{"alternatives around a file", mixed(alternative(plain("Before."), rich("<p>Before!</p>")), pdf,
			alternative(rich("<p>After!</p>"), plain("After."))),
			"Before.\n\nAfter.", []string{"<p>Before!</p>", "<p>After!</p>"}, true},
		{"related gives its first HTML", []byte(multipart("related", "r", rich("<p>Page.</p>"), rich("<p>Frame.</p>"))),
			"Page.", []string{"<p>Page.</p>"}, true},
		{"attached and named text is no body", mixed(plain("Before."),
			part("text/plain", "", noteData, `Content-Disposition: attachment; filename="notes.txt"`),
			part(`text/html; name="page.html"`, "", noteData), plain("After.")), "Before.\n\nAfter.", nil, false},
		{"text after a corrupt part", mixed(plain("Before."),
			"Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\nQUJD!!!!\r\n", plain("After.")),
			"Before.\n\nABC\n\nAfter.", nil, false},
	} {
		text, html, hasHTML, err := Body(tc.raw)
		if err != nil || text != tc.text || !slices.Equal(html, tc.html) || hasHTML != tc.hasHTML {
			t.Errorf("%s: Body = %q, %q, %v, %v; want %q, %q, %v", tc.name, text, html, hasHTML, err, tc.text, tc.html, tc.hasHTML)
		}
	}
}
