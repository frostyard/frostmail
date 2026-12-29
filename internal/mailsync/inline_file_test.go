package mailsync_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
)

// inlineMessage is a multipart/mixed message of parts, each its header
// lines, a blank line and its body.
func inlineMessage(subject string, parts ...string) string {
	return "From: Bob <bob@x.test>\r\nTo: ann@x.test\r\nSubject: " + subject + "\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n" +
		strings.Join(parts, "\r\n--b\r\n") + "\r\n--b--\r\n"
}

const (
	textBefore  = "Content-Type: text/plain\r\n\r\nBefore."
	textAfter   = "Content-Type: text/plain\r\n\r\nAfter."
	inlineNotes = "Content-Type: text/plain\r\nContent-Disposition: inline; filename=notes.txt\r\n\r\nBefore."
	inlinePDF   = "Content-Type: application/pdf\r\nContent-Disposition: inline; filename=plan.pdf\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\nJVBERi0xLjQK"
	inlinePhoto = "Content-Type: image/jpeg\r\nContent-Disposition: inline; filename=photo.jpg\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n/9j/4AAQ"
	inlineLogo = "Content-Type: image/png\r\nContent-ID: <logo@x>\r\nContent-Disposition: inline; filename=logo.png\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\niVBORw0KGgo="
	attachedCSV = "Content-Type: text/csv\r\nContent-Disposition: attachment; filename=q3.csv\r\n\r\na,b"
)

func fileNames(d *api.Draft) []string {
	var names []string
	for _, a := range d.Attachments {
		names = append(names, a.Filename)
	}
	return names
}

// TestAFileMarkedInline: a named file marked inline has a paperclip and a
// size, and goes with a forward and a reopened draft. An image marked inline
// does not. A text file marked inline is shown too when it is the first text.
func TestAFileMarkedInline(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	for _, tc := range []struct {
		subject string
		parts   []string
		text    string
		files   []string
		sizes   map[string]int64
	}{
		{"File", []string{textBefore, inlinePDF, inlinePhoto, inlineLogo, textAfter}, "Before.\n\nAfter.", []string{"plan.pdf"}, map[string]int64{"2": 9}},
		{"Text", []string{inlineNotes}, "Before.", []string{"notes.txt"}, map[string]int64{"1": 7}},
		{"Images", []string{textBefore, inlinePhoto, inlineLogo, textAfter}, "Before.\n\nAfter.", nil, nil},
	} {
		raw := inlineMessage(tc.subject, tc.parts...)
		id := h.deliver("INBOX", raw, tc.subject)
		m, err := h.c.Message().Get(ctx, &api.MessageGetParams{ID: id})
		if err != nil {
			t.Fatal(err)
		}
		if m.Summary.HasAttachments != (tc.files != nil) {
			t.Errorf("%s: hasAttachments = %v", tc.subject, m.Summary.HasAttachments)
		}
		r, err := h.c.Message().Render(ctx, &api.MessageRenderParams{ID: id})
		if err != nil {
			t.Fatal(err)
		}
		if r.Text != tc.text || r.HTML != "" {
			t.Errorf("%s: the reader shows %q, %q", tc.subject, r.Text, r.HTML)
		}
		if !maps.Equal(r.AttachmentSizes, tc.sizes) {
			t.Errorf("%s: attachment sizes = %v, want %v", tc.subject, r.AttachmentSizes, tc.sizes)
		}
		fwd, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindForward, SourceID: &id})
		if err != nil {
			t.Fatal(err)
		}
		if got := fileNames(fwd); !slices.Equal(got, tc.files) {
			t.Errorf("%s: forwarded files = %q, want %q", tc.subject, got, tc.files)
		}
		draft := h.deliver("Drafts", raw, tc.subject, imap.FlagDraft)
		opened, err := h.c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: draft})
		if err != nil {
			t.Fatal(err)
		}
		if got := fileNames(opened); !slices.Equal(got, tc.files) {
			t.Errorf("%s: files of the reopened draft = %q, want %q", tc.subject, got, tc.files)
		}
	}
}

// TestTextAfterAnInlineFile: the text after a file marked inline is in the
// reader, a reply, a forward and a reopened draft, for plain text and for
// HTML, when the message is fetched and when it is stored. An invalid byte in
// it breaks none of them.
func TestTextAfterAnInlineFile(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	const (
		htmlBefore = "Content-Type: text/html\r\n\r\n<p>Before.</p>"
		htmlAfter  = "Content-Type: text/html\r\n\r\n<p>After.</p>"
		inlinePage = "Content-Type: text/html\r\nContent-Disposition: inline; filename=page.html\r\n\r\n<p>Page.</p>"
		open       = `<div style="display:flow-root;clip-path:inset(0 -9999px -9999px)">`
		page       = open + "<p>Before.</p></div>" + open + "<p>After.</p></div>"
	)
	for _, tc := range []struct {
		subject string
		parts   []string
		text    string
		html    string // the reader's
		quoted  string // in a reply, a forward and a reopened draft
	}{
		{"Plain", []string{textBefore, inlinePDF, textAfter}, "Before.\n\nAfter.", "", "<p>Before.<br><br>After.</p>"},
		{"HTML", []string{htmlBefore, inlinePhoto, htmlAfter}, "Before.\n\nAfter.", page, page},
		{"Page", []string{textBefore, inlinePage, textAfter}, "Before.\n\nAfter.", "", "<p>Before.<br><br>After.</p>"},
		{"Notes", []string{htmlBefore, inlineNotes, htmlAfter}, "Before.\n\nAfter.", page, page},
		{"Invalid", []string{textBefore, inlinePDF, textAfter + "\xff"}, "Before.\n\nAfter.\uFFFD", "", "<p>Before.<br><br>After.\uFFFD</p>"},
	} {
		raw := inlineMessage(tc.subject, tc.parts...)
		id := h.deliver("INBOX", raw, tc.subject)
		for range 2 { // fetched, then stored
			r, err := h.c.Message().Render(ctx, &api.MessageRenderParams{ID: id})
			if err != nil {
				t.Fatal(err)
			}
			if r.Text != tc.text || r.HTML != tc.html {
				t.Errorf("%s: the reader shows %q, %q", tc.subject, r.Text, r.HTML)
			}
		}
		for _, kind := range []api.DraftKind{api.DraftKindReply, api.DraftKindForward} {
			d, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: kind, SourceID: &id})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(d.Content.HTML, tc.quoted) {
				t.Errorf("%s: %s quotes %q", tc.subject, kind, d.Content.HTML)
			}
		}
		draft := h.deliver("Drafts", raw, tc.subject, imap.FlagDraft)
		opened, err := h.c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: draft})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(opened.Content.HTML, tc.quoted) {
			t.Errorf("%s: the reopened draft has %q", tc.subject, opened.Content.HTML)
		}
	}
}

// TestACorruptFileMarkedInline is left out of a forward and of a reopened
// draft, which keep the attachment after it.
func TestACorruptFileMarkedInline(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	raw := inlineMessage("Corrupt", textBefore, strings.Replace(inlinePDF, "JVBE", "JV!!", 1), attachedCSV)

	id := h.deliver("INBOX", raw, "Corrupt")
	fwd, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindForward, SourceID: &id})
	if err != nil {
		t.Fatal(err)
	}
	if got := fileNames(fwd); !slices.Equal(got, []string{"q3.csv"}) {
		t.Errorf("forwarded files = %q", got)
	}

	id = h.deliver("Drafts", raw, "Corrupt", imap.FlagDraft)
	opened, err := h.c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: id})
	if err != nil {
		t.Fatal(err)
	}
	if got := fileNames(opened); !slices.Equal(got, []string{"q3.csv"}) {
		t.Errorf("files of the reopened draft = %q", got)
	}
}
