//go:build integration && linux

package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

type liveDraftOpen struct {
	api.DraftService
	opened chan [2]int64
}

func (d liveDraftOpen) Open(ctx context.Context, p *api.DraftOpenParams) (*api.Draft, error) {
	draft, err := d.DraftService.Open(ctx, p)
	if err == nil {
		select {
		case d.opened <- [2]int64{p.MessageID, draft.ID}:
		case <-ctx.Done():
		}
	}
	return draft, err
}

func TestSavedDraftInWindow(t *testing.T) {
	ready(t)
	// Observe the handoff over the real socket. Go test binds the shell under
	// its package path, not main.Shell, so the window launch itself is tested
	// by the UI's compose handoff test.
	opened := make(chan [2]int64, 1)
	srv := rpctest.StartWith(t, rpctest.Options{Services: func(s *api.Services) {
		s.Draft = liveDraftOpen{DraftService: s.Draft, opened: opened}
	}})
	ctx := t.Context()
	mail := srv.Dial(t)
	const address = "me@mailtest.test"
	account, err := mail.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: address,
		IMAP: &api.ServerConfig{Host: "imap.mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: address},
		SMTP: &api.ServerConfig{Host: "smtp.mailtest.test", Port: 587, TLS: api.TLSModeStartTLS, Username: address},
	})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := srv.DB.DefaultIdentity(ctx, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	const subject = "Saturday plans"
	const draftText = "A detail only present at the end of the full draft."
	const draftPreview = "I am still deciding."
	const draftRecipient = "Draft Recipient"
	body, err := srv.Blobs.Put(ctx, strings.NewReader("From: Ann <ann@mailtest.test>\r\nSubject: Saturday plans\r\n\r\nHow about Saturday?"))
	if err != nil {
		t.Fatal(err)
	}
	draftBody, err := srv.Blobs.Put(ctx, strings.NewReader("From: Draft Sender <"+address+">\r\nTo: "+draftRecipient+" <ann@mailtest.test>\r\nSubject: Re: "+subject+"\r\n\r\n"+strings.Repeat("Planning the day. ", 20)+"\r\n\r\n"+draftText))
	if err != nil {
		t.Fatal(err)
	}
	var draftID, originalID, copyID int64
	err = srv.DB.Tx(ctx, func(tx *store.Tx) error {
		mbs, err := tx.ReplaceMailboxes(ctx, account.ID, []store.ServerMailbox{
			{Path: "INBOX", Role: api.MailboxRoleInbox, Selectable: true},
			{Path: "Sent", Role: api.MailboxRoleSent, Selectable: true},
			{Path: "Drafts", Role: api.MailboxRoleDrafts, Selectable: true},
		})
		if err != nil {
			return err
		}
		byRole := make(map[api.MailboxRole]int64)
		for _, mb := range mbs {
			byRole[mb.Role] = mb.ID
		}
		day := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
		original := store.MessageHeader{UID: 1, Subject: subject, InternalDate: day, MessageID: "sat@mailtest.test",
			From: store.Address{Name: "Ann", Addr: "ann@mailtest.test"}, Flags: store.Flags{Seen: true}}
		insert := func(role api.MailboxRole, h store.MessageHeader, blob string) (int64, error) {
			ids, err := tx.InsertHeaders(ctx, account.ID, byRole[role], []store.MessageHeader{h})
			if err != nil {
				return 0, err
			}
			return ids[0], tx.SetBody(ctx, ids[0], blob)
		}
		originalID, err = insert(api.MailboxRoleInbox, original, body)
		if err != nil {
			return err
		}
		reply := store.MessageHeader{UID: 1, Subject: "Re: " + subject, InternalDate: day.Add(time.Hour),
			MessageID: "sent-sat@mailtest.test", InReplyTo: original.MessageID,
			From: store.Address{Name: "Brian", Addr: address}, Flags: store.Flags{Seen: true}}
		replyID, err := insert(api.MailboxRoleSent, reply, body)
		if err != nil {
			return err
		}
		reply.InternalDate = day.Add(2 * time.Hour)
		reply.MessageID, reply.Preview = "draft-sat@mailtest.test", draftPreview
		reply.From.Name, reply.Flags = "Draft Sender", store.Flags{Draft: true}
		reply.To = []store.Address{{Name: draftRecipient, Addr: "ann@mailtest.test"}}
		copyID, err = insert(api.MailboxRoleDrafts, reply, draftBody)
		if err != nil {
			return err
		}
		draft, err := tx.CreateDraft(ctx, store.Draft{
			AccountID: account.ID, Kind: "reply", SourceID: originalID, MessageID: reply.MessageID, InReplyTo: original.MessageID,
			Content: store.DraftContent{IdentityID: identity.ID, Subject: reply.Subject, HTML: "<p>" + draftText + "</p>"},
		})
		if err != nil {
			return err
		}
		draftID = draft.ID
		_, err = tx.AssignThreads(ctx, account.ID, []int64{originalID, replyID, copyID})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Let the real Wails client connect on its next retry, only after the
	// fixture is ready. Other window tests see their usual disconnected app.
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
	row := fmt.Sprintf(`document.querySelector('[role="option"][data-message-id="%d"]')`, originalID)
	waitFor(t, "the original conversation row", func() bool { return ask(t, `return !!`+row) == "true" })
	if got := ask(t, `return `+row+`.querySelector('[aria-label$=" messages"]')?.getAttribute('aria-label')`); got != `"2 messages"` {
		t.Errorf("list counts %s; want two delivered messages", got)
	}
	ask(t, row+`.click()`)
	// Wait for the ordinary message, a success control that also proves the
	// reader finished loading before any assertions about the draft.
	const reader = `document.querySelector('section[aria-label="Message"]')`
	waitFor(t, "the original in the reader", func() bool {
		return strings.Contains(ask(t, `return `+reader+`?.textContent`), "How about Saturday?")
	})
	const draft = reader + `?.querySelector('article[aria-label^="Draft:"]')`
	waitFor(t, "the full draft in the reader", func() bool {
		got := ask(t, `return `+draft+`?.textContent`)
		return strings.Contains(got, draftText) && strings.Contains(got, draftRecipient)
	})
	if got := ask(t, `const draft=`+draft+`;
		const button=[...draft.querySelectorAll('button')].find(b=>b.textContent.trim()==='Continue Writing');
		if(!draft.checkVisibility() || ![...draft.querySelectorAll('span')].some(s=>s.textContent==='Draft' && s.checkVisibility()) || !button?.checkVisibility()) return false;
		button.click(); return true;`); got != "true" {
		t.Fatalf("the draft has no accessible resume control: %s", got)
	}
	select {
	case got := <-opened:
		if want := [2]int64{copyID, draftID}; got != want {
			t.Errorf("opened [message ID, draft ID] = %v; want %v", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Continue Writing did not open the saved draft on maild's socket")
	}
	stored, err := srv.DB.GetMessage(ctx, copyID)
	if err != nil || stored.Flags.Seen {
		t.Errorf("opening a conversation marked the draft read: seen=%v, %v", stored.Flags.Seen, err)
	}
}
