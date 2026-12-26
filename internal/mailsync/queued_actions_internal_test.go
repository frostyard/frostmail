package mailsync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/blob"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/store"
)

// actionQueue controls replay explicitly: no actor runs in the background,
// so actions can be queued while offline without waiting on a network timer.
// It uses the real store and wire IMAP client on both sides of a restart.
type actionQueue struct {
	t    *testing.T
	dir  string
	mem  *imapxtest.Mem
	db   *store.DB
	cmd  *imapx.Session
	a    *actor
	acct store.Account
	mbs  map[string]store.Mailbox
	feed *activity.Hub
}

func newActionQueue(t *testing.T) *actionQueue {
	h := &actionQueue{t: t, dir: t.TempDir(), mem: imapxtest.StartMemFull(t), mbs: map[string]store.Mailbox{}, feed: activity.New(nil)}
	t.Cleanup(func() {
		if h.cmd != nil {
			_ = h.cmd.Close()
		}
		if h.db != nil {
			_ = h.db.Close()
		}
	})
	h.open()
	ctx := t.Context()
	o := h.mem.DialOptions()
	server := store.ServerConfig{Host: o.Host, Port: o.Port, TLS: o.TLS, Username: o.Username}
	h.check(h.db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		if h.acct, err = tx.InsertAccount(ctx, store.Account{Kind: api.AccountKindIMAP, Email: "ann@x.test", Auth: api.AuthKindPassword, IMAP: server, SMTP: server}); err != nil {
			return err
		}
		boxes, err := tx.ReplaceMailboxes(ctx, h.acct.ID, []store.ServerMailbox{
			{Path: "INBOX", Selectable: true, Role: api.MailboxRoleInbox},
			{Path: "Archive", Selectable: true, Role: api.MailboxRoleArchive},
			{Path: "Trash", Selectable: true, Role: api.MailboxRoleTrash},
		})
		for _, mb := range boxes {
			h.mbs[mb.Path] = mb
		}
		return err
	}))
	h.a.acct = h.acct
	return h
}

func (h *actionQueue) open() {
	h.t.Helper()
	ctx := h.t.Context()
	var err error
	h.db, err = store.Open(ctx, filepath.Join(h.dir, "mail.db"))
	h.check(err)
	h.cmd, err = imapx.Open(ctx, h.mem.DialOptions())
	h.check(err)
	m := New(h.db, nil, blob.New(filepath.Join(h.dir, "blobs")), slog.New(slog.DiscardHandler), Config{Chunk: 2, Activity: h.feed}, func([]api.EventEnvelope) {})
	h.a = &actor{m: m, acct: h.acct, unsaved: map[int64]time.Time{}}
}

func (h *actionQueue) restart() {
	h.t.Helper()
	h.check(h.cmd.Close())
	h.check(h.db.Close())
	h.open()
}

func (h *actionQueue) check(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *actionQueue) add(box, subject, msgID, day, body string) {
	h.t.Helper()
	raw := fmt.Sprintf("From: Ann <ann@x.test>\r\nSubject: %s\r\nDate: %s Dec 2026 10:00:00 +0000\r\nMessage-ID: <%s>\r\n\r\n%s\r\n", subject, day, msgID, body)
	_, err := h.mem.User.Append(box, strings.NewReader(raw), &imap.AppendOptions{})
	h.check(err)
}

func (h *actionQueue) selectBox(box string) imapx.Selected {
	h.t.Helper()
	sel, err := h.cmd.Select(h.t.Context(), box)
	h.check(err)
	return sel
}

func (h *actionQueue) renumber(box string) {
	h.t.Helper()
	old := h.selectBox(box)
	h.check(h.mem.User.Delete(box))
	h.check(h.mem.User.Create(box, nil))
	if h.selectBox(box).UIDValidity == old.UIDValidity {
		h.t.Fatal("server fixture did not change UIDVALIDITY")
	}
}

func (h *actionQueue) pass() {
	h.t.Helper()
	ctx := h.t.Context()
	h.check(h.a.replay(ctx, h.cmd))
	for _, box := range []string{"INBOX", "Archive", "Trash"} {
		h.check(h.a.reconcile(ctx, h.cmd, h.mbs[box]))
	}
}

func (h *actionQueue) id(subject string) (id int64) {
	h.t.Helper()
	ctx := h.t.Context()
	h.check(h.db.Tx(ctx, func(tx *store.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT id FROM messages WHERE subject = ?`, subject).Scan(&id)
	}))
	return id
}

func (h *actionQueue) expect(box string, want ...string) {
	h.t.Helper()
	ctx := h.t.Context()
	h.selectBox(box)
	uids, err := h.cmd.UIDs(ctx)
	h.check(err)
	hs, err := h.cmd.FetchHeaders(ctx, uids)
	h.check(err)
	var got []string
	for _, hdr := range hs {
		s := hdr.Subject
		if hdr.Flags.Seen {
			s += "+seen"
		}
		got = append(got, s)
	}
	if !slices.Equal(got, want) {
		h.t.Errorf("%s on server = %v, want %v", box, got, want)
	}
}

// Undo can be submitted after the first queue has survived restart, or it
// can itself survive restart. The original message retains its local ID.
func TestUndoQueuedMailAcrossRestart(t *testing.T) {
	for _, where := range []string{"Archive", "Trash"} {
		for _, restartBeforeUndo := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/before-undo=%t", where, restartBeforeUndo), func(t *testing.T) {
				h := newActionQueue(t)
				h.add("INBOX", "Receipt", "receipt@x.test", "24", "receipt")
				h.pass()
				id := h.id("Receipt")
				ctx := t.Context()
				if where == "Trash" {
					h.check(h.a.m.Delete(ctx, []int64{id}))
				} else {
					h.check(h.a.m.Move(ctx, []int64{id}, 0, h.mbs[where].ID))
				}
				if restartBeforeUndo {
					h.restart()
				}
				h.check(h.a.m.Move(ctx, []int64{id}, h.mbs[where].ID, h.mbs["INBOX"].ID))
				if !restartBeforeUndo {
					h.restart()
				}
				h.pass()
				h.expect("INBOX", "Receipt")
				h.expect(where)
				if got := h.id("Receipt"); got != id {
					t.Errorf("restored message ID = %d, want %d", got, id)
				}
			})
		}
	}
}

func TestFlagsAndDeleteAfterQueuedMove(t *testing.T) {
	h := newActionQueue(t)
	h.add("INBOX", "Receipt", "receipt@x.test", "24", "receipt")
	h.pass()
	ids := []int64{h.id("Receipt")}
	ctx := t.Context()
	h.check(h.a.m.Move(ctx, ids, 0, h.mbs["Archive"].ID))
	h.check(h.a.m.SetFlags(ctx, ids, store.FlagChange{Seen: new(true)}))
	h.check(h.a.m.Delete(ctx, ids))
	h.pass()
	h.expect("INBOX")
	h.expect("Archive")
	h.expect("Trash", "Receipt+seen")
}

// Server search can return a substring hit, and Message-ID alone is not
// unique. Only a matching full tuple must be targeted after renumbering.
func TestQueuedActionsResolveExactIdentityAfterRenumber(t *testing.T) {
	for _, action := range []string{"delete", "flags", "copy", "expunge", "legacy move"} {
		t.Run(action, func(t *testing.T) {
			h := newActionQueue(t)
			box := "INBOX"
			if action == "expunge" {
				box = "Trash"
			}
			h.add(box, "Target", "same@x.test", "24", "same message")
			h.pass()
			ids := []int64{h.id("Target")}
			ctx := t.Context()
			switch action {
			case "flags":
				h.check(h.a.m.SetFlags(ctx, ids, store.FlagChange{Seen: new(true)}))
			case "copy":
				h.check(h.a.m.Copy(ctx, ids, h.mbs["Archive"].ID))
			case "legacy move":
				h.check(h.a.m.Move(ctx, ids, 0, h.mbs["Archive"].ID))
				// The on-disk shape from a release before move generation/identity.
				h.check(h.db.Tx(ctx, func(tx *store.Tx) error {
					_, err := tx.ExecContext(ctx, `UPDATE pending_ops SET payload_json = json_remove(payload_json, '$.items[0].identity', '$.items[0].validity')`)
					return err
				}))
			default:
				h.check(h.a.m.Delete(ctx, ids))
			}
			h.renumber(box)
			h.add(box, "Substr", "prefix-same@x.test", "24", "match") // the reused UID
			h.add(box, "Size!!", "same@x.test", "24", "a different sized body")
			h.add(box, "Date!!", "same@x.test", "25", "same message")
			h.add(box, "Target", "same@x.test", "24", "same message")
			h.restart()
			h.pass()
			switch action {
			case "delete":
				h.expect(box, "Substr", "Size!!", "Date!!")
				h.expect("Trash", "Target")
			case "flags":
				h.expect(box, "Substr", "Size!!", "Date!!", "Target+seen")
			case "copy":
				h.expect(box, "Substr", "Size!!", "Date!!", "Target")
				h.expect("Archive", "Target")
			case "legacy move":
				h.expect(box, "Substr", "Size!!", "Date!!")
				h.expect("Archive", "Target")
			case "expunge":
				h.expect(box, "Substr", "Size!!", "Date!!")
			}
		})
	}
}

// A failed identification drops the queued action and a dependent follow-up,
// restores the visible folder, and commits a user notice, not a sync retry.
func TestQueuedDeleteAmbiguousOrMissingAfterRenumber(t *testing.T) {
	for _, copies := range []int{0, 2} {
		t.Run(fmt.Sprint(copies), func(t *testing.T) {
			h := newActionQueue(t)
			ctx := t.Context()
			h.add("INBOX", "Target", "same@x.test", "24", "same")
			h.pass()
			ids := []int64{h.id("Target")}
			h.check(h.a.m.Delete(ctx, ids))
			h.check(h.a.m.Move(ctx, ids, h.mbs["Trash"].ID, h.mbs["Archive"].ID))
			h.renumber("INBOX")
			h.add("INBOX", "Other!", "other@x.test", "24", "same")
			want := []string{"Other!"}
			for range copies {
				h.add("INBOX", "Target", "same@x.test", "24", "same")
				want = append(want, "Target")
			}
			h.pass()
			h.expect("INBOX", want...)
			h.expect("Trash")
			h.expect("Archive")
			if queued, err := h.db.HasQueuedOps(ctx, h.acct.ID); queued || err != nil {
				t.Fatalf("queued after failed proof: %t, %v", queued, err)
			}
			if !slices.ContainsFunc(h.feed.Recent(20), func(e api.ActivityEntry) bool { return e.Kind == api.ActivityKindOfflinechangedropped }) {
				t.Error("missing dropped-action Activity entry")
			}
			h.check(h.db.Tx(ctx, func(tx *store.Tx) error {
				var events, optimistic int
				if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM changes WHERE event = 'message.refused'`).Scan(&events); err != nil {
					return err
				}
				if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM message_mailbox WHERE pending OR mailbox_id <> ?`, h.mbs["INBOX"].ID).Scan(&optimistic); err != nil {
					return err
				}
				if events != 1 || optimistic != 0 {
					t.Errorf("durable refusal events=%d, still optimistic=%d; want 1, 0", events, optimistic)
				}
				return nil
			}))
		})
	}
}

// A MOVE server can give no COPYUID. Hide it at the connection boundary
// while leaving the real MOVE, SEARCH, FETCH and UID allocation intact.
type withoutCopyUID struct{ conn }

func (c withoutCopyUID) Capabilities() imapx.Capabilities {
	caps := c.conn.Capabilities()
	caps.UIDPlus = false
	return caps
}

func (c withoutCopyUID) MoveWithValidity(ctx context.Context, uids []uint32, dest string) (map[uint32]uint32, uint32, error) {
	_, _, err := c.conn.MoveWithValidity(ctx, uids, dest)
	return nil, 0, err
}

func TestUndoWithoutCopyUIDDoesNotMoveAPreexistingTwin(t *testing.T) {
	h := newActionQueue(t)
	ctx := t.Context()
	for _, box := range []string{"INBOX", "Archive"} {
		h.add(box, "Receipt", "receipt@x.test", "24", "same")
	}
	h.pass()
	in, archive := h.mbs["INBOX"].ID, h.mbs["Archive"].ID
	var id int64
	h.check(h.db.Tx(ctx, func(tx *store.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT message_id FROM message_mailbox WHERE mailbox_id = ?`, in).Scan(&id)
	}))
	h.check(h.a.m.Move(ctx, []int64{id}, in, archive))
	h.check(h.a.m.Move(ctx, []int64{id}, archive, in))
	h.check(h.a.replay(ctx, withoutCopyUID{h.cmd}))
	h.expect("INBOX", "Receipt")
	h.expect("Archive", "Receipt")
	h.selectBox("Archive")
	uids, err := h.cmd.UIDs(ctx)
	h.check(err)
	if !slices.Equal(uids, []uint32{1}) {
		t.Fatalf("Archive UIDs = %v, want its original copy at UID 1", uids)
	}
}

type afterFirstMove struct {
	conn
	after func()
}

func (c *afterFirstMove) MoveWithValidity(ctx context.Context, uids []uint32, dest string) (map[uint32]uint32, uint32, error) {
	moved, validity, err := c.conn.MoveWithValidity(ctx, uids, dest)
	if c.after != nil && err == nil {
		c.after()
		c.after = nil
	}
	return moved, validity, err
}

// The COPYUID handoff belongs to the destination's generation at the time
// of MOVE, even if the server has already reallocated that number by Undo.
func TestUndoReResolvesIfDestinationRenumbers(t *testing.T) {
	h := newActionQueue(t)
	h.add("INBOX", "Receipt", "receipt@x.test", "24", "same")
	h.pass()
	ctx := t.Context()
	ids := []int64{h.id("Receipt")}
	in, archive := h.mbs["INBOX"].ID, h.mbs["Archive"].ID
	h.check(h.a.m.Move(ctx, ids, in, archive))
	h.check(h.a.m.Move(ctx, ids, archive, in))
	cmd := &afterFirstMove{conn: h.cmd, after: func() {
		h.renumber("Archive")
		h.add("Archive", "Other", "other@x.test", "24", "same")
		h.add("Archive", "Receipt", "receipt@x.test", "24", "same")
	}}
	h.check(h.a.replay(ctx, cmd))
	h.expect("INBOX", "Receipt")
	h.expect("Archive", "Other")
}

func (h *actionQueue) expectRefusals(want int) {
	h.t.Helper()
	h.check(h.db.Tx(h.t.Context(), func(tx *store.Tx) error {
		var events int
		if err := tx.QueryRowContext(h.t.Context(), `SELECT COUNT(*) FROM changes WHERE event = 'message.refused'`).Scan(&events); err != nil {
			return err
		}
		if events != want {
			h.t.Errorf("durable refusal events = %d, want %d", events, want)
		}
		return nil
	}))
	if !slices.ContainsFunc(h.feed.Recent(20), func(e api.ActivityEntry) bool { return e.Kind == api.ActivityKindOfflinechangedropped }) {
		h.t.Error("missing dropped-action Activity entry")
	}
}

func TestUndoSentArchiveWithoutCachedDestination(t *testing.T) {
	for _, lostReply := range []bool{false, true} {
		t.Run(fmt.Sprintf("lost-reply=%t", lostReply), func(t *testing.T) {
			h := newActionQueue(t)
			h.add("INBOX", "Receipt", "receipt@x.test", "24", "same")
			h.pass() // Cache both folder generations, including empty Archive.
			ctx := t.Context()
			ids := []int64{h.id("Receipt")}
			in, archive := h.mbs["INBOX"].ID, h.mbs["Archive"].ID
			h.check(h.a.m.Move(ctx, ids, 0, archive))
			if lostReply {
				if err := h.a.replay(ctx, loseMoveReply{h.cmd}); !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("first replay: got %v, want a lost reply", err)
				}
				h.restart()
			} else {
				h.renumber("Archive")
				h.add("Archive", "Other", "other@x.test", "24", "same")
			}
			h.check(h.a.replay(ctx, h.cmd))
			if err := h.a.m.Move(ctx, ids, archive, in); err == nil {
				t.Error("Undo returned success without a destination to move from")
			}
			h.pass()
			h.expect("INBOX")
			if lostReply {
				h.expect("Archive", "Receipt")
				h.expectRefusals(2) // lost MOVE and subsequent Undo
			} else {
				h.expect("Archive", "Other", "Receipt")
				h.expectRefusals(1)
			}
		})
	}
}

type loseMoveReply struct{ conn }

func (c loseMoveReply) MoveWithValidity(ctx context.Context, uids []uint32, dest string) (map[uint32]uint32, uint32, error) {
	_, _, err := c.conn.MoveWithValidity(ctx, uids, dest)
	if err != nil {
		return nil, 0, err
	}
	return nil, 0, io.ErrUnexpectedEOF
}

type refuseMove struct{ conn }

func (refuseMove) MoveWithValidity(context.Context, []uint32, string) (map[uint32]uint32, uint32, error) {
	return nil, 0, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "move refused by test"}
}

func TestRefusedMoveReportsDroppedDependentAction(t *testing.T) {
	for _, action := range []string{"read", "delete"} {
		t.Run(action, func(t *testing.T) {
			h := newActionQueue(t)
			h.add("INBOX", "Receipt", "receipt@x.test", "24", "same")
			h.pass()
			ctx := t.Context()
			ids := []int64{h.id("Receipt")}
			h.check(h.a.m.Move(ctx, ids, 0, h.mbs["Archive"].ID))
			if action == "read" {
				h.check(h.a.m.SetFlags(ctx, ids, store.FlagChange{Seen: new(true)}))
			} else {
				h.check(h.a.m.Delete(ctx, ids))
			}
			h.check(h.a.replay(ctx, refuseMove{h.cmd}))
			h.pass()
			h.expect("INBOX", "Receipt")
			h.expect("Archive")
			h.expect("Trash")
			h.expectRefusals(1)
		})
	}
}

func TestQueuedMoveKeepsPresentMessages(t *testing.T) {
	for _, reset := range []bool{false, true} {
		t.Run(fmt.Sprintf("reset=%t", reset), func(t *testing.T) {
			h := newActionQueue(t)
			ctx := t.Context()
			subjects := []string{"One", "Two", "Gone", "Four", "Five"}
			for _, subject := range subjects {
				h.add("INBOX", subject, subject+"@x.test", "24", subject)
			}
			h.pass()
			var ids []int64
			for _, subject := range subjects {
				ids = append(ids, h.id(subject))
			}
			h.check(h.a.m.Move(ctx, ids, h.mbs["INBOX"].ID, h.mbs["Archive"].ID))
			if reset {
				h.renumber("INBOX")
				for _, subject := range []string{"One", "Two", "Four", "Five"} {
					h.add("INBOX", subject, subject+"@x.test", "24", subject)
				}
			} else {
				h.selectBox("INBOX")
				h.check(h.cmd.StoreFlags(ctx, []uint32{3}, []string{`\Deleted`}, nil))
				h.check(h.cmd.Expunge(ctx, []uint32{3}))
			}
			h.pass()
			h.expect("INBOX")
			h.expect("Archive", "One", "Two", "Four", "Five")
			h.expectRefusals(1)
		})
	}
}

func TestRefusedUndoWithoutDependentAction(t *testing.T) {
	h := newActionQueue(t)
	h.add("INBOX", "Receipt", "receipt@x.test", "24", "same")
	h.pass()
	ctx := t.Context()
	ids := []int64{h.id("Receipt")}
	in, archive := h.mbs["INBOX"].ID, h.mbs["Archive"].ID
	h.check(h.a.m.Move(ctx, ids, in, archive))
	h.pass()
	h.check(h.a.m.Move(ctx, ids, archive, in))
	h.check(h.a.replay(ctx, refuseMove{h.cmd}))
	h.pass()
	h.expect("INBOX")
	h.expect("Archive", "Receipt")
	h.expectRefusals(1)
}

func TestQueuedExpungeKeepsProvenTargets(t *testing.T) {
	h := newActionQueue(t)
	ctx := t.Context()
	for _, subject := range []string{"Gone", "Delete", "Keep"} {
		h.add("Trash", subject, subject+"@x.test", "24", subject)
	}
	h.pass()
	h.check(h.a.m.Delete(ctx, []int64{h.id("Gone"), h.id("Delete")}))
	h.renumber("Trash")
	h.add("Trash", "Keep", "Keep@x.test", "24", "Keep")
	h.add("Trash", "Delete", "Delete@x.test", "24", "Delete")
	h.pass()
	h.expect("Trash", "Keep")
	h.expectRefusals(1)
}

func TestMoveQueuesPresentMessagesDespiteMissingLocalSource(t *testing.T) {
	h := newActionQueue(t)
	h.add("INBOX", "Receipt", "receipt@x.test", "24", "same")
	h.pass()
	h.check(h.a.m.Move(t.Context(), []int64{h.id("Receipt"), 1 << 40}, h.mbs["INBOX"].ID, h.mbs["Archive"].ID))
	h.pass()
	h.expect("INBOX")
	h.expect("Archive", "Receipt")
	h.expectRefusals(1)
}
