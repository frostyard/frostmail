package engine_test

import (
	"errors"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestDraftCopyInOutboxCannotBeOpenedForEditing(t *testing.T) {
	srv := rpctest.Start(t)
	ctx := t.Context()
	c := srv.Dial(t)
	a, err := c.Account().Create(ctx, createParams("me@mailtest.test"))
	if err != nil {
		t.Fatal(err)
	}
	draft, err := c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &a.ID,
		To: []api.Address{{Address: "ann@mailtest.test"}}})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := srv.DB.GetDraft(ctx, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	var copyID, threadID int64
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		mbs, err := tx.ReplaceMailboxes(ctx, a.ID, []store.ServerMailbox{
			{Path: "Drafts", Role: api.MailboxRoleDrafts, Selectable: true},
		})
		if err != nil {
			return err
		}
		// A role-only draft copy is enough. Its Message-ID is the same
		// as both the local draft and the built outgoing message.
		ids, err := tx.InsertHeaders(ctx, a.ID, mbs[0].ID, []store.MessageHeader{{
			UID: 1, Subject: "Saturday", MessageID: stored.MessageID, InternalDate: time.Now(),
		}})
		if err != nil {
			return err
		}
		threads, err := tx.AssignThreads(ctx, a.ID, ids)
		if err != nil {
			return err
		}
		copyID, threadID = ids[0], threads[0]
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	check := func(state string, editable bool) {
		t.Helper()
		// Use the same two RPC paths the reader uses: thread summaries for
		// the offer, and draft.open to recheck at the time of the click.
		rows, err := c.Thread().Messages(ctx, &api.ThreadMessagesParams{ID: threadID})
		if err != nil || len(rows) != 1 || rows[0].ID != copyID || !rows[0].Flags.Draft {
			t.Fatalf("%s: wrong draft copy: %+v, %v", state, rows, err)
		}
		if got := rows[0].EditableDraft != nil && *rows[0].EditableDraft; got != editable {
			t.Errorf("%s: editableDraft = %v, want %v", state, got, editable)
		}
		opened, err := c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: copyID})
		if editable {
			if err != nil || opened.ID != draft.ID {
				t.Errorf("%s: open = %+v, %v; want existing draft %d", state, opened, err, draft.ID)
			}
		} else if !errors.Is(err, api.ErrConflict) {
			t.Errorf("%s: open = %+v, %v; want an outbox conflict", state, opened, err)
		}
	}
	check("saved", true)
	at := time.Now().Add(time.Hour)
	queued, err := c.Draft().Send(ctx, &api.DraftSendParams{ID: draft.ID, SendAt: &at})
	if err != nil || !queued.Scheduled || queued.State != api.OutboxStateQueued {
		t.Fatalf("queue scheduled send: %+v, %v", queued, err)
	}
	check("Send Later", false)
	if d, err := c.Outbox().Cancel(ctx, &api.OutboxCancelParams{ID: queued.ID}); err != nil || d.ID != draft.ID {
		t.Fatalf("cancel scheduled send: %+v, %v", d, err)
	}
	check("cancelled", true)

	queued, err = c.Draft().Send(ctx, &api.DraftSendParams{ID: draft.ID})
	if err != nil || queued.Scheduled || queued.State != api.OutboxStateQueued {
		t.Fatalf("queue immediate send: %+v, %v", queued, err)
	}
	check("undo delay", false)
	move := func(from, to string, deleteDraft bool) {
		t.Helper()
		if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
			if err := tx.MoveOutbox(ctx, queued.ID, from, to); err != nil || !deleteDraft {
				return err
			}
			_, err := tx.DeleteDraft(ctx, draft.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	move("queued", "sending", false)
	check("sending", false)
	// Acceptance removes the local draft, but the server copy can linger
	// until the next sync. It must not be adopted as a new draft.
	move("sending", "accepted", true)
	check("accepted", false)
	move("accepted", "sent", false)
	check("sent with lingering copy", false)
}
