package store

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
)

// TestDismissedFollowUps: a dismissal is of one message. It holds after the
// database is opened again and when the message gets a new row, of a
// message without a Message-ID too while its row stays, and goes when it is
// taken back, by the ID it was made with too after that row went.
func TestDismissedFollowUps(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "frostmail.db")
	open := func() *DB {
		t.Helper()
		d, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = d.Close() })
		d.Now = func() time.Time { return testNow }
		return d
	}
	d := open()
	var acct int64
	var boxes []Mailbox
	insert := func(d *DB, box int, uid uint32, msgid string) int64 {
		t.Helper()
		var ids []int64
		err := d.Tx(ctx, func(tx *Tx) error {
			var err error
			ids, err = tx.InsertHeaders(ctx, acct, boxes[box].ID, []MessageHeader{{UID: uid, Subject: "s", MessageID: msgid,
				Date: testNow.Add(-time.Hour), InternalDate: testNow}})
			if err != nil {
				return err
			}
			_, err = tx.AssignThreads(ctx, acct, ids)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return ids[0]
	}
	dismissed := func(d *DB) []int64 {
		t.Helper()
		rows, err := d.NewestMessages(ctx, NewestFilter{After: testNow.Add(-24 * time.Hour), Until: testNow})
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, n := range rows {
			if n.FollowUpDismissed {
				out = append(out, n.MessageID)
			}
		}
		slices.Sort(out)
		return out
	}
	want := func(d *DB, when string, ids ...int64) {
		t.Helper()
		if got := dismissed(d); !slices.Equal(got, ids) {
			t.Errorf("%s: dismissed = %v, want %v", when, got, ids)
		}
	}

	if err := d.Tx(ctx, func(tx *Tx) error {
		a, err := tx.InsertAccount(ctx, Account{Kind: api.AccountKindIMAP, Email: "me@a.test", Auth: api.AuthKindPassword,
			IMAP: ServerConfig{Host: "h", Port: 1, TLS: api.TLSModeInsecure, Username: "me"},
			SMTP: ServerConfig{Host: "h", Port: 1, TLS: api.TLSModeInsecure, Username: "me"}})
		if err != nil {
			return err
		}
		acct = a.ID
		boxes, err = tx.ReplaceMailboxes(ctx, acct, []ServerMailbox{{Path: "Sent", Role: api.MailboxRoleSent, Selectable: true},
			{Path: "Projects", Role: api.MailboxRoleNone, Selectable: true}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(boxes, func(a, b Mailbox) int { return strings.Compare(b.Path, a.Path) }) // Sent, Projects
	first, second := insert(d, 0, 1, "one@a.test"), insert(d, 0, 2, "two@a.test")
	bare, bare2 := insert(d, 0, 3, ""), insert(d, 0, 4, "")
	want(d, "at first")

	var events []api.EventEnvelope
	d.OnCommit = func(evs []api.EventEnvelope) { events = append(events, evs...) }
	var changed []int64
	set := func(d *DB, on bool, ids ...int64) error {
		return d.Tx(ctx, func(tx *Tx) (err error) {
			changed, err = tx.DismissFollowUps(ctx, ids, on)
			return err
		})
	}
	wantChanged := func(when string, ids ...int64) {
		t.Helper()
		if !slices.Equal(changed, ids) {
			t.Errorf("%s: changed = %v, want %v", when, changed, ids)
		}
	}
	for _, ids := range [][]int64{{first, bare}, nil} { // again changes nothing
		if err := set(d, true, first, bare); err != nil {
			t.Fatal(err)
		}
		wantChanged("a dismissal", ids...)
	}
	want(d, "after a dismissal", first, bare)
	if len(events) != 2 || slices.ContainsFunc(events, func(e api.EventEnvelope) bool { return e.Event != "message.followUpChanged" }) {
		t.Errorf("events = %+v, want message.followUpChanged alone for each call", events)
	}
	if err := set(d, true, second, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("dismissing a message that does not exist = %v, want ErrNotFound", err)
	}
	want(d, "after a refused dismissal", first, bare)

	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d = open()
	want(d, "after a restart", first, bare)

	// Another client moves the first one: its row goes and a new one comes.
	if err := d.Tx(ctx, func(tx *Tx) error {
		_, err := tx.RemoveUIDs(ctx, boxes[0].ID, []uint32{1})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	moved := insert(d, 1, 1, "one@a.test")
	if moved == first {
		t.Fatal("the moved message kept its row; the test shows nothing")
	}
	want(d, "after a move by another client", bare, moved)
	if err := set(d, true, moved, bare); err != nil {
		t.Fatal(err)
	}
	wantChanged("dismissing it again by its new row")

	if err := set(d, false, moved, bare, bare2); err != nil {
		t.Fatal(err)
	}
	wantChanged("taking it back", bare, moved)
	want(d, "after taking it back")

	// Undo after another move: the app still has the IDs it dismissed.
	if err := set(d, true, moved, bare, bare2); err != nil {
		t.Fatal(err)
	}
	if err := d.Tx(ctx, func(tx *Tx) error {
		if _, err := tx.RemoveUIDs(ctx, boxes[1].ID, []uint32{1}); err != nil {
			return err
		}
		_, err := tx.RemoveUIDs(ctx, boxes[0].ID, []uint32{3})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	again := insert(d, 0, 5, "one@a.test")
	want(d, "after a second move", bare2, again)
	if err := set(d, true, moved); !errors.Is(err, ErrNotFound) {
		t.Errorf("dismissing a row that is gone = %v, want ErrNotFound", err)
	}
	events = nil
	d.OnCommit = func(evs []api.EventEnvelope) { events = append(events, evs...) }
	if err := set(d, false, moved, bare); err != nil {
		t.Fatalf("taking a dismissal back by the row that is gone: %v", err)
	}
	want(d, "after taking it back by the old row", bare2)
	wantChanged("taking it back by the old row", bare, moved)
	if len(events) != 1 || events[0].Event != "message.followUpChanged" {
		t.Errorf("events = %+v, want one message.followUpChanged", events)
	}
	if err := set(d, false, moved); !errors.Is(err, ErrNotFound) {
		t.Errorf("taking it back again by the row that is gone = %v, want ErrNotFound", err)
	}
}
