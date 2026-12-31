package mimex

import (
	"errors"
	"io"
	"strings"
	"unicode"

	"github.com/emersion/go-message"
	"golang.org/x/net/html"
)

// maxJoined is the most bytes of text parts JoinedBody joins.
const maxJoined = 1 << 20

// JoinedBody is Body, except that in some messages it also gives the text
// after an inline file, such as a PDF or a photo in the middle of a letter.
// It does so for a multipart/mixed message with no multipart in it, whose text
// parts are all plain or all HTML, blank ones too, and have at most maxJoined
// bytes. text is then that of the parts that have any, in the order of the
// message, with a blank line between 2, and docs holds the first HTML part and
// the later ones that have text. Which text and HTML files marked inline count
// as text parts is in docs/design/rendering.md.
//
// When one of the HTML parts is too large to parse (ErrHTMLSize), docs is empty
// and text still has the text of every part.
//
// Any other message gives what Body gives. So does one whose first HTML part
// is empty, and one that sets laterParts.lost.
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
	toText := HTMLToText
	if b.later.large {
		toText = largeHTMLToText
	} else if b.later.html {
		docs = joined
	}
	var texts []string
	for _, s := range joined {
		if b.later.html {
			s = toText(s)
		}
		if s = tidyLines(s); s != "" {
			texts = append(texts, s)
		}
	}
	return strings.Join(texts, "\n\n"), docs, b.hasHTML, nil
}

// laterParts collects the text parts after the first of their kind, and what
// decides whether JoinedBody joins them.
type laterParts struct {
	mixed     bool     // the message is a multipart/mixed
	nested    bool     // a multipart is in it
	plain     bool     // a plain part counts as body text (bodyParts.visit)
	html      bool     // an HTML part counts as body text
	lost      bool     // text would be missing with nothing to show for it
	large     bool     // an HTML part with text is too large to parse
	file      bool     // an inline file was seen
	afterFile bool     // one of texts comes after an inline file
	texts     []string // the later parts that have text, as valid UTF-8
	size      int      // bytes read by add
}

// multipart records a multipart container.
func (l *laterParts) multipart(path []int, mediaType string) {
	if len(path) == 0 {
		l.mixed = mediaType == "multipart/mixed"
	} else {
		l.nested = true
	}
}

// add reads one more text part. One that cannot be read to its end, or whose
// text HTMLToText does not find, counts as lost.
func (l *laterParts) add(part *message.Entity, isHTML bool) {
	if !l.mixed || l.nested || l.size > maxJoined {
		return
	}
	data, err := io.ReadAll(io.LimitReader(part.Body, int64(maxJoined-l.size)+1))
	l.size += len(data)
	s := strings.ToValidUTF8(string(data), "\uFFFD")
	var lost, large bool
	if isHTML {
		lost, large = losesText(s)
	}
	if err != nil && !isDecodingError(err) || part.Header.Get(OmittedHeader) != "" || lost {
		l.lost = true
		return
	}
	// Known limit: a list item with only an image counts as text, since
	// HTMLToText writes a dash for it.
	if large && tidyLines(largeHTMLToText(s)) == "" || !large && readable(s, isHTML) == "" {
		return
	}
	l.large = l.large || large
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
	if !l.mixed || l.nested || l.lost || !l.afterFile || l.plain && l.html || len(first)+l.size > maxJoined {
		return nil
	}
	if strings.TrimSpace(first) == "" {
		if l.html {
			return nil
		}
		return l.texts
	}
	first = strings.ToValidUTF8(first, "\uFFFD")
	if l.html {
		lost, large := losesText(first)
		if lost {
			return nil
		}
		b.later.large = l.large || large
	}
	return append([]string{first}, l.texts...)
}

// losesText reports whether HTMLToText gives less text than the parsed
// document has, as for a <head> without its end tag, or whether the document
// cannot be parsed. Dashes do not count, since HTMLToText adds them to lists.
// large reports instead that the document is too large to tell.
func losesText(src string) (lost, large bool) {
	doc, err := ParseHTML(src)
	if errors.Is(err, ErrHTMLSize) {
		return false, true
	}
	return err != nil || textSize(doc) > runes(HTMLToText(src)), false
}

// textSize is runes of the text in n, without the elements HTMLToText skips.
func textSize(n *html.Node) int {
	if n.Type == html.TextNode {
		return runes(n.Data)
	}
	size := 0
	if n.Type != html.ElementNode || !isSkipped(n.Data) {
		for c := range n.ChildNodes() {
			size += textSize(c)
		}
	}
	return size
}

// runes counts the characters of s that are neither space nor a dash.
func runes(s string) int {
	n := 0
	for _, r := range s {
		if r != '-' && !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// readable is the text of a text part's content, "" when it is blank.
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
