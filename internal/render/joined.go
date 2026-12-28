package render

import (
	"encoding/json/jsontext"
	"errors"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/mimex"
)

const (
	// maxLaterImages bounds the image bytes embedded in a page when an HTML
	// part after the first adds one: an image past it keeps its mailpart URL.
	// A remote image that the first part shows too is not added by a later one.
	maxLaterImages = 6 << 20
	// maxJoinedReply bounds a page of several HTML parts and its text, as
	// JSON. It leaves 2 MiB of a message to the app for the rest, such as a
	// signature.
	maxJoinedReply = api.MaxMessageSize - 2<<20
)

// partStyle is for an HTML part shown with others: display:flow-root contains
// its floats and stops its margins from collapsing with those around it, and
// the clip-path cuts off what it would paint above its top.
const partStyle = "display:flow-root;clip-path:inset(0 -9999px -9999px)"

// sanitizePart is sanitizeHTML for an HTML part shown with others. Its <style>
// elements are left out, since their rules would apply to every part.
func sanitizePart(src string, resolve imageResolver) (string, error) {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return "", err
	}
	removeStyles(doc)
	clean, err := sanitizeTree(doc, resolve)
	if err != nil || strings.TrimSpace(clean) == "" {
		return "", err
	}
	return `<div style="` + partStyle + `">` + clean + `</div>`, nil
}

// sanitizeLater is sanitizePart of the HTML parts after the first. A part with
// no text left is an error: it had some, and would vanish from the page.
func sanitizeLater(docs []string, resolve imageResolver) (string, error) {
	var page strings.Builder
	for _, doc := range docs {
		clean, err := sanitizePart(doc, resolve)
		if err != nil {
			return "", err
		}
		if mimex.HTMLToText(clean) == "" {
			return "", errors.New("render: no text left in the HTML after an inline file")
		}
		page.WriteString(clean)
	}
	return page.String(), nil
}

func removeStyles(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.DataAtom == atom.Style {
			n.RemoveChild(c)
		} else {
			removeStyles(c)
		}
		c = next
	}
}

// fitsReply reports whether a page of several HTML parts and its text are
// within maxJoinedReply.
func fitsReply(r Rendering) bool {
	size := 0
	for _, s := range []string{r.HTML, r.Text} {
		quoted, err := jsontext.AppendQuote(nil, s)
		if err != nil {
			return false
		}
		size += len(quoted)
	}
	return size <= maxJoinedReply
}
