package store

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestSavedDraftsAreNotConversationReplies(t *testing.T) {
	d := threadViewFixture(t)
	ctx := t.Context()
	// One provider uses the mailbox role without the flag. Another keeps a
	// flagged draft in the same source as its thread. Both are newer than
	// their respective originals, and neither is a sent reply.
	err := d.Tx(ctx, func(tx *Tx) error {
		for _, q := range []string{
			`UPDATE mailboxes SET role = 'drafts' WHERE id = 11`,
			`UPDATE messages SET seen = 0 WHERE id = 3`,
			`UPDATE messages SET draft = 1, seen = 0, answered = 1, forwarded = 1 WHERE id = 6`,
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Mailbox 11 also holds 4. Its draft status does not hide it, even in a
	// grouped view. The originals keep their own positions in the list.
	for _, tc := range []struct {
		f    ViewFilter
		want []int64
	}{
		{ViewFilter{Threads: true}, []int64{7, 6, 2, 4, 3, 1}},
		{ViewFilter{Threads: true, Role: "inbox"}, []int64{7, 6, 2, 4, 1}},
		{ViewFilter{Threads: true, Role: "drafts"}, []int64{4, 3}},
	} {
		if got, err := d.ViewIDs(ctx, tc.f); err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("view %q = %v, %v; want %v", tc.f.Role, got, err, tc.want)
		}
	}

	sums, err := d.Summaries(ctx, []int64{1, 2, 3, 6})
	if err != nil || len(sums) != 4 {
		t.Fatalf("summaries: %v, %v", sums, err)
	}
	for i, s := range sums {
		if s.Flags.Draft != (i >= 2) || s.ThreadCount != 1 {
			t.Errorf("message %d: draft=%v, count=%d; want draft=%v, count=1", s.ID, s.Flags.Draft, s.ThreadCount, i >= 2)
		}
	}
	counts, err := d.ThreadUnread(ctx, ViewFilter{}, []int64{1, 2, 3, 6})
	if err != nil || len(counts) != 4 || counts[1] != 1 || counts[2] != 0 || counts[3] != 0 || counts[6] != 0 {
		t.Errorf("unread = %v, %v; want only the unread original", counts, err)
	}
	// The draft is still a member for the reader to show and reopen.
	if got, err := d.ThreadMessageIDs(ctx, sums[0].ThreadID); err != nil || !slices.Equal(got, []int64{1, 3}) {
		t.Errorf("reader membership = %v, %v; want [1 3]", got, err)
	}
}

func longConversation(t testing.TB, n int) (*DB, []int64) {
	t.Helper()
	ctx := t.Context()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "mail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := d.Tx(ctx, func(tx *Tx) error {
		for _, query := range []string{
			`INSERT INTO accounts (id, kind, email, auth, imap_host, imap_port, imap_tls, imap_username,
				smtp_host, smtp_port, smtp_tls, smtp_username, created_at)
				VALUES (1, 'imap', 'a@mailtest.test', 'password', 'h', 993, 'tls', 'u', 'h', 587, 'starttls', 'u', 'now')`,
			`INSERT INTO mailboxes (id, account_id, path, name, role) VALUES
				(1, 1, 'INBOX', 'INBOX', 'inbox'), (2, 1, 'Drafts', 'Drafts', 'drafts')`,
			`INSERT INTO threads (id, account_id, last_date, msg_count) VALUES (1, 1, 'x', ?1 - 1)`,
			`WITH RECURSIVE ids(i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM ids WHERE i < ?1)
				INSERT INTO messages (id, account_id, thread_id, internal_date, draft, deleted)
				SELECT i, 1, 1, '2026-12-25T00:00:00.000Z', i = 2, i = 3 FROM ids`,
			`INSERT INTO message_mailbox (message_id, mailbox_id, uid) SELECT id, CASE WHEN id = 1 THEN 2 ELSE 1 END, id FROM messages`,
		} {
			var args []any
			if strings.Contains(query, "?1") {
				args = []any{n}
			}
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	return d, ids
}

func TestLongConversationDraftCounts(t *testing.T) {
	const n = 1000
	d, _ := longConversation(t, n)
	ids, err := d.ThreadMessageIDs(t.Context(), 1)
	if err != nil || len(ids) != n-1 {
		t.Fatalf("thread membership = %d rows, %v; want %d", len(ids), err, n-1)
	}
	rows, err := d.Summaries(t.Context(), ids)
	if err != nil || len(rows) != len(ids) {
		t.Fatalf("summaries = %d rows, %v; want %d", len(rows), err, len(ids))
	}
	for _, row := range rows {
		want := int64(n - 3)
		if row.ID == 1 || row.ID == 2 {
			want = 1
		}
		if row.ThreadCount != want {
			t.Fatalf("message %d count = %d, want %d", row.ID, row.ThreadCount, want)
		}
	}
}

func BenchmarkConversationSummaries(b *testing.B) {
	for _, n := range []int{300, 1000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			d, ids := longConversation(b, n)
			for b.Loop() {
				if _, err := d.Summaries(b.Context(), ids); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
