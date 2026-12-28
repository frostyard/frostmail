//go:build linux

package main

// This test needs the real data lock from internal/datalock.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/datalock"
	"github.com/frostyard/frostmail/internal/rpctest"
)

// A maild that holds the lock without answering on the socket keeps the
// import out: it fails within its wait, and changes nothing. Once the lock
// goes, the same import goes through.
func TestImportRefusesWhileTheLockIsHeld(t *testing.T) {
	f := newImportFixture(t)
	if err := os.MkdirAll(f.data, 0o700); err != nil {
		t.Fatal(err)
	}
	release, err := datalock.Acquire(f.data) // stands for a maild that is starting
	if err != nil {
		t.Fatal(err)
	}
	held := true
	defer func() {
		if held {
			release()
		}
	}()

	var out bytes.Buffer
	err = runImport(t.Context(), &out, &rootOptions{}, f.export.dir, 300*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "is still locked") {
		t.Fatalf("import beside a held lock = %v\n%s", err, out.String())
	}
	refusedCleanly(t, f.data, "")

	release()
	held = false
	out.Reset()
	if err := runImport(t.Context(), &out, &rootOptions{}, f.export.dir, 300*time.Millisecond); err != nil {
		t.Fatalf("import after the lock went = %v\n%s", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(f.data, "frostmail.db")); err != nil {
		t.Errorf("the import placed no database: %v", err)
	}
}

// A lock fault after import asked a daemon to stop leaves the store alone
// and tells the user how to start the daemon without using the import grant.
func TestFlatpakImportLockFailureAfterShutdown(t *testing.T) {
	f := newImportFixture(t)
	if err := os.MkdirAll(f.data, 0o700); err != nil {
		t.Fatal(err)
	}
	release, err := datalock.Acquire(f.data) // another process keeps the lock
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	srv := rpctest.Start(t)
	t.Setenv("FROSTMAIL_SOCKET", srv.Socket)
	t.Setenv("FLATPAK_ID", config.AppID)
	var out bytes.Buffer
	err = runImport(t.Context(), &out, &rootOptions{}, f.export.dir, 300*time.Millisecond)
	if err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("import beside a held lock = %v\n%s", err, out.String())
	}
	<-srv.Stopped() // the maild that ran before was asked to stop
	if !strings.Contains(out.String(), "flatpak run org.frostyard.Frostmail --start-maild") {
		t.Errorf("the refused import does not give a separate startup command:\n%s", out.String())
	}
	refusedCleanly(t, f.data, "")
}
