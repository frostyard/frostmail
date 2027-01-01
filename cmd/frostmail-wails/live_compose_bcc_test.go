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

	id := xdotool(t, "search", "--onlyvisible", "--name", "^New Message$")
	xdotool(t, "windowactivate", "--sync", id)
	before := askIn(t, w, `const body=document.querySelector('[aria-label="Message body"]');
		body.focus();
		const range=document.createRange();
		range.selectNodeContents(body); range.collapse(false);
		const selection=window.getSelection();
		selection.removeAllRanges(); selection.addRange(range);
		return body.innerHTML;`)
	xdotool(t, "key", "ctrl+shift+b")
	waitFor(t, "the Bcc row to show and take the cursor after a real Ctrl+Shift+B", func() bool {
		return askIn(t, w, `const field=document.querySelector('[aria-label="Bcc"]');
			return !!field && document.activeElement===field`) == "true"
	})

	if got := askIn(t, w, `return document.querySelector('[aria-label="Show Bcc"]')===null`); got != "true" {
		t.Fatalf("the Bcc control stayed after the row opened: %s", got)
	}
	if got := askIn(t, w, `return document.querySelector('[aria-label="Message body"]')?.innerHTML;`); got != before {
		t.Fatalf("Ctrl+Shift+B changed the message body: before=%s after=%s", before, got)
	}
	if dir != "" {
		shot := exec.CommandContext(t.Context(), "import", "-window", "root", filepath.Join(dir, "after.png"))
		if out, err := shot.CombinedOutput(); err != nil {
			t.Fatalf("after screenshot: %v: %s", err, out)
		}
	}

	xdotool(t, "key", "ctrl+shift+b")
	waitFor(t, "the real Ctrl+Shift+B to hide empty Bcc and return to To", func() bool {
		return askIn(t, w, `const to=document.querySelector('[aria-label="To"]');
			return document.querySelector('[aria-label="Bcc"]')===null && document.activeElement===to`) == "true"
	})
	if got := askIn(t, w, `await new Promise(resolve => setTimeout(resolve, 750));
		return document.querySelector('[aria-label="Message body"]')?.innerHTML;`); got != before {
		t.Fatalf("hiding Bcc changed the message body: before=%s after=%s", before, got)
	}
	if got := rpc.updates.Load(); got != 0 {
		t.Errorf("showing or hiding Bcc saved the draft %d times; want 0", got)
	}
}
