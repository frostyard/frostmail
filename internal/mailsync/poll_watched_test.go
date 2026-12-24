package mailsync_test

import (
	"io"
	"slices"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/store"
)

// memLiteral is an APPEND body for the memory server.
type memLiteral struct {
	data []byte
	off  int
}

func (l *memLiteral) Read(p []byte) (int, error) {
	if l.off >= len(l.data) {
		return 0, io.EOF
	}
	n := copy(p, l.data[l.off:])
	l.off += n
	return n, nil
}

func (l *memLiteral) Size() int64 { return int64(len(l.data)) }

// TestPollRefreshesTheWatchedInbox covers the poll backstop: the watch on
// INBOX reports no update, so a message appended after the first sync must
// reach the store and the activity stream through the normal poll, which
// refreshes the watched mailbox with SELECT and its fast path rather than a
// STATUS. Unchanged polls must take that fast path without reporting a
// busy phase, but still publish a new check time.
func TestPollRefreshesTheWatchedInbox(t *testing.T) {
	mem, counts := imapxtest.StartMemCondStore(t)
	cfg := testConfig
	cfg.PollInterval = 200 * time.Millisecond
	h := newHarnessWith(t, mem.DialOptions(), imapxtest.Password, cfg)
	h.waitPhase(api.SyncPhaseIdle)
	// The watch's first wake reconciles INBOX once; let it settle, so the
	// append below is the poll's to find.
	h.waitActivity(api.ActivityKindIdle, nil)
	h.waitPhase(api.SyncPhaseIdle)
	inbox := h.inbox()
	if got := h.subjects(inbox.ID); len(got) != 0 {
		t.Fatalf("INBOX starts with %q", got)
	}

	seq := int64(0)
	for _, e := range h.srv.Activity.Recent(activity.MaxRecent) {
		seq = max(seq, e.Seq)
	}
	raw := "From: Sender <sender@x.test>\r\nTo: ann@x.test\r\nSubject: Poll backstop\r\n" +
		"Message-ID: <poll-backstop@x.test>\r\nDate: Mon, 09 Nov 2026 09:41:00 +0000\r\n\r\nnew\r\n"
	if _, err := mem.User.Append("INBOX", &memLiteral{data: []byte(raw)}, &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}

	h.waitFor(10*time.Second, "the poll reporting INBOX sync progress", func(_ api.EventEnvelope, ev api.Event) bool {
		p, ok := ev.(api.SyncProgress)
		return ok && p.Status.AccountID == h.acct && p.Status.Phase == api.SyncPhaseSyncing &&
			p.Status.Mailbox != nil && *p.Status.Mailbox == inbox.Path && p.Status.Done == 1 && p.Status.Total == 1
	})
	last := h.waitPhase(api.SyncPhaseIdle).LastSyncAt
	if last == nil {
		t.Fatal("the poll that found mail did not report a successful check time")
	}
	if got := h.subjects(inbox.ID); !slices.Equal(got, []string{"Poll backstop"}) {
		t.Fatalf("INBOX = %q after the poll, want the new message", got)
	}
	entry := h.waitActivity(api.ActivityKindPollcaught, func(e api.ActivityEntry) bool {
		return e.MailboxID != nil && *e.MailboxID == inbox.ID
	})
	if entry.N == nil || *entry.N != 1 {
		t.Fatalf("the catch records %v new messages, want 1", entry.N)
	}
	for _, e := range h.srv.Activity.Recent(activity.MaxRecent) {
		if e.Seq > seq && e.Kind == api.ActivityKindIdle && e.AccountID != nil && *e.AccountID == h.acct {
			t.Fatalf("the suppressed IDLE reported the message: %+v", e)
		}
	}

	// Each subsequent check must publish an idle event with a newer time
	// and no busy phase before it. Also wait for at least two more SELECTs
	// so these events cannot pass the test without checking the server.
	if got := counts.StatusInbox(); got != 0 {
		t.Fatalf("the watched mailbox got %d STATUS commands, want 0", got)
	}
	selects, fetches, searches := counts.Selects(), counts.Fetches(), counts.Searches()
	checks := 0
	h.waitFor(10*time.Second, "2 more idle checks of the watched mailbox", func(_ api.EventEnvelope, ev api.Event) bool {
		p, ok := ev.(api.SyncProgress)
		if !ok || p.Status.AccountID != h.acct {
			return false
		}
		if p.Status.Phase != api.SyncPhaseIdle {
			t.Fatalf("unchanged watched Inbox poll reported %s, want idle", p.Status.Phase)
		}
		if p.Status.LastSyncAt == nil || !p.Status.LastSyncAt.After(*last) {
			t.Fatalf("unchanged poll check time = %v, want newer than %v", p.Status.LastSyncAt, last)
		}
		last = p.Status.LastSyncAt
		checks++
		return checks >= 2 && counts.Selects() >= selects+2
	})
	if got := counts.Fetches(); got != fetches {
		t.Fatalf("an unchanged poll fetched: %d fetches, want %d", got, fetches)
	}
	if got := counts.Searches(); got != searches {
		t.Fatalf("an unchanged poll searched: %d searches, want %d", got, searches)
	}
	catches := 0
	for _, e := range h.srv.Activity.Recent(activity.MaxRecent) {
		if e.Kind == api.ActivityKindPollcaught && e.MailboxID != nil && *e.MailboxID == inbox.ID {
			catches++
		}
	}
	if catches != 1 {
		t.Fatalf("the poll recorded the catch %d times, want 1", catches)
	}
	if got := counts.StatusInbox(); got != 0 {
		t.Fatalf("the watched mailbox got %d STATUS commands, want 0", got)
	}
	if got := len(h.subjects(inbox.ID)); got != 1 {
		t.Fatalf("INBOX holds %d messages after the unchanged polls, want 1", got)
	}

	// An explicit Get Mail still reports listing and INBOX sync progress,
	// even though that mailbox hasn't changed since the quiet polls.
	if err := h.c.Sync().Now(t.Context(), &api.SyncNowParams{AccountID: h.acct}); err != nil {
		t.Fatal(err)
	}
	h.waitPhase(api.SyncPhaseListing)
	p := h.waitPhase(api.SyncPhaseSyncing)
	if p.Mailbox == nil || *p.Mailbox != inbox.Path {
		t.Fatalf("manual Get Mail synced mailbox %v first, want INBOX", p.Mailbox)
	}
	h.waitPhase(api.SyncPhaseIdle)
}

// TestPollStoresAFlagOnlyChangeInTheWatchedInbox covers a flag-only change
// on a server that supplies modification sequences: another client marks
// the message read on the server, and the next poll of the watched mailbox
// must see SELECT's moved HIGHESTMODSEQ, fetch the flags and store them,
// and record no catch: no new message arrived.
func TestPollStoresAFlagOnlyChangeInTheWatchedInbox(t *testing.T) {
	mem, _ := imapxtest.StartMemCondStore(t)
	raw := "From: Sender <sender@x.test>\r\nTo: ann@x.test\r\nSubject: Flag backstop\r\n" +
		"Message-ID: <flag-backstop@x.test>\r\nDate: Mon, 09 Nov 2026 09:41:00 +0000\r\n\r\nnew\r\n"
	app, err := mem.User.Append("INBOX", &memLiteral{data: []byte(raw)}, &imap.AppendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig
	cfg.PollInterval = 200 * time.Millisecond
	h := newHarnessWith(t, mem.DialOptions(), imapxtest.Password, cfg)
	h.waitPhase(api.SyncPhaseIdle)
	// The watch's first wake reconciles INBOX once; let it settle, so the
	// flag change below is the poll's to find.
	h.waitActivity(api.ActivityKindIdle, nil)
	h.waitPhase(api.SyncPhaseIdle)
	inbox := h.inbox()
	if got := h.subjects(inbox.ID); !slices.Contains(got, "Flag backstop") {
		t.Fatalf("INBOX = %q, want the appended message", got)
	}

	// Another client marks the message read on the server: a flag-only
	// change, no new mail.
	ctx := t.Context()
	cmd, err := imapx.Open(ctx, mem.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Close() }()
	if _, err := cmd.Select(ctx, "INBOX"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.StoreFlags(ctx, []uint32{uint32(app.UID)}, []string{`\Seen`}, nil); err != nil {
		t.Fatal(err)
	}

	waitUntil(t, 10*time.Second, "the poll stored the flag change", func() bool {
		return h.seen(inbox.ID, "Flag backstop")
	})
	for _, e := range h.srv.Activity.Recent(activity.MaxRecent) {
		if e.Kind == api.ActivityKindPollcaught && e.MailboxID != nil && *e.MailboxID == inbox.ID {
			t.Fatalf("a flag-only change recorded a catch: %+v", e)
		}
	}
}

// seen reports whether the stored message of this subject in the mailbox
// carries \Seen.
func (h *harness) seen(mailboxID int64, subject string) bool {
	h.t.Helper()
	ctx := h.t.Context()
	v, err := h.c.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{MailboxID: &mailboxID}})
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = h.c.View().Close(ctx, &api.ViewCloseParams{ID: v.ID}) }()
	rows, err := h.c.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, Start: 0, End: v.Count})
	if err != nil {
		h.t.Fatal(err)
	}
	for _, r := range rows {
		if r.Subject == subject {
			return r.Flags.Seen
		}
	}
	return false
}

// TestPollContinuesWhileDraftCopyIsDeferred covers a Drafts copy whose
// deletion the server refuses with a healthy NO (ADR-0065): the op stays
// queued with a later next try, and the passes go on storing new mail.
//
// A pass replays the ops that were queued when it began. The test queues
// its ops while the watch's first wake may be running, whose replay can
// have read the queue already, so it waits for the replay that defers the
// op before it appends the mail: a pass that stores that mail then ran
// while the op was deferred.
func TestPollContinuesWhileDraftCopyIsDeferred(t *testing.T) {
	mem, _ := imapxtest.StartMemCondStoreRefusingStore(t)
	cfg := testConfig
	cfg.PollInterval = 150 * time.Millisecond
	h := newHarnessWith(t, mem.DialOptions(), imapxtest.Password, cfg)
	h.waitPhase(api.SyncPhaseIdle)
	ctx := t.Context()

	raw := "Message-ID: <draft@poll>\r\nX-Frostmail-Copy: refusedtag\r\nSubject: copy\r\n\r\nbody\r\n"
	uid, err := mem.User.Append("Drafts", &memLiteral{data: []byte(raw)}, &imap.AppendOptions{Flags: []imap.Flag{imap.FlagDraft}})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		if err := mailsync.QueueRemoveDraftCopy(ctx, tx, h.acct, store.DraftCopy{Path: "Drafts", UID: uint32(uid.UID), MessageID: "draft@poll", Tag: "refusedtag"}); err != nil {
			return err
		}
		return mailsync.QueueRemoveDraftCopy(ctx, tx, h.acct, store.DraftCopy{Path: "Drafts", UID: uint32(uid.UID), MessageID: "draft@poll", Tag: "nomatch"})
	}); err != nil {
		t.Fatal(err)
	}

	// The op of the tag no copy has is replayed and gone; the op of the
	// copy is tried once, refused, and kept.
	waitUntil(t, 10*time.Second, "a replay defers the refused copy op", func() bool {
		ops, err := h.srv.DB.QueuedOps(ctx, h.acct, "delete")
		if err != nil {
			t.Fatal(err)
		}
		return len(ops) == 1 && ops[0].Attempts > 0
	})

	inbox := h.inbox()
	message := "Message-ID: <poll-while-deferred@x.test>\r\nFrom: Sender <sender@x.test>\r\nSubject: Poll while deferred\r\n\r\nnew\r\n"
	if _, err := mem.User.Append("INBOX", &memLiteral{data: []byte(message)}, &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "a pass stores new mail while the copy op is deferred", func() bool {
		return slices.Contains(h.subjects(inbox.ID), "Poll while deferred")
	})
	ops, err := h.srv.DB.QueuedOps(ctx, h.acct, "delete")
	if err != nil || len(ops) != 1 || ops[0].Attempts == 0 {
		t.Fatalf("queued delete ops = %+v, %v; want the refused op still deferred", ops, err)
	}
	var next string
	if err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT next_try_at FROM pending_ops WHERE id = ?`, ops[0].ID).Scan(&next)
	}); err != nil {
		t.Fatal(err)
	}
	at, err := store.ParseTime(next)
	if err != nil || !at.After(time.Now()) {
		t.Fatalf("next_try_at = %q (%v), want a future retry", next, err)
	}
}
