package mailsync_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
)

// TestMovedDraftCopyMovesToTheNewAccount: after draft.move, the old
// account's actor deletes the old draft's copy in its Drafts mailbox, and
// the new account's actor saves the new draft's copy, from the new
// identity, in its own (ADR-0065).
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
