package render

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/emersion/go-message"
	messagemail "github.com/emersion/go-message/mail"
	"golang.org/x/net/html"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/mimex"
)

const (
	// Sending allows 25 MB of files when SMTP SIZE is unknown and just under
	// 50 MB on large servers (engine/attachment_limit.go). At 1.37x for MIME
	// base64 with line breaks, 50 MB takes about 65.3 MiB on the wire and
	// 47.7 MiB decoded. Round up to leave room for the body and MIME overhead.
	MaxAttachedBytes = 80 << 20 // .eml file before MIME decoding
	maxDecodedBytes  = 64 << 20 // MIME leaves after transfer and charset decoding
	// Count text and markup separately from the image payloads we embed.
	maxAttachedRenderedBytes = 16 << 20
	// Limit the standalone tokenizer's token count and buffer, not the
	// renderer's tree size or parsing memory. Hostile markup can still use
	// much memory, as when the main reader parses the same HTML.
	maxAttachedHTMLTokens    = 128 << 10
	maxAttachedHTMLTokenSize = 16 << 20
	MaxAttachedDepth         = 5  // attached messages, excluding the carrying mail
	maxMIMEDepth             = 16 // multipart levels within one attached message
	maxMIMEEntities          = 256
)

var (
	ErrAttachedLarge = errors.New("attached message is too large to open")
	ErrAttachedDeep  = errors.New("attached messages are nested too deeply")
	ErrAttachedMIME  = errors.New("attached message has too many MIME parts or levels")
	ErrAttachedBad   = errors.New("attached message is damaged or is not an email")
)

// AttachedMessage has reader fields but no identity in a mailbox. Its parts
// are already decoded: Path is a cache path rather than an IMAP specifier.
type AttachedMessage struct {
	Subject  string        `json:"subject"`
	From     api.Address   `json:"from"`
	To       []api.Address `json:"to"`
	Cc       []api.Address `json:"cc"`
	Date     *time.Time    `json:"date"`
	HTML     string        `json:"html"`
	Text     string        `json:"text"`
	Remote   int           `json:"remote"`
	Trackers int           `json:"trackers"`
	Parts    []api.Part    `json:"parts"`
}

// ReadAttached reads one attached mail, never descending into a message
// attachment. Its files live in a separate namespace from maild's parts,
// with the new depth encoded in their path. Only an explicit open reads
// and renders a nested message. No fetcher or sender policy is consulted.
func ReadAttached(ctx context.Context, cache *PartsCache, in io.Reader, depth int) (*AttachedMessage, error) {
	if depth < 1 || depth > MaxAttachedDepth {
		return nil, ErrAttachedDeep
	}
	raw, err := io.ReadAll(io.LimitReader(in, MaxAttachedBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read attached message: %w", err)
	}
	if len(raw) > MaxAttachedBytes {
		return nil, ErrAttachedLarge
	}
	root, err := message.Read(bytes.NewReader(raw))
	if root == nil || root.Header.Len() == 0 || (err != nil && !message.IsUnknownCharset(err)) {
		return nil, ErrAttachedBad
	}
	header := messagemail.Header{Header: root.Header}
	entities, tokens, remaining := 0, 0, int64(maxDecodedBytes)
	err = root.Walk(func(path []int, entity *message.Entity, err error) error {
		entities++
		if len(path) > maxMIMEDepth || entities > maxMIMEEntities {
			return ErrAttachedMIME
		}
		if err != nil && !message.IsUnknownCharset(err) {
			return ErrAttachedBad
		}
		typ, params, err := entity.Header.ContentType()
		if err != nil {
			return ErrAttachedBad
		}
		if !strings.HasPrefix(typ, "multipart/") {
			limit := &io.LimitedReader{R: entity.Body, N: remaining + 1}
			if typ == "text/html" && mimex.IsBodyText(typ, params, &entity.Header) {
				err = scanAttachedHTML(limit, &tokens)
			} else {
				_, err = io.Copy(io.Discard, limit)
			}
			remaining = limit.N - 1
			if remaining < 0 || errors.Is(err, ErrAttachedLarge) {
				return ErrAttachedLarge
			}
			if err != nil {
				return ErrAttachedBad
			}
		}
		return ctx.Err()
	})
	if err != nil {
		if errors.Is(err, ErrAttachedMIME) || errors.Is(err, ErrAttachedLarge) || ctx.Err() != nil {
			return nil, err
		}
		return nil, ErrAttachedBad
	}

	prefix := fmt.Sprintf("attached/%d/%x", depth, sha256.Sum256(raw))
	r := Renderer{Parts: cache}
	body, err := r.renderMessage(ctx, prefix, raw, false)
	if err != nil {
		return nil, ErrAttachedBad
	}
	if len(body.HTML)+len(body.Text)-body.embeddedBytes > maxAttachedRenderedBytes {
		return nil, ErrAttachedLarge
	}
	out := &AttachedMessage{
		To: attachedAddresses(&header, "To"), Cc: attachedAddresses(&header, "Cc"),
		HTML: body.HTML, Text: body.Text, Remote: body.Remote, Trackers: body.Trackers, Parts: []api.Part{},
	}
	out.Subject, _ = header.Subject()
	if from := attachedAddresses(&header, "From"); len(from) != 0 {
		out.From = from[0]
	}
	if date, err := header.Date(); err == nil && !date.IsZero() {
		out.Date = &date
	}
	err = mimex.WalkParts(raw, func(p mimex.PartInfo, in io.Reader) error {
		if !mimex.IsReaderAttachment(p.Disposition, p.Filename, p.ContentType) {
			return nil
		}
		name := SafeFilename(p.Filename, p.Path, p.ContentType)
		path := prefix + "/" + p.Path + "/" + name
		size, cached := cache.Size(path)
		if !cached {
			data, err := io.ReadAll(in) // already bounded by the validation walk
			if err != nil {
				return ErrAttachedBad
			}
			if err := cache.Write(path, data); err != nil {
				return err
			}
			size = int64(len(data))
		}
		out.Parts = append(out.Parts, api.Part{
			Path: path, Filename: name, ContentType: p.ContentType, Disposition: p.Disposition, Size: size,
		})
		return ctx.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func attachedAddresses(h *messagemail.Header, field string) []api.Address {
	addresses, _ := h.AddressList(field)
	out := make([]api.Address, 0, len(addresses))
	for _, a := range addresses {
		out = append(out, api.Address{Name: a.Name, Address: a.Address})
	}
	return out
}

// scanAttachedHTML counts tokens from decoded HTML body candidates across
// MIME leaves. It consumes the same bounded MIME leaf as byte-only validation.
func scanAttachedHTML(in io.Reader, tokens *int) error {
	z := html.NewTokenizer(in)
	z.SetMaxBuf(maxAttachedHTMLTokenSize)
	for z.Next() != html.ErrorToken {
		*tokens++
		if *tokens > maxAttachedHTMLTokens {
			return ErrAttachedLarge
		}
	}
	switch err := z.Err(); {
	case errors.Is(err, html.ErrBufferExceeded):
		return ErrAttachedLarge
	case errors.Is(err, io.EOF):
		return nil
	default:
		return err
	}
}
