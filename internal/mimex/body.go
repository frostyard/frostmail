package mimex

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset"
)

// Body returns a raw RFC 5322 message's readable body in one parse of its
// MIME tree: its text, the HTML documents to show in order, and whether the
// message carries HTML. BodyText and BodyHTML are its halves.
//
// The parts of a multipart/mixed are all shown, in order. A
// multipart/alternative or multipart/related gives one form: for the text its
// first plain one, for the HTML its first one with HTML.
func Body(raw []byte) (text string, docs []string, hasHTML bool, err error) {
	root, err := message.Read(bytes.NewReader(raw))
	if err != nil && !isDecodingError(err) {
		return "", nil, false, parseFailed(fmt.Errorf("mimex: read message: %w", err))
	}
	if root == nil {
		return "", nil, false, parseFailed(errors.New("mimex: read message: no entity"))
	}

	var w bodyWalk
	f := w.forms(root)
	var texts []string
	for _, p := range f.text {
		if t := p.asText(); t != "" {
			texts = append(texts, t)
		}
	}
	if slices.ContainsFunc(f.shown, isHTML) {
		for _, p := range f.shown {
			docs = append(docs, p.asHTML())
		}
	}
	return strings.Join(texts, "\n\n"), docs, w.hasHTML, nil
}

// BodyText returns the readable text of a raw RFC 5322 message and whether
// the message carries an HTML part. The text is that of the text/plain parts,
// and text made from a text/html part that has no plain form; a blank line
// separates 2 parts. Attachments and forwarded messages are never the body.
func BodyText(raw []byte) (string, bool, error) {
	text, _, hasHTML, err := Body(raw)
	if err != nil {
		return "", false, err
	}
	return text, hasHTML, nil
}

// BodyHTML returns the body as HTML documents decoded to UTF-8, to show in
// order, or nil when the message has no HTML to show. Each is a document of
// its own, so that an element or comment one leaves open cannot swallow the
// next: sanitize them one by one. A plain part among them is escaped.
func BodyHTML(raw []byte) ([]string, error) {
	_, docs, _, err := Body(raw)
	return docs, err
}

// bodyPart is the decoded content of one text part that is not blank.
type bodyPart struct {
	content string
	html    bool
}

func isHTML(p bodyPart) bool { return p.html }

func (p bodyPart) asText() string {
	if p.html {
		return tidyLines(HTMLToText(p.content))
	}
	return tidyLines(p.content)
}

func (p bodyPart) asHTML() string {
	if p.html {
		return p.content
	}
	// pre-wrap keeps runs of spaces; <br> keeps the lines in a quoted
	// message whose reader ignores pre-wrap.
	return `<div style="white-space:pre-wrap">` +
		strings.ReplaceAll(html.EscapeString(tidyLines(p.content)), "\n", "<br>") + `</div>`
}

// bodyForms is what an entity adds to the body: the parts its text is made
// from and the parts shown as HTML. They differ where a multipart/alternative
// has both forms.
type bodyForms struct {
	text, shown []bodyPart
}

// bodyWalk walks a message's MIME tree for its body.
type bodyWalk struct {
	hasHTML bool
}

// forms returns the forms of an entity. A multipart that breaks off keeps the
// parts before the break.
func (w *bodyWalk) forms(e *message.Entity) bodyForms {
	mr := e.MultipartReader()
	if mr == nil {
		return w.leaf(e)
	}
	var parts []bodyForms
	for {
		part, err := mr.NextPart()
		if part == nil || (err != nil && !isDecodingError(err)) {
			break
		}
		parts = append(parts, w.forms(part))
	}
	switch mediaType, _, _ := e.Header.ContentType(); mediaType {
	case "multipart/alternative", "multipart/related":
		return oneForm(parts)
	}
	var all bodyForms
	for _, p := range parts {
		all.text = append(all.text, p.text...)
		all.shown = append(all.shown, p.shown...)
	}
	return all
}

// leaf returns the forms of an entity that is not a multipart.
func (w *bodyWalk) leaf(e *message.Entity) bodyForms {
	mediaType, params, _ := e.Header.ContentType()
	if mediaType != "text/plain" && mediaType != "text/html" || notBodyText(params, &e.Header) {
		return bodyForms{}
	}
	p := bodyPart{content: readBody(e), html: mediaType == "text/html"}
	w.hasHTML = w.hasHTML || p.html
	if strings.TrimSpace(p.content) == "" {
		return bodyForms{}
	}
	return bodyForms{text: []bodyPart{p}, shown: []bodyPart{p}}
}

// oneForm picks from the parts of a multipart that says the same more than
// once: the first plain text, and the first part with HTML. Each falls back
// to the first part that has any.
func oneForm(parts []bodyForms) bodyForms {
	var out bodyForms
	var plain, rich bool
	for _, p := range parts {
		if len(p.text) > 0 && !plain {
			if plain = !slices.ContainsFunc(p.text, isHTML); plain || out.text == nil {
				out.text = p.text
			}
		}
		if len(p.shown) > 0 && !rich {
			if rich = slices.ContainsFunc(p.shown, isHTML); rich || out.shown == nil {
				out.shown = p.shown
			}
		}
	}
	return out
}

// notBodyText reports whether a text part is an attachment rather than
// readable body text: its disposition says so, or it is named but not marked
// inline.
func notBodyText(params map[string]string, header *message.Header) bool {
	disp, dispParams, _ := header.ContentDisposition()
	if disp == "attachment" {
		return true
	}
	return disp != "inline" && (dispParams["filename"] != "" || params["name"] != "")
}

// readBody reads a part's decoded body. An unknown charset or encoding leaves
// the bytes as read, and a corrupt or cut part gives what comes before the
// fault.
func readBody(part *message.Entity) string {
	b, _ := io.ReadAll(part.Body)
	return string(b)
}

// isDecodingError reports whether err only says go-message does not know
// the charset or transfer encoding, which still leaves the bytes readable.
func isDecodingError(err error) bool {
	return message.IsUnknownCharset(err) || message.IsUnknownEncoding(err)
}

// tidyLines normalizes line endings, trims trailing whitespace from every
// line except the signature separator "-- " (RFC 3676, 4.3), and drops the
// leading and trailing blank lines so the result begins and ends with text.
func tidyLines(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if line == "-- " {
			continue
		}
		lines[i] = strings.TrimRightFunc(line, unicode.IsSpace)
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}
