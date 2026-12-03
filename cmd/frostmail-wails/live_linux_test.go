//go:build integration && linux

package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// liveOrigin is where Wails serves the app's pages on Linux.
const liveOrigin = "wails://localhost/"

// liveSocket is a socket no maild listens at.
func liveSocket(dir string) string { return filepath.Join(dir, "no-maild.sock") }

// liveSetup has nothing to set on Linux.
func liveSetup() {}

// press clicks the middle of the main window with the X server's own
// pointer: a press the web view takes as the user's.
func press(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("xdotool"); err != nil {
		t.Fatal("the live tests press with xdotool, which is not installed")
	}
	out, err := exec.Command("xdotool", "search", "--onlyvisible", "--class", appID).Output()
	if err != nil {
		t.Fatalf("no window to press: %v", err)
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		t.Fatal("no window to press")
	}
	id := ids[len(ids)-1]
	for _, args := range [][]string{
		{"windowactivate", "--sync", id},
		{"mousemove", "--window", id, "300", "300"},
		{"click", "1"},
	} {
		if out, err := exec.Command("xdotool", args...).CombinedOutput(); err != nil {
			t.Fatalf("xdotool %v: %v: %s", args, err, out)
		}
	}
}
