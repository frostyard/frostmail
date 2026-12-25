package store

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"

	"github.com/frostyard/frostmail/api"
)

// NewIMAPIdentities keeps only candidates with an identifiable Message-ID
// not already known to this account. Call before assigning threads: thread_refs
// can still know the source of a server-side move after its row is gone.
func (t *Tx) NewIMAPIdentities(ctx context.Context, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	return queryIDs(ctx, t, "new IMAP identities", `SELECT m.id FROM messages m
		WHERE m.id IN (SELECT value FROM json_each(?)) AND m.msgid_hdr <> ''
		AND NOT EXISTS (SELECT 1 FROM thread_refs r WHERE r.account_id = m.account_id AND r.msgid_hdr = m.msgid_hdr)
		AND NOT EXISTS (SELECT 1 FROM messages known WHERE known.account_id = m.account_id
			AND known.msgid_hdr = m.msgid_hdr AND known.id < m.id)`, string(encoded))
}

// ViewSnapshot reads a threaded view, its arrival provenance and the log
// cursor in one snapshot. A commit that lands during recompute is observed
// with both its row and its provenance, or with neither.
func (d *DB) ViewSnapshot(ctx context.Context, f ViewFilter, previous []int64, since int64) ([]int64, int64, []api.ViewArrival, error) {
	if !f.Threads {
		ids, err := d.ViewIDs(ctx, f)
		return ids, 0, nil, err
	}
	where, args, err := d.viewWhere(ctx, f)
	if err != nil {
		return nil, 0, nil, err
	}
	tx, err := d.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, nil, fmt.Errorf("view snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name = 'changes'), 0)`).Scan(&seq); err != nil {
		return nil, 0, nil, fmt.Errorf("view snapshot cursor: %w", err)
	}
	ids, err := queryIDs(ctx, tx, "view ids", viewIDsSQL(f, where), args...)
	if err != nil || len(previous) == 0 || len(ids) == 0 || seq <= since {
		return ids, seq, nil, err
	}
	arrivals, err := viewArrivals(ctx, tx, where, args, previous, ids, since)
	return ids, seq, arrivals, err
}

func viewArrivals(ctx context.Context, tx *sql.Tx, where string, args []any, previous, ids []int64, since int64) ([]api.ViewArrival, error) {
	next := make(map[int64]int64, len(ids))
	for i, id := range ids {
		next[id] = int64(i)
	}
	var departed []int64
	old := make(map[int64]bool, len(previous))
	for _, id := range previous {
		old[id] = true
		if _, ok := next[id]; !ok {
			departed = append(departed, id)
		}
	}
	if len(departed) == 0 {
		return nil, nil
	}
	var inserted []int64
	for _, id := range ids {
		if !old[id] {
			inserted = append(inserted, id)
		}
	}
	if len(inserted) == 0 {
		return nil, nil
	}
	addedJSON, err := json.Marshal(inserted)
	if err != nil {
		return nil, err
	}
	departedJSON, err := json.Marshal(departed)
	if err != nil {
		return nil, err
	}
	// Reapply the view's exact filters, including its Unread keep set, to
	// the old representative. A simultaneous move or filter change must
	// not be mistaken for a displacement by the new reply.
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT m.id, arrived.id
		FROM changes c, json_each(c.data, '$.arrived') a
		JOIN messages arrived ON arrived.id = a.value
		JOIN messages m ON m.thread_id = arrived.thread_id
		WHERE c.seq > ? AND c.event = 'message.changed'
		AND arrived.id IN (SELECT value FROM json_each(?))
		AND m.id IN (SELECT value FROM json_each(?))
		AND (arrived.msgid_hdr = '' OR NOT EXISTS (
			SELECT 1 FROM messages known WHERE known.account_id = arrived.account_id
			AND known.msgid_hdr = arrived.msgid_hdr AND known.id < arrived.id
		)) AND `+where, append([]any{since, string(addedJSON), string(departedJSON)}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("view arrivals: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var arrivals []api.ViewArrival
	for rows.Next() {
		var a api.ViewArrival
		if err := rows.Scan(&a.PreviousID, &a.ID); err != nil {
			return nil, err
		}
		a.Index = next[a.ID]
		arrivals = append(arrivals, a)
	}
	return arrivals, rows.Err()
}
