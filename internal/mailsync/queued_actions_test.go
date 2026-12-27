package mailsync_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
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

// A move with neither MOVE nor UIDPLUS must be refused, not retried as a
// connection failure. Delete to Trash goes through the same replay path.
func TestUnsupportedMoveKeepsSyncing(t *testing.T) {
	for _, action := range []struct{ name, destination string }{
		{"move", "Archive"},
		{"delete", "Trash"},
	} {
		t.Run(action.name, func(t *testing.T) {
			mem := imapxtest.StartMem(t)
			appendNew(t, mem, "INBOX", "Original")
			// A bare EXPUNGE would also erase this unrelated message.
			if _, err := mem.User.Append("INBOX", strings.NewReader(plain("bob@x.test", "Marked elsewhere")),
				&imap.AppendOptions{Flags: []imap.Flag{imap.FlagDeleted}}); err != nil {
				t.Fatal(err)
			}
			cfg := testConfig
			cfg.PollInterval = 100 * time.Millisecond
			h := newHarnessWith(t, mem.DialOptions(), imapxtest.Password, cfg)
			h.waitPhase(api.SyncPhaseIdle)
			inbox, dest := h.inbox(), h.mailboxByPath(action.destination)
			ids := h.viewIDs(inbox.ID)
			if len(ids) != 1 {
				t.Fatalf("initial visible INBOX IDs = %v, want just Original", ids)
			}
			before := h.newestActivity()
			ctx := t.Context()
			var err error
			if action.name == "delete" {
				err = h.c.Message().Delete(ctx, &api.MessageDeleteParams{IDs: ids})
			} else {
				err = h.c.Message().Move(ctx, &api.MessageMoveParams{IDs: ids, MailboxID: dest.ID})
			}
			if err != nil {
				t.Fatal(err)
			}
			h.waitFor(5*time.Second, "a refusal notice", func(_ api.EventEnvelope, ev api.Event) bool {
				switch e := ev.(type) {
				case api.SyncProgress:
					if e.Status.AccountID == h.acct && e.Status.Phase == api.SyncPhaseOffline {
						t.Fatalf("%s took the account offline instead of reporting a refusal", action.name)
					}
				case api.MessageRefused:
					return e.AccountID == h.acct
				}
				return false
			})
			if queued, err := h.srv.DB.HasQueuedOps(ctx, h.acct); err != nil || queued {
				t.Errorf("refused op still queued: %t, %v", queued, err)
			}
			if got := h.viewIDs(inbox.ID); !slices.Equal(got, ids) || h.onlyIn(ids[0]) != inbox.ID {
				t.Errorf("INBOX after refusal = %v; want %v restored only to INBOX", got, ids)
			}
			if got := serverCount(t, mem, "INBOX"); got != 2 {
				t.Errorf("server INBOX after refusal has %d messages, want both originals", got)
			}
			if got := serverCount(t, mem, dest.Path); got != 0 {
				t.Errorf("server %s after refusal has %d messages, want none", dest.Path, got)
			}

			appendNew(t, mem, "INBOX", "Later")
			waitUntil(t, 5*time.Second, "new mail synced without intervention", func() bool {
				return slices.Contains(h.subjects(inbox.ID), "Later")
			})
			for _, e := range h.srv.Activity.Recent(activity.MaxRecent) {
				if e.Seq > before && e.Kind == api.ActivityKindOffline {
					t.Errorf("unexpected offline activity after %s: %+v", action.name, e)
				}
			}
		})
	}
}
