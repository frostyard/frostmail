package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/frostyard/frostmail/api"
)

// KeptCopy is a kept_copies row: a new event, contact or task whose
// creation failed for good, apart from the synced ones (ADR-0080).
type KeptCopy struct {
	ID         int64
	AccountID  int64
	Collection string // its name
	Kind       api.KeptKind
	Title      string
	Date       string // an event's start as events.start_at, a task's due date, or ""
	Reason     string
	Source     []byte // iCalendar, or a contact's vCard
	KeptAt     time.Time
}

const keptColumns = `SELECT id, account_id, collection, kind, title, date, reason, source, kept_at FROM kept_copies`

func scanKept(row rowScanner) (KeptCopy, error) {
	var c KeptCopy
	var at string
	if err := row.Scan(&c.ID, &c.AccountID, &c.Collection, &c.Kind, &c.Title, &c.Date, &c.Reason, &c.Source, &at); err != nil {
		return KeptCopy{}, err
	}
	var err error
	c.KeptAt, err = ParseTime(at)
	return c, err
}

// KeepCopy stores a copy, under an ID never used before, and emits
// api.KeptChanged.
func (t *Tx) KeepCopy(ctx context.Context, c KeptCopy) error {
	if _, err := t.ExecContext(ctx, `INSERT INTO kept_copies
		(account_id, collection, kind, title, date, reason, source, kept_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.AccountID, c.Collection, c.Kind, c.Title, c.Date, c.Reason, c.Source, FormatTime(t.Now())); err != nil {
		return fmt.Errorf("keep copy: %w", err)
	}
	return t.Emit(ctx, api.KeptChanged{AccountID: c.AccountID})
}

// KeptCopies returns every kept copy, oldest first.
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
	c, err := scanKept(d.db.QueryRowContext(ctx, keptColumns+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return KeptCopy{}, ErrNotFound
	}
	if err != nil {
		return KeptCopy{}, fmt.Errorf("kept copy %d: %w", id, err)
	}
	return c, nil
}

// DropKeptCopy deletes one kept copy and emits api.KeptChanged;
// ErrNotFound when it is gone.
func (t *Tx) DropKeptCopy(ctx context.Context, id int64) error {
	var account int64
	err := t.QueryRowContext(ctx, `DELETE FROM kept_copies WHERE id = ? RETURNING account_id`, id).Scan(&account)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("drop kept copy: %w", err)
	}
	return t.Emit(ctx, api.KeptChanged{AccountID: account})
}
