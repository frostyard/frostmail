package store

import (
	"errors"
	"testing"
	"time"
)

// TestMoveDraft: MoveDraft sets the account, the content and the
// Message-ID, clears the server copy and moves updated_at forward, even on
// a clock that has not moved.
func TestMoveDraft(t *testing.T) {
	d, acct, source := draftFixture(t)
	other := addAccount(t, d, "b@mailtest.test")
	ctx := t.Context()
	dr := createDraft(t, d, sampleDraft(acct, source))
	if err := d.Tx(ctx, func(tx *Tx) error { return tx.SetDraftServerCopy(ctx, dr.ID, 7, dr.UpdatedAt) }); err != nil {
		t.Fatal(err)
	}
	content := DraftContent{IdentityID: 3, To: []Address{{Addr: "x@y.test"}}, Subject: "Moved", HTML: "<p>m</p>"}
	var moved Draft
	err := d.Tx(ctx, func(tx *Tx) error {
		var err error
		moved, err = tx.MoveDraft(ctx, dr.ID, other, content, "new@second.test")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if moved.AccountID != other || moved.MessageID != "new@second.test" || moved.Content.Subject != "Moved" || moved.Content.IdentityID != 3 {
		t.Errorf("moved = %+v", moved)
	}
	if moved.ServerUID != 0 || !moved.SavedAt.IsZero() || !moved.UpdatedAt.After(dr.UpdatedAt) {
		t.Errorf("server copy %d saved %v, updated %v (was %v); want none and a newer update", moved.ServerUID, moved.SavedAt, moved.UpdatedAt, dr.UpdatedAt)
	}
	if moved.Kind != dr.Kind || moved.SourceID != dr.SourceID || moved.InReplyTo != dr.InReplyTo || len(moved.References) != 2 {
		t.Errorf("moved lost its reply context: %+v", moved)
	}
	if got, _ := d.DraftsToSave(ctx, other, moved.UpdatedAt.Add(time.Second)); len(got) != 1 || got[0].ID != dr.ID {
		t.Errorf("the new account's drafts to save = %+v; want the moved draft", got)
	}
	err = d.Tx(ctx, func(tx *Tx) error {
		_, err := tx.MoveDraft(ctx, 999, other, content, "x@y")
		return err
	})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("MoveDraft(999) = %v, want ErrNotFound", err)
	}
}

// TestSetSavedDraftCopyRefusesAStaleCopy: a copy built before the draft
// moved (other account, or the same account with a new Message-ID after a
// move back) or was deleted records nothing and wraps ErrNotFound, so its
// UID is never taken for the draft's copy in another mailbox.
func TestSetSavedDraftCopyRefusesAStaleCopy(t *testing.T) {
	d, acct, source := draftFixture(t)
	other := addAccount(t, d, "b@mailtest.test")
	ctx := t.Context()
	read := createDraft(t, d, sampleDraft(acct, source)) // as the actor read it
	save := func(built Draft) error {
		return d.Tx(ctx, func(tx *Tx) error { return tx.SetSavedDraftCopy(ctx, built, 9, built.UpdatedAt) })
	}
	move := func(to int64, msgid string) {
		t.Helper()
		if err := d.Tx(ctx, func(tx *Tx) error {
			_, err := tx.MoveDraft(ctx, read.ID, to, read.Content, msgid)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	if err := save(read); err != nil {
		t.Fatalf("a current copy = %v; want it recorded", err)
	}
	if got, _ := d.GetDraft(ctx, read.ID); got.ServerUID != 9 {
		t.Fatalf("server UID = %d, want 9", got.ServerUID)
	}

	move(other, "moved@b.test")
	if err := save(read); !errors.Is(err, ErrNotFound) {
		t.Errorf("a copy of a draft that moved away = %v; want ErrNotFound", err)
	}
	move(acct, "back@a.test")
	if err := save(read); !errors.Is(err, ErrNotFound) {
		t.Errorf("a copy of a draft that moved away and back = %v; want ErrNotFound", err)
	}
	if got, _ := d.GetDraft(ctx, read.ID); got.ServerUID != 0 {
		t.Errorf("server UID after stale copies = %d, want 0", got.ServerUID)
	}
	if err := d.Tx(ctx, func(tx *Tx) error { _, err := tx.DeleteDraft(ctx, read.ID); return err }); err != nil {
		t.Fatal(err)
	}
	if err := save(read); !errors.Is(err, ErrNotFound) {
		t.Errorf("a copy of a deleted draft = %v; want ErrNotFound", err)
	}
}

// TestQueueDraftOutboxRefusesAStaleDraft: a message built from a draft is
// queued only while the draft is in the message's account with its
// Message-ID, so a draft that moved after Send built it is not sent from
// the old account.
func TestQueueDraftOutboxRefusesAStaleDraft(t *testing.T) {
	d, acct, source := draftFixture(t)
	other := addAccount(t, d, "b@mailtest.test")
	ctx := t.Context()
	dr := createDraft(t, d, sampleDraft(acct, source))
	queueDraft := func(account int64, msgid string) error {
		return d.Tx(ctx, func(tx *Tx) error {
			_, err := tx.QueueDraftOutbox(ctx, OutboxItem{AccountID: account, DraftID: dr.ID, SendAt: testNow,
				BlobID: "b", MessageID: msgid, From: "a@mailtest.test", Recipients: []string{"x@y.test"}})
			return err
		})
	}
	if err := queueDraft(acct, dr.MessageID); err != nil {
		t.Fatalf("a current draft = %v; want it queued", err)
	}
	if err := d.Tx(ctx, func(tx *Tx) error {
		_, err := tx.MoveDraft(ctx, dr.ID, other, dr.Content, "moved@b.test")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		account int64
		msgid   string
	}{
		{"the old account", acct, dr.MessageID},
		{"the new account with the old Message-ID", other, dr.MessageID},
		{"the old account with the new Message-ID", acct, "moved@b.test"},
	} {
		if err := queueDraft(c.account, c.msgid); !errors.Is(err, ErrNotFound) {
			t.Errorf("a draft that moved, queued in %s = %v; want ErrNotFound", c.name, err)
		}
	}
	if err := d.Tx(ctx, func(tx *Tx) error { _, err := tx.DeleteDraft(ctx, dr.ID); return err }); err != nil {
		t.Fatal(err)
	}
	if err := queueDraft(other, "moved@b.test"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a deleted draft = %v; want ErrNotFound", err)
	}
}
