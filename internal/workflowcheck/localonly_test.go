package workflowcheck

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopHasNoServerBuild(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, path := range []string{"internal/lodge", "internal/mcpserver", "packaging/lodge", "packaging/nfpm.yaml", "cmd/frostmail-wails/frontend/src/lodge"} {
		if _, err := os.Stat(filepath.Join(root, path)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("retired path %s: stat returned %v", path, err)
		}
	}
	for _, path := range []string{"go.mod", "cmd/frostmail-wails/go.mod", "cmd/frostmail-wails/frontend/package.json", "cmd/frostmail-wails/frontend/pnpm-lock.yaml", "packaging/flatpak/go-sources.json"} {
		b, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"frostyard/lodge", "lodge-client", "modelcontextprotocol/go-sdk"} {
			if strings.Contains(string(b), name) {
				t.Errorf("%s still depends on %s", path, name)
			}
		}
	}
}
