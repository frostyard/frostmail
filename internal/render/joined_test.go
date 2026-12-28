package render

import (
	"encoding/base64"
	"encoding/json/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
)

const (
	photoPart = "Content-Type: image/png\r\nContent-Disposition: inline; filename=photo.png\r\n\r\nx"
	partOpen  = `<div style="` + partStyle + `">`
)

func renderMixed(t *testing.T, parts ...string) Rendering {
	t.Helper()
	raw := "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n" + strings.Join(parts, "\r\n--b\r\n") + "\r\n--b--\r\n"
	r := &Renderer{Parts: &PartsCache{Root: t.TempDir()}}
	got, err := r.Render(t.Context(), 1, []byte(raw), false)
	if err != nil {
		t.Fatal(err)
	}
	checkSafe(t, got.HTML)
	return got
}

func htmlPart(s string) string { return "Content-Type: text/html\r\n\r\n" + s }

// Each HTML part around an inline file is sanitized on its own: what one
// leaves open does not swallow the next.
func TestRenderSanitizesEachPart(t *testing.T) {
	for _, open := range []string{"<!-- ", "<style>p{", "<title>", "<textarea>", "<script>", "<table><tr><td>", "<plaintext>", `<a href="`} {
		got := renderMixed(t, htmlPart("<p>Before</p>"+open), photoPart,
			htmlPart(`<body bgcolor="#eee"><p onclick="x()">After<script>x()</script></p>`))
		want := partOpen + `<div bgcolor="#eee"><p>After</p></div></div>`
		if !strings.HasPrefix(got.HTML, partOpen+"<p>Before</p>") || !strings.HasSuffix(got.HTML, want) {
			t.Errorf("after %q:\n%s\nwant the end\n%s", open, got.HTML, want)
		}
	}
}

// A style sheet in one HTML part would apply to the others, so none is kept
// when 2 are shown, and a remote image it names is not counted.
func TestRenderPartsHaveNoStyleSheets(t *testing.T) {
	const sheet = `<style>body{font-size:0;background:url(https://x.test/a.png)}</style>`
	first := htmlPart(sheet + `<p style="color:red">Before</p>`)
	got := renderMixed(t, first, photoPart, htmlPart("<div>"+sheet+"After</div>"))
	want := partOpen + `<p style="color:red">Before</p></div>` + partOpen + `<div>After</div></div>`
	if got.HTML != want || got.Remote != 0 {
		t.Errorf("HTML = %s, %d remote; want %s", got.HTML, got.Remote, want)
	}
	// With no text to add, or HTML too deep to parse, the first part is as it
	// is alone.
	alone := renderMixed(t, first)
	for _, later := range []string{"<p><br></p>", "<form>After</form>", sheet, strings.Repeat("<div>", 600) + "After"} {
		got := renderMixed(t, first, photoPart, htmlPart(later))
		if !strings.Contains(got.HTML, "font-size:0") || got.HTML != alone.HTML || got.Text != alone.Text {
			t.Errorf("before %q: %q, %q; want %q, %q", later, got.HTML, got.Text, alone.HTML, alone.Text)
		}
	}
}

// A first part the sanitizer leaves nothing of is shown as text, as it is
// alone, and so is the text after the file.
func TestRenderFirstPartSanitizedAway(t *testing.T) {
	got := renderMixed(t, htmlPart("<form>Before</form>"), photoPart, htmlPart("<p>After</p>"))
	if got.HTML != "" || got.Text != "Before\n\nAfter" {
		t.Errorf("HTML = %q, text = %q", got.HTML, got.Text)
	}
}

// Images in the HTML parts after a file do not make a page too big to send,
// and never cost the first part an image.
func TestRenderPartsFitAReply(t *testing.T) {
	image := func(id string, size int) string {
		return "Content-Type: image/jpeg\r\nContent-ID: <" + id + ">\r\nContent-Disposition: inline; filename=" + id +
			".jpg\r\nContent-Transfer-Encoding: base64\r\n\r\n" + base64.StdEncoding.EncodeToString(make([]byte, size))
	}
	text := func(id string) string { return htmlPart("<p>Text " + id + `</p><img src="cid:` + id + `">`) }
	const mib = 1 << 20
	for _, tc := range []struct {
		name             string
		sizes            []int
		embedded, linked int
		texts            int
	}{
		{"5 photos of 2.6 MiB", []int{26 * mib / 10, 26 * mib / 10, 26 * mib / 10, 26 * mib / 10, 26 * mib / 10}, 2, 3, 5},
		{"a first photo that fills the reply", []int{11 * mib, 1000}, 1, 0, 1},
	} {
		var parts []string
		for i, size := range tc.sizes {
			id := strconv.Itoa(i)
			parts = append(parts, text(id), image(id, size))
		}
		got := renderMixed(t, parts...)
		data, err := json.Marshal(got)
		if err != nil || len(data) >= api.MaxMessageSize {
			t.Errorf("%s: %d bytes, %v", tc.name, len(data), err)
		}
		embedded, linked := strings.Count(got.HTML, `src="data:`), strings.Count(got.HTML, `src="`+PartURL)
		if embedded != tc.embedded || linked != tc.linked || strings.Count(got.HTML, "<p>Text ") != tc.texts || strings.Count(got.Text, "Text ") != tc.texts {
			t.Errorf("%s: %d images embedded, %d linked, text %q", tc.name, embedded, linked, got.Text)
		}
	}
}
