package render_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/internal/compose"
	"github.com/frostyard/frostmail/internal/render"
)

func TestReadAttachedLimits(t *testing.T) {
	const plain = "From: Ada <ada@example.test>\r\nSubject: A note\r\n\r\nA plain body.\r\n"
	multipart := func(levels int) string {
		raw := plain
		for i := range levels {
			b := strings.Repeat("x", i+1)
			raw = "Content-Type: multipart/mixed; boundary=" + b + "\r\n\r\n--" + b + "\r\n" + raw + "\r\n--" + b + "--\r\n"
		}
		return raw
	}
	cache := &render.PartsCache{Root: t.TempDir()}
	for _, tc := range []struct {
		name, raw string
		depth     int
		want      error
	}{
		{"plain at deepest allowed level", plain, render.MaxAttachedDepth, nil},
		{"attached depth", plain, render.MaxAttachedDepth + 1, render.ErrAttachedDeep},
		{"multipart depth at limit", multipart(16), 1, nil},
		{"too many multipart levels", multipart(17), 1, render.ErrAttachedMIME},
		{"too many entities", "Content-Type: multipart/mixed; boundary=p\r\n\r\n" + strings.Repeat("--p\r\n\r\nhi\r\n", 256) + "--p--\r\n", 1, render.ErrAttachedMIME},
		{"broken", "This is not an RFC 5322 message", 1, render.ErrAttachedBad},
		{"broken multipart", "Content-Type: multipart/mixed; boundary=broken\r\n\r\n--broken\r\n\r\nnot closed", 1, render.ErrAttachedBad},
		{"broken transfer encoding", "Content-Transfer-Encoding: base64\r\n\r\n???", 1, render.ErrAttachedBad},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := render.ReadAttached(t.Context(), cache, strings.NewReader(tc.raw), tc.depth)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if tc.want == nil && got.Text != "A plain body." {
				t.Errorf("unexpected body: %q", got.Text)
			}
		})
	}
}

func TestReadAttachedLargeForward(t *testing.T) {
	// Three photos totaling 49,999,998 bytes: just below the send budget
	// for a server with a sufficiently large SMTP SIZE (ADR-0086).
	const photoSize = 16_666_666
	dir := t.TempDir()
	photo := filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(photo, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(photo, photoSize); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, "forward.eml"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	msg := compose.Message{
		From: compose.Address{Addr: "ada@example.test"}, To: []compose.Address{{Addr: "sam@example.test"}},
		Date: time.Now(), MessageID: "forward@example.test", Subject: "Fwd: Photos", HTML: "<p>Photos from the coast.</p>",
	}
	for _, name := range []string{"coast.jpg", "pier.jpg", "ferry.jpg"} {
		msg.Attachments = append(msg.Attachments, compose.Attachment{
			Filename: name, ContentType: "image/jpeg", Open: func() (io.ReadCloser, error) { return os.Open(photo) },
		})
	}
	if err := compose.Build(file, msg); err != nil {
		t.Fatal(err)
	}
	cache := &render.PartsCache{Root: filepath.Join(dir, "parts")}
	read := func() (*render.AttachedMessage, error) {
		t.Helper()
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		return render.ReadAttached(t.Context(), cache, file, 1)
	}
	got, err := read()
	if err != nil {
		t.Fatal(err)
	}
	if got.Subject != msg.Subject || !strings.Contains(got.HTML, msg.HTML) || len(got.Parts) != len(msg.Attachments) {
		t.Fatalf("unexpected attached message: %+v", got)
	}
	for i, p := range got.Parts {
		if size, cached := cache.Size(p.Path); p.Filename != msg.Attachments[i].Filename || p.Size != photoSize || !cached || size != photoSize {
			t.Errorf("unexpected part: %+v (cached size %d, present %t)", p, size, cached)
		}
	}
	// Extend with MIME epilogue bytes: the message still has the same body
	// and parts, but is one byte over the raw .eml limit.
	if err := file.Truncate(render.MaxAttachedBytes + 1); err != nil {
		t.Fatal(err)
	}
	if _, err := read(); !errors.Is(err, render.ErrAttachedLarge) {
		t.Fatalf("over the .eml limit: got %v, want %v", err, render.ErrAttachedLarge)
	}
}

func TestReadAttachedInlinePhotos(t *testing.T) {
	const photoSize = 4 << 20
	// A JPEG padded to the size of a photo, sent as three independent parts.
	var small bytes.Buffer
	if err := jpeg.Encode(&small, image.NewRGBA(image.Rect(0, 0, 16, 16)), nil); err != nil {
		t.Fatal(err)
	}
	photo := make([]byte, photoSize)
	copy(photo, small.Bytes())
	msg := compose.Message{
		From: compose.Address{Addr: "ada@example.test"}, To: []compose.Address{{Addr: "sam@example.test"}},
		Date: time.Now(), MessageID: "inline@example.test", Subject: "Photos",
		HTML: "<p>From the coast.</p>",
	}
	for _, cid := range []string{"coast@example.test", "pier@example.test", "ferry@example.test"} {
		msg.HTML += `<img src="cid:` + cid + `">`
		msg.Inline = append(msg.Inline, compose.Inline{
			CID: cid, ContentType: "image/jpeg",
			Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(photo)), nil },
		})
	}
	var wire bytes.Buffer
	if err := compose.Build(&wire, msg); err != nil {
		t.Fatal(err)
	}
	cache := &render.PartsCache{Root: t.TempDir()}
	got, err := render.ReadAttached(t.Context(), cache, &wire, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "From the coast." || !strings.Contains(got.HTML, "<p>From the coast.</p>") {
		t.Fatal("attached message lost its body")
	}
	img := `src="data:image/jpeg;base64,` + base64.StdEncoding.EncodeToString(photo) + `"`
	if n := strings.Count(got.HTML, img); n != len(msg.Inline) {
		t.Errorf("got %d intact embedded photos, want %d", n, len(msg.Inline))
	}
}

func TestReadAttachedRenderedLimit(t *testing.T) {
	// Large plain text reaches the rendered limit without any HTML parsing
	// or embedded-image allowance, well inside the wire and decoded limits.
	const limit = 16 << 20
	cache := &render.PartsCache{Root: t.TempDir()}
	for _, tc := range []struct {
		name string
		size int
		want error
	}{
		{"at limit", limit, nil},
		{"over limit", limit + 1, render.ErrAttachedLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := strings.NewReader("Content-Type: text/plain\r\n\r\n" + strings.Repeat("a", tc.size))
			got, err := render.ReadAttached(t.Context(), cache, in, 1)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err == nil && len(got.Text) != tc.size {
				t.Errorf("got %d bytes of text, want %d", len(got.Text), tc.size)
			}
		})
	}
}

func TestReadAttachedHTMLTokenLimit(t *testing.T) {
	cache := &render.PartsCache{Root: t.TempDir()}
	const header = "Content-Type: text/html\r\n"
	body := strings.Repeat("<br>", 128<<10) + "End"
	if _, err := render.ReadAttached(t.Context(), cache, strings.NewReader(header+"\r\n"+body), 1); !errors.Is(err, render.ErrAttachedLarge) {
		t.Errorf("over the HTML token limit: got %v, want %v", err, render.ErrAttachedLarge)
	}
	// The same HTML can be carried as a file without parsing its markup.
	raw := "Content-Type: multipart/mixed; boundary=p\r\n\r\n--p\r\n\r\nNote\r\n--p\r\n" +
		header + "Content-Disposition: attachment; filename=page.html\r\n\r\n" + body + "\r\n--p--\r\n"
	got, err := render.ReadAttached(t.Context(), cache, strings.NewReader(raw), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "Note" || len(got.Parts) != 1 || got.Parts[0].Size != int64(len(body)) {
		t.Fatalf("unexpected attached message: %+v", got)
	}
}

func TestReadAttachedDecodedLimit(t *testing.T) {
	// An unencoded binary leaf crosses the decoded limit, not the file limit.
	const header = "Content-Type: application/octet-stream\r\n\r\n"
	file, err := os.Create(filepath.Join(t.TempDir(), "binary.eml"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(header); err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(int64(len(header)) + 64<<20 + 1); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	cache := &render.PartsCache{Root: t.TempDir()}
	if _, err := render.ReadAttached(t.Context(), cache, file, 1); !errors.Is(err, render.ErrAttachedLarge) {
		t.Fatalf("over the decoded limit: got %v, want %v", err, render.ErrAttachedLarge)
	}
}

func TestReadAttachedHTMLAndParts(t *testing.T) {
	const nested = "From: Ada <ada@example.test>\r\nSubject: Nested note\r\n\r\nA plain body.\r\n"
	const raw = "Subject: =?UTF-8?Q?Caf=C3=A9?=\r\nFrom: Helena <helena@example.test>\r\nTo: George <george@example.test>\r\nDate: Tue, 1 Dec 2026 10:00:00 +0000\r\n" +
		"Content-Type: multipart/mixed; boundary=mixed\r\n\r\n--mixed\r\nContent-Type: text/html\r\n\r\n" +
		`<p>Attached HTML</p><script>hiddenCode()</script><img src="https://example.test/a.png"><a href="https://example.test/help">Help</a>` +
		"\r\n--mixed\r\nContent-Type: message/rfc822\r\n\r\n" + nested + "\r\n--mixed--\r\n"
	cache := &render.PartsCache{Root: t.TempDir()}
	got, err := render.ReadAttached(t.Context(), cache, strings.NewReader(raw), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Subject != "Café" || got.From.Name != "Helena" || len(got.To) != 1 || got.To[0].Name != "George" || got.Date == nil || got.Date.Day() != 1 {
		t.Fatalf("unexpected header: %+v", got)
	}
	if !strings.Contains(got.HTML, "Attached HTML") || !strings.Contains(got.HTML, "https://example.test/help") ||
		strings.Contains(got.HTML, "hiddenCode") || strings.Contains(got.HTML, "a.png") || got.Remote != 1 {
		t.Fatalf("unexpected rendering: %+v", got)
	}
	if len(got.Parts) != 1 || got.Parts[0].Filename != "part-2.eml" || got.Parts[0].Size != int64(len(nested)) {
		t.Fatalf("unexpected nested attachments: %+v", got.Parts)
	}
	f, err := cache.Open(got.Parts[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil || string(b) != nested {
		t.Fatalf("nested file was not preserved: %q, %v", b, err)
	}
}
