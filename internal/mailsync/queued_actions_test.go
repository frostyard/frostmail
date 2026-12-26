package mailsync_test

import (
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
)

// TestUndoWhileMoveIsOnTheWire sends the same inverse RPC as the desktop.
// Both messages already moved locally, but neither has a destination UID
// when Undo is called. An unrelated message already in Archive stays there.
func TestUndoWhileMoveIsOnTheWire(t *testing.T) {
	mem, gates := imapxtest.StartMemFullGated(t)
	seed(t, mem)
	for _, path := range []string{"INBOX", "Archive"} {
		if _, err := mem.User.Append(path, strings.NewReader("From: a@example.test\r\nSubject: Other "+path+"\r\n\r\nBody\r\n"), &imap.AppendOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarness(t, mem.DialOptions(), imapxtest.Password)
	h.waitPhase(api.SyncPhaseIdle)
	ctx := t.Context()
	inbox, archive := h.inbox(), h.mailboxByPath("Archive")
	ids := h.viewIDs(inbox.ID)
	if len(ids) < 2 {
		t.Fatalf("the fixture needs two messages, got %v", ids)
	}
	ids = ids[:2]
	hold := gates.HoldMove()
	t.Cleanup(hold.Release)
	if err := h.c.Message().Move(ctx, &api.MessageMoveParams{IDs: ids, MailboxID: archive.ID}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-hold.Reached:
	case <-time.After(10 * time.Second):
		t.Fatal("maild did not send MOVE")
	}
	if err := h.c.Message().Move(ctx, &api.MessageMoveParams{IDs: ids, MailboxID: inbox.ID, FromMailboxID: &archive.ID}); err != nil {
		t.Fatal(err)
	}
	hold.Release()
	h.waitReplayed()
	if got := serverCount(t, mem, "Archive"); got != 1 {
		t.Fatalf("Archive after one Undo has %d messages; want only the unrelated one", got)
	}
	if got := serverCount(t, mem, "INBOX"); got != uint32(inbox.Total) {
		t.Fatalf("INBOX after Undo has %d messages; want %d", got, inbox.Total)
	}
	for _, id := range ids {
		if got := h.onlyIn(id); got != inbox.ID {
			t.Errorf("message %d ended in %d, want INBOX", id, got)
		}
	}
}
