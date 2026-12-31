package mimex

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// treeSize is what the tree of n takes, as treeFeed counts it.
func treeSize(n *html.Node) int {
	size := nodeBytes + len(n.Data) + attributeBytes*len(n.Attr)
	for _, a := range n.Attr {
		size += len(a.Key) + len(a.Val)
	}
	for c := range n.ChildNodes() {
		size += treeSize(c)
	}
	return size
}

// checkTree fails the test unless ParseHTML gives the tree html.Parse gives,
// and counts enough for it.
func checkTree(t *testing.T, src string) {
	t.Helper()
	want, wantErr := html.Parse(strings.NewReader(src))
	f := newTreeFeed(src, 1<<40)
	got, err := parseHTML(f)
	if (err == nil) != (wantErr == nil) || err != nil && err.Error() != wantErr.Error() {
		t.Fatalf("%q: error %v, want %v", src, err, wantErr)
	}
	if err != nil {
		return
	}
	if !sameTree(got, want) {
		var a, b bytes.Buffer
		_, _ = html.Render(&a, got), html.Render(&b, want)
		t.Fatalf("%q:\n%s\nwant\n%s", src, a.String(), b.String())
	}
	// Every tree has a document, html, head and body.
	if size := treeSize(want); size > 2*f.size+5*nodeBytes {
		t.Fatalf("%q: counted %d for a tree of %d", src, f.size, size)
	}
}

func sameTree(a, b *html.Node) bool {
	if a.Type != b.Type || a.Data != b.Data || a.DataAtom != b.DataAtom || a.Namespace != b.Namespace || len(a.Attr) != len(b.Attr) {
		return false
	}
	for i := range a.Attr {
		if a.Attr[i] != b.Attr[i] {
			return false
		}
	}
	x, y := a.FirstChild, b.FirstChild
	for ; x != nil && y != nil; x, y = x.NextSibling, y.NextSibling {
		if !sameTree(x, y) {
			return false
		}
	}
	return x == nil && y == nil
}

// Every document has the tree html.Parse gives it, and its count covers what
// the parser opens again, also around tables and in SVG and MathML, where the
// parser splits the text into other tokens.
func TestParseHTMLIsTheParser(t *testing.T) {
	pieces := []string{
		"<b>", "<b id=1>", "<b id=2 class=x>", "</b>", "<i>", "</i>", "<font color=red>", "</font>", "<nobr>", "</nobr>",
		`<a href="https://x.test">`, "</a>", "<code>", "<u>", "</u>", "<p>", "<p>", "</p>", "<div>", "<div>", "</div>", "</div>", "x", " ", "x &amp; y",
		"<table>", "</table>", "<tr>", "</tr>", "<td>", "</td>", "<th>", "<caption>", "</caption>", "<colgroup>", "<col>", "<tbody>",
		"<li>", "<ul>", "</ul>", "<h1>", "</h1>", "<button>", "</button>", "<br>", "</br>", "<br/>", "<hr>", `<img src="cid:a">`,
		"<svg>", "</svg>", "<svg/>", "<math>", "</math>", "<mi>", "<foreignObject>", "</foreignObject>", "<desc>", "<title>", "</title>", "<style>", "</style>", "<style/>",
		"<![CDATA[<p>x]]>", "<!-- c -->", "<!--", "<!doctype html>", "<script>", "</script>", "<textarea>", "</textarea>", "<select>", "<option>", "</select>",
		"<template>", "</template>", "<object>", "</object>", "<marquee>", "<head>", "</head>", "<body>", "</body>", "<html>", "</html>", "<frameset>", "<noscript>", "</noscript>",
		"<plaintext>", "<", "</", "<p", `<b title="`, `">`, "\x00", "é", "<iframe>", "</iframe>", "<xmp>", "</xmp>", "<form>", "</form>", "<input type=hidden>",
	}
	hostile, err := filepath.Glob("../render/testdata/hostile/*.html")
	if err != nil || len(hostile) == 0 {
		t.Fatalf("no hostile mail: %v", err)
	}
	for _, name := range hostile {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		checkTree(t, string(src))
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		// Few kinds of piece, so that they meet more often.
		few := make([]string, 2+r.IntN(12))
		for i := range few {
			few[i] = pieces[r.IntN(len(pieces))]
		}
		var src strings.Builder
		for range r.IntN(150) {
			src.WriteString(few[r.IntN(len(few))])
		}
		checkTree(t, src.String())
	}
}

func FuzzParseHTML(f *testing.F) {
	for _, s := range []string{"<p><b id=1><b id=2>x<p>y<p>z", "<svg><style><p>x</style></svg>", "<table><b>x<td>y</b></table>", "<svg><![CDATA[<p>]]></svg>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) { checkTree(t, src) })
}

// reopened is a document whose <b> elements come back in each of n later
// paragraphs.
func reopened(b string, n int) string { return "<p>" + b + strings.Repeat("<p>x", n) }

// A document may count up to the limit, and not a byte more. One past it is
// not read to its end.
func TestParseHTMLLimit(t *testing.T) {
	var many strings.Builder
	for i := range 400 {
		fmt.Fprintf(&many, "<b id=%d>", i)
	}
	for _, src := range []string{strings.Repeat("<br>", 5000), reopened(many.String(), 100), reopened(`<b title="`+strings.Repeat("y", 5000)+`">`, 100)} {
		f := newTreeFeed(src, 1<<40)
		if _, err := parseHTML(f); err != nil {
			t.Fatal(err)
		}
		size := f.size
		if _, err := parseHTML(newTreeFeed(src, size)); err != nil {
			t.Errorf("%.20q at its size: %v", src, err)
		}
		if doc, err := parseHTML(newTreeFeed(src, size-1)); !errors.Is(err, ErrHTMLSize) || doc != nil {
			t.Errorf("%.20q over the limit: %v", src, err)
		}
		half := newTreeFeed(src, size/2)
		if _, err := parseHTML(half); !errors.Is(err, ErrHTMLSize) || half.src.token > len(src)-150 {
			t.Errorf("%.20q far over the limit: %v after %d of %d bytes", src, err, half.src.token, len(src))
		}
	}
	// The count is of the tree, not of the document: 4 KB with tags that come
	// back cost more than 20 KB without.
	small, large := newTreeFeed(reopened(many.String(), 100), 1<<40), newTreeFeed(strings.Repeat("<br>", 5000), 1<<40)
	if _, err := parseHTML(small); err != nil {
		t.Fatal(err)
	}
	if _, err := parseHTML(large); err != nil || small.size < 5*large.size {
		t.Errorf("counted %d and %d, %v", small.size, large.size, err)
	}
}

// A tag with very many attributes is too large to parse, and the text around
// it stays. One with a long attribute is not.
func TestHTMLTagWithManyAttributes(t *testing.T) {
	const text = "Before\n\nAfter"
	for _, attrs := range []string{strings.Repeat(" a", maxTagSeparators*5/4), strings.Repeat(` a=">"`, maxTagSeparators/2)} {
		src := "<p>Before</p><p" + attrs + ">After</p>"
		if _, err := ParseHTML(src); !errors.Is(err, ErrHTMLSize) {
			t.Errorf("%.8q: %v", attrs, err)
		}
		if got := HTMLToText(src); got != text {
			t.Errorf("%.8q: text %.40q", attrs, got)
		}
	}
	src := `<p>Before</p><img src="data:image/png;base64,` + strings.Repeat("AAAA", 1<<19) + `"><p>After</p>`
	if _, err := ParseHTML(src); err != nil {
		t.Error(err)
	}
	if got := HTMLToText(src); got != text {
		t.Errorf("text %.40q", got)
	}
}

// tooLarge is HTML with the text s that is too large to parse.
func tooLarge(s string) string {
	return "<p>" + s + `<b title="` + strings.Repeat("y", 100<<10) + `">` + strings.Repeat("<p>.", 130)
}

func TestLargeBodyText(t *testing.T) {
	dots := strings.Repeat("\n\n.", 130)
	page := htmlPart("<html><head><title>T</title><body>" + tooLarge("Hello."))
	for _, tc := range []struct {
		name string
		raw  []byte
		want string
	}{
		{"only HTML, without </head>", []byte(page), "Hello." + dots},
		{"an alternative", []byte(multipart("alternative", "a", plainPart("Plain."), page)), "Plain."},
		{"an alternative in a mixed", mixed(multipart("alternative", "a", plainPart("Plain."), multipart("related", "r", page)), attachedPDF), "Plain."},
		{"a blank alternative", []byte(multipart("alternative", "a", plainPart(" \r\n"), page)), "Hello." + dots},
		{"plain, then HTML", mixed(plainPart("Plain."), page), "Plain.\n\nHello." + dots},
		{"HTML, then plain", mixed(page, plainPart("Plain.")), "Hello." + dots + "\n\nPlain."},
		{"an alternative without the HTML", mixed(multipart("alternative", "a", plainPart("Plain.")), page), "Plain.\n\nHello." + dots},
		{"no text", []byte(htmlPart("<br>")), ""},
	} {
		if got, err := LargeBodyText(tc.raw); err != nil || got != tc.want {
			t.Errorf("%s: %.60q, %v; want %.60q", tc.name, got, err, tc.want)
		}
	}
}

// Each part around an inline file keeps its text when one is too large to
// parse, and there is no HTML to show.
func TestJoinedBodyWithLargeHTML(t *testing.T) {
	dots := strings.Repeat("\n\n.", 130)
	first, last := htmlPart("<p>First.</p>"), htmlPart("<p>Last.</p>")
	large := htmlPart("<html><head><title>T</title><body>" + tooLarge("Large."))
	for _, tc := range []struct {
		raw  []byte
		want string
	}{
		{mixed(large, inlinePDF, last), "Large." + dots + "\n\nLast."},
		{mixed(first, inlinePDF, large), "First.\n\nLarge." + dots},
		{mixed(first, inlinePDF, large, inlinePhoto, last), "First.\n\nLarge." + dots + "\n\nLast."},
	} {
		text, docs, hasHTML, err := JoinedBody(tc.raw)
		if err != nil || text != tc.want || docs != nil || !hasHTML {
			t.Errorf("JoinedBody = %.60q, %d docs, %v, %v; want %.60q", text, len(docs), hasHTML, err, tc.want)
		}
	}
}
