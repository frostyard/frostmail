package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// MailAnswer is an answer the user gave to an invitation from its mail.
type MailAnswer struct {
	Answer string
	At     time.Time
}

// RecordMailAnswer keeps that the user gave answer from the message now.
// outboxID is the reply mailed for it, 0 when maild mailed none. A message
// that is gone by now records nothing: the answer itself stands.
func (t *Tx) RecordMailAnswer(ctx context.Context, messageID int64, answer string, outboxID int64) error {
	if _, err := t.ExecContext(ctx, `INSERT INTO mail_answers (message_id, answer, answered_at, outbox_id)
		SELECT id, ?, ?, NULLIF(?, 0) FROM messages WHERE id = ?`,
		answer, FormatTime(t.Now()), outboxID, messageID); err != nil {
		return fmt.Errorf("record the answer from message %d: %w", messageID, err)
	}
	return nil
}

// MailAnswer returns the last answer the user gave from the message, false
// when there is none.
func (d *DB) MailAnswer(ctx context.Context, messageID int64) (MailAnswer, bool, error) {
	return mailAnswer(ctx, d.db, messageID)
}

// MailAnswer is DB.MailAnswer in the transaction.
func (t *Tx) MailAnswer(ctx context.Context, messageID int64) (MailAnswer, bool, error) {
	return mailAnswer(ctx, t, messageID)
}

// mailAnswer leaves out answers whose reply was undone. An earlier reply
// with the same answer still counts then, but not one with another answer:
// the undone one had replaced it.
func mailAnswer(ctx context.Context, q querier, messageID int64) (MailAnswer, bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.answer, a.answered_at, COALESCE(r.undone, 0)
		FROM mail_answers a LEFT JOIN invitation_replies r ON r.outbox_id = a.outbox_id
		WHERE a.message_id = ? ORDER BY a.id DESC`, messageID)
	if err != nil {
		return MailAnswer{}, false, fmt.Errorf("answer from message %d: %w", messageID, err)
	}
	defer rows.Close()
	last := sql.NullString{}
	for rows.Next() {
		var a MailAnswer
		var at string
		var undone bool
		if err := rows.Scan(&a.Answer, &at, &undone); err != nil {
			return MailAnswer{}, false, fmt.Errorf("answer from message %d: %w", messageID, err)
		}
		if last.Valid && a.Answer != last.String {
			break
		}
		last = sql.NullString{String: a.Answer, Valid: true}
		if undone {
			continue
		}
		if a.At, err = ParseTime(at); err != nil {
			return MailAnswer{}, false, fmt.Errorf("answer from message %d: %w", messageID, err)
		}
		return a, true, nil
	}
	return MailAnswer{}, false, rows.Err()
}
