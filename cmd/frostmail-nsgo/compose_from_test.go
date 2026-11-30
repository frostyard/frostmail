//go:build linux && integration

package main

import (
	"context"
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
	a.Type("label:To", "bob@example.test")
	a.Type("label:Subject", "From the second account")
	a.Press("label:Save and close")
	a.WaitUntil(5*time.Second, func() bool { return !a.Exists("label:Subject") })

	var drafts []api.Draft
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		drafts, err = c.Draft().List(deadline, &api.DraftListParams{})
		if err != nil {
			t.Fatal(err)
		}
		if len(drafts) == 1 && drafts[0].Content.Subject == "From the second account" {
			break
		}
		select {
		case <-deadline.Done():
			t.Fatalf("drafts = %+v; want the saved draft", drafts)
		case <-time.After(20 * time.Millisecond):
		}
	}
	if d := drafts[0]; d.AccountID != second.ID || d.Content.IdentityID != ids[0].ID {
		t.Errorf("the draft is in account %d with identity %d; want account %d (not %d) with identity %d",
			d.AccountID, d.Content.IdentityID, second.ID, work.ID, ids[0].ID)
	}
}
