package mailsync_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
	"github.com/frostyard/frostmail/internal/store"
)

// TestMovedDraftCopyMovesToTheNewAccount: after draft.move, the old
// account's actor deletes the copy in its Drafts mailbox, and the new
// account's actor saves a copy, from the new identity, in its own
// (ADR-0065).
func TestMovedDraftCopyMovesToTheNewAccount(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	mem := imapxtest.StartMemFull(t)
	sm := smtpxtest.Start(t, imapxtest.Password)
	o := mem.DialOptions()
	b, err := h.c.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Email: "ann@y.test", DisplayName: "Ann Other", Auth: api.AuthKindPassword,
		IMAP: &api.ServerConfig{Host: o.Host, Port: int64(o.Port), TLS: o.TLS, Username: o.Username},
		SMTP: sm.Config(imapxtest.Username),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: b.ID, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	ids, err := h.c.Identity().List(ctx, &api.IdentityListParams{AccountID: &b.ID})
	if err != nil || len(ids) == 0 {
		t.Fatalf("identities of the second account = %v, %v", ids, err)
	}

	d := h.draft("Before", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "the first account's copy", func(raws [][]byte) bool { return len(raws) == 1 })

	content := d.Content
	content.IdentityID = ids[0].ID
	content.Subject = "After"
	if _, err := h.c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	h.waitServer("Drafts", "the first account's copy deleted", func(raws [][]byte) bool { return len(raws) == 0 })
	moved := func() bool {
		raws := memMessages(t, mem, "Drafts")
		return len(raws) == 1 && bytes.Contains(raws[0], []byte("Subject: After")) &&
			bytes.Contains(raws[0], []byte("ann@y.test"))
	}
	if !moved() {
		h.waitFor(10*time.Second, "the second account's copy", func(api.EventEnvelope, api.Event) bool { return moved() })
	}
}

// TestSentMessageLeavesADraftThatMoved: when the server takes a message,
// the sender deletes its draft only while the draft is in the message's
// account with its Message-ID. A draft that moved to another account
// (here by the store, as a move between Send's build and its queue would)
// is not the message's, and stays.
func TestSentMessageLeavesADraftThatMoved(t *testing.T) {
	h := newSendHarness(t, time.Second)
	ctx := t.Context()
	b, err := h.c.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Email: "ann@y.test", DisplayName: "Ann Other", Auth: api.AuthKindPassword,
		IMAP: &api.ServerConfig{Host: "127.0.0.1", Port: 1, TLS: api.TLSModeTLS, Username: "ann"},
		SMTP: &api.ServerConfig{Host: "127.0.0.1", Port: 1, TLS: api.TLSModeTLS, Username: "ann"},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := h.draft("Lunch", []api.Address{bob}, nil, nil)
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	var moved store.Draft
	err = h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		cur, err := tx.GetDraft(ctx, d.ID)
		if err != nil {
			return err
		}
		moved, err = tx.MoveDraft(ctx, d.ID, b.ID, cur.Content, "moved@y.test")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	got, err := h.srv.DB.GetDraft(ctx, d.ID)
	if err != nil || got.AccountID != b.ID || got.MessageID != moved.MessageID {
		t.Fatalf("the moved draft after the send = %+v, %v; want it kept in account %d", got, err, b.ID)
	}
	for _, env := range h.events {
		ev, err := api.DecodeEvent(env.Event, env.Data)
		if dc, ok := ev.(api.DraftChanged); err == nil && ok && dc.ID == d.ID && dc.Deleted {
			t.Errorf("draft.changed %+v: the sender deleted the moved draft", dc)
		}
	}
}
