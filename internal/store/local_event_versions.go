package store

import (
	"context"
	"fmt"
)

// RecordLocalEventVersion marks a sequence Frostmail raised. If inherited
// is set, mark the new version only if it derives from an already marked one.
func (t *Tx) RecordLocalEventVersion(ctx context.Context, accountID int64, event EventRow, inherited *EventRow) error {
	query := `INSERT OR IGNORE INTO local_event_versions (account_id, uid, recurrence_id, organizer, sequence, start_at, end_at)
		SELECT ?, ?, ?, ?, ?, ?, ?`
	args := eventVersionArgs(accountID, event)
	if inherited != nil {
		query += ` WHERE EXISTS (SELECT 1 FROM local_event_versions WHERE account_id = ? AND uid = ? AND recurrence_id = ?
			AND organizer = ? AND sequence = ? AND start_at = ? AND end_at = ?)`
		args = append(args, eventVersionArgs(inherited.AccountID, *inherited)...)
	}
	if _, err := t.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("record local event version: %w", err)
	}
	return nil
}

func eventVersionArgs(accountID int64, event EventRow) []any {
	return []any{accountID, event.UID, event.RecurrenceID, event.Organizer, event.Sequence,
		eventTime(event.Start, event.AllDay), eventTime(event.End, event.AllDay)}
}
