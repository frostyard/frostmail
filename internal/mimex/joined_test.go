package mimex

import (
	"slices"
	"strings"
	"testing"
)

// mixed is a multipart/mixed message of parts.
func mixed(parts ...string) []byte {
	return []byte("MIME-Version: 1.0\r\n" + multipart("mixed", "m", parts...))
}

func plainPart(s string, extra ...string) string {
	return part("text/plain; charset=utf-8", "quoted-printable", []byte(s), extra...)
}

func htmlPart(s string, extra ...string) string {
	return part("text/html; charset=utf-8", "quoted-printable", []byte(s), extra...)
}

var (
	inlinePDF   = part("application/pdf", "base64", pdfData, `Content-Disposition: inline; filename="plan.pdf"`)
	inlinePhoto = part("image/jpeg", "base64", pngData, "Content-Disposition: inline")
	inlineNotes = plainPart("Notes.", `Content-Disposition: inline; filename="notes.txt"`)
	inlinePage  = htmlPart("<p>Before!</p>", `Content-Disposition: inline; filename="page.html"`)
	attachedPDF = part("application/pdf", "base64", pdfData, `Content-Disposition: attachment; filename="plan.pdf"`)
)

// TestJoinedBody: the text after an inline file is part of the body, in order.
func TestJoinedBody(t *testing.T) {
	const damaged = "Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\nQUJD!!!!\r\n"
	for _, tc := range []struct {
		name string
		raw  []byte
		text string
		docs []string
	}{
		{"text around a PDF", mixed(plainPart("Before."), inlinePDF, plainPart("After.")), "Before.\n\nAfter.", nil},
		{"text around photos", mixed(plainPart("One.\r\n\r\n"), inlinePhoto, plainPart("\r\nTwo."), inlinePhoto, plainPart("Three.")),
			"One.\n\nTwo.\n\nThree.", nil},
		{"blank text before a file", mixed(plainPart("\r\n"), inlinePDF, plainPart("After.")), "After.", nil},
		{"HTML around a PDF", mixed(htmlPart("<p>Before.</p>"), inlinePDF, htmlPart("<p>After.</p>")),
			"Before.\n\nAfter.", []string{"<p>Before.</p>", "<p>After.</p>"}},
		{"HTML around a PDF, then blank HTML", mixed(htmlPart("<p>Before.</p>"), inlinePDF, htmlPart("<p>After.</p>"), inlinePDF, htmlPart("<p>&nbsp;<br></p>")),
			"Before.\n\nAfter.", []string{"<p>Before.</p>", "<p>After.</p>"}},
		{"a text file marked inline, first", mixed(inlineNotes, plainPart("After.")), "Notes.\n\nAfter.", nil},
		{"a text file marked inline, later", mixed(plainPart("Before."), inlineNotes, plainPart("After.")), "Before.\n\nAfter.", nil},
		{"plain around an HTML file marked inline", mixed(plainPart("Before."), inlinePage, plainPart("After.")), "Before.\n\nAfter.", nil},
		{"plain around a PDF, then an HTML file marked inline", mixed(plainPart("Before."), inlinePDF, plainPart("After."), inlinePage),
			"Before.\n\nAfter.", nil},
		{"HTML around a text file marked inline", mixed(htmlPart("<p>Before.</p>"), inlineNotes, htmlPart("<p>After.</p>")),
			"Before.\n\nAfter.", []string{"<p>Before.</p>", "<p>After.</p>"}},
		{"attached text", mixed(plainPart("Before."), inlinePDF,
			plainPart("Attached.", `Content-Disposition: attachment; filename="a.txt"`), plainPart("After.")), "Before.\n\nAfter.", nil},
		{"a damaged part", mixed(plainPart("Before."), inlinePDF, damaged, plainPart("After.")), "Before.\n\nABC\n\nAfter.", nil},
		{"an invalid byte", mixed(plainPart("Before."), inlinePDF, "Content-Type: text/plain\r\n\r\nAft\xffer.\r\n"), "Before.\n\nAft\uFFFDer.", nil},
	} {
		text, docs, hasHTML, err := JoinedBody(tc.raw)
		if err != nil || text != tc.text || !slices.Equal(docs, tc.docs) || hasHTML != (tc.docs != nil) {
			t.Errorf("%s: JoinedBody = %q, %q, %v, %v; want %q, %q", tc.name, text, docs, hasHTML, err, tc.text, tc.docs)
		}
	}
}

// TestJoinedBodyGivesTheFirstText: every other message has the body it always
// had, the first text and the first HTML.
func TestJoinedBodyGivesTheFirstText(t *testing.T) {
	alternative := multipart("alternative", "a", plainPart("Before."), htmlPart("<p>Before!</p>"))
	attached := strings.Replace(multipart("mixed", "n", plainPart("Attached.")), "\r\n\r\n",
		"\r\nContent-Disposition: attachment; filename=\"old\"\r\n\r\n", 1)
	page := []string{"<p>Before!</p>"}
	for _, tc := range []struct {
		name string
		raw  []byte
		text string
		docs []string
	}{
		{"no file", mixed(plainPart("Before."), plainPart("Footer.")), "Before.", nil},
		{"file after all text", mixed(plainPart("Before."), plainPart("Footer."), inlinePDF), "Before.", nil},
		{"attached file", mixed(plainPart("Before."), attachedPDF, plainPart("After.")), "Before.", nil},
		{"calendar", mixed(plainPart("Before."), part("text/calendar", "", noteData, "Content-Disposition: inline"), plainPart("After.")), "Before.", nil},
		{"plain, then HTML", mixed(plainPart("Before."), inlinePDF, htmlPart("<p>Before!</p>")), "Before.", page},
		{"HTML, then plain", mixed(htmlPart("<p>Before!</p>"), inlinePDF, plainPart("After.")), "After.", page},
		{"plain, then an HTML file marked inline", mixed(plainPart("Before."), inlinePage), "Before.", page},
		{"an HTML file marked inline, then plain", mixed(inlinePage, plainPart("After.")), "After.", page},
		{"blank text, an HTML file marked inline, then plain", mixed(plainPart("\r\n"), inlinePage, plainPart("After.")), "Before!", page},
		{"plain, an HTML file marked inline, then HTML", mixed(plainPart("Before."), inlinePage, htmlPart("<p>After!</p>")), "Before.", page},
		{"HTML, a text file marked inline, then plain", mixed(htmlPart("<p>Before!</p>"), inlineNotes, plainPart("After.")), "Notes.", page},
		{"no file in a multipart marked inline", []byte("Content-Disposition: inline\r\n" + string(mixed(plainPart("Before."), plainPart("After.")))), "Before.", nil},
		{"no file in a named multipart marked inline", []byte("Content-Disposition: inline; filename=mail\r\n" +
			string(mixed(htmlPart("<p>Before!</p>"), htmlPart("<p>After!</p>")))), "Before!", page},
		{"empty HTML before a file", mixed(htmlPart("\r\n"), inlinePhoto, htmlPart("<p>After!</p>")), "", nil},
		{"alternative, then plain", mixed(alternative, inlinePDF, plainPart("After.")), "Before.", page},
		{"alternative with a mixed in it", []byte(multipart("alternative", "a", plainPart("Before."),
			multipart("mixed", "m", htmlPart("<p>Before!</p>"), inlinePDF, htmlPart("<p>After!</p>")))), "Before.", page},
		{"related", []byte(multipart("related", "r", htmlPart("<p>Before!</p>"), inlinePhoto, htmlPart("<p>After!</p>"))), "Before!", page},
		{"related with a mixed root", []byte(multipart("related", "r",
			multipart("mixed", "m", htmlPart("<p>Before!</p>"), inlinePDF, htmlPart("<p>After!</p>")), inlinePhoto)), "Before!", page},
		{"attached multipart", mixed(plainPart("Before."), inlinePDF, attached), "Before.", nil},
		{"attached multipart after text", mixed(plainPart("Before."), inlinePDF, plainPart("After."), attached), "Before.", nil},
		{"long text", mixed(plainPart("Before."), inlinePDF, plainPart(strings.Repeat("After.\r\n", maxJoined/8+1))), "Before.", nil},
	} {
		text, docs, hasHTML, err := JoinedBody(tc.raw)
		if err != nil || text != tc.text || !slices.Equal(docs, tc.docs) {
			t.Errorf("%s: JoinedBody = %.80q, %q, %v; want %q, %q", tc.name, text, docs, err, tc.text, tc.docs)
		}
		first, html, firstHTML, err := Body(tc.raw)
		if err != nil || first != tc.text || len(tc.docs) > 0 && html != tc.docs[0] || hasHTML != firstHTML {
			t.Errorf("%s: Body = %q, %q, %v, %v; JoinedBody has HTML: %v", tc.name, first, html, firstHTML, err, hasHTML)
		}
	}
}
