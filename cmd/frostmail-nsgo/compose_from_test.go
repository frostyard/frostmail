//go:build linux && integration

package main

import (
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestFromListsEveryAccountAndMovesTheDraft checks the compose window's
// From menu (ADR-0065): a new message from All Inboxes starts in the first
// account, From lists the identities of every account that is not
// read-only, and choosing another account's identity moves the draft to
// that account.
func TestFromListsEveryAccountAndMovesTheDraft(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ctx := t.Context()
	account := func(email string, readOnly bool) api.Account {
		t.Helper()
		a, err := c.Account().Create(ctx, &api.AccountCreateParams{
			Kind: api.AccountKindIMAP, Email: email, DisplayName: "Ann", Auth: api.AuthKindPassword, ReadOnly: &readOnly,
			IMAP: &api.ServerConfig{Host: "imap.example.test", Port: 993, TLS: api.TLSModeTLS, Username: email},
			SMTP: &api.ServerConfig{Host: "smtp.example.test", Port: 587, TLS: api.TLSModeStartTLS, Username: email},
		})
		if err != nil {
			t.Fatal(err)
		}
		return *a
	}
	work := account("ann@work.test", false)
	second := account("ann@second.test", false)
	account("ann@archive.test", true)
	ids, err := c.Identity().List(ctx, &api.IdentityListParams{AccountID: &second.ID})
	if err != nil || len(ids) != 1 {
		t.Fatalf("identities of the second account = %v, %v", ids, err)
	}

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("FROSTMAIL_SOCKET", srv.Socket)
	a := nsgotest.Start(t, root, nsgotest.Size(1280, 820),
		nsgotest.Environment(core.Environment{OS: "linux", Idiom: core.IdiomDesktop, PixelRatio: 1}))
	a.WaitFor("id:connection >> text:Local", 20*time.Second)
	a.Press("label:Compose")
	a.WaitFor("label:Subject", 5*time.Second)
	a.WaitFor("label:From >> text:ann@work.test", 5*time.Second)

	a.Press("label:From")
	a.WaitFor("role:option ann@second.test", 5*time.Second)
	a.Find("role:option ann@work.test")
	if a.Exists("role:option ann@archive.test") {
		t.Error("From lists the identity of a read-only account")
	}
	a.Press("role:option ann@second.test")
	// The next save moves the draft: a new draft in the second account,
	// and the first one deleted. (In this suite, a choice in From alone
	// did not start the timed save; an edit in a field does.)
	a.Type("label:To", "bob@example.test")
	a.Advance(time.Second)
	drafts := func(what string, ok func([]api.Draft) bool) []api.Draft {
		t.Helper()
		var list []api.Draft
		a.WaitUntil(5*time.Second, func() bool {
			var err error
			list, err = c.Draft().List(ctx, &api.DraftListParams{})
			return err == nil && ok(list)
		})
		return list
	}
	moved := drafts("1 draft in the second account", func(list []api.Draft) bool {
		return len(list) == 1 && list[0].AccountID == second.ID
	})[0]
	if moved.Content.IdentityID != ids[0].ID {
		t.Errorf("the moved draft's identity = %d, want %d", moved.Content.IdentityID, ids[0].ID)
	}

	// The window goes on with the new draft.
	a.Type("label:Subject", "From the second account")
	a.Press("label:Save and close")
	a.WaitUntil(5*time.Second, func() bool { return !a.Exists("label:Subject") })
	saved := drafts("the saved draft", func(list []api.Draft) bool {
		return len(list) == 1 && list[0].Content.Subject == "From the second account"
	})[0]
	if saved.ID != moved.ID || saved.AccountID != second.ID || len(saved.Content.To) != 1 {
		t.Errorf("the saved draft = %+v; want draft %d in account %d (not %d) with its recipient", saved, moved.ID, second.ID, work.ID)
	}
}
