package render

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/frostyard/frostmail/internal/mimex"
)

// comesBack is a page whose <b>, with a title of 1 MiB, the parser opens again
// in each of n later paragraphs. The page counts 16 MiB for each time, so 11
// are within the limit of mimex.ParseHTML and 12 are not.
func comesBack(n int) string {
	return "<html><head><title>T</title><body><p>Hello.<b title=\"" + strings.Repeat("y", 1<<20) + `">` + strings.Repeat("<p>x", n)
}

const alternative = "Content-Type: multipart/alternative; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nPlain.\r\n--b\r\n%s\r\n--b--\r\n"

// HTML up to the limit is shown as formatted, and HTML over it as text: the
// plain part's, or else its own, also when its <head> does not end.
func TestRenderLargeHTML(t *testing.T) {
	const image = `<img src="%s/a.png">`
	requests := atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer srv.Close()
	img := fmt.Sprintf(image, srv.URL)
	for _, tc := range []struct {
		name, raw, text string
		large           bool
	}{
		{"under", htmlPart(comesBack(11)), "", false},
		{"under, with plain text", fmt.Sprintf(alternative, htmlPart(comesBack(11))), "Plain.", false},
		{"over", htmlPart(comesBack(12) + img), "Hello." + strings.Repeat("\n\nx", 12), true},
		{"over, with plain text", fmt.Sprintf(alternative, htmlPart(comesBack(12)+img)), "Plain.", true},
		{"over, without text", htmlPart(strings.ReplaceAll(strings.Replace(comesBack(12), "Hello.", "", 1), "<p>x", "<p><i>&nbsp;</i>") + img), noLargeText, true},
	} {
		cache := &PartsCache{Root: t.TempDir()}
		r := &Renderer{Parts: cache, Fetcher: NewFetcher(cache, loopback)}
		got, err := r.Render(t.Context(), 1, []byte(tc.raw), true)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if (got.HTML == "") != tc.large || got.Text != tc.text || got.Remote != 0 || !tc.large && strings.Count(got.HTML, "<b title=") != 12 {
			t.Errorf("%s: %d bytes of HTML, text %.60q; want %.60q", tc.name, len(got.HTML), got.Text, tc.text)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests for images of mail shown as text", n)
	}
}

// Every part around an inline file keeps its text when one is too large.
func TestRenderPartsWithLargeHTML(t *testing.T) {
	large := `<p>Large.<b title="` + strings.Repeat("y", 100<<10) + `">` + strings.Repeat("<p>x", 130)
	if _, err := mimex.ParseHTML(large); err == nil {
		t.Fatal("the part is not too large")
	}
	xs := strings.Repeat("\n\nx", 130)
	for _, tc := range []struct {
		parts []string
		want  string
	}{
		{[]string{htmlPart(large), photoPart, htmlPart("<p>Last.</p>")}, "Large." + xs + "\n\nLast."},
		{[]string{htmlPart("<p>First.</p>"), photoPart, htmlPart(large)}, "First.\n\nLarge." + xs},
	} {
		if got := renderMixed(t, tc.parts...); got.HTML != "" || got.Text != tc.want {
			t.Errorf("%d bytes of HTML, text %.60q; want %.60q", len(got.HTML), got.Text, tc.want)
		}
	}
}

// An attached mail with such HTML is shown as text too.
func TestReadAttachedLargeHTML(t *testing.T) {
	cache := &PartsCache{Root: t.TempDir()}
	got, err := ReadAttached(t.Context(), cache, strings.NewReader("Subject: Big\r\n"+htmlPart(comesBack(12))), 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Hello." + strings.Repeat("\n\nx", 12); got.HTML != "" || got.Text != want {
		t.Errorf("%d bytes of HTML, text %.60q; want %.60q", len(got.HTML), got.Text, want)
	}
}
