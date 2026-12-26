package store

import (
	"context"
	"fmt"
)

// InvitationReplyKey identifies the target of an iTIP REPLY, independent
// of which mail or calendar copy the user answered from.
type InvitationReplyKey struct {
	AccountID                              int64
	UID, RecurrenceID, Organizer, Attendee string
}

const replyTarget = `account_id, uid, recurrence_id, organizer, attendee`

func (k InvitationReplyKey) args() []any {
	return []any{k.AccountID, k.UID, k.RecurrenceID, k.Organizer, k.Attendee}
}

// RecordInvitationReply ties a queued reply to its target and retires any
// conflicting answers in the queue or waiting for Retry, including unconfirmed
// ones. A submission already in flight is left to settle.
func (t *Tx) RecordInvitationReply(ctx context.Context, key InvitationReplyKey, answer string, id int64) ([]OutboxItem, error) {
	args := append(key.args(), answer)
	if _, err := t.ExecContext(ctx, `INSERT INTO invitation_replies (`+replyTarget+`, answer, outbox_id)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, append(args, id)...); err != nil {
		return nil, fmt.Errorf("record invitation reply: %w", err)
	}
	rows, err := t.QueryContext(ctx, `DELETE FROM outbox WHERE state IN ('queued', 'failed')
		AND id IN (SELECT outbox_id FROM invitation_replies WHERE (`+replyTarget+`) = (?, ?, ?, ?, ?) AND answer != ?)
		RETURNING id, state`, args...)
	if err != nil {
		return nil, fmt.Errorf("retire superseded invitation replies: %w", err)
	}
	defer rows.Close()
	var removed []OutboxItem
	for rows.Next() {
		o := OutboxItem{AccountID: key.AccountID}
		if err := rows.Scan(&o.ID, &o.State); err != nil {
			return nil, err
		}
		removed = append(removed, o)
	}
	return removed, rows.Err()
}

// InvitationReplySuperseded reports whether the user gave a different
// answer for this target after this reply, even if they later undid it.
func (t *Tx) InvitationReplySuperseded(ctx context.Context, id int64) (bool, error) {
	var stale bool
	err := t.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM invitation_replies old JOIN invitation_replies newer
		ON (old.account_id, old.uid, old.recurrence_id, old.organizer, old.attendee) =
		   (newer.account_id, newer.uid, newer.recurrence_id, newer.organizer, newer.attendee)
		WHERE old.outbox_id = ? AND newer.outbox_id > old.outbox_id AND newer.answer != old.answer)`, id).Scan(&stale)
	return stale, err
}

// InvitationReplyUndone reports whether the current answer was queued but
// every reply for it was undone. A previously sent answer still counts if
// the user undoes a later reply that only added a note.
func (t *Tx) InvitationReplyUndone(ctx context.Context, key InvitationReplyKey, answer string) (bool, error) {
	var undone bool
	err := t.QueryRowContext(ctx, `WITH replies AS (
		SELECT outbox_id, answer, undone FROM invitation_replies WHERE (`+replyTarget+`) = (?, ?, ?, ?, ?)
	) SELECT COALESCE(MIN(undone), 0) FROM replies
	  WHERE outbox_id > COALESCE((SELECT MAX(outbox_id) FROM replies WHERE answer != ?), 0)`,
		append(key.args(), answer)...).Scan(&undone)
	return undone, err
}
