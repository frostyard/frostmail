package mimex

import (
	"errors"
	"io"
	"math"
	"reflect"

	"golang.org/x/net/html"
)

const (
	// maxHTMLTree is the most bytes a document's tree may take, as treeFeed
	// counts them. What it takes in memory is of that order.
	maxHTMLTree = 192 << 20
	// maxTagSeparators bounds the characters that can end an attribute, in a
	// tag of longTag bytes or more: the tokenizer lists a tag's attributes.
	maxTagSeparators = 1 << 20
	longTag          = 1 << 20
	nodeBytes        = 112 // an html.Node
	attributeBytes   = 48  // an html.Attribute
	// copiedText is the weight of the text of a copied attribute. The tree
	// shares it with the first one, but the sanitized page has it each time.
	copiedText = 16
)

// ErrHTMLSize means that the tree of an HTML document would take too much
// memory.
var ErrHTMLSize = errors.New("mimex: the HTML is too large to parse")

// errParserFields means that html.Parse no longer has the fields treeFeed
// reads.
var errParserFields = errors.New("mimex: the HTML parser has changed")

// ParseHTML is html.Parse, except that it stops with ErrHTMLSize before the
// tree takes much more memory than maxHTMLTree.
func ParseHTML(src string) (*html.Node, error) {
	return parseHTML(newTreeFeed(src, maxHTMLTree))
}

func parseHTML(f *treeFeed) (*html.Node, error) {
	return html.ParseWithOptions(f, parserOption(html.ParseOptionEnableScripting(true), f.watch))
}

// parserOption makes a parse option that shows fn the parser. The type of the
// parser, P, has no name outside its package: it comes from another option.
func parserOption[P any](_ func(P), fn func(parser any)) func(P) {
	return func(p P) { fn(p) }
}

// treeFeed gives the parser a document one token at a time, and counts what
// each adds to the tree.
//
// The size of a document does not bound its tree. A formatting element that is
// still open when its parent ends, such as the <b> in <p><b>x<p>y, is opened
// again in what follows, with a copy of its attributes: 500 of them come back
// for each later <p>x. Only the parser knows which, so treeFeed looks at its
// list of active formatting elements. It reads the parser and changes nothing
// in it.
type treeFeed struct {
	src    *htmlSource
	tokens *html.Tokenizer
	next   string // what is left of the token to give
	start  bool   // the token before was a start tag

	open, active reflect.Value // the parser's oe and afe, each a []*html.Node
	seen         []uintptr     // the elements of active at the last look

	size, limit int
}

func newTreeFeed(src string, limit int) *treeFeed {
	f := &treeFeed{src: &htmlSource{src: src, check: longTag}, limit: limit}
	f.tokens = html.NewTokenizer(f.src)
	return f
}

// watch keeps the 2 lists of the parser.
func (f *treeFeed) watch(parser any) {
	v := reflect.Indirect(reflect.ValueOf(parser))
	list := reflect.TypeFor[[]*html.Node]()
	if v.Kind() != reflect.Struct {
		return
	}
	open, active := v.FieldByName("oe"), v.FieldByName("afe")
	if open.IsValid() && active.IsValid() && open.Type().ConvertibleTo(list) && active.Type().ConvertibleTo(list) {
		f.open, f.active = open, active
	}
}

// Read is called when the parser has worked through every token before, or
// all but a last text, which only ends where the next tag begins.
func (f *treeFeed) Read(b []byte) (int, error) {
	if f.next == "" {
		if err := f.advance(); err != nil {
			return 0, err
		}
	}
	n := copy(b, f.next)
	f.next = f.next[n:]
	return n, nil
}

func (f *treeFeed) advance() error {
	if !f.open.IsValid() {
		return errParserFields
	}
	f.countReopened()
	// In SVG and MathML the parser reads CDATA, and tags in a <style>.
	foreign := false
	if n := f.open.Len(); n > 0 {
		foreign = f.open.Index(n-1).Elem().FieldByName("Namespace").Len() > 0
	}
	f.tokens.AllowCDATA(foreign)
	if f.start && foreign {
		f.tokens.NextIsNotRawText()
	}
	kind := f.tokens.Next()
	if kind == html.ErrorToken {
		if err := f.tokens.Err(); !errors.Is(err, io.EOF) {
			return err
		}
		f.next = f.src.rest() // a tag without its end
	} else {
		f.next = f.src.took(f.tokens.Raw())
	}
	if f.next == "" {
		return io.EOF
	}
	f.start = kind == html.StartTagToken || kind == html.SelfClosingTagToken
	f.size += len(f.next)
	switch {
	case f.start:
		f.size += nodeBytes
		for _, more := f.tokens.TagName(); more; {
			_, _, more = f.tokens.TagAttr()
			f.size += attributeBytes
		}
	case kind != html.EndTagToken:
		f.size += nodeBytes
	default:
		// The parser makes an element of these 2 end tags.
		if name, _ := f.tokens.TagName(); string(name) == "p" || string(name) == "br" {
			f.size += nodeBytes
		}
	}
	if f.size > f.limit {
		return ErrHTMLSize
	}
	return nil
}

// countReopened adds the formatting elements opened again since the last look.
// They are copies, at the end of the list.
func (f *treeFeed) countReopened() {
	n := f.active.Len()
	same := n
	for ; same > 0; same-- {
		if same <= len(f.seen) && f.seen[same-1] == f.active.Index(same-1).Pointer() {
			break
		}
	}
	f.seen = f.seen[:min(same, len(f.seen))]
	for i := same; i < n; i++ {
		e := f.active.Index(i)
		f.seen = append(f.seen, e.Pointer())
		if html.NodeType(e.Elem().FieldByName("Type").Uint()) != html.ElementNode {
			continue // the mark of a table cell
		}
		attrs := e.Elem().FieldByName("Attr")
		f.size += nodeBytes + attributeBytes*attrs.Len()
		for j := range attrs.Len() {
			a := attrs.Index(j)
			f.size += copiedText * (a.FieldByName("Key").Len() + a.FieldByName("Val").Len())
		}
	}
}

// htmlSource gives a tokenizer a document, and stops with ErrHTMLSize in a tag
// with very many attributes.
type htmlSource struct {
	src     string
	token   int // where the current token starts
	read    int // how much of src was read
	check   int // the length of the current token at which to look at it
	counted int // where separators stops
	// separators counts what can end an attribute in the current token.
	separators int
}

// took ends the current token, which is raw, and returns it.
func (s *htmlSource) took(raw []byte) string {
	t := s.src[s.token : s.token+len(raw)]
	s.token += len(raw)
	s.check, s.counted, s.separators = longTag, s.token, 0
	return t
}

// rest ends the document and returns what is left of it.
func (s *htmlSource) rest() string {
	t := s.src[s.token:]
	s.token = len(s.src)
	return t
}

// withoutAttributes is what is left of the document, with the tag Read stopped
// in as an end tag: the tokenizer keeps no attributes of those.
func (s *htmlSource) withoutAttributes() *htmlSource {
	return &htmlSource{src: "</" + s.src[s.token+1:], check: math.MaxInt}
}

func (s *htmlSource) Read(b []byte) (int, error) {
	if size := s.read - s.token; size >= s.check {
		for ; s.counted < s.read; s.counted++ {
			switch s.src[s.counted] {
			case ' ', '\t', '\r', '\n', '\f', '/', '"', '\'':
				s.separators++
			}
		}
		if s.separators > maxTagSeparators && s.src[s.token] == '<' && isLetter(s.src[s.token+1]) {
			return 0, ErrHTMLSize
		}
		b = b[:min(len(b), size/8)] // to look again before the tag is much longer
	}
	if s.read == len(s.src) {
		return 0, io.EOF
	}
	n := copy(b, s.src[s.read:])
	s.read += n
	return n, nil
}

func isLetter(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }
