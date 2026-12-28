//go:build integration

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/rpctest"
)

// An app.json that still selects a server opens on a choice, not on an empty
// window, and setting it aside leads to the welcome's Add Account (ADR-0085).
func TestServerModeInWindow(t *testing.T) {
	ready(t)
	srv := rpctest.Start(t)
	path, err := config.AppConfigFile(live.host.getenv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const original = `{"lodge":"https://mail.example.test"}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path); _ = os.Remove(path + ".server") })
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })

	page := func() string { return ask(t, `return document.querySelector("#root").textContent`) }
	waitFor(t, "the choice to use this computer", func() bool {
		return ask(t, `return [...document.querySelectorAll("button")].some(b => b.textContent === "Use This Computer")`) == "true"
	})
	if got := page(); strings.Contains(got, "mail.example.test") || strings.Contains(got, "Add Account") {
		t.Fatalf("the window before the choice shows %s", got)
	}
	// A test binary's package is not main, so the page's calls of main.Shell
	// reach nothing here: the press is Connecting.test.tsx's, and the shell's
	// half of it runs from the test.
	if err := (&Shell{h: live.host}).UseThisComputer(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the welcome with Add Account", func() bool { return strings.Contains(page(), "Add Account…") })
	if got, err := os.ReadFile(path + ".server"); err != nil || string(got) != original {
		t.Fatalf("the selection set aside = %q, %v; want %q", got, err, original)
	}
}
