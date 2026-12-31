package render_test

import (
	"errors"
	"io"
	"strings"
	"testing"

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
		{"oversized input", plain + strings.Repeat("x", render.MaxAttachedBytes), 1, render.ErrAttachedLarge},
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
