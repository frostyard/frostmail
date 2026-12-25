package engine_test

import (
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestDraftCopyEditabilityAndFailedSendRetry(t *testing.T) {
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
		// Use the same summaries as the reader and the activation check.
		rows, err := c.Thread().Messages(ctx, &api.ThreadMessagesParams{ID: threadID})
		if err != nil || len(rows) != 1 || rows[0].ID != copyID || !rows[0].Flags.Draft {
			t.Fatalf("%s: wrong draft copy: %+v, %v", state, rows, err)
		}
		if got := rows[0].EditableDraft; got == nil || *got != editable {
			t.Errorf("%s: editableDraft = %v, want explicit %v", state, got, editable)
		}
		if got := rows[0].DraftMessageID; got == nil || *got != stored.MessageID {
			t.Errorf("%s: wrong stable draft identity: %v", state, got)
		}
		sums, err := c.Message().Summaries(ctx, &api.MessageSummariesParams{IDs: []int64{copyID}})
		if err != nil || len(sums) != 1 || sums[0].EditableDraft == nil || *sums[0].EditableDraft != editable {
			t.Errorf("%s: activation summaries = %+v, %v; want editability %v", state, sums, err, editable)
		}
	}
	open := func() {
		t.Helper()
		opened, err := c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: copyID})
		if err != nil || opened.ID != draft.ID {
			t.Fatalf("open = %+v, %v; want existing draft %d", opened, err, draft.ID)
		}
	}
	check("saved", true)
	open()
	at := time.Now().Add(time.Hour)
	queued, err := c.Draft().Send(ctx, &api.DraftSendParams{ID: draft.ID, SendAt: &at})
	if err != nil || !queued.Scheduled || queued.State != api.OutboxStateQueued {
		t.Fatalf("queue scheduled send: %+v, %v", queued, err)
	}
	check("Send Later", false)
	open() // the desktop gates the action; the daemon RPC is unchanged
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
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		return tx.FailOutbox(ctx, queued.ID, "test refusal")
	}); err != nil {
		t.Fatal(err)
	}
	check("failed", true)
	open()
	retried, err := c.Draft().Send(ctx, &api.DraftSendParams{ID: draft.ID})
	if err != nil || retried.ID == queued.ID || retried.State != api.OutboxStateQueued {
		t.Fatalf("send after reopening failed copy: %+v, %v", retried, err)
	}
	queued = retried
	check("queued after failure", false)
	move("queued", "sending", false)
	// Acceptance removes the local draft, but the server copy can linger
	// until the next sync. It must not be adopted as a new draft.
	move("sending", "accepted", true)
	check("accepted", false)
	move("accepted", "sent", false)
	check("sent with lingering copy", false)
}
