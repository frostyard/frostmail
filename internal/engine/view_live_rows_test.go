package engine_test

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func TestViewPublishesConversationUnreadChanges(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ids := conversation(t, srv, c)
	ctx := t.Context()
	sums, err := c.Message().Summaries(ctx, &api.MessageSummariesParams{IDs: ids})
	if err != nil || len(sums) != len(ids) {
		t.Fatalf("fixture summaries: %v, %v", sums, err)
	}
	q := api.ViewQuery{Role: ptr(api.MailboxRoleInbox), Threads: ptr(true)}
	v, err := c.View().Open(ctx, &api.ViewOpenParams{Query: q})
	if err != nil || v.Count != 2 {
		t.Fatalf("open: %v, %v", v, err)
	}
	rows, err := c.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, Start: 1, End: 2, Live: ptr(true)})
	if err != nil || len(rows) != 1 || rows[0].ID != ids[1] || rows[0].ThreadUnread == nil || *rows[0].ThreadUnread != 2 {
		t.Fatalf("initial thread: %v, %v", rows, err)
	}
	if rows[0].ViewIndex == nil || *rows[0].ViewIndex != 1 {
		t.Fatal("missing live snapshot index")
	}
	change := func(id int64, changes store.FlagChange, count int64, flag bool) {
		t.Helper()
		if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
			touched, err := tx.ChangeFlags(ctx, []int64{id}, changes)
			if err != nil {
				return err
			}
			return tx.Emit(ctx, api.MessageChanged{AccountID: sums[0].AccountID, IDs: touched})
		}); err != nil {
			t.Fatal(err)
		}
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		for {
			select {
			case env := <-c.Notifications():
				event, err := api.DecodeEvent(env.Event, env.Data)
				d, ok := event.(api.ViewDelta)
				if err != nil || !ok || d.ID != v.ID {
					continue
				}
				if d.Count != 2 || len(d.Ops) != 0 || len(d.Rows) != 1 {
					t.Fatalf("wanted a row-only update: %+v", d)
				}
				r := d.Rows[0]
				if r.ID != ids[1] || !r.Flags.Seen || r.Flags.Flagged != flag || r.ThreadUnread == nil || *r.ThreadUnread != count {
					t.Fatalf("updated representative: %+v, want unread %d and flagged %t", r, count, flag)
				}
				return
			case <-timer.C:
				t.Fatalf("no view update for changed message %d (wanted unread %d)", id, count)
			}
		}
	}
	change(ids[1], store.FlagChange{Seen: ptr(true)}, 1, false)
	change(ids[1], store.FlagChange{Color: ptr(4)}, 1, true)
	// Reading the older matching message clears the row even though the
	// archive copy is still unread, and without another range request.
	change(ids[0], store.FlagChange{Seen: ptr(true)}, 0, true)
	totals, err := c.View().Count(ctx, &api.ViewCountParams{Queries: []api.ViewQuery{q}})
	// The other inbox conversation contributes the only remaining unread message.
	if err != nil || len(totals) != 1 || totals[0].Unread != 1 {
		t.Fatalf("inbox unread after reading the conversation: %v, %v", totals, err)
	}
	// Hold back the expunge's notification: the old index snapshot can
	// be read while the message itself is already gone from storage.
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE id = ?`, ids[2])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rows, err = c.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, Start: 0, End: 2, Live: ptr(true)})
	if err != nil || len(rows) != 1 || rows[0].ID != ids[1] || rows[0].ViewIndex == nil || *rows[0].ViewIndex != 1 {
		t.Fatalf("a short live range must keep the survivor's old index: %+v, %v", rows, err)
	}
}

func TestViewDeltaDistinguishesExpungeFromMove(t *testing.T) {
	for _, name := range []string{"expunge", "expunge_during_recompute", "move"} {
		t.Run(name, func(t *testing.T) {
			var hold atomic.Bool
			atQuery, resume := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(resume) })
			defer release()
			// A view with Conditions consults the store clock while building
			// its SQL, after the manager drained its event batch. The rest of
			// fixture setup and the event that starts the pass use it unarmed.
			srv := rpctest.StartWith(t, rpctest.Options{Now: func() time.Time {
				if hold.CompareAndSwap(true, false) {
					close(atQuery)
					<-resume
				}
				return time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
			}})
			c := srv.Dial(t)
			ids := conversation(t, srv, c)
			ctx := t.Context()
			sums, err := c.Message().Summaries(ctx, &api.MessageSummariesParams{IDs: ids})
			if err != nil || len(sums) != 4 || len(sums[3].MailboxIDs) != 1 {
				t.Fatalf("fixture summaries: %v, %v", sums, err)
			}
			account, target := sums[0].AccountID, ids[2]
			q := api.ViewQuery{Role: ptr(api.MailboxRoleInbox), Threads: ptr(true), Conditions: &api.Conditions{Match: api.ConditionMatchAll}}
			v, err := c.View().Open(ctx, &api.ViewOpenParams{Query: q})
			if err != nil || v.Count != 2 {
				t.Fatalf("open: %v, %v", v, err)
			}
			rows, err := c.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, End: 2, Live: ptr(true)})
			if err != nil || len(rows) != 2 || rows[0].ID != target {
				t.Fatalf("initial rows: %v, %v", rows, err)
			}
			if name == "expunge_during_recompute" {
				if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
					touched, err := tx.ChangeFlags(ctx, ids[1:2], store.FlagChange{Color: ptr(3)})
					if err != nil {
						return err
					}
					if err := tx.Emit(ctx, api.MessageChanged{AccountID: account, IDs: touched}); err != nil {
						return err
					}
					hold.Store(true)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				select {
				case <-atQuery:
				case <-time.After(5 * time.Second):
					t.Fatal("recompute did not reach its view query")
				}
			}
			if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
				if name == "move" {
					if _, err := tx.ExecContext(ctx, `UPDATE message_mailbox SET mailbox_id = ?, uid = 2 WHERE message_id = ?`, sums[3].MailboxIDs[0], target); err != nil {
						return err
					}
					return tx.Emit(ctx, api.MessageChanged{AccountID: account, IDs: []int64{target}})
				}
				if _, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE id = ?`, target); err != nil {
					return err
				}
				return tx.Emit(ctx, api.MessageRemoved{AccountID: account, IDs: []int64{target}})
			}); err != nil {
				t.Fatal(err)
			}
			release()
			wantOps := []api.ViewOp{{Op: api.ViewOpKindRemove, At: 0, Count: 1}}
			var wantExpunged []int64
			if name != "move" {
				wantExpunged = []int64{target}
			}
			timeout := time.After(5 * time.Second)
			for {
				select {
				case env := <-c.Notifications():
					ev, err := api.DecodeEvent(env.Event, env.Data)
					d, ok := ev.(api.ViewDelta)
					if err != nil || !ok || d.ID != v.ID || len(d.Ops) == 0 {
						continue
					}
					if d.Count != 1 || !slices.Equal(d.Ops, wantOps) || !slices.Equal(d.Expunged, wantExpunged) {
						t.Fatalf("structural delta: count %d, ops %v, expunged %v; want count 1, ops %v, expunged %v", d.Count, d.Ops, d.Expunged, wantOps, wantExpunged)
					}
					return
				case <-timeout:
					t.Fatal("no structural view delta")
				}
			}
		})
	}
}

func TestViewDeltaIdentifiesOnlyArrivingRepresentatives(t *testing.T) {
	for _, name := range []string{"arrival", "moved_in", "copy", "known_copy", "moved_out_with_arrival"} {
		t.Run(name, func(t *testing.T) {
			srv := rpctest.Start(t)
			c := srv.Dial(t)
			ctx := t.Context()
			ids := conversation(t, srv, c)
			sums, err := c.Message().Summaries(ctx, &api.MessageSummariesParams{IDs: ids})
			if err != nil || len(sums) != 4 {
				t.Fatalf("fixture: %v, %v", sums, err)
			}
			inbox, archive := sums[0].MailboxIDs[0], sums[3].MailboxIDs[0]
			account, old := sums[1].AccountID, ids[1]
			v, err := c.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{Role: ptr(api.MailboxRoleInbox), Threads: ptr(true), Unread: ptr(true)}})
			if err != nil || v.Count != 2 {
				t.Fatalf("open: %v, %v", v, err)
			}
			var reply int64
			if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
				// The opened representative has been read, but the Unread view
				// still keeps it. That must not prevent arrival classification.
				if _, err := tx.ChangeFlags(ctx, []int64{old}, store.FlagChange{Seen: ptr(true)}); err != nil {
					return err
				}
				if name == "moved_in" {
					reply = ids[3]
					if _, err := tx.ExecContext(ctx, `UPDATE message_mailbox SET mailbox_id = ?, uid = 4 WHERE message_id = ?`, inbox, reply); err != nil {
						return err
					}
					return tx.Emit(ctx, api.MessageChanged{AccountID: account, IDs: []int64{old, reply}})
				}
				if name == "moved_out_with_arrival" {
					if _, err := tx.ExecContext(ctx, `UPDATE message_mailbox SET mailbox_id = ?, uid = 2 WHERE message_id = ?`, archive, old); err != nil {
						return err
					}
				}
				msgid := "reply@x"
				if name == "known_copy" {
					msgid = "d@x"
				}
				when := time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)
				newIDs, err := tx.InsertHeaders(ctx, account, inbox, []store.MessageHeader{
					{UID: 4, InternalDate: when, Date: when, MessageID: msgid, InReplyTo: "a@x", Subject: "Re: Plan"},
				})
				if err != nil {
					return err
				}
				reply = newIDs[0]
				if _, err := tx.AssignThreads(ctx, account, newIDs); err != nil {
					return err
				}
				change := api.MessageChanged{AccountID: account, IDs: []int64{old, reply}}
				if name != "copy" {
					change.Arrived = newIDs
				}
				return tx.Emit(ctx, change)
			}); err != nil {
				t.Fatal(err)
			}
			var want []api.ViewArrival
			if name == "arrival" {
				want = []api.ViewArrival{{PreviousID: old, ID: reply, Index: 0}}
			}
			timeout := time.After(5 * time.Second)
			for {
				select {
				case env := <-c.Notifications():
					ev, err := api.DecodeEvent(env.Event, env.Data)
					d, ok := ev.(api.ViewDelta)
					if err != nil || !ok || d.ID != v.ID || len(d.Ops) == 0 {
						continue
					}
					if !slices.Equal(d.Arrivals, want) {
						t.Fatalf("view arrivals = %v, want %v", d.Arrivals, want)
					}
					rows, err := c.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, End: 2})
					if err != nil || len(rows) != 2 || rows[0].ID != reply {
						t.Fatalf("the changed conversation should lead with %d: %v, %v", reply, rows, err)
					}
					return
				case <-timeout:
					t.Fatal("no structural view delta")
				}
			}
		})
	}
}
