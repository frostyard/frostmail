package render

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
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

// A later HTML part whose text would vanish, from the text or from the page,
// leaves the first part as it is alone, also when another part has text.
func TestRenderNoPartVanishes(t *testing.T) {
	first := htmlPart(`<style>p{color:red}</style><p>Before</p>`)
	alone := renderMixed(t, first)
	if alone.HTML != "<style>p{color:red}</style><p>Before</p>" || alone.Text != "Before" {
		t.Fatalf("alone: %q, %q", alone.HTML, alone.Text)
	}
	for _, later := range []string{"<html><head><title>T</title><body><p>After</p></body></html>", "<form>After</form>"} {
		for _, parts := range [][]string{
			{first, photoPart, htmlPart(later)},
			{first, photoPart, htmlPart(later), photoPart, htmlPart("<p>Last</p>")},
			{first, photoPart, htmlPart("<p>Last</p>"), photoPart, htmlPart(later)},
		} {
			if got := renderMixed(t, parts...); got.HTML != alone.HTML || got.Text != alone.Text {
				t.Errorf("%d parts with %q: %q, %q; want %q, %q", len(parts), later, got.HTML, got.Text, alone.HTML, alone.Text)
			}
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

// An empty first HTML part shows nothing, as it does alone: the part after a
// file does not take its place.
func TestRenderEmptyFirstPart(t *testing.T) {
	photo := base64.StdEncoding.EncodeToString(make([]byte, 28<<20/10))
	parts := []string{htmlPart("\r\n")}
	page := "<p>After</p>"
	for i := range 5 {
		id := strconv.Itoa(i)
		parts = append(parts, "Content-Type: image/jpeg\r\nContent-ID: <"+id+">\r\nContent-Disposition: inline; filename="+id+
			".jpg\r\nContent-Transfer-Encoding: base64\r\n\r\n"+photo)
		page += `<img src="cid:` + id + `">`
	}
	if got := renderMixed(t, append(parts, htmlPart(page))...); got.HTML != "" || got.Text != "" {
		t.Errorf("%d bytes of HTML, text %q", len(got.HTML), got.Text)
	}
}

// The first part shown alone after all has the remote images it has without
// the later part, also one that only its style sheet names.
func TestRenderFirstPartAloneIsUnchanged(t *testing.T) {
	big := append(pngBytes(t), make([]byte, 4<<20)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		if strings.HasPrefix(req.URL.Path, "/big") {
			_, _ = w.Write(big)
		} else {
			_, _ = w.Write(pngBytes(t))
		}
	}))
	defer srv.Close()
	render := func(parts ...string) Rendering {
		raw := "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n" + strings.Join(parts, "\r\n--b\r\n") + "\r\n--b--\r\n"
		cache := &PartsCache{Root: t.TempDir()}
		r := &Renderer{Parts: cache, Fetcher: NewFetcher(cache, loopback)}
		got, err := r.Render(t.Context(), 1, []byte(raw), true)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := "<style>p{background:url(" + srv.URL + "/sheet)}</style><p>Before</p>"
	for i := range 3 {
		first += fmt.Sprintf(`<img src="%s/big%d">`, srv.URL, i)
	}
	later := "<p>After</p>"
	for i := range MaxImagesPerMail {
		later += fmt.Sprintf(`<img src="%s/later%d">`, srv.URL, i)
	}
	alone := render(htmlPart(first), photoPart)
	got := render(htmlPart(first), photoPart, htmlPart(later))
	if got.HTML != alone.HTML || got.Text != alone.Text || got.Remote != 0 {
		t.Errorf("%d bytes, text %q, %d remote; want %d bytes, %q", len(got.HTML), got.Text, got.Remote, len(alone.HTML), alone.Text)
	}
}

// Showing the first part alone after all asks for no remote image twice, and
// the 2 tries together for no more than one message may.
func TestRenderPartsFetchImagesOnce(t *testing.T) {
	big := append(pngBytes(t), make([]byte, 4<<20)...)
	for _, tc := range []struct {
		name          string
		cid           int // the bytes of the first part's own photo
		sheet         int // the images only its style sheet names
		requests, big int
	}{
		{"too big before the fetch", 11 << 20, 0, MaxImagesPerMail, 0},
		{"too big after the fetch", 0, 0, MaxImagesPerMail, 3},
		{"too big after the fetch, with a style sheet", 0, 5, MaxImagesPerMail, 3},
	} {
		var mu sync.Mutex
		asked := map[string]int{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			asked[req.URL.Path]++
			mu.Unlock()
			if !strings.HasPrefix(req.URL.Path, "/big") {
				http.NotFound(w, req)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(big)
		}))
		defer srv.Close()
		var first, later strings.Builder
		for i := range tc.sheet {
			fmt.Fprintf(&first, "<style>p{background:url(%s/sheet%d)}</style>", srv.URL, i)
		}
		first.WriteString(`<p>Before</p><img src="cid:photo">`)
		for i := range tc.big {
			fmt.Fprintf(&first, `<img src="%s/big%d">`, srv.URL, i)
		}
		later.WriteString("<p>After</p>")
		for i := range MaxImagesPerMail {
			fmt.Fprintf(&first, `<img src="%s/first%d">`, srv.URL, i)
			fmt.Fprintf(&later, `<img src="%s/later%d">`, srv.URL, i)
		}
		raw := "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\n" + strings.Join([]string{
			htmlPart(first.String()),
			"Content-Type: image/jpeg\r\nContent-ID: <photo>\r\nContent-Disposition: inline; filename=photo.jpg\r\n" +
				"Content-Transfer-Encoding: base64\r\n\r\n" + base64.StdEncoding.EncodeToString(make([]byte, tc.cid)),
			htmlPart(later.String()),
		}, "\r\n--b\r\n") + "\r\n--b--\r\n"
		cache := &PartsCache{Root: t.TempDir()}
		r := &Renderer{Parts: cache, Fetcher: NewFetcher(cache, loopback)}
		got, err := r.Render(t.Context(), 1, []byte(raw), true)
		if err != nil {
			t.Fatal(err)
		}
		if got.Text != "Before" || strings.Count(got.HTML, "data:image/png") != tc.big {
			t.Errorf("%s: text %q, %d remote images embedded", tc.name, got.Text, strings.Count(got.HTML, "data:image/png"))
		}
		requests := 0
		for path, n := range asked {
			requests += n
			if n > 1 || strings.HasPrefix(path, "/later") {
				t.Errorf("%s: %d requests for %s", tc.name, n, path)
			}
		}
		if requests != tc.requests {
			t.Errorf("%s: %d requests, want %d", tc.name, requests, tc.requests)
		}
	}
}
