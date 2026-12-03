//go:build linux

package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// wailsBuildTree is a checkout as build-wails-native.sh sees it: the script
// at scripts/, the client's directory with or without a built UI, and a
// fake go first on PATH that records its arguments and writes a program
// that answers -version.
func wailsBuildTree(t *testing.T, page string) (root, calls string, env []string) {
	t.Helper()
	root = t.TempDir()
	script, err := os.ReadFile("build-wails-native.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "build-wails-native.sh"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(root, "cmd", "frostmail-wails", "frontend", "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	// What git holds of the directory.
	if err := os.WriteFile(filepath.Join(dist, ".gitkeep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if page != "-" {
		if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(root, "bin")
	calls = filepath.Join(root, "go.calls")
	fake := `#!/bin/sh
printf '%s|CGO_ENABLED=%s\n' "$*" "${CGO_ENABLED:-}" >> "$CALLS"
out=
while [ "$#" -gt 0 ]; do
  if [ "$1" = -o ]; then out=$2; fi
  shift
done
printf '#!/bin/sh\necho frostmail-wails fake\n' > "$out"
chmod +x "$out"
`
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "CALLS="+calls, "CGO_ENABLED=0")
	return root, calls, env
}

// A checkout whose UI was not built compiles no program: one compiled then
// would embed an empty directory and open an empty window (ADR-0067).
func TestBuildWailsRefusesACheckoutWithoutItsUI(t *testing.T) {
	for name, page := range map[string]string{"no page": "-", "an empty page": ""} {
		t.Run(name, func(t *testing.T) {
			root, calls, env := wailsBuildTree(t, page)
			out := filepath.Join(root, "out", "frostmail-wails")
			cmd := exec.Command(filepath.Join(root, "scripts", "build-wails-native.sh"), out)
			cmd.Dir = root
			cmd.Env = env
			got, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("the build passed:\n%s", got)
			}
			if !strings.Contains(string(got), "holds no built UI; run make wails-ui first") {
				t.Errorf("the build does not say what is missing:\n%s", got)
			}
			if _, err := os.Stat(calls); err == nil {
				t.Error("go ran on a checkout without its UI")
			}
			if _, err := os.Stat(out); err == nil {
				t.Error("a program was written")
			}
		})
	}
}

// With the UI built, the script compiles the client with cgo on, whatever
// the caller's CGO_ENABLED is (the Flatpak's manifest sets 0 for maild),
// stamps the release's version, and runs the program's own check.
func TestBuildWailsCompilesWithCgoAndTheVersion(t *testing.T) {
	root, calls, env := wailsBuildTree(t, "<!doctype html>")
	out := filepath.Join(root, "out", "frostmail-wails")
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(root, "scripts", "build-wails-native.sh"), "out/frostmail-wails")
	cmd.Dir = root
	cmd.Env = append(env, "FROSTMAIL_VERSION=1.2.3")
	if got, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the build failed: %v\n%s", err, got)
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	call := strings.TrimSpace(string(data))
	for _, want := range []string{"build ", "-X main.version=1.2.3", "-o " + out + " .", "|CGO_ENABLED=1"} {
		if !strings.Contains(call, want) {
			t.Errorf("go ran as %q, without %q", call, want)
		}
	}
	if strings.Count(call, "\n") != 0 {
		t.Errorf("go ran more than once:\n%s", call)
	}
}
