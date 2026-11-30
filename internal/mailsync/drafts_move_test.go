package mailsync_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
	"github.com/frostyard/frostmail/internal/store"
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
	if _, err := h.c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: content}); err != nil {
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

// TestDraftCopyIsDeletedOnlyWhereItWasSaved: a draft's server copy is
// bound to the mailbox and the UIDVALIDITY it was saved in (ADR-0065).
// After the Drafts role moves to another mailbox, a move or a delete
// deletes the copy in the mailbox that holds it, and the message at the
// same UID in the new Drafts mailbox stays. After a new UIDVALIDITY, the
// UID names another message, which stays, also when its Message-ID
// contains the draft's.
func TestDraftCopyIsDeletedOnlyWhereItWasSaved(t *testing.T) {
	keep := func(msgid string) string {
		return "From: Carol <carol@x.test>\r\nTo: ann@x.test\r\nSubject: Keep me\r\n" +
			"Message-ID: <" + msgid + ">\r\n\r\nNot a draft.\r\n"
	}
	roleToArchive := func(t *testing.T, h *sendHarness, d store.Draft) {
		if _, err := h.mem.User.Append("Archive", strings.NewReader(keep("keep@x.test")), &imap.AppendOptions{}); err != nil {
			t.Fatal(err)
		}
		boxes, err := h.c.Mailbox().List(t.Context(), &api.MailboxListParams{AccountID: &h.acct})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range boxes {
			if b.Path == "Archive" {
				if _, err := h.c.Mailbox().SetRole(t.Context(), &api.MailboxSetRoleParams{ID: b.ID, Role: api.MailboxRoleDrafts}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	newValidity := func(t *testing.T, h *sendHarness, d store.Draft) {
		if err := h.mem.User.Delete("Drafts"); err != nil {
			t.Fatal(err)
		}
		if err := h.mem.User.Create("Drafts", &imap.CreateOptions{SpecialUse: []imap.MailboxAttr{imap.MailboxAttrDrafts}}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.mem.User.Append("Drafts", strings.NewReader(keep("other-"+d.MessageID)), &imap.AppendOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		change  func(*testing.T, *sendHarness, store.Draft)
		other   string // the mailbox that holds a message at the copy's UID
		gone    string // the mailbox the copy is deleted from; "" when it stays
		discard bool   // draft.delete, not draft.move
	}{
		{"a move after the Drafts role moved", roleToArchive, "Archive", "Drafts", false},
		{"a delete after the Drafts role moved", roleToArchive, "Archive", "Drafts", true},
		{"a move after a new UIDVALIDITY", newValidity, "Drafts", "", false},
		{"a delete after a new UIDVALIDITY", newValidity, "Drafts", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newSendHarness(t, 0)
			ctx := t.Context()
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
			d := h.draft("Before", []api.Address{bob}, nil, nil)
			var saved store.Draft
			waitUntil(t, 10*time.Second, "the draft's copy bound in the store", func() bool {
				saved, err = h.srv.DB.GetDraft(ctx, d.ID)
				return err == nil && saved.ServerCopy().Bound()
			})

			tc.change(t, h, saved)
			if uids := memUIDs(t, h.mem, tc.other); !slices.Contains(uids, saved.ServerUID) {
				t.Fatalf("UIDs of %s = %v; the test needs UID %d there", tc.other, uids, saved.ServerUID)
			}
			if tc.discard {
				err = h.c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d.ID})
			} else {
				content := d.Content
				content.IdentityID = ids[0].ID
				_, err = h.c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: b.ID, Content: content})
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.gone != "" {
				h.waitServer(tc.gone, "the copy deleted where it was saved", func(raws [][]byte) bool { return len(raws) == 0 })
			}
			h.waitReplayed()
			raws := memMessages(t, h.mem, tc.other)
			if !slices.ContainsFunc(raws, func(raw []byte) bool { return bytes.Contains(raw, []byte("Subject: Keep me")) }) {
				t.Errorf("%s holds %d messages, without the unrelated one", tc.other, len(raws))
			}
		})
	}
}

// memUIDs lists the UIDs of a mailbox on the test server.
func memUIDs(t *testing.T, mem *imapxtest.Mem, mailbox string) []uint32 {
	t.Helper()
	s, err := imapx.Open(t.Context(), mem.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Select(t.Context(), mailbox); err != nil {
		t.Fatal(err)
	}
	uids, err := s.UIDs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return uids
}
