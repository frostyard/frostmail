package mailsync

import (
	"bytes"
	"log/slog"
	"path/filepath"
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

// countedHarness is one account with an INBOX, a real session to a memory
// server, and an activity hub, for the counted pass.
type countedHarness struct {
	a   *actor
	db  *store.DB
	mb  store.Mailbox
	cmd *imapx.Session
	hub *activity.Hub
}

func newCountedHarness(t *testing.T, mem *imapxtest.Mem) *countedHarness {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "mail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	hub := activity.New(nil)
	m := New(db, nil, blob.New(filepath.Join(dir, "blobs")), slog.New(slog.DiscardHandler),
		Config{Chunk: 10, Activity: hub}, func([]api.EventEnvelope) {})
	o := mem.DialOptions()
	server := store.ServerConfig{Host: o.Host, Port: o.Port, TLS: o.TLS, Username: o.Username}
	h := &countedHarness{db: db, hub: hub}
	err = db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		if h.a == nil {
			var acct store.Account
			if acct, err = tx.InsertAccount(ctx, store.Account{Kind: api.AccountKindIMAP, Email: "ann@x.test",
				Auth: api.AuthKindPassword, IMAP: server, SMTP: server}); err != nil {
				return err
			}
			h.a = &actor{m: m, acct: acct, unsaved: map[int64]time.Time{}}
		}
		list, err := tx.ReplaceMailboxes(ctx, h.a.acct.ID, []store.ServerMailbox{
			{Path: "INBOX", Delimiter: "/", Role: api.MailboxRoleInbox, Selectable: true},
		})
		if err != nil {
			return err
		}
		h.mb = list[0]
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if h.cmd, err = imapx.Open(ctx, o); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.cmd.Close() })
	return h
}

func (h *countedHarness) reconcile(t *testing.T) int {
	t.Helper()
	n, err := h.a.reconcileCounted(t.Context(), h.cmd, h.mb, false)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func appendMessage(t *testing.T, mem *imapxtest.Mem, subject, id string) {
	t.Helper()
	raw := "From: Sender <sender@x.test>\r\nTo: ann@x.test\r\nSubject: " + subject + "\r\n" +
		"Message-ID: <" + id + "@x.test>\r\nDate: Mon, 09 Nov 2026 09:41:00 +0000\r\n\r\nnew\r\n"
	if _, err := mem.User.Append("INBOX", bytes.NewReader([]byte(raw)), &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
}

// TestReconcileCountedFirstSyncAddsNoNewMail: the counted pass reports what
// it created, not the candidate UIDs, so a first sync reports nothing and
// MailboxSynced keeps its own count.
func TestReconcileCountedFirstSyncAddsNoNewMail(t *testing.T) {
	mem := imapxtest.StartMemFull(t)
	appendMessage(t, mem, "One", "one")
	appendMessage(t, mem, "Two", "two")
	h := newCountedHarness(t, mem)

	if n := h.reconcile(t); n != 0 {
		t.Fatalf("the first sync reported %d new messages, want 0", n)
	}
	var added int
	for _, e := range h.hub.Recent(activity.MaxRecent) {
		if e.Kind == api.ActivityKindMailboxsynced && e.Added != nil {
			added = int(*e.Added)
		}
	}
	if added != 2 {
		t.Fatalf("MailboxSynced reports %d added messages, want 2", added)
	}

	arrivalsSince := func(since int64) (int64, []int64) {
		t.Helper()
		events, err := h.db.ChangesSince(t.Context(), since)
		if err != nil {
			t.Fatal(err)
		}
		var arrived []int64
		for _, env := range events {
			ev, err := api.DecodeEvent(env.Event, env.Data)
			if err != nil {
				t.Fatal(err)
			}
			if change, ok := ev.(api.MessageChanged); ok {
				arrived = append(arrived, change.Arrived...)
			}
			since = env.Seq
		}
		return since, arrived
	}
	seq, arrived := arrivalsSince(0)
	if len(arrived) != 0 {
		t.Fatalf("first sync tagged historical mail as arrivals: %v", arrived)
	}
	appendMessage(t, mem, "Three", "three")
	if n := h.reconcile(t); n != 1 {
		t.Fatalf("a pass with one new message reported %d, want 1", n)
	}
	seq, arrived = arrivalsSince(seq)
	if len(arrived) != 1 {
		t.Fatalf("incremental sync arrival IDs: %v, want one", arrived)
	}
	rows, err := h.db.Summaries(t.Context(), arrived)
	if err != nil || len(rows) != 1 || rows[0].Subject != "Three" {
		t.Fatalf("incremental arrival: %v, %v", rows, err)
	}

	// An external copy can acquire a new UID, but is not new mail.
	appendMessage(t, mem, "One", "one")
	h.reconcile(t)
	if _, got := arrivalsSince(seq); len(got) != 0 {
		t.Fatalf("copy of a known message tagged as an arrival: %v", got)
	}
}

// TestReconcileCountedUIDValidityResetAddsNoNewMail: a reset resyncs the
// whole mailbox without counting it as new mail.
func TestReconcileCountedUIDValidityResetAddsNoNewMail(t *testing.T) {
	mem := imapxtest.StartMemFull(t)
	appendMessage(t, mem, "One", "one")
	appendMessage(t, mem, "Two", "two")
	h := newCountedHarness(t, mem)
	h.reconcile(t) // the first sync is the test above's

	st, ok, err := h.db.MailboxSyncState(t.Context(), h.mb.ID)
	if err != nil || !ok {
		t.Fatalf("sync state: %v, %v", ok, err)
	}
	st.UIDValidity++
	if err := h.db.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.SetMailboxSyncState(t.Context(), h.mb.ID, st)
	}); err != nil {
		t.Fatal(err)
	}
	var seq int64
	for _, e := range h.hub.Recent(activity.MaxRecent) {
		seq = max(seq, e.Seq)
	}
	if n := h.reconcile(t); n != 0 {
		t.Fatalf("a UIDVALIDITY reset reported %d new messages, want 0", n)
	}
	// The reset must really resync the mailbox, not only report nothing:
	// the two messages are back in the store, and the pass records its
	// MailboxSynced with them.
	uids, err := h.db.MailboxUIDs(t.Context(), h.mb.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(uids) != 2 {
		t.Fatalf("the reset left %d messages in the store, want 2", len(uids))
	}
	synced := false
	for _, e := range h.hub.Recent(activity.MaxRecent) {
		if e.Seq > seq && e.Kind == api.ActivityKindMailboxsynced {
			if e.Added == nil || *e.Added != 2 {
				t.Fatalf("the MailboxSynced after the reset reports %v added, want 2", e.Added)
			}
			synced = true
		}
	}
	if !synced {
		t.Fatal("no MailboxSynced entry after the UIDVALIDITY reset")
	}
}

// TestReconcileCountedSkipsAMissingFetchedUID: a UID the search listed but
// the fetch did not return is not counted as new mail.
func TestReconcileCountedSkipsAMissingFetchedUID(t *testing.T) {
	mem, drop := imapxtest.StartMemDropHeaders(t)
	appendMessage(t, mem, "One", "one")
	h := newCountedHarness(t, mem)
	h.reconcile(t) // the first sync is TestReconcileCountedFirstSyncAddsNoNewMail's

	appendMessage(t, mem, "Two", "two")
	drop.Drop(1)
	if n := h.reconcile(t); n != 0 {
		t.Fatalf("a missing fetched UID counted %d new messages, want 0", n)
	}
	// The drop must have been used: the pass really asked the server for
	// the new UID and got nothing, rather than never asking for it.
	if got := drop.Dropped(); got != 1 {
		t.Fatalf("the fixture dropped %d header fetches, want the one targeted fetch dropped", got)
	}
}
