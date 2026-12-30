package engine_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestCopyDraftToAccountOffline(t *testing.T) {
	srv, c, old, dest := draftSwitchFixture(t)
	ctx := t.Context()
	// Neither account has a sync actor. SMTP SIZE is also too small to send
	// this message; that limit does not prevent switching accounts.
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE accounts SET smtp_max_size = 1 WHERE id = ?`, dest.AccountID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	alias, err := c.Identity().Create(ctx, &api.IdentityCreateParams{AccountID: old.AccountID, Email: "alias@mailtest.test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Identity().Update(ctx, &api.IdentityUpdateParams{ID: alias.ID, SignatureHTML: new("<p>Alias</p>")}); err != nil {
		t.Fatal(err)
	}
	const body = "<p>Keep all the words.</p>"
	const sep = "<p><br></p>"
	const before, after = body + sep + "<p>Personal</p>", body + sep + "<p>Work</p>"
	for _, test := range []struct {
		name, html, want string
		identityID       int64
	}{
		{"unedited signature", before, after, old.Content.IdentityID},
		{"address changed within the account", before, after, alias.ID},
		{"edited signature", body + sep + "<p>Personal, edited</p>", body + sep + "<p>Personal, edited</p>", old.Content.IdentityID},
		{"formatted signature", body + sep + "<p><strong>Personal</strong></p>", body + sep + "<p><strong>Personal</strong></p>", old.Content.IdentityID},
		{"removed signature", body, body, old.Content.IdentityID},
	} {
		t.Run(test.name, func(t *testing.T) {
			content := old.Content
			content.HTML, content.IdentityID = test.html, test.identityID
			old, err := c.Draft().Update(ctx, &api.DraftUpdateParams{ID: old.ID, Content: content})
			if err != nil {
				t.Fatal(err)
			}
			copy, err := c.Draft().CopyToAccount(ctx, &api.DraftCopyToAccountParams{ID: old.ID, UpdatedAt: old.UpdatedAt, IdentityID: dest.ID})
			if err != nil {
				t.Fatal(err)
			}
			content.HTML, content.IdentityID = test.want, dest.ID
			if copy.ID == old.ID || copy.AccountID != dest.AccountID || copy.Kind != api.DraftKindNew || !reflect.DeepEqual(copy.Content, content) {
				t.Fatalf("copy = %+v, want new draft with %+v", copy, content)
			}
			src, err := srv.DB.GetDraft(ctx, old.ID)
			if err != nil {
				t.Fatal(err)
			}
			saved, err := srv.DB.GetDraft(ctx, copy.ID)
			if err != nil {
				t.Fatal(err)
			}
			if src.Content.HTML != test.html || src.MessageID == saved.MessageID || len(src.Attachments) != 1 || len(saved.Attachments) != 1 {
				t.Fatalf("source = %+v, clone = %+v", src, saved)
			}
			a, b := src.Attachments[0], saved.Attachments[0]
			if a.ID == b.ID || a.BlobID == "" {
				t.Fatalf("attachment IDs: %+v / %+v", a, b)
			}
			a.ID = b.ID
			if a != b {
				t.Fatalf("attachment did not reuse its blob and metadata: %+v / %+v", a, b)
			}
			if !saved.UpdatedAt.After(saved.CreatedAt) || !saved.SavedAt.IsZero() {
				t.Fatalf("new draft is not marked for its first save: %+v", saved)
			}
			rows, err := c.Draft().Unsaved(ctx, &api.DraftUnsavedParams{AccountID: &dest.AccountID})
			if err != nil || len(rows) != 1 || rows[0].ID != copy.ID {
				t.Fatalf("destination drafts while offline = %+v, %v", rows, err)
			}
			if err := c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: copy.ID}); err != nil {
				t.Fatal(err)
			}
		})
	}
	out, err := c.Outbox().List(ctx, &api.OutboxListParams{})
	if err != nil || len(out) != 0 {
		t.Fatalf("outbox after the account switches = %+v, %v", out, err)
	}
}

func TestCopyDraftToAccountEditorSignatures(t *testing.T) {
	// composeEditor.test.ts uses the settings and compose editor implementations
	// to verify that Saved is what the editor actually writes.
	data, err := os.ReadFile("testdata/draft-switch-signatures.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Stored, Edit, Saved string
	}
	if err := json.Unmarshal(data, &cases, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	for _, test := range cases {
		t.Run(test.Name, func(t *testing.T) {
			_, c, old, dest := draftSwitchFixture(t)
			ctx := t.Context()
			if _, err := c.Identity().Update(ctx, &api.IdentityUpdateParams{ID: old.Content.IdentityID, SignatureHTML: &test.Stored}); err != nil {
				t.Fatal(err)
			}
			content := old.Content
			content.HTML = test.Saved
			old, err := c.Draft().Update(ctx, &api.DraftUpdateParams{ID: old.ID, Content: content})
			if err != nil {
				t.Fatal(err)
			}
			copy, err := c.Draft().CopyToAccount(ctx, &api.DraftCopyToAccountParams{ID: old.ID, UpdatedAt: old.UpdatedAt, IdentityID: dest.ID})
			if err != nil {
				t.Fatal(err)
			}
			want := "<p>Keep all the words.</p><p><br></p><p>Work</p>"
			if test.Edit != "" {
				want = test.Saved
			}
			if copy.Content.HTML != want {
				t.Errorf("copied HTML = %q, want %q", copy.Content.HTML, want)
			}
		})
	}
}

func TestCopyDraftToAccountRollback(t *testing.T) {
	srv, c, old, dest := draftSwitchFixture(t)
	ctx := t.Context()
	// Abort the last write, after the draft and attachment were inserted.
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TRIGGER refuse_draft_switch BEFORE INSERT ON changes
		 WHEN NEW.event = 'draft.changed' BEGIN SELECT RAISE(ABORT, 'test refused change'); END`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p := api.DraftCopyToAccountParams{ID: old.ID, UpdatedAt: old.UpdatedAt, IdentityID: dest.ID}
	if _, err := c.Draft().CopyToAccount(ctx, &p); err == nil {
		t.Fatal("copy unexpectedly committed")
	}
	rows, err := c.Draft().List(ctx, &api.DraftListParams{})
	if err != nil || len(rows) != 1 || !reflect.DeepEqual(rows[0], *old) {
		t.Fatalf("failed switch changed drafts: %+v, %v", rows, err)
	}
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `DROP TRIGGER refuse_draft_switch`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Draft().CopyToAccount(ctx, &p); err != nil {
		t.Fatalf("unchanged request should work after the write is restored: %v", err)
	}
}

func TestCopyDraftToAccountGuards(t *testing.T) {
	for _, guard := range []string{"reopened reply", "forward kind", "read-only", "stale version", "queued send", "failed send"} {
		t.Run(guard, func(t *testing.T) {
			srv, c, old, dest := draftSwitchFixture(t)
			ctx := t.Context()
			switch guard {
			case "reopened reply":
				raw, err := srv.Blobs.Put(ctx, strings.NewReader("From: personal@mailtest.test\r\nSubject: Re: Plans\r\n\r\nKeep me."))
				if err != nil {
					t.Fatal(err)
				}
				var id int64
				if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
					mbs, err := tx.ReplaceMailboxes(ctx, old.AccountID, []store.ServerMailbox{{Path: "Drafts", Role: api.MailboxRoleDrafts, Selectable: true}})
					if err != nil {
						return err
					}
					ids, err := tx.InsertHeaders(ctx, old.AccountID, mbs[0].ID, []store.MessageHeader{{UID: 1,
						MessageID: "server-reply@mailtest.test", InReplyTo: "parent@mailtest.test", Flags: store.Flags{Draft: true},
						From: store.Address{Addr: "personal@mailtest.test"}, InternalDate: time.Now()}})
					if err != nil {
						return err
					}
					id = ids[0]
					return tx.SetBody(ctx, id, raw)
				}); err != nil {
					t.Fatal(err)
				}
				old, err = c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: id})
				if err != nil || old.Kind != api.DraftKindNew || old.InReplyTo == nil || *old.InReplyTo != "parent@mailtest.test" {
					t.Fatalf("not a reopened reply with new kind: %+v, %v", old, err)
				}
			case "forward kind", "read-only":
				if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
					if guard == "forward kind" {
						_, err := tx.ExecContext(ctx, `UPDATE drafts SET kind = 'forward' WHERE id = ?`, old.ID)
						return err
					}
					_, err := tx.ExecContext(ctx, `UPDATE accounts SET read_only = 1 WHERE id = ?`, dest.AccountID)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			case "stale version":
				old.UpdatedAt = old.UpdatedAt.Add(-time.Second)
			case "queued send", "failed send":
				out, err := c.Draft().Send(ctx, &api.DraftSendParams{ID: old.ID})
				if err != nil {
					t.Fatal(err)
				}
				if guard == "failed send" {
					if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
						return tx.MoveOutbox(ctx, out.ID, "queued", "failed")
					}); err != nil {
						t.Fatal(err)
					}
				}
			}
			_, err := c.Draft().CopyToAccount(ctx, &api.DraftCopyToAccountParams{ID: old.ID, UpdatedAt: old.UpdatedAt, IdentityID: dest.ID})
			wantRPCCode(t, err, api.CodeConflict)
			rows, err := c.Draft().List(ctx, &api.DraftListParams{AccountID: &dest.AccountID})
			if err != nil || len(rows) != 0 {
				t.Fatalf("refusal created a destination draft: %+v, %v", rows, err)
			}
		})
	}
}

func TestDiscardAfterCopyKeepsTheOrdinaryServerProof(t *testing.T) {
	srv, c, old, dest := draftSwitchFixture(t)
	ctx := t.Context()
	src, err := srv.DB.GetDraft(ctx, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		return tx.SetDraftServerCopyDetails(ctx, src.ID, "Drafts", 7, "old-copy-tag", src.UpdatedAt)
	}); err != nil {
		t.Fatal(err)
	}
	copy, err := c.Draft().CopyToAccount(ctx, &api.DraftCopyToAccountParams{ID: old.ID, UpdatedAt: old.UpdatedAt, IdentityID: dest.ID})
	if err != nil {
		t.Fatal(err)
	}
	ops, err := srv.DB.QueuedOps(ctx, src.AccountID, "delete")
	if err != nil || len(ops) != 0 {
		t.Fatalf("copy queued a deletion before confirmation: %+v, %v", ops, err)
	}
	if err := c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: old.ID, IfUnchanged: &old.UpdatedAt}); err != nil {
		t.Fatal(err)
	}
	ops, err = srv.DB.QueuedOps(ctx, src.AccountID, "delete")
	if err != nil || len(ops) != 1 {
		t.Fatalf("discard queued %+v, %v; want one ordinary delete", ops, err)
	}
	var proof struct {
		Path      string `json:"path"`
		UID       uint32 `json:"uid"`
		MessageID string `json:"messageId"`
		Tag       string `json:"tag"`
	}
	if err := json.Unmarshal(ops[0].Payload, &proof); err != nil {
		t.Fatal(err)
	}
	if proof.Path != "Drafts" || proof.UID != 7 || proof.MessageID != src.MessageID || proof.Tag != "old-copy-tag" {
		t.Fatalf("copy proof = %+v, want the old server copy's exact path, UID, Message-ID and tag", proof)
	}
	stored, err := srv.DB.GetDraft(ctx, copy.ID)
	if err != nil || len(stored.Attachments) != 1 || stored.Attachments[0].BlobID != src.Attachments[0].BlobID {
		t.Fatalf("copy lost its attachment after source discard: %+v, %v", stored, err)
	}
}

func TestDiscardAfterCopyRejectsInterveningSend(t *testing.T) {
	_, c, old, dest := draftSwitchFixture(t)
	ctx := t.Context()
	copy, err := c.Draft().CopyToAccount(ctx, &api.DraftCopyToAccountParams{ID: old.ID, UpdatedAt: old.UpdatedAt, IdentityID: dest.ID})
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Draft().Send(ctx, &api.DraftSendParams{ID: old.ID})
	if err != nil {
		t.Fatal(err)
	}
	p := api.DraftDeleteParams{ID: old.ID, IfUnchanged: &old.UpdatedAt}
	wantRPCCode(t, c.Draft().Delete(ctx, &p), api.CodeConflict)
	rows, err := c.Draft().List(ctx, &api.DraftListParams{})
	if err != nil || len(rows) != 2 {
		t.Fatalf("guarded discard changed the drafts: %+v, %v", rows, err)
	}
	// Undo removes the row; there is no durable send history in that case.
	if _, err := c.Outbox().Cancel(ctx, &api.OutboxCancelParams{ID: out.ID}); err != nil {
		t.Fatal(err)
	}
	if err := c.Draft().Delete(ctx, &p); err != nil {
		t.Fatal(err)
	}
	rows, err = c.Draft().List(ctx, &api.DraftListParams{})
	if err != nil || len(rows) != 1 || rows[0].ID != copy.ID {
		t.Fatalf("after discard: %+v, %v; want only the copy", rows, err)
	}
}

func draftSwitchFixture(t *testing.T) (*rpctest.Server, *api.Client, *api.Draft, store.Identity) {
	t.Helper()
	srv := rpctest.Start(t)
	c, ctx := srv.Dial(t), t.Context()
	var ids []store.Identity
	for _, name := range []string{"Personal", "Work"} {
		acct, err := c.Account().Create(ctx, createParams(strings.ToLower(name)+"@mailtest.test"))
		if err != nil {
			t.Fatal(err)
		}
		ident, err := srv.DB.DefaultIdentity(ctx, acct.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Identity().Update(ctx, &api.IdentityUpdateParams{ID: ident.ID, SignatureHTML: new(fmt.Sprintf("<p>%s</p>", name))}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, ident)
	}
	old, err := c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &ids[0].AccountID})
	if err != nil {
		t.Fatal(err)
	}
	content := old.Content
	content.Subject = "Plans"
	content.To = []api.Address{{Address: "to@mailtest.test"}}
	content.Cc = []api.Address{{Address: "cc@mailtest.test"}}
	content.Bcc = []api.Address{{Address: "bcc@mailtest.test"}}
	if _, err := c.Draft().Update(ctx, &api.DraftUpdateParams{ID: old.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "plans.txt")
	if err := os.WriteFile(file, []byte("Saturday"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Draft().Attach(ctx, &api.DraftAttachParams{ID: old.ID, Path: file}); err != nil {
		t.Fatal(err)
	}
	old, err = c.Draft().Get(ctx, &api.DraftGetParams{ID: old.ID})
	if err != nil {
		t.Fatal(err)
	}
	return srv, c, old, ids[1]
}

func wantRPCCode(t *testing.T, err error, code api.ErrorCode) {
	t.Helper()
	var e *api.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("error = %v; want %s", err, code)
	}
}
