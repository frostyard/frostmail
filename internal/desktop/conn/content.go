package conn

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SafeName is a file name that stays in its directory: no separators, no
// leading dot, no control characters.
func SafeName(name string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r == '/' || r == '\\' || r == ':' {
			return '_'
		}
		return r
	}, name)
	trimmed := strings.TrimLeft(strings.TrimSpace(cleaned), ".")
	if trimmed == "" {
		return "attachment"
	}
	return trimmed
}

// WriteFrom puts what src holds at path, the file the user chose, readable
// by the user only. It writes a temporary file of its own beside path and
// puts it in path's place once every byte is written and the file is
// closed, so a copy that fails leaves the file that was at path as it was,
// and leaves no file of its own.
func WriteFrom(path string, src io.Reader) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("not an absolute path: %s", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".download-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
