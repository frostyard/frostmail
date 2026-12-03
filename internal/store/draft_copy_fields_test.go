package store

import (
	"testing"
	"time"
)

func TestUnprovenDraftCopyKeepsPathAndTagWithZeroUID(t *testing.T) {
	d, acct, source := draftFixture(t)
	dr := createDraft(t, d, sampleDraft(acct, source))
	err := d.Tx(t.Context(), func(tx *Tx) error {
		if _, err := tx.SetDraftPendingCopy(t.Context(), dr.ID, "Drafts", "pending-tag"); err != nil {
			return err
		}
		prev, err := tx.RecordDraftServerCopy(t.Context(), dr.ID, "Drafts", 0, "saved-tag", testNow)
		if err != nil {
			return err
		}
		if prev.PendingPath != "Drafts" || prev.PendingTag != "pending-tag" {
			t.Errorf("previous pending = %q %q", prev.PendingPath, prev.PendingTag)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.GetDraft(t.Context(), dr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ServerUID != 0 || got.ServerPath != "Drafts" || got.ServerTag != "saved-tag" ||
		got.PendingPath != "" || got.PendingTag != "" || !got.SavedAt.Equal(testNow.Truncate(time.Millisecond)) {
		t.Fatalf("draft copy = uid %d path %q tag %q pending %q %q saved %v",
			got.ServerUID, got.ServerPath, got.ServerTag, got.PendingPath, got.PendingTag, got.SavedAt)
	}
}
