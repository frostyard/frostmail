package main

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// builtPage is a page as Vite writes it: 1 script and 1 stylesheet of the
// build, by the names given.
func builtPage(script, style string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(`<!doctype html>
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <title>Frostmail</title>
    <script type="module" crossorigin src="` + script + `"></script>
    <link rel="stylesheet" crossorigin href="` + style + `">
  </head>
  <body><div id="root"></div></body>
</html>
`)}
}

// A program compiled before its UI was built holds only the directory's
// placeholder, and one compiled on a stale or a partly copied build holds a
// page whose script or stylesheet is not there. Neither starts anything in
// the window, and each says so; a page with the files it names is the UI.
func TestBuiltUI(t *testing.T) {
	file := &fstest.MapFile{Data: []byte("x")}
	page := builtPage("/assets/index-new.js", "/assets/index-new.css")
	for name, tc := range map[string]struct {
		files fstest.MapFS
		says  string
	}{
		"only the placeholder": {fstest.MapFS{"frontend/dist/.gitkeep": {}}, "no whole UI"},
		"no page":              {fstest.MapFS{"frontend/dist/assets/index-new.js": file}, "no whole UI"},
		"an empty page":        {fstest.MapFS{"frontend/dist/index.html": {}, "frontend/dist/assets/index-new.js": file}, "no whole UI"},
		"no assets":            {fstest.MapFS{"frontend/dist/index.html": page}, `names "/assets/index-new.js", which the build does not hold`},
		// The reviewer's case: the page of 1 build beside the files of another.
		"a script of another build": {fstest.MapFS{
			"frontend/dist/index.html":           page,
			"frontend/dist/assets/index-old.js":  file,
			"frontend/dist/assets/index-new.css": file,
		}, `names "/assets/index-new.js", which the build does not hold`},
		"a stylesheet of another build": {fstest.MapFS{
			"frontend/dist/index.html":           page,
			"frontend/dist/assets/index-new.js":  file,
			"frontend/dist/assets/index-old.css": file,
		}, `names "/assets/index-new.css", which the build does not hold`},
		"an empty script": {fstest.MapFS{
			"frontend/dist/index.html":           page,
			"frontend/dist/assets/index-new.js":  {},
			"frontend/dist/assets/index-new.css": file,
		}, `names "/assets/index-new.js", which the build does not hold`},
		"a script that is a directory": {fstest.MapFS{
			"frontend/dist/index.html":            page,
			"frontend/dist/assets/index-new.js/x": file,
			"frontend/dist/assets/index-new.css":  file,
		}, `names "/assets/index-new.js", which the build does not hold`},
		"a script from another host": {fstest.MapFS{
			"frontend/dist/index.html":           builtPage("https://cdn.example/index.js", "/assets/index-new.css"),
			"frontend/dist/assets/index-new.css": file,
		}, "which is not a file of the build"},
		"a script from another host, with no scheme": {fstest.MapFS{
			"frontend/dist/index.html":           builtPage("//cdn.example/index.js", "/assets/index-new.css"),
			"frontend/dist/assets/index-new.css": file,
		}, "which is not a file of the build"},
		"a page with no script": {fstest.MapFS{
			"frontend/dist/index.html":        {Data: []byte(`<!doctype html><link rel="stylesheet" href="/assets/a.css">`)},
			"frontend/dist/assets/a.css":      file,
			"frontend/dist/assets/unnamed.js": file,
		}, "names no script"},
	} {
		_, err := builtUI(tc.files)
		if !errors.Is(err, errNoUI) {
			t.Errorf("%s: builtUI = %v, want errNoUI", name, err)
			continue
		}
		if !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: builtUI says %q, want it to say %q", name, err, tc.says)
		}
	}
	dist, err := builtUI(fstest.MapFS{
		"frontend/dist/index.html":           page,
		"frontend/dist/assets/index-new.js":  file,
		"frontend/dist/assets/index-new.css": file,
		// A file of an older build beside them does no harm.
		"frontend/dist/assets/index-old.js": file,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		t.Errorf("the UI's root is not the build's: %v", err)
	}
	// A page built with a relative base names its files without the first slash.
	if _, err := builtUI(fstest.MapFS{
		"frontend/dist/index.html":           builtPage("./assets/index-new.js", "assets/index-new.css"),
		"frontend/dist/assets/index-new.js":  file,
		"frontend/dist/assets/index-new.css": file,
	}); err != nil {
		t.Errorf("files named from a relative base: %v", err)
	}
	// A reference with a query, as a cache key, is the same file.
	if _, err := builtUI(fstest.MapFS{
		"frontend/dist/index.html":           builtPage("/assets/index-new.js?v=1", "/assets/index-new.css"),
		"frontend/dist/assets/index-new.js":  file,
		"frontend/dist/assets/index-new.css": file,
	}); err != nil {
		t.Errorf("a script named with a query: %v", err)
	}
}
