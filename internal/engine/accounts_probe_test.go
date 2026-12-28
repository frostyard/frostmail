package engine_test

import (
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/secrets"
)

// A Flatpak without Secret Service refuses to add an account. Settings
// shows the RPC message, so it must explain what to do without D-Bus or
// probe details, and still offer the existing explicit plain-file option.
func TestAccountCreateFailsWhenTheSecretStoreCannotKeepASecret(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FROSTMAIL_SECRETS", "")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(dir, "no-bus"))
	ctx := t.Context()
	sec, err := secrets.Open(ctx, filepath.Join(dir, "secrets.json"), slog.New(slog.DiscardHandler), secrets.FlatpakOptions("probe-test"))
	if err != nil {
		t.Fatal(err)
	}
	c := rpctest.StartWith(t, rpctest.Options{Secrets: sec}).Dial(t)
	_, err = c.Account().Create(ctx, createParams("probe@mailtest.test"))
	var rpcErr *api.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeUnavailable {
		t.Fatalf("create = %v, want unavailable", err)
	}
	for _, want := range []string{"no account was added", "No desktop keyring is available", "make sure your keyring is running and set up", "Then log out of your desktop session and log back in.", "flatpak override --user --env=FROSTMAIL_SECRETS=file org.frostyard.Frostmail"} {
		if !strings.Contains(rpcErr.Message, want) {
			t.Errorf("the error lacks %q: %v", want, err)
		}
	}
	if strings.Contains(rpcErr.Message, "probe/") || strings.Contains(rpcErr.Message, "no-bus") {
		t.Errorf("the error includes internal details: %v", err)
	}
	if strings.Contains(rpcErr.Message, "restart Frostmail") {
		t.Errorf("reopening the app does not restart Flatpak maild: %v", err)
	}
	list, err := c.Account().List(ctx, nil)
	if err != nil || len(list) != 0 {
		t.Fatalf("list = %+v, %v; want no account", list, err)
	}
}

// With a store that works, create succeeds and the probe leaves no item.
func TestAccountCreateProbeLeavesNoSecret(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ctx := t.Context()
	if _, err := c.Account().Create(ctx, createParams("probe@mailtest.test")); err != nil {
		t.Fatalf("create: %v", err)
	}
	all, err := srv.Secrets.All()
	if err != nil {
		t.Fatal(err)
	}
	for key := range all {
		if strings.HasPrefix(key, secrets.ProbeKeyPrefix) {
			t.Errorf("the probe key %q is still in the store", key)
		}
	}
	if len(all) != 0 {
		t.Errorf("the store holds %d secrets; want none", len(all))
	}
}
