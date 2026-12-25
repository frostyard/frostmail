package store

import (
	"slices"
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
