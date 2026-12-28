package pimsync

import (
	"context"
	"time"

	"github.com/frostyard/frostmail/internal/calendar"
	"github.com/frostyard/frostmail/internal/store"
)

// RecordEventSequences records raised versions of a local edit before its
// put can go out. Undo, which raises every component, passes no before
// source. A new override inherits the master's old sequence; a split changes
// the UID but otherwise carries the old versions into the new series.
func RecordEventSequences(ctx context.Context, tx *store.Tx, from, to int64, before, after []byte, local *time.Location) error {
	opts := calendar.Options{Local: local}
	written, err := calendar.Parse(after, opts)
	if err != nil {
		return nil // an unparseable source provides no indexed evidence
	}
	var prior map[string]store.EventRow
	if before != nil {
		old, err := calendar.Parse(before, opts)
		if err != nil {
			return nil
		}
		prior = make(map[string]store.EventRow, len(old))
		for _, e := range old {
			row := EventRow(e)
			row.AccountID = from
			if _, seen := prior[e.RecurrenceID]; !seen {
				prior[e.RecurrenceID] = row
			}
		}
	}
	for _, e := range written {
		if e.Sequence <= 0 || e.Organizer == nil || e.Organizer.Email == "" {
			continue
		}
		next := EventRow(e)
		var inherited *store.EventRow
		if prior != nil {
			old, ok := prior[e.RecurrenceID]
			if !ok {
				old, ok = prior[""]
			}
			if !ok {
				continue
			}
			switch {
			case next.Sequence < old.Sequence:
				continue
			case next.Sequence == old.Sequence:
				if from == to && next.UID == old.UID && next.RecurrenceID == old.RecurrenceID &&
					next.Organizer == old.Organizer && next.AllDay == old.AllDay && next.Start.Equal(old.Start) && next.End.Equal(old.End) {
					continue // same version key: no need to copy its marker
				}
				inherited = &old
			}
		}
		if err := tx.RecordLocalEventVersion(ctx, to, next, inherited); err != nil {
			return err
		}
	}
	return nil
}
