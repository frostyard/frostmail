package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// MailAnswer is an answer the user gave to an invitation from its mail.
type MailAnswer struct {
	Answer string
	At     time.Time
}

// RecordMailAnswer keeps that the user gave answer from the message now, in
// place of an earlier one. outboxID is the reply mailed for it, 0 when maild
// mails none; the record goes when that reply leaves the Outbox
// before it was recorded as sent. A message
// that is gone by now records nothing: the answer itself stands.
func (t *Tx) RecordMailAnswer(ctx context.Context, messageID int64, answer string, outboxID int64) error {
	if _, err := t.ExecContext(ctx, `INSERT OR REPLACE INTO mail_answers (message_id, answer, answered_at, outbox_id)
		SELECT id, ?, ?, NULLIF(?, 0) FROM messages WHERE id = ?`,
		answer, FormatTime(t.Now()), outboxID, messageID); err != nil {
		return fmt.Errorf("record the answer from message %d: %w", messageID, err)
	}
	return nil
}

// MailAnswer returns the last answer the user gave from the message, false
// when there is none.
func (d *DB) MailAnswer(ctx context.Context, messageID int64) (MailAnswer, bool, error) {
	var a MailAnswer
	var at string
	err := d.db.QueryRowContext(ctx, `SELECT answer, answered_at FROM mail_answers WHERE message_id = ?`, messageID).Scan(&a.Answer, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return MailAnswer{}, false, nil
	}
	if err == nil {
		a.At, err = ParseTime(at)
	}
	if err != nil {
		return MailAnswer{}, false, fmt.Errorf("answer from message %d: %w", messageID, err)
	}
	return a, true, nil
}
