package store

import (
	"context"
	"database/sql"
	"fmt"
)

// rememberRemovedEvents is called only by calendar reconciliation, before
// deleting a server copy or its collection. href, when set, selects one
// object in the collection.
func (t *Tx) rememberRemovedEvents(ctx context.Context, col Collection, href *string) error {
	_, err := t.ExecContext(ctx, `INSERT INTO removed_event_versions (account_id, uid, recurrence_id, organizer, sequence, start_at, end_at)
		SELECT ?, e.uid, e.recurrence_id, e.organizer, e.sequence, e.start_at, e.end_at
		FROM objects o JOIN events e ON e.object_id = o.id
		WHERE o.collection_id = ? AND (? IS NULL OR o.href = ?) AND o.etag <> ''
			AND e.organizer <> '' AND e.sequence > 0
			AND NOT EXISTS (SELECT 1 FROM local_event_versions l
				WHERE l.account_id = ? AND l.uid = e.uid AND l.recurrence_id = e.recurrence_id
					AND l.organizer = e.organizer AND l.sequence = e.sequence
					AND l.start_at = e.start_at AND l.end_at = e.end_at)
			AND NOT EXISTS (SELECT 1 FROM pim_ops p WHERE p.object_id = o.id AND p.state IN ('queued', 'running'))
		ON CONFLICT (account_id, uid, recurrence_id, organizer) DO UPDATE
			SET sequence = excluded.sequence, start_at = excluded.start_at, end_at = excluded.end_at
			WHERE excluded.sequence > removed_event_versions.sequence`, col.AccountID, col.ID, href, href, col.AccountID)
	if err != nil {
		return fmt.Errorf("remember removed event versions: %w", err)
	}
	return nil
}

// ForgetRemovedEventVersions clears older removal evidence when the user
// chooses to delete a live copy themselves.
func (t *Tx) ForgetRemovedEventVersions(ctx context.Context, accountID, objectID int64) error {
	_, err := t.ExecContext(ctx, `DELETE FROM removed_event_versions WHERE account_id = ? AND (uid, recurrence_id, organizer) IN (
		SELECT uid, recurrence_id, organizer FROM events WHERE object_id = ?
	)`, accountID, objectID)
	if err != nil {
		return fmt.Errorf("forget removed event versions: %w", err)
	}
	return nil
}

// HasNewerRemovedEvent reports whether sync removed a copy with both a
// higher SEQUENCE and a different time. A sequence alone may be a bump
// from an attendee edit or the server, not a newer invitation.
func (d *DB) HasNewerRemovedEvent(ctx context.Context, accountID int64, event EventRow) (bool, error) {
	return hasNewerRemovedEvent(ctx, d.db, accountID, event)
}

// HasNewerRemovedEvent checks removed versions inside a write transaction.
func (t *Tx) HasNewerRemovedEvent(ctx context.Context, accountID int64, event EventRow) (bool, error) {
	return hasNewerRemovedEvent(ctx, t, accountID, event)
}

func hasNewerRemovedEvent(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, accountID int64, event EventRow) (bool, error) {
	var newer bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM removed_event_versions
		WHERE account_id = ? AND uid = ? AND recurrence_id = ? AND organizer = ? AND sequence > ?
			AND (start_at <> ? OR end_at <> ?)
	)`, accountID, event.UID, event.RecurrenceID, event.Organizer, event.Sequence,
		eventTime(event.Start, event.AllDay), eventTime(event.End, event.AllDay)).Scan(&newer)
	if err != nil {
		return false, fmt.Errorf("check removed event version: %w", err)
	}
	return newer, nil
}
