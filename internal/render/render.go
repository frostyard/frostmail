// Package render prepares stored messages for the reader: sanitized HTML whose
// images are embedded as data: URLs (WebKitGTK does not load the app's
// mailpart:// scheme inside the reader's frame), inline parts decoded into
// the parts cache, and remote images fetched only when allowed
// (docs/design/rendering.md, ADR-0005).
package render

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/frostyard/std/problems"

	"github.com/frostyard/frostmail/internal/mimex"
)

// PartURL is the prefix of every URL the app resolves through the parts cache.
const PartURL = "mailpart://localhost/"

// MaxEmbeddedBytes bounds the image bytes one rendering embeds as data:
// URLs; images past it keep their mailpart URL.
const MaxEmbeddedBytes = 16 << 20

// embeddable are the image types embedded as data: URLs: those the
// sanitizer admits in data: URLs.
var embeddable = map[string]string{"png": "image/png", "gif": "image/gif", "jpg": "image/jpeg", "webp": "image/webp"}

// embedder turns cached images into data: URLs within limit bytes of images.
type embedder struct {
	parts *PartsCache
	limit int
	used  int
}

// url is the data: URL of the cached image rel, or its mailpart URL when it
// cannot be embedded.
func (e *embedder) url(rel string) string {
	ext := rel[strings.LastIndexByte(rel, '.')+1:]
	mime, ok := embeddable[ext]
	if !ok {
		return PartURL + rel
	}
	f, err := e.parts.Open(rel)
	if err != nil {
		return PartURL + rel
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(e.limit-e.used)+1))
	if err != nil || e.used+len(data) > e.limit {
		return PartURL + rel
	}
	e.used += len(data)
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// ErrNoPart means a message has no part with the requested path.
var ErrNoPart = errors.New("render: no such part")

// ErrOmitted means the message is a display copy (ADR-0037) that left the
// part's content out: render the part from the whole message.
var ErrOmitted = errors.New("render: the part's content was left out")

// Rendering is a message prepared for the reader (api.Rendering).
type Rendering struct {
	AttachmentSizes map[string]int64 // decoded bytes by part path, when known
	HTML            string
	Text            string
	Remote          int  // remote resources left out
	Trackers        int  // tracking images removed
	HasRemoteImages bool // non-tracking remote images, including ones loaded
}

// PartFile is a part decoded into the parts cache (api.PartFile).
type PartFile struct {
	Path        string
	ContentType string
	Filename    string
	Size        int64
}

// Renderer renders messages into its parts cache. Fetcher may be nil, which
// leaves every remote image out.
type Renderer struct {
	Parts   *PartsCache
	Fetcher *Fetcher
	// Problems, when set, records CodeParseFailed in the local journal each
	// time a stored message cannot be parsed for display (ADR-0049). nil
	// records nothing.
	Problems *problems.Recorder
}

// CodeParseFailed is the problem code of a stored message that mimex cannot
// parse for display (mimex.ErrParse). The record's MESSAGE is the error's
// text; the code names no mail.
const CodeParseFailed = "mime.parse_failed"

// parseFailed records CodeParseFailed when err is a parse error of the
// message, and returns err as it is.
func (r *Renderer) parseFailed(err error) error {
	if errors.Is(err, mimex.ErrParse) {
		r.Problems.Error(CodeParseFailed, err)
	}
	return err
}

var dataImage = regexp.MustCompile(`^data:image/(png|gif|jpeg|webp);base64,[A-Za-z0-9+/=\s]+$`)

// Render prepares a raw message. With remote, remote images (not trackers)
// are fetched into the cache; otherwise they are left out and counted.
//
// HTML parts to show together (mimex.JoinedBody) are only shown so when each
// later one has text left and the result fits in a reply. Else the first is
// shown alone (mimex.Body). It is rendered before the others are, so that
// they change nothing in it, and no remote image is asked for twice.
func (r *Renderer) Render(ctx context.Context, messageID int64, raw []byte, remote bool) (Rendering, error) {
	return r.renderMessage(ctx, fmt.Sprintf("m/%d", messageID), raw, remote)
}

func (r *Renderer) renderMessage(ctx context.Context, prefix string, raw []byte, remote bool) (Rendering, error) {
	text, docs, _, err := mimex.JoinedBody(raw)
	if err != nil {
		return Rendering{}, r.parseFailed(err)
	}
	fetched := map[string]string{}
	if len(docs) < 2 {
		return r.render(ctx, prefix, raw, text, docs, remote, fetched)
	}
	firstText, first, _, err := mimex.Body(raw)
	if err != nil {
		return Rendering{}, r.parseFailed(err)
	}
	alone, err := r.render(ctx, prefix, raw, firstText, []string{first}, remote, fetched)
	if err != nil {
		return Rendering{}, err
	}
	if all, err := r.render(ctx, prefix, raw, text, docs, remote, fetched); err == nil && fitsReply(all) {
		return all, nil
	}
	return alone, nil
}

// render prepares the body text and the HTML documents docs of a message.
// fetched is what fetchAll keeps between 2 calls for one message.
func (r *Renderer) render(ctx context.Context, prefix string, raw []byte, text string, docs []string, remote bool, fetched map[string]string) (Rendering, error) {
	out := Rendering{Text: text, AttachmentSizes: attachmentSizes(raw)}
	if len(docs) == 0 {
		return out, nil
	}
	// The image parts are read only for a message that names a cid: URL.
	// Only the resolver can tell: the sanitizer decodes an entity or a CSS
	// escape first, so the URL is not in the source as written.
	var inline map[string]inlinePart
	var inlineErr error
	inlineLoaded := false
	nonce, err := randomHex(16)
	if err != nil {
		return Rendering{}, err
	}
	var pending []string
	index := map[string]int{}
	embed := &embedder{parts: r.Parts, limit: MaxEmbeddedBytes}
	resolve := func(ref string, tracker bool) string {
		ref = strings.TrimSpace(ref)
		lower := strings.ToLower(ref)
		switch {
		case strings.HasPrefix(lower, "cid:"):
			if !inlineLoaded {
				inline, inlineErr = inlineParts(raw)
				inlineLoaded = true
			}
			rel := r.inlinePart(prefix, inline, ref[4:])
			if rel == "" {
				return ""
			}
			return embed.url(rel)
		case strings.HasPrefix(lower, "data:"):
			if dataImage.MatchString(ref) {
				return ref
			}
			return ""
		case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
			u, err := url.Parse(ref)
			if err != nil {
				return ""
			}
			if tracker || trackerURL(u) {
				out.Trackers++
				return ""
			}
			out.HasRemoteImages = true
			if !remote || r.Fetcher == nil {
				out.Remote++
				return ""
			}
			i, ok := index[u.String()]
			if !ok {
				i = len(pending)
				index[u.String()] = i
				pending = append(pending, u.String())
			}
			return pendingToken(nonce, i)
		}
		return ""
	}
	sanitize := sanitizeHTML
	if len(docs) > 1 {
		sanitize = sanitizePart
	}
	html, err := sanitize(docs[0], resolve)
	if err != nil {
		return Rendering{}, err
	}
	firstPending := len(pending) // the remote images of docs[0]
	if len(docs) > 1 {
		if html == "" {
			return out, nil // the app shows the text, which has every part's
		}
		embed.limit = maxLaterImages
		later, err := sanitizeLater(docs[1:], resolve)
		if err != nil {
			return Rendering{}, err
		}
		html += later
	}
	if inlineErr != nil {
		return Rendering{}, r.parseFailed(inlineErr)
	}
	if len(docs) > 1 && !fitsReply(Rendering{HTML: html, Text: text}) {
		return Rendering{}, errors.New("render: too big before its remote images")
	}
	if len(pending) > 0 {
		paths := r.fetchAll(ctx, pending, fetched)
		embed.limit = MaxEmbeddedBytes
		for i, p := range paths {
			if i >= firstPending {
				embed.limit = maxLaterImages
			}
			target := ""
			if p != "" {
				target = embed.url(p)
			} else {
				out.Remote += strings.Count(html, pendingToken(nonce, i))
			}
			html = strings.ReplaceAll(html, pendingToken(nonce, i), target)
		}
	}
	out.HTML = html
	return out, nil
}

// pendingToken stands in for a remote image until it is fetched. The nonce
// is random per render, so message content cannot forge one.
func pendingToken(nonce string, i int) string {
	return "frostmail-pending:" + nonce + "/" + strconv.Itoa(i) + "/"
}

// fetchAll fetches urls with fetchWorkers workers; paths[i] is "" on failure
// and for URLs past MaxImagesPerMail. fetched holds the path of every URL
// asked for so far, "" on failure: they count towards MaxImagesPerMail and are
// not asked for again.
func (r *Renderer) fetchAll(ctx context.Context, urls []string, fetched map[string]string) []string {
	paths := make([]string, len(urls))
	work := make(chan int)
	var wg sync.WaitGroup
	for range fetchWorkers {
		wg.Go(func() {
			for i := range work {
				if p, err := r.Fetcher.Fetch(ctx, urls[i]); err == nil {
					paths[i] = p
				}
			}
		})
	}
	var asked []int
	for i, u := range urls {
		if _, ok := fetched[u]; !ok && len(fetched)+len(asked) < MaxImagesPerMail {
			asked = append(asked, i)
			work <- i
		}
	}
	close(work)
	wg.Wait()
	for _, i := range asked {
		fetched[urls[i]] = paths[i]
	}
	for i, u := range urls {
		paths[i] = fetched[u]
	}
	return paths
}

// attachmentSizes counts the bytes the part decoder would hand to the user,
// without caching files or fetching parts that the display copy left out.
func attachmentSizes(raw []byte) map[string]int64 {
	var sizes map[string]int64
	// Sizing is best-effort: a broken attachment must not break the body.
	_ = mimex.WalkParts(raw, func(p mimex.PartInfo, body io.Reader) error {
		if p.Omitted || !mimex.IsReaderAttachment(p.Disposition, p.Filename, p.ContentType) {
			return nil
		}
		if n, err := io.Copy(io.Discard, body); err == nil {
			if sizes == nil {
				sizes = make(map[string]int64)
			}
			sizes[p.Path] = n
		}
		return nil
	})
	return sizes
}

// inlinePart is a part a cid: URL can name.
type inlinePart struct {
	path, contentType string
	data              []byte
}

func inlineParts(raw []byte) (map[string]inlinePart, error) {
	parts := map[string]inlinePart{}
	err := mimex.WalkParts(raw, func(p mimex.PartInfo, body io.Reader) error {
		if p.ContentID == "" || p.Omitted || !strings.HasPrefix(p.ContentType, "image/") {
			return nil
		}
		data, err := io.ReadAll(body)
		if err != nil {
			return nil // a truncated image is skipped, not the message
		}
		parts[p.ContentID] = inlinePart{path: p.Path, contentType: p.ContentType, data: data}
		return nil
	})
	return parts, err
}

// inlinePart decodes the part a cid: URL names into the cache and returns
// its path there, or "" when the message has no such image part.
func (r *Renderer) inlinePart(prefix string, parts map[string]inlinePart, cid string) string {
	if unescaped, err := url.PathUnescape(cid); err == nil {
		cid = unescaped
	}
	p, ok := parts[strings.Trim(cid, "<>")]
	if !ok {
		return ""
	}
	ext, ok := imageTypes[p.contentType]
	if !ok {
		return ""
	}
	rel := fmt.Sprintf("%s/%s.%s", prefix, p.path, ext)
	if !r.Parts.Has(rel) {
		if err := r.Parts.Write(rel, p.data); err != nil {
			return ""
		}
	}
	return rel
}

// Part decodes the part at path (an IMAP part specifier) into
// m/<messageID>/<path>/<safe file name>. A part already in the cache is not
// read or written again: its file's size is what it reports.
func (r *Renderer) Part(messageID int64, raw []byte, path string) (PartFile, error) {
	var out PartFile
	found := false
	err := mimex.WalkParts(raw, func(p mimex.PartInfo, body io.Reader) error {
		if p.Path != path {
			return nil
		}
		if p.Omitted {
			return fmt.Errorf("%w: %q", ErrOmitted, path)
		}
		name := SafeFilename(p.Filename, p.Path, p.ContentType)
		rel := fmt.Sprintf("m/%d/%s/%s", messageID, p.Path, name)
		out = PartFile{Path: rel, ContentType: p.ContentType, Filename: name}
		found = true
		size, cached := r.Parts.Size(rel)
		if cached {
			out.Size = size
			return errStop
		}
		data, err := io.ReadAll(body)
		if err != nil {
			return fmt.Errorf("render: read part %s: %w", path, err)
		}
		if err := r.Parts.Write(rel, data); err != nil {
			return err
		}
		out.Size = int64(len(data))
		return errStop
	})
	if err != nil && !errors.Is(err, errStop) {
		return PartFile{}, r.parseFailed(err)
	}
	if !found {
		return PartFile{}, fmt.Errorf("%w: %q", ErrNoPart, path)
	}
	return out, nil
}

var errStop = errors.New("stop")

// SafeFilename makes a part's file name safe to create: no path separators,
// control characters or leading dots, at most 200 bytes. An empty result
// becomes part-<path>.<ext>.
func SafeFilename(name, partPath, contentType string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	// The reader recognizes a mail file by its extension even when another
	// client sent it as application/octet-stream. Keep that extension when
	// stripping leading dots or shortening the name.
	eml := ""
	if len(name) >= 4 && strings.EqualFold(name[len(name)-4:], ".eml") {
		name, eml = name[:len(name)-4], name[len(name)-4:]
	}
	name = strings.TrimLeft(name, ".")
	for len(name)+len(eml) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name == "" {
		ext := imageTypes[contentType]
		if eml != "" {
			return "part-" + partPath + eml
		}
		if contentType == "message/rfc822" {
			ext = "eml"
		} else if ext == "" {
			ext = "bin"
		}
		name = "part-" + partPath + "." + ext
	}
	return name + eml
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
