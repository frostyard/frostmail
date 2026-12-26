package mailsync

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/internal/store"
)

// The matrix tests run every mail action on two messages, Target and Other,
// with Target in each state that can stop an action. In every cell Other must
// get the action, Target must get it or be reported, no server copy may be
// lost, and the store must agree with the server after the next pass.

type matrixAction struct {
	name string
	do   func(m *Manager, ids []int64, twice bool) error
	want string // where an applied action leaves a message on the server
}

// again runs an action once, or twice as a repeated key press does.
func again(twice bool, f func() error) error {
	if err := f(); err != nil || !twice {
		return err
	}
	return f()
}

func refusals(t *testing.T, db *store.DB) (n int) {
	t.Helper()
	if err := db.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM changes WHERE event = 'message.refused'`).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// local describes the stored copies of subject as the servers' where does.
func local(t *testing.T, db *store.DB, subject string) string {
	t.Helper()
	var out []string
	if err := db.Tx(t.Context(), func(tx *store.Tx) error {
		rows, err := tx.QueryContext(t.Context(), `SELECT mb.path, m.seen FROM messages m
			JOIN message_mailbox mm ON mm.message_id = m.id JOIN mailboxes mb ON mb.id = mm.mailbox_id
			WHERE m.subject = ? AND m.deleted = 0`, subject)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var path string
			var seen bool
			if err := rows.Scan(&path, &seen); err != nil {
				return err
			}
			if seen {
				path += "+seen"
			}
			out = append(out, path)
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// where describes the server's copies of subject.
func (h *actionQueue) where(subject string) string {
	h.t.Helper()
	var out []string
	for _, box := range []string{"Archive", "INBOX", "Trash"} {
		h.selectBox(box)
		uids, err := h.cmd.UIDs(h.t.Context())
		h.check(err)
		hs, err := h.cmd.FetchHeaders(h.t.Context(), uids)
		h.check(err)
		for _, hdr := range hs {
			if hdr.Subject == subject {
				if hdr.Flags.Seen {
					out = append(out, box+"+seen")
				} else {
					out = append(out, box)
				}
			}
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (h *actionQueue) addAll(box string, subjects ...string) {
	h.t.Helper()
	for _, s := range subjects {
		h.add(box, s, s+"@x.test", "24", s)
	}
}

func TestActionMatrixIMAP(t *testing.T) {
	seen := store.FlagChange{Seen: new(true)}
	newActions := func(h *actionQueue) []matrixAction {
		ctx := t.Context()
		in, archive, trash := h.mbs["INBOX"].ID, h.mbs["Archive"].ID, h.mbs["Trash"].ID
		return []matrixAction{
			{"move", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.Move(ctx, ids, in, trash) })
			}, "Trash"},
			{"archive", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.Move(ctx, ids, 0, archive) })
			}, "Archive"},
			{"delete", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.Delete(ctx, ids) })
			}, "Trash"},
			{"undo", func(m *Manager, ids []int64, twice bool) error {
				if err := m.Move(ctx, ids, in, archive); err != nil {
					return err
				}
				return again(twice, func() error { return m.Move(ctx, ids, archive, in) })
			}, "INBOX"},
			{"read", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.SetFlags(ctx, ids, seen) })
			}, "INBOX+seen"},
			{"copy", func(m *Manager, ids []int64, _ bool) error { return m.Copy(ctx, ids, archive) }, "Archive INBOX"},
			{"mark all read", func(m *Manager, _ []int64, twice bool) error {
				return again(twice, func() error { _, err := m.MarkMailboxRead(ctx, in); return err })
			}, "INBOX+seen"},
		}
	}
	for i, name := range []string{"move", "archive", "delete", "undo", "read", "copy", "mark all read"} {
		for _, state := range []string{"pending move", "sent move", "gone", "renumbered", "renumbered and gone", "twice"} {
			t.Run(name+"/"+state, func(t *testing.T) {
				h := newActionQueue(t)
				h.t = t
				earlier := strings.HasSuffix(state, "move")
				if earlier {
					h.addAll("Archive", "Target")
					h.addAll("INBOX", "Other")
				} else {
					h.addAll("INBOX", "Target", "Other")
				}
				h.pass()
				act := newActions(h)[i]
				ids := []int64{h.id("Target"), h.id("Other")}
				if earlier {
					h.check(h.a.m.Move(t.Context(), ids[:1], h.mbs["Archive"].ID, h.mbs["INBOX"].ID))
				}
				if state == "sent move" {
					h.check(h.a.replay(t.Context(), h.cmd))
				}
				h.check(act.do(h.a.m, ids, state == "twice"))
				switch state {
				case "gone":
					h.selectBox("INBOX")
					h.check(h.cmd.StoreFlags(t.Context(), []uint32{1}, []string{`\Deleted`}, nil))
					h.check(h.cmd.Expunge(t.Context(), []uint32{1}))
				case "renumbered":
					h.renumber("INBOX")
					h.addAll("INBOX", "Filler", "Other", "Target")
				case "renumbered and gone":
					h.renumber("INBOX")
					h.addAll("INBOX", "Filler", "Other")
				}
				h.pass()

				gone := strings.HasSuffix(state, "gone")
				want := act.want
				if gone {
					want = ""
				}
				if got := h.where("Target"); got != want {
					t.Errorf("Target on the server: %q, want %q", got, want)
				}
				if got := h.where("Other"); got != act.want {
					t.Errorf("Other on the server: %q, want %q", got, act.want)
				}
				// A second Delete before the first is sent cannot be told from
				// a Delete in Trash, so it is reported and never expunges.
				reported := gone || name == "delete" && state == "twice"
				if got := refusals(t, h.db); (got == 1) != reported || got > 1 {
					t.Errorf("%d refusals, want one: %t", got, reported)
				}
				for _, s := range []string{"Target", "Other"} {
					if l, srv := local(t, h.db, s), h.where(s); l != srv {
						t.Errorf("%s in the store: %q, on the server: %q", s, l, srv)
					}
				}
			})
		}
	}
}

// where describes the model's copy of subject by the folders that show it.
func (e *gmailEnv) where(subject string) string {
	var out []string
	for path := range e.mbs {
		for _, m := range e.g.in(path) {
			if m.subject != subject {
				continue
			}
			if slices.Contains(m.flags, `\Seen`) {
				path += "+seen"
			}
			out = append(out, path)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (e *gmailEnv) renumber() {
	f := e.g.folders[gAll]
	msgs := e.g.in(gAll)
	f.validity, f.next = f.validity+1, 1
	for _, m := range slices.Backward(msgs) {
		e.g.place(m, gAll)
	}
}

func TestActionMatrixGmail(t *testing.T) {
	const starred = "[Gmail]/Starred"
	newActions := func(e *gmailEnv, ctx context.Context) []matrixAction {
		in, all, work := e.mbs["INBOX"], e.mbs[gAll], e.mbs["Work"]
		return []matrixAction{
			{"move", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.Move(ctx, ids, in, work) })
			}, "Work " + gAll},
			{"archive", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.Move(ctx, ids, in, all) })
			}, gAll},
			{"delete", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.Delete(ctx, ids) })
			}, gTrash},
			{"undo", func(m *Manager, ids []int64, twice bool) error {
				if err := m.Move(ctx, ids, in, all); err != nil {
					return err
				}
				return again(twice, func() error { return m.Copy(ctx, ids, in) })
			}, "INBOX " + gAll},
			{"read", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.SetFlags(ctx, ids, store.FlagChange{Seen: new(true)}) })
			}, "INBOX+seen " + gAll + "+seen"},
			{"flag", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.SetFlags(ctx, ids, store.FlagChange{Flagged: new(true)}) })
			}, "INBOX " + gAll + " " + starred},
			{"label", func(m *Manager, ids []int64, twice bool) error {
				return again(twice, func() error { return m.Copy(ctx, ids, work) })
			}, "INBOX Work " + gAll},
			{"mark all read", func(m *Manager, _ []int64, twice bool) error {
				return again(twice, func() error { _, err := m.MarkMailboxRead(ctx, in); return err })
			}, "INBOX+seen " + gAll + "+seen"},
		}
	}
	// Until All Mail syncs, a restored message has no labels to edit and no
	// copy to delete; its flags are found by Gmail ID.
	needsAllMail := []string{"move", "archive", "delete", "undo", "label"}
	for i, name := range []string{"move", "archive", "delete", "undo", "read", "flag", "label", "mark all read"} {
		for _, state := range []string{"pending restore", "sent restore", "gone", "renumbered", "renumbered and gone", "restored, then trashed elsewhere", "twice"} {
			t.Run(name+"/"+state, func(t *testing.T) {
				e := newGmailEnv(t)
				restored := strings.Contains(state, "restore")
				if restored {
					e.g.add(gSpam, "Target", 0)
				} else {
					e.g.add(gAll, "Target", 0, `\Inbox`)
				}
				e.g.add(gAll, "Other", 0, `\Inbox`)
				e.pass()
				act := newActions(e, t.Context())[i]
				ids := []int64{e.id("Target"), e.id("Other")}
				if restored {
					e.move(ids[:1], gSpam, "INBOX")
				}
				if state != "pending restore" && restored {
					e.replay()
				}
				if err := act.do(e.a.m, ids, state == "twice"); err != nil {
					t.Fatal(err)
				}
				if strings.HasPrefix(state, "renumbered") {
					e.renumber()
				}
				gone := strings.HasSuffix(state, "gone")
				if gone {
					e.g.msgs = slices.DeleteFunc(e.g.msgs, func(m *gmMsg) bool { return m.subject == "Target" })
				}
				if state == "restored, then trashed elsewhere" {
					e.g.place(e.g.find("Target"), gTrash)
				}
				e.replay()
				e.pass()

				trashed := state == "restored, then trashed elsewhere"
				blocked := restored && slices.Contains(needsAllMail, name)
				want := act.want
				switch {
				case trashed:
					want = gTrash
				case gone:
					want = ""
				case blocked:
					want = "INBOX " + gAll
				}
				if got := e.where("Target"); got != want {
					t.Errorf("Target on the server: %q, want %q", got, want)
				}
				if got := e.where("Other"); got != act.want {
					t.Errorf("Other on the server: %q, want %q", got, act.want)
				}
				reported := gone || trashed || blocked || name == "delete" && state == "twice"
				if got := refusals(t, e.db); (got > 0) != reported {
					t.Errorf("%d refusals, want some: %t", got, reported)
				}
				for _, s := range []string{"Target", "Other"} {
					if l, srv := local(t, e.db, s), e.where(s); l != srv {
						t.Errorf("%s in the store: %q, on the server: %q", s, l, srv)
					}
				}
			})
		}
	}
}

// Delete on a message whose move to Trash is still queued must not expunge
// it. Once it is in Trash, a deliberate Delete erases it, and pressing twice
// there reports nothing.
func TestRepeatedDeleteNeverExpunges(t *testing.T) {
	h := newActionQueue(t)
	h.addAll("INBOX", "Target", "Other")
	h.pass()
	ctx := t.Context()
	ids := []int64{h.id("Target")}
	for range 3 {
		h.check(h.a.m.Delete(ctx, ids))
	}
	h.pass()
	h.expect("INBOX", "Other")
	h.expect("Trash", "Target")
	before := refusals(t, h.db)
	h.check(h.a.m.Delete(ctx, ids))
	h.check(h.a.m.Delete(ctx, ids))
	h.pass()
	h.expect("Trash")
	if got := refusals(t, h.db); got != before {
		t.Errorf("a repeated Delete in Trash reported %d refusals", got-before)
	}
}

func TestGmailRepeatedDeleteNeverExpunges(t *testing.T) {
	e := newGmailEnv(t)
	e.g.add(gAll, "Target", 0, `\Inbox`)
	e.pass()
	ids := []int64{e.id("Target")}
	del := func() {
		t.Helper()
		if err := e.a.m.Delete(t.Context(), ids); err != nil {
			t.Fatal(err)
		}
	}
	del()
	del()
	e.replay()
	e.pass()
	eq(t, "Trash after two deletes", e.subjects(gTrash), []string{"Target"})
	del()
	e.replay()
	if e.g.find("Target") != nil {
		t.Error("a deliberate Delete in Trash left the message on the server")
	}
}

// One flag change can cover several mailboxes; one that is gone must not
// stop the others.
func TestFlagsSurviveAMissingMailbox(t *testing.T) {
	h := newActionQueue(t)
	h.addAll("Archive", "Target")
	h.addAll("INBOX", "Other")
	h.pass()
	ids := []int64{h.id("Target"), h.id("Other")}
	h.check(h.a.m.SetFlags(t.Context(), ids, store.FlagChange{Seen: new(true)}))
	h.check(h.mem.User.Delete("Archive"))
	h.check(h.a.replay(t.Context(), h.cmd))
	h.expect("INBOX", "Other+seen")
	h.expectRefusals(1)
}

// A message that is gone locally is reported; the rest get the change.
func TestFlagsSkipAMissingMessage(t *testing.T) {
	h := newActionQueue(t)
	h.addAll("INBOX", "Other")
	h.pass()
	h.check(h.a.m.SetFlags(t.Context(), []int64{h.id("Other"), 1 << 40}, store.FlagChange{Seen: new(true)}))
	h.pass()
	h.expect("INBOX", "Other+seen")
	h.expectRefusals(1)
}

// A flag change queued by an earlier release names messages whose move was
// pending without a target; they are looked up when it replays.
func TestLegacyFlagsLookUpUnnamedTargets(t *testing.T) {
	h := newActionQueue(t)
	h.addAll("INBOX", "Target", "Other")
	h.pass()
	h.check(h.a.m.SetFlags(t.Context(), []int64{h.id("Target"), h.id("Other")}, store.FlagChange{Seen: new(true)}))
	h.check(h.db.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE pending_ops SET payload_json = json_remove(payload_json, '$.at[0]')`)
		return err
	}))
	h.pass()
	h.expect("INBOX", "Target+seen", "Other+seen")
	if n := refusals(t, h.db); n != 0 {
		t.Errorf("%d refusals, want none", n)
	}
}
