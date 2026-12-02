package main

import (
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/desktop/mail"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestGetMailSyncsEveryAccount: one press asks every account once, in order,
// and a failure on the first does not keep the second from being asked.
func TestGetMailSyncsEveryAccount(t *testing.T) {
	srv := rpctest.StartWith(t, rpctest.Options{Sync: &mailsync.Config{MinBackoff: time.Hour, MaxBackoff: time.Hour}})
	c := srv.Dial(t)
	ctx := t.Context()
	server := api.ServerConfig{Host: "127.0.0.1", Port: 1, TLS: api.TLSModeInsecure, Username: "test"}
	a, err := c.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Email: "ok@x.test", Auth: api.AuthKindPassword, IMAP: &server, SMTP: &server,
	})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		statuses, err := c.Sync().Status(ctx, &api.SyncStatusParams{AccountID: &a.ID})
		if err == nil && len(statuses) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the account's sync did not start: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	accounts := []api.Account{
		{ID: 1 << 30, Email: "broken@x.test"},
		{ID: a.ID, Email: "ok@x.test"},
	}
	failed := syncEach(ctx, c, accounts)
	if len(failed) != 2 {
		t.Fatalf("one press returned %d results (%+v), want one for each account", len(failed), failed)
	}
	if failed[0].email != "broken@x.test" || failed[0].err == nil {
		t.Fatalf("the first account's result = %+v, want its email and error", failed[0])
	}
	if failed[1].email != "ok@x.test" || failed[1].err != nil {
		t.Fatalf("the second account's result = %+v, want it reached without error", failed[1])
	}
}

// TestGetMailShowsSyncState: the spinner while any account works, the alert
// and named account with a problem, the oldest last sync in the tooltip, and
// a press that still goes through while the spinner shows.
func TestGetMailShowsSyncState(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	earlier, later := now.Add(-3*time.Hour), now.Add(-time.Hour)
	str := func(s string) *string { return &s }
	accounts := []api.Account{{ID: 1, Email: "a@x.test"}, {ID: 2, Email: "b@x.test"}}

	if got := getMailSync(accounts, nil).tooltip(now); got != "Get Mail (Ctrl+Shift+N)" {
		t.Errorf("a first sync's tooltip = %q", got)
	}

	idle := map[int64]api.SyncStatus{
		1: {AccountID: 1, Phase: api.SyncPhaseIdle, LastSyncAt: &earlier},
		2: {AccountID: 2, Phase: api.SyncPhaseIdle, LastSyncAt: &later},
	}
	if got, want := getMailSync(accounts, idle).tooltip(now), "Get Mail (Ctrl+Shift+N) · Last synced "+mail.WhenText(earlier, now); got != want {
		t.Errorf("the tooltip with two last syncs = %q, want the older: %q", got, want)
	}

	problem := map[int64]api.SyncStatus{
		1: {AccountID: 1, Phase: api.SyncPhaseIdle, LastSyncAt: &earlier},
		2: {AccountID: 2, Phase: api.SyncPhaseFailed, Error: str("boom")},
	}
	state := getMailSync(accounts, problem)
	if !state.hasProblem() || state.syncing {
		t.Fatalf("a failed account = %+v, want a problem and no spinner", state)
	}
	if got := state.tooltip(now); !strings.Contains(got, "b@x.test: boom") || strings.Contains(got, "Last synced") {
		t.Errorf("the failure tooltip = %q, want the account and its error", got)
	}

	busyAndFailed := map[int64]api.SyncStatus{
		1: {AccountID: 1, Phase: api.SyncPhaseSyncing},
		2: {AccountID: 2, Phase: api.SyncPhaseUnauthorized, Error: str("sign in again")},
	}
	state = getMailSync(accounts, busyAndFailed)
	if !state.syncing || !state.hasProblem() {
		t.Fatalf("a syncing account beside a failed one = %+v, want both", state)
	}
	if got := state.tooltip(now); !strings.Contains(got, "b@x.test: sign in again") {
		t.Errorf("the busy tooltip = %q, want the failure kept", got)
	}

	pressed := 0
	focus := &core.Style{OutlineWidth: 2}
	button := getMailButton(state, func() { pressed++ }, func() core.Color { return 0 }, focus)
	if _, ok := button.Children[0].(ui.Spinner); !ok {
		t.Fatalf("the busy icon slot holds %T, want ui.Spinner", button.Children[0])
	}
	if button.Disabled != nil {
		t.Error("Get Mail is disabled while busy; it must stay pressable")
	}
	button.OnPress(core.PressEvent{})
	if pressed != 1 {
		t.Fatalf("a press while busy called sync %d times, want 1", pressed)
	}
	if got := button.StyleFunc().FocusVisible; got != focus {
		t.Fatalf("the toolbar button's focus ring = %v, want the kit's ring", got)
	}

	alert := getMailButton(getMailSync(accounts, problem), func() {}, func() core.Color { return 0 }, focus)
	icon, ok := alert.Children[0].(core.Icon)
	if !ok || icon.SVG != lucide.CircleAlert() {
		t.Fatalf("the problem icon slot holds %T, want the alert glyph", alert.Children[0])
	}
}
