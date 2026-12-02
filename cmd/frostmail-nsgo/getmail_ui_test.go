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
	results := make(chan []accountSyncError, 1)
	hook := func(ctx context.Context, c *api.Client, accounts []api.Account) []accountSyncError {
		// A missing account fails sync.now; the fixture's account follows.
		run := append([]api.Account{{ID: 1 << 30, Email: "broken@x.test"}}, accounts[0])
		out := syncEach(ctx, c, run)
		results <- out
		return out
	}
	smtp := smtpxtest.Start(t, "")
	a, _ := fixtureView(t, rootWith(clientOptions{syncAccounts: hook}), smtp.Addr, 1280, 820, false)
	a.WaitFor("label:Get Mail", 10*time.Second)
	a.Press("label:Get Mail")

	select {
	case got := <-results:
		if len(got) != 2 {
			t.Fatalf("one press reached %d accounts, want 2", len(got))
		}
		if got[0].email != "broken@x.test" || got[0].err == nil {
			t.Fatalf("the first account = %+v, want its RPC error", got[0])
		}
		if got[1].err != nil {
			t.Fatalf("the second account = %+v, want it reached after the first error", got[1])
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a press on Get Mail never reached the sync action")
	}
	a.WaitFor("text:broken@x.test", 5*time.Second)
}
