//go:build linux && integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
)

// TestGetMailInToolbarAndNarrowMenu: Get Mail is an accessible button in the
// Mail toolbar, and the same action is in the narrow window's menu.
func TestGetMailInToolbarAndNarrowMenu(t *testing.T) {
	a := fixtureWorkspace(t)
	a.WaitFor("label:Get Mail", 10*time.Second)
	a.Focus("label:Get Mail")
	if !a.Find("label:Get Mail").Focused {
		t.Fatal("Tab focus did not reach Get Mail")
	}
	a.Press("label:Get Mail")

	narrow := fixtureSized(t, "", 600, 700)
	narrow.Press("label:More")
	narrow.WaitFor("text:Get Mail", 8*time.Second)
}

// TestGetMailToolbarSyncsEveryAccount: pressing the real toolbar button runs
// the accounts through sync.now, once each in order, and the first RPC's
// failure does not keep the second from running. The second account is the
// fixture's own, so maild really answers it.
func TestGetMailToolbarSyncsEveryAccount(t *testing.T) {
	type press struct {
		inputs int
		out    []accountSyncError
	}
	results := make(chan press, 1)
	hook := func(ctx context.Context, c *api.Client, accounts []api.Account) []accountSyncError {
		if len(accounts) < 2 {
			results <- press{inputs: len(accounts)}
			return nil
		}
		// The live state's first account follows a missing one, which fails
		// sync.now in a real RPC.
		run := append([]api.Account{{ID: 1 << 30, Email: "broken@x.test"}}, accounts[0])
		out := syncEach(ctx, c, run)
		results <- press{inputs: len(accounts), out: out}
		return out
	}
	smtp := smtpxtest.Start(t, "")
	a, _ := fixtureView(t, rootWith(clientOptions{syncAccounts: hook}), smtp.Addr, 1280, 820, false)
	a.WaitFor("label:Get Mail", 10*time.Second)
	a.Press("label:Get Mail")

	select {
	case got := <-results:
		if got.inputs < 2 {
			t.Fatalf("the live state gave the toolbar %d accounts, want at least 2", got.inputs)
		}
		if len(got.out) != 2 {
			t.Fatalf("one press reached %d accounts, want 2", len(got.out))
		}
		if got.out[0].email != "broken@x.test" || got.out[0].err == nil {
			t.Fatalf("the first account = %+v, want its RPC error", got.out[0])
		}
		if got.out[1].err != nil {
			t.Fatalf("the second account = %+v, want it reached after the first error", got.out[1])
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a press on Get Mail never reached the sync action")
	}
	a.WaitFor("text:broken@x.test", 5*time.Second)
}
