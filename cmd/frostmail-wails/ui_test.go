package main

import (
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
)

// A program compiled before its UI was built holds only the directory's
// placeholder, and says so; one with the page and its assets has its UI.
func TestBuiltUI(t *testing.T) {
	page := &fstest.MapFile{Data: []byte("<!doctype html>")}
	asset := &fstest.MapFile{Data: []byte("x")}
	for name, files := range map[string]fstest.MapFS{
		"only the placeholder": {"frontend/dist/.gitkeep": {}},
		"no assets":            {"frontend/dist/index.html": page},
		"an empty page":        {"frontend/dist/index.html": {}, "frontend/dist/assets/index.js": asset},
		"no page":              {"frontend/dist/assets/index.js": asset},
	} {
		if _, err := builtUI(files); !errors.Is(err, errNoUI) {
			t.Errorf("%s: builtUI = %v, want errNoUI", name, err)
		}
	}
	dist, err := builtUI(fstest.MapFS{"frontend/dist/index.html": page, "frontend/dist/assets/index.js": asset})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		t.Errorf("the UI's root is not the build's: %v", err)
	}
}
