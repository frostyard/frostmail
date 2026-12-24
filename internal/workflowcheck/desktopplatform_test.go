package workflowcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Historical plans and interoperability references are not desktop support
// claims. Check only active files that described retired build or app paths.
func TestActiveDesktopFilesDoNotReferenceRetiredWindowsFeatures(t *testing.T) {
	for name, retired := range map[string][]string{
		".github/workflows/ci.yml":         {"RUST_TOOLCHAIN", "runs-on: windows-", "windows-installer"},
		"cmd/frostmail-wails/live_test.go": {"wails-live.ps1"},
		"docs/specs/parity.md":             {"taskbar overlay", "Windows toast"},
		"internal/desktop/conn/lodge.go":   {"named pipe", "local socket or pipe"},
		"mise.toml":                        {"Node, pnpm, Rust"},
	} {
		data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		for _, ref := range retired {
			if strings.Contains(string(data), ref) {
				t.Errorf("%s still refers to retired desktop feature %q", name, ref)
			}
		}
	}
}
