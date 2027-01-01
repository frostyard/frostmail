//go:build integration && linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestComposeVisibleBcc(t *testing.T) {
	t.Helper()
	rpc := &closeDraftRPC{}
	w := openLiveCompose(t, rpc)

	dir := os.Getenv("FROSTMAIL_BCC_PICTURES")
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if got := askIn(t, w, `const button=document.querySelector('[aria-label="Show Bcc"]');
		return !!button && button.textContent.trim()==='Bcc' &&
			button.title==='Show Bcc (Ctrl+Shift+B)'`); got != "true" {
		t.Fatalf("the hidden Bcc control was not visible as specified: %s", got)
	}
	if dir != "" {
		shot := exec.CommandContext(t.Context(), "import", "-window", "root", filepath.Join(dir, "before.png"))
		if out, err := shot.CombinedOutput(); err != nil {
			t.Fatalf("before screenshot: %v: %s", err, out)
		}
	}

	askIn(t, w, `document.querySelector('[aria-label="Show Bcc"]')?.click(); return true`)
	waitFor(t, "the Bcc row to show and take the cursor", func() bool {
		return askIn(t, w, `const field=document.querySelector('[aria-label="Bcc"]');
			return !!field && document.activeElement===field`) == "true"
	})

	if got := askIn(t, w, `return document.querySelector('[aria-label="Show Bcc"]')===null`); got != "true" {
		t.Fatalf("the Bcc control stayed after the row opened: %s", got)
	}
	if dir != "" {
		shot := exec.CommandContext(t.Context(), "import", "-window", "root", filepath.Join(dir, "after.png"))
		if out, err := shot.CombinedOutput(); err != nil {
			t.Fatalf("after screenshot: %v: %s", err, out)
		}
	}
	if got := rpc.updates.Load(); got != 0 {
		t.Errorf("showing Bcc saved the draft %d times; want 0", got)
	}
}
