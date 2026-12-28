package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// PIMOp is a pim_ops row: a change made here to a contact, event or task,
// waiting to be written to the server (docs/design/pim.md, Writes).
type PIMOp struct {
	ID           int64
	AccountID    int64
	CollectionID int64
	ObjectID     *int64 // nil once a delete removed the object
	Kind         string // put, delete, tasks.insert, tasks.patch, tasks.delete
	Href         string
	IfMatch      string // the ETag the change was made on; "" creates
	Payload      string // the patch as JSON, to apply again after a 412
	State        string // queued, running, failed
	Attempts     int
	NextTryAt    time.Time
	LastError    string
	Answer       string // nonempty after a create was accepted, pending read-back
}

// QueuePIMOp queues a change, due at op.NextTryAt or now when that is
// zero, and returns its ID.
func (t *Tx) QueuePIMOp(ctx context.Context, op PIMOp) (int64, error) {
	if op.Payload == "" {
		op.Payload = "{}"
	}
	now := FormatTime(t.Now())
	due := now
	if !op.NextTryAt.IsZero() {
		due = FormatTime(op.NextTryAt)
	}
	res, err := t.ExecContext(ctx, `INSERT INTO pim_ops
		(account_id, collection_id, object_id, kind, href, if_match, payload_json, next_try_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		op.AccountID, op.CollectionID, op.ObjectID, op.Kind, op.Href, op.IfMatch, op.Payload, due, now)
	if err != nil {
		return 0, fmt.Errorf("queue pim op: %w", err)
	}
	return res.LastInsertId()
}

// DuePIMOps returns an account's queued changes that are due at now, oldest
// first.
func (d *DB) DuePIMOps(ctx context.Context, accountID int64, now time.Time) ([]PIMOp, error) {
	return queuedPIMOps(ctx, d.db, `account_id = ? AND next_try_at <= ?`, accountID, FormatTime(now))
}

// WaitingPIMOps returns an account's queued changes, oldest first.
func (t *Tx) WaitingPIMOps(ctx context.Context, accountID int64) ([]PIMOp, error) {
	return queuedPIMOps(ctx, t, `account_id = ?`, accountID)
}

// LatePIMOps returns the changes made at or before a time that still wait
// and have no notice (KeptCopy.OpID), oldest first: of an item the oldest
// one only, and of a move the put its delete waits for.
func (t *Tx) LatePIMOps(ctx context.Context, madeBy time.Time) ([]PIMOp, error) {
	return queuedPIMOps(ctx, t, `created_at <= ? AND NOT EXISTS (SELECT 1 FROM kept_copies k WHERE k.op_id = pim_ops.id)
		AND NOT EXISTS (SELECT 1 FROM pim_ops o WHERE o.state = 'queued' AND o.object_id = pim_ops.object_id AND o.id < pim_ops.id)
		AND NOT EXISTS (SELECT 1 FROM pim_ops o
			WHERE o.id = iif(json_valid(pim_ops.payload_json), json_extract(pim_ops.payload_json, '$.after'), NULL))`, FormatTime(madeBy))
}

func queuedPIMOps(ctx context.Context, q collectionReader, where string, args ...any) ([]PIMOp, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, account_id, collection_id, object_id, kind, href, if_match,
		payload_json, state, attempts, next_try_at, last_error, answer_json
		FROM pim_ops WHERE state = 'queued' AND `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, fmt.Errorf("queued pim ops: %w", err)
	}
	defer rows.Close()
	var out []PIMOp
	for rows.Next() {
		var (
			op   PIMOp
			obj  sql.NullInt64
			next string
		)
		if err := rows.Scan(&op.ID, &op.AccountID, &op.CollectionID, &obj, &op.Kind, &op.Href, &op.IfMatch,
			&op.Payload, &op.State, &op.Attempts, &next, &op.LastError, &op.Answer); err != nil {
			return nil, fmt.Errorf("queued pim ops: %w", err)
		}
		if obj.Valid {
			op.ObjectID = &obj.Int64
		}
		if op.NextTryAt, err = ParseTime(next); err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	return out, rows.Err()
}

// DonePIMOp removes a change that ended, with the notice that it waits.
func (t *Tx) DonePIMOp(ctx context.Context, id int64) error {
	if err := t.dropLateNotices(ctx, `id = ?`, id); err != nil {
		return err
	}
	if _, err := t.ExecContext(ctx, `DELETE FROM pim_ops WHERE id = ?`, id); err != nil {
		return fmt.Errorf("done pim op: %w", err)
	}
	return nil
}

// SavePIMOpAnswer records a create's response before reading it back.
// Match the original href too: SQLite can reuse the ID of a discarded row.
func (t *Tx) SavePIMOpAnswer(ctx context.Context, op PIMOp, answer string) (bool, error) {
	res, err := t.ExecContext(ctx, `UPDATE pim_ops SET answer_json = ? WHERE id = ? AND href = ?`, answer, op.ID, op.Href)
	if err != nil {
		return false, fmt.Errorf("save pim op answer: %w", err)
	}
	n, err := res.RowsAffected()
	return n != 0, err
}

// ClearPIMOpAnswer is for a row rebased to carry only an edit made
// after the create went out.
func (t *Tx) ClearPIMOpAnswer(ctx context.Context, id int64) error {
	_, err := t.ExecContext(ctx, `UPDATE pim_ops SET answer_json = '' WHERE id = ?`, id)
	return err
}

// HasAcceptedCreateID reports whether a create with a known server ID
// is still awaiting its read-back. It is not a local-only object to drop.
func (t *Tx) HasAcceptedCreateID(ctx context.Context, objectID int64) (bool, error) {
	var has bool
	err := t.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pim_ops WHERE object_id = ?
		AND json_extract(NULLIF(answer_json, ''), '$.id') <> '')`, objectID).Scan(&has)
	return has, err
}

// RetryPIMOp counts a failed attempt and waits until next; with next zero
// the change has failed for good and the server's version stands. It waits
// no longer, so the notice of that goes.
func (t *Tx) RetryPIMOp(ctx context.Context, id int64, next time.Time, errText string) error {
	state, nextAt := "queued", FormatTime(next)
	if next.IsZero() {
		state, nextAt = "failed", FormatTime(t.Now())
		if err := t.dropLateNotices(ctx, `id = ?`, id); err != nil {
			return err
		}
	}
	_, err := t.ExecContext(ctx, `UPDATE pim_ops SET state = ?, attempts = attempts + 1, next_try_at = ?, last_error = ?
		WHERE id = ?`, state, nextAt, errText, id)
	if err != nil {
		return fmt.Errorf("retry pim op: %w", err)
	}
	return nil
}

// RebasePIMOps moves the waiting changes made on one version of an object
// (its href and the ETag they were made on) to the version a write left,
// the change written among them, and returns how many it moved.
func (t *Tx) RebasePIMOps(ctx context.Context, collectionID int64, href, ifMatch, newHref, newETag string) (int64, error) {
	res, err := t.ExecContext(ctx, `UPDATE pim_ops SET href = ?, if_match = ?
		WHERE collection_id = ? AND href = ? AND if_match = ? AND state = 'queued'`,
		newHref, newETag, collectionID, href, ifMatch)
	if err != nil {
		return 0, fmt.Errorf("rebase pim ops: %w", err)
	}
	return res.RowsAffected()
}

// SetObjectETag records the ETag the server gave an object Frostmail wrote.
func (t *Tx) SetObjectETag(ctx context.Context, id int64, etag string) error {
	if _, err := t.ExecContext(ctx, `UPDATE objects SET etag = ? WHERE id = ?`, etag, id); err != nil {
		return fmt.Errorf("set object etag: %w", err)
	}
	return nil
}

// PIMOpState is a change's state (queued, running or failed); ok is false
// once it is done and gone.
func (d *DB) PIMOpState(ctx context.Context, id int64) (state string, ok bool, err error) {
	err = d.db.QueryRowContext(ctx, `SELECT state FROM pim_ops WHERE id = ?`, id).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("pim op state: %w", err)
	}
	return state, true, nil
}

// DropDeletesAfter removes the deletes waiting for a put (a move's,
// ADR-0030) when the server refused it, and returns their collections.
func (t *Tx) DropDeletesAfter(ctx context.Context, putID int64) ([]int64, error) {
	rows, err := t.QueryContext(ctx, `SELECT id, collection_id FROM pim_ops
		WHERE kind = 'delete' AND state = 'queued' AND json_extract(payload_json, '$.after') = ?`, putID)
	if err != nil {
		return nil, fmt.Errorf("deletes after: %w", err)
	}
	var ids, cols []int64
	for rows.Next() {
		var id, col int64
		if err := rows.Scan(&id, &col); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("deletes after: %w", err)
		}
		ids, cols = append(ids, id), append(cols, col)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("deletes after: %w", err)
	}
	for _, id := range ids {
		if err := t.DonePIMOp(ctx, id); err != nil {
			return nil, err
		}
	}
	return cols, nil
}
