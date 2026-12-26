//go:build integration && linux

package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
	"github.com/frostyard/frostmail/internal/store"
)

// A reply reaches an already open reader and Sent before any scheduled
// sync (docs/design/send.md, Accepted; docs/specs/ui.md, Read state).
func TestSentReplyInOpenConversation(t *testing.T) {
	ready(t)
	srv := rpctest.StartWith(t, rpctest.Options{Sync: &mailsync.Config{
		PollInterval: time.Hour, GmailPoll: time.Hour, IdleMax: time.Hour, DraftQuiet: time.Hour, NoPrefetch: true,
	}})
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
	for _, kind := range []api.AccountKind{api.AccountKindIMAP, api.AccountKindGmail} {
		t.Run(string(kind), func(t *testing.T) { testSentReplyInOpenConversation(t, srv, kind) })
	}
}

func testSentReplyInOpenConversation(t *testing.T, srv *rpctest.Server, kind api.AccountKind) {
	t.Helper()
	ctx := t.Context()
	mem := imapxtest.StartMemFull(t)
	smtp := smtpxtest.Start(t, imapxtest.Password)
	mail := srv.Dial(t)
	name := string(kind)
	address := name + "@mailtest.test"
	original := "Original message body for " + name
	raw := "From: Ann <ann@mailtest.test>\r\nTo: " + address + "\r\nSubject: Weekend plans" +
		"\r\nMessage-ID: <original-" + address + ">\r\n\r\n" + original + "\r\n"
	if _, err := mem.User.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagSeen}}); err != nil {
		t.Fatal(err)
	}
	o := mem.DialOptions()
	acct, err := mail.Account().Create(ctx, &api.AccountCreateParams{
		Kind: kind, Email: address, DisplayName: name, Auth: api.AuthKindPassword,
		IMAP: &api.ServerConfig{Host: o.Host, Port: int64(o.Port), TLS: o.TLS, Username: o.Username},
		SMTP: smtp.Config(o.Username),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mail.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: acct.ID, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	var id int64
	waitFor(t, "initial mailbox sync", func() bool {
		statuses := srv.Sync.Status(acct.ID)
		if len(statuses) != 1 || statuses[0].Phase != api.SyncPhaseIdle {
			return false
		}
		ids, err := srv.DB.ViewIDs(ctx, store.ViewFilter{AccountID: acct.ID, Role: string(api.MailboxRoleInbox)})
		if err == nil && len(ids) == 1 {
			id = ids[0]
		}
		return id != 0
	})
	row := fmt.Sprintf(`document.querySelector('[role="option"][data-message-id="%d"]')`, id)
	waitFor(t, "the original conversation row", func() bool { return ask(t, `return !!`+row) == "true" })
	ask(t, row+`.click()`)
	const reader = `document.querySelector('section[aria-label="Message"]')`
	waitFor(t, "the original body in the open reader", func() bool {
		return strings.Contains(ask(t, `return `+reader+`?.textContent`), original)
	})
	role := api.MailboxRoleSent
	sent, err := mail.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{Role: &role, AccountID: &acct.ID}})
	if err != nil || sent.Count != 0 {
		t.Fatalf("initial Sent view = %+v, %v; want empty", sent, err)
	}

	draft, err := mail.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindReply, SourceID: &id})
	if err != nil {
		t.Fatal(err)
	}
	reply := "One newly sent reply for " + name
	draft.Content.HTML = "<p>" + reply + "</p>"
	if _, err := mail.Draft().Update(ctx, &api.DraftUpdateParams{ID: draft.ID, Content: draft.Content}); err != nil {
		t.Fatal(err)
	}
	release := smtp.Hold()
	t.Cleanup(func() { release(false) })
	item, err := mail.Draft().Send(ctx, &api.DraftSendParams{ID: draft.ID})
	if err != nil {
		t.Fatal(err)
	}
	if kind == api.AccountKindGmail {
		// Model Gmail filing the same bytes before SMTP answers. The memory
		// server exercises the Gmail profile's SavesSent quirk, not X-GM-EXT-1.
		smtp.WaitHeld(t, 1, 5*time.Second)
		o, err := srv.DB.GetOutbox(ctx, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		built, err := srv.Blobs.Open(o.BlobID)
		if err != nil {
			t.Fatal(err)
		}
		defer built.Close()
		raw, err := io.ReadAll(built)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mem.User.Append("Sent", bytes.NewReader(raw), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagSeen}}); err != nil {
			t.Fatal(err)
		}
	}
	release(true)
	smtp.WaitMessages(t, 1, 5*time.Second)
	waitFor(t, "the sent reply in the unchanged open reader (without a poll)", func() bool {
		return strings.Contains(ask(t, `return `+reader+`?.textContent`), reply)
	})
	if got := ask(t, `const text=`+reader+`.textContent; return [text.includes(`+strconv.Quote(original)+`), text.split(`+strconv.Quote(reply)+`).length - 1]`); got != `[true,1]` {
		t.Errorf("reader [original still open, reply count] = %s; want [true,1]", got)
	}
	var rows []api.MessageSummary
	waitFor(t, "the already open Sent view to grow", func() bool {
		rows, err = mail.View().Range(ctx, &api.ViewRangeParams{ID: sent.ID, End: 2})
		if err != nil {
			t.Fatal(err)
		}
		return len(rows) != 0
	})
	if len(rows) != 1 || rows[0].Preview != reply {
		t.Errorf("Sent rows = %+v; want the new reply once", rows)
	}
}
