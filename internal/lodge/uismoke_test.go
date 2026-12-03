//go:build linux

package lodge_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// uiSmoke is the browser test of the React UI in Lodge (plan 0021).
const uiSmoke = "dev/lodge/ui-smoke.py"

// runUISmoke runs the browser test from the repository's root, as its
// users do, and answers its output and whether it failed.
func runUISmoke(t *testing.T, args ...string) (string, error) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	cmd := exec.Command("python3", append([]string{uiSmoke}, args...)...)
	cmd.Dir = filepath.Join("..", "..")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// stagedApp is a directory that passes for make lodge-ui-app's.
func stagedApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "web", "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestUISmokeKeepRemovesNothing: --keep names where a run's Lodge root
// stays, for its logs. The test never clears a directory it is given: one
// that holds anything is refused, with its files as they were, whether or
// not the staged build is there.
func TestUISmokeKeepRemovesNothing(t *testing.T) {
	for _, tc := range []struct {
		name, staged, want string
	}{
		{"with a staged build", stagedApp(t), "is not an empty directory"},
		{"without a staged build", filepath.Join(t.TempDir(), "absent"), "has no web build"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keep := t.TempDir()
			mine := filepath.Join(keep, "notes.txt")
			if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := runUISmoke(t, t.TempDir(), "--staged", tc.staged, "--keep", keep)
			if err == nil {
				t.Fatalf("the run passed:\n%s", out)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("output does not say %q:\n%s", tc.want, out)
			}
			if got, err := os.ReadFile(mine); err != nil || string(got) != "mine" {
				t.Errorf("the file in --keep's directory is %q, %v: want it as it was", got, err)
			}
		})
	}
}

// TestUISmokeKeepTakesAnEmptyDirectory: an empty directory is not refused
// for what it holds; with no tools the run then stops at the tools, and
// the directory is still there.
func TestUISmokeKeepTakesAnEmptyDirectory(t *testing.T) {
	keep := t.TempDir()
	out, err := runUISmoke(t, t.TempDir(), "--staged", stagedApp(t), "--keep", keep)
	if err == nil {
		t.Fatalf("the run passed with no tools:\n%s", out)
	}
	if strings.Contains(out, "is not an empty directory") || !strings.Contains(out, "has no lodge/lodge-e2e") {
		t.Errorf("want the run to stop at the missing tools, not at the empty directory:\n%s", out)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("--keep's directory: %v", err)
	}
}

// TestUISmokeDebNeedsAFile: --deb names a package to run on in place of a
// staged build (plan 0021, Phase 3). A name that is no file stops the run
// before anything is made, and a file in --keep's directory is as it was;
// with a file, the run no longer asks for a staged build.
func TestUISmokeDebNeedsAFile(t *testing.T) {
	keep := t.TempDir()
	mine := filepath.Join(keep, "notes.txt")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	absent := filepath.Join(t.TempDir(), "absent")
	out, err := runUISmoke(t, t.TempDir(), "--deb", filepath.Join(t.TempDir(), "absent.deb"), "--staged", absent, "--keep", keep)
	if err == nil {
		t.Fatalf("the run passed:\n%s", out)
	}
	if !strings.Contains(out, "is not a file") {
		t.Errorf("output does not say the package is not a file:\n%s", out)
	}
	if got, err := os.ReadFile(mine); err != nil || string(got) != "mine" {
		t.Errorf("the file in --keep's directory is %q, %v: want it as it was", got, err)
	}

	deb := filepath.Join(t.TempDir(), "mail.deb")
	if err := os.WriteFile(deb, []byte("!<arch>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = runUISmoke(t, t.TempDir(), "--deb", deb, "--staged", absent)
	if err == nil {
		t.Fatalf("the run passed with no tools:\n%s", out)
	}
	if strings.Contains(out, "has no web build") || !strings.Contains(out, "has no lodge/lodge-e2e") {
		t.Errorf("want the run to stop at the missing tools, not at the staged build:\n%s", out)
	}
}
