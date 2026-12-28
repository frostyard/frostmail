package mimex

import (
	"io"
	"strings"

	"github.com/emersion/go-message"
)

// maxJoined bounds the text parts JoinedBody reads for one body, in bytes.
const maxJoined = 1 << 20

// JoinedBody is Body, except that it also gives the text after an inline
// file, such as a PDF or a photo in the middle of a letter. When a
// multipart/mixed message has such text, no multipart in it, and body text of
// one kind (all plain or all HTML) of at most maxJoined bytes, text is that
// of every body part in order, with a blank line between 2, docs holds every
// HTML part, and hasHTML says which kind it is. A text or HTML file marked
// inline is not body text when some text comes before it. Any other message,
// such as one whose first HTML part is empty, gives what Body gives.
//
// Each of docs is a document of its own: sanitize them one by one, so that
// what one leaves open cannot swallow the next.
func JoinedBody(raw []byte) (text string, docs []string, hasHTML bool, err error) {
	b, err := readBodyParts(raw)
	if err != nil {
		return "", nil, false, err
	}
	joined := b.joined()
	if joined == nil {
		if strings.TrimSpace(b.html) != "" {
			docs = []string{b.html}
		}
		return b.text(), docs, b.hasHTML, nil
	}
	isHTML := b.later.html
	if isHTML {
		docs = joined
	}
	var texts []string
	for _, s := range joined {
		if s = readable(s, isHTML); s != "" {
			texts = append(texts, s)
		}
	}
	return strings.Join(texts, "\n\n"), docs, isHTML, nil
}

// laterParts collects the body text Body leaves out: the text parts after the
// first of their kind.
type laterParts struct {
	mixed     bool     // the message is a multipart/mixed
	nested    bool     // a multipart is in it
	plain     bool     // a plain part is body text, not a file after some text
	html      bool     // an HTML part is body text, not a file after some text
	file      bool     // an inline file was seen
	afterFile bool     // one of texts comes after an inline file
	texts     []string // the parts that have text, as valid UTF-8
	size      int      // bytes read for texts
}

// multipart records a multipart container.
func (l *laterParts) multipart(path []int, mediaType string) {
	if len(path) == 0 {
		l.mixed = mediaType == "multipart/mixed"
	} else {
		l.nested = true
	}
}

// add reads one more text part. A damaged one gives what comes before the
// fault, and never fails the body.
func (l *laterParts) add(part *message.Entity, isHTML bool) {
	if !l.mixed || l.nested || l.size > maxJoined {
		return
	}
	data, _ := io.ReadAll(io.LimitReader(part.Body, int64(maxJoined-l.size)+1))
	l.size += len(data)
	s := strings.ToValidUTF8(string(data), "\uFFFD")
	if readable(s, isHTML) == "" {
		return
	}
	l.texts = append(l.texts, s)
	l.afterFile = l.afterFile || l.file
}

// joined returns the body parts to show together, or nil when the message is
// not one JoinedBody joins.
func (b *bodyParts) joined() []string {
	first, l := b.plain, b.later
	if l.html {
		first = b.html
	}
	if !l.mixed || l.nested || !l.afterFile || l.plain && l.html || len(first)+l.size > maxJoined {
		return nil
	}
	if strings.TrimSpace(first) == "" {
		if l.html {
			return nil
		}
		return l.texts
	}
	return append([]string{strings.ToValidUTF8(first, "\uFFFD")}, l.texts...)
}

// readable is the text a reader sees of a text part's content.
func readable(content string, isHTML bool) string {
	if isHTML {
		content = HTMLToText(content)
	}
	return tidyLines(content)
}

// isInlineFile reports whether a part is a file marked inline: it has a name,
// or is neither text nor a message. A multipart is a container, not a file.
func isInlineFile(mediaType string, params map[string]string, header *message.Header) bool {
	disp, dispParams, _ := header.ContentDisposition()
	if disp != "inline" || strings.HasPrefix(mediaType, "multipart/") {
		return false
	}
	return dispParams["filename"] != "" || params["name"] != "" ||
		!strings.HasPrefix(mediaType, "text/") && !strings.HasPrefix(mediaType, "message/")
}
