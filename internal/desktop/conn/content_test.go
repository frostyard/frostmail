package conn_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/internal/desktop/conn"
)

func TestSafeNameStaysInItsDirectory(t *testing.T) {
	for name, want := range map[string]string{
		"a.pdf":        "a.pdf",
		"../../etc/pw": "_.._etc_pw",
		".hidden":      "hidden",
		"a\x00b:c\\d":  "a_b_c_d",
		"  ":           "attachment",
		"...":          "attachment",
	} {
		if got := conn.SafeName(name); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestWriteFromKeepsTheFileWhenTheCopyFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.pdf")
	const old = "the user's own file, longer than what the failed copy wrote"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("the read failed")
	err := conn.WriteFrom(path, &failingReader{data: []byte("partial"), err: failed})
	if !errors.Is(err, failed) {
		t.Fatalf("WriteFrom = %v, want the read's error", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != old {
		t.Errorf("after a failed copy the file holds %q, %v; want what it held", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("the directory holds %v, %v: the failed copy left a file", entries, err)
	}
	if err := conn.WriteFrom(path, strings.NewReader("the part")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "the part" {
		t.Errorf("after a copy the file holds %q, %v", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("the directory holds %v, %v: the copy left a file", entries, err)
	}
	if err := conn.WriteFrom("report.pdf", strings.NewReader("x")); err == nil {
		t.Error("a relative path was written")
	}
}

type failingReader struct {
	data []byte
	err  error
}

func (r *failingReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

// A copy that fails part way leaves the file the user chose to replace as
// it was, and no file of its own; a copy that ends well replaces it.
