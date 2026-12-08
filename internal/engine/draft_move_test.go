package engine_test

import (
	"errors"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestDraftMoveControlsAndRetry(t *testing.T) {
	srv := rpctest.Start(t)
	c, _ := srv.DialAs(t, api.Caller{Kind: api.CallerKindSession, Login: "fixture"})
	ctx := t.Context()
	create := func(email string, readOnly bool) *api.Account {
		t.Helper()
		p := createParams(email)
		p.ReadOnly = &readOnly
		a, err := c.Account().Create(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	source := create("source@mailtest.test", false)
	target := create("target@mailtest.test", false)
	reader := create("reader@mailtest.test", true)
	identity := func(account int64) int64 {
		t.Helper()
		ids, err := c.Identity().List(ctx, &api.IdentityListParams{AccountID: &account})
		if err != nil || len(ids) != 1 {
			t.Fatalf("identities for %d: %v, %v", account, ids, err)
		}
		return ids[0].ID
	}
	d, err := c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &source.ID,
		To: []api.Address{{Address: "recipient@mailtest.test"}}})
	if err != nil {
		t.Fatal(err)
	}
	expect := func(err error, code api.ErrorCode) {
		t.Helper()
		var rpc *api.Error
		if !errors.As(err, &rpc) || rpc.Code != code {
			t.Fatalf("got %v, want %s", err, code)
		}
	}
	content := d.Content
	content.Subject = "Pending edits"
	content.HTML = "<p>Text and edited signature</p>"
	p := &api.DraftMoveParams{ID: d.ID, AccountID: target.ID, Content: content}
	_, err = c.Draft().Move(ctx, p)
	expect(err, api.CodeInvalidParams)
	p.AccountID, p.Content.IdentityID = reader.ID, identity(reader.ID)
	_, err = c.Draft().Move(ctx, p)
	expect(err, api.CodeConflict)
	p.AccountID, p.Content.IdentityID = target.ID, identity(target.ID)
	row, err := c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Draft().Move(ctx, p)
	expect(err, api.CodeConflict)
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		if err := tx.MoveOutbox(ctx, row.ID, "queued", "sending"); err != nil {
			return err
		}
		return tx.FailOutbox(ctx, row.ID, "fixture refused")
	}); err != nil {
		t.Fatal(err)
	}
	moved, err := c.Draft().Move(ctx, p)
	if err != nil || moved.ID == d.ID || moved.AccountID != target.ID || moved.Content.HTML != content.HTML {
		t.Fatalf("moved draft: %+v, %v", moved, err)
	}
	items, err := c.Outbox().List(ctx, &api.OutboxListParams{})
	if err != nil || len(items) != 0 {
		t.Fatalf("failed original send stayed in the outbox: %v, %v", items, err)
	}
	_, err = c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	expect(err, api.CodeNotFound)
	// A stale fresh URL can still ask for untouched-window cleanup.
	if err := c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: moved.ID, IfUntouched: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if kept, err := c.Draft().Get(ctx, &api.DraftGetParams{ID: moved.ID}); err != nil || kept.Content.HTML != content.HTML {
		t.Fatalf("untouched-window cleanup changed the moved draft: %+v, %v", kept, err)
	}
	edit := moved.Content
	edit.Subject = "Edited after moving"
	if _, err := c.Draft().Update(ctx, &api.DraftUpdateParams{ID: moved.ID, Content: edit}); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	reconnected, _ := srv.DialAs(t, api.Caller{Kind: api.CallerKindSession, Login: "fixture"})
	retry, err := reconnected.Draft().Move(ctx, p)
	if err != nil || retry.ID != moved.ID || retry.Content.Subject != edit.Subject {
		t.Fatalf("retried draft: %+v, %v", retry, err)
	}
	p.AccountID = source.ID
	_, err = reconnected.Draft().Move(ctx, p)
	expect(err, api.CodeNotFound)
}

func TestUntouchedDraftCleanupKeepsEdits(t *testing.T) {
	c := rpctest.Start(t).Dial(t)
	ctx := t.Context()
	if _, err := c.Account().Create(ctx, createParams("source@mailtest.test")); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []bool{false, true} {
		d, err := c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew})
		if err != nil || d.Disposable == nil || !*d.Disposable {
			t.Fatalf("new draft: %+v, %v", d, err)
		}
		if edit {
			content := d.Content
			content.Subject = "Saved"
			if _, err := c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d.ID, IfUntouched: ptr(true)}); err != nil {
			t.Fatal(err)
		}
		got, err := c.Draft().Get(ctx, &api.DraftGetParams{ID: d.ID})
		if edit {
			if err != nil || got.Content.Subject != "Saved" {
				t.Fatalf("cleanup lost a saved draft: %+v, %v", got, err)
			}
		} else if !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("untouched draft was not removed: %v", err)
		}
	}
}
