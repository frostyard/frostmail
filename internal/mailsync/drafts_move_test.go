package mailsync_test

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
)

// TestMovedDraftCopyMovesToTheNewAccount: after draft.move, the new
// account's actor saves the new draft's copy, from the new identity, in its
// own Drafts mailbox, and the old draft's copy stays in the old account's:
// a move deletes no server copy (ADR-0065).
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
	if _, err := h.c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	moved := func() bool {
		raws := memMessages(t, mem, "Drafts")
		return len(raws) == 1 && bytes.Contains(raws[0], []byte("Subject: After")) &&
			bytes.Contains(raws[0], []byte("ann@y.test"))
	}
	if !moved() {
		h.waitFor(10*time.Second, "the second account's copy", func(api.EventEnvelope, api.Event) bool { return moved() })
	}
	h.waitReplayed()
	if raws := h.serverMessages("Drafts"); len(raws) != 1 || !bytes.Contains(raws[0], []byte("Subject: Before")) {
		t.Errorf("the first account's Drafts holds %d messages; want the old copy only", len(raws))
	}
}

// TestMovedReplyKeepsItsContext: a reply that moves to another account
// stays a reply to the same message: its kind, its source and its
// In-Reply-To and References (ADR-0065).
func TestMovedReplyKeepsItsContext(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	src := h.deliver("INBOX", plansMessage, "Plans")
	reply, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindReply, SourceID: &src})
	if err != nil {
		t.Fatal(err)
	}
	before, err := h.srv.DB.GetDraft(ctx, reply.ID)
	if err != nil || before.InReplyTo == "" || len(before.References) == 0 {
		t.Fatalf("reply = %+v, %v; want its reply context", before, err)
	}
	b, err := h.c.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Email: "ann@y.test", DisplayName: "Ann Other", Auth: api.AuthKindPassword,
		IMAP: &api.ServerConfig{Host: "127.0.0.1", Port: 1, TLS: api.TLSModeTLS, Username: "ann"},
		SMTP: &api.ServerConfig{Host: "127.0.0.1", Port: 1, TLS: api.TLSModeTLS, Username: "ann"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := h.c.Identity().List(ctx, &api.IdentityListParams{AccountID: &b.ID})
	if err != nil || len(ids) == 0 {
		t.Fatalf("identities of the second account = %v, %v", ids, err)
	}
	content := reply.Content
	content.IdentityID = ids[0].ID
	moved, err := h.c.Draft().Move(ctx, &api.DraftMoveParams{ID: reply.ID, AccountID: b.ID, Content: content})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Kind != api.DraftKindReply || moved.SourceID == nil || *moved.SourceID != src {
		t.Errorf("moved reply = %+v; want a reply to message %d", moved, src)
	}
	after, err := h.srv.DB.GetDraft(ctx, moved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.InReplyTo != before.InReplyTo || !slices.Equal(after.References, before.References) {
		t.Errorf("moved reply In-Reply-To %q References %v; want %q %v", after.InReplyTo, after.References, before.InReplyTo, before.References)
	}
}
