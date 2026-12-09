package workflowcheck

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestOnlyImapxImportsGoIMAP keeps the production import boundary of AGENTS.md.
func TestOnlyImapxImportsGoIMAP(t *testing.T) {
	root := filepath.Join("..", "..")
	parsed := 0
	// walked holds the production files the guard actually checked, so that the
	// test can prove it covered a known package instead of just parsing
	// something (Refs #363, item 3).
	var walked []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && (skipped(d.Name(), nil) || strings.HasPrefix(d.Name(), ".")) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		for _, prefix := range []string{"internal/imapx/", "third_party/", "tools/msprobe/"} {
			if strings.HasPrefix(rel, prefix) {
				return nil
			}
		}
		file, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		parsed++
		walked = append(walked, rel)
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			if path == "github.com/emersion/go-imap" || strings.HasPrefix(path, "github.com/emersion/go-imap/") {
				t.Errorf("%s imports %s: only internal/imapx may import go-imap", rel, path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if parsed == 0 {
		t.Fatal("parsed 0 Go files: check the repository root")
	}
	// A guard that parses only test helpers or a stray file would pass on
	// `parsed > 0`. Assert it walked a known production package.
	const knownPkg = "internal/mailsync/"
	known := 0
	for _, rel := range walked {
		if strings.HasPrefix(rel, knownPkg) {
			known++
		}
	}
	if known == 0 {
		t.Fatalf("no file under %s was parsed (%d files parsed): the guard does not cover a known production package", knownPkg, parsed)
	}
}
