package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/frostyard/frostmail/api"
)

// KeptCopy is a kept_copies row: a change to an event, contact or task that
// failed for good, or that has waited long (ADR-0080). It is apart from the
// synced items.
type KeptCopy struct {
	ID         int64
	AccountID  int64
	Collection string // its name
	Kind       api.KeptKind
	Change     api.KeptChange // "" is a create
	OpID       int64          // the change while it waits, else 0
	Title      string
	Date       string // an event's start as events.start_at, a task's due date, or ""
	Reason     string
	Source     []byte // iCalendar or a contact's vCard; none of a delete or a waiting change
	KeptAt     time.Time
}

const keptColumns = `SELECT id, account_id, collection, kind, change, COALESCE(op_id, 0), title, date, reason, source, kept_at
	FROM kept_copies WHERE dismissed = 0`

func scanKept(row rowScanner) (KeptCopy, error) {
	var c KeptCopy
	var at string
	if err := row.Scan(&c.ID, &c.AccountID, &c.Collection, &c.Kind, &c.Change, &c.OpID, &c.Title, &c.Date, &c.Reason, &c.Source, &at); err != nil {
		return KeptCopy{}, err
	}
	var err error
	c.KeptAt, err = ParseTime(at)
	return c, err
}

// keptText is s as kept.list can always send it: valid UTF-8 and at most
// 500 bytes, as one text it cannot send would hide every notice. The
// source keeps the whole of a title.
func keptText(s string) string {
	const limit = 500
	short := s[:min(len(s), limit)]
	for i := 0; len(short) < len(s) && i < utf8.UTFMax-1 && !utf8.RuneStart(s[len(short)]); i++ {
		short = short[:len(short)-1]
	}
	if len(short) < len(s) {
		short += "…"
	}
	return strings.ToValidUTF8(short, "\uFFFD")
}

// KeepCopy stores a copy, under an ID never used before, and emits
// api.KeptChanged.
func (t *Tx) KeepCopy(ctx context.Context, c KeptCopy) error {
	if _, err := t.ExecContext(ctx, `INSERT INTO kept_copies
		(account_id, collection, kind, change, op_id, title, date, reason, source, kept_at)
		VALUES (?, ?, ?, ?, NULLIF(?, 0), ?, ?, ?, COALESCE(?, x''), ?)`,
		c.AccountID, keptText(c.Collection), c.Kind, cmp.Or(c.Change, api.KeptChangeCreate), c.OpID,
		keptText(c.Title), c.Date, keptText(c.Reason), c.Source, FormatTime(t.Now())); err != nil {
		return fmt.Errorf("keep copy: %w", err)
	}
	return t.Emit(ctx, api.KeptChanged{AccountID: c.AccountID})
}

// dropLateNotices deletes the notices that changes wait, when the changes
// where selects end or have nothing left to write.
func (t *Tx) dropLateNotices(ctx context.Context, where string, args ...any) error {
	var account int64
	err := t.QueryRowContext(ctx, `SELECT account_id FROM kept_copies WHERE op_id IN (SELECT id FROM pim_ops WHERE `+where+`)`, args...).Scan(&account)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil {
		_, err = t.ExecContext(ctx, `DELETE FROM kept_copies WHERE op_id IN (SELECT id FROM pim_ops WHERE `+where+`)`, args...)
	}
	if err != nil {
		return fmt.Errorf("drop late notices: %w", err)
	}
	return t.Emit(ctx, api.KeptChanged{AccountID: account})
}

// KeptCopies returns every kept copy not dismissed, oldest first.
func (d *DB) KeptCopies(ctx context.Context) ([]KeptCopy, error) {
	rows, err := d.db.QueryContext(ctx, keptColumns+` ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("kept copies: %w", err)
	}
	defer rows.Close()
	var out []KeptCopy
	for rows.Next() {
		c, err := scanKept(rows)
		if err != nil {
			return nil, fmt.Errorf("kept copies: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// KeptCopy returns one kept copy, or ErrNotFound.
func (d *DB) KeptCopy(ctx context.Context, id int64) (KeptCopy, error) {
	c, err := scanKept(d.db.QueryRowContext(ctx, keptColumns+` AND id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return KeptCopy{}, ErrNotFound
	}
	if err != nil {
		return KeptCopy{}, fmt.Errorf("kept copy %d: %w", id, err)
	}
	return c, nil
}

// DropKeptCopy dismisses one kept copy and emits api.KeptChanged;
// ErrNotFound when it is gone. A waiting change's row is hidden until the
// change ends; any other is deleted.
func (t *Tx) DropKeptCopy(ctx context.Context, id int64) error {
	var account int64
	err := t.QueryRowContext(ctx, `UPDATE kept_copies SET dismissed = 1 WHERE id = ? AND dismissed = 0 RETURNING account_id`, id).Scan(&account)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err == nil {
		_, err = t.ExecContext(ctx, `DELETE FROM kept_copies WHERE id = ? AND op_id IS NULL`, id)
	}
	if err != nil {
		return fmt.Errorf("drop kept copy: %w", err)
	}
	return t.Emit(ctx, api.KeptChanged{AccountID: account})
}
