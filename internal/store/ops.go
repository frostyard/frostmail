package store

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
)

// Op is a queued offline action (docs/design/sync.md, offline actions). Its
// payload is owned by the sync engine.
type Op struct {
	ID        int64
	AccountID int64
	Kind      string // flags, move, expunge, delete
	Payload   []byte
	Attempts  int
	CreatedAt time.Time
}

// ObserveQueuedMessages calls observe for each successful QueueOp in this
// transaction, with the message IDs it covers. The caller must not report
// these ops as committed unless the transaction succeeds.
func (t *Tx) ObserveQueuedMessages(observe func([]int64)) { t.queuedMessages = observe }

// QueueOp records an action to replay against the server. messages are the
// messages it covers: until the action is deleted or fails, UpdateFlags
// leaves their flags alone.
func (t *Tx) QueueOp(ctx context.Context, accountID int64, kind string, payload any, messages []int64) (int64, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("queue %s op: %w", kind, err)
	}
	now := FormatTime(t.Now())
	res, err := t.ExecContext(ctx, `INSERT INTO pending_ops (account_id, kind, payload_json, next_try_at, created_at)
		VALUES (?, ?, ?, ?, ?)`, accountID, kind, string(data), now, now)
	if err != nil {
		return 0, fmt.Errorf("queue %s op: %w", kind, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, m := range messages {
		if _, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO pending_op_messages (op_id, message_id) VALUES (?, ?)`, id, m); err != nil {
			return 0, fmt.Errorf("queue %s op: %w", kind, err)
		}
	}
	if t.queuedMessages != nil {
		t.queuedMessages(messages)
	}
	return id, nil
}

// DueOps returns an account's queued actions due by now, oldest first.
func (d *DB) DueOps(ctx context.Context, accountID int64, now time.Time) ([]Op, error) {
	return d.queryOps(ctx, `WHERE account_id = ? AND state = 'queued' AND next_try_at <= ? ORDER BY id`,
		accountID, FormatTime(now))
}

// QueuedOps returns an account's queued actions of one kind, due or not,
// oldest first.
func (d *DB) QueuedOps(ctx context.Context, accountID int64, kind string) ([]Op, error) {
	return d.queryOps(ctx, `WHERE account_id = ? AND state = 'queued' AND kind = ? ORDER BY id`, accountID, kind)
}

func (d *DB) queryOps(ctx context.Context, where string, args ...any) ([]Op, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id, account_id, kind, payload_json, attempts, created_at FROM pending_ops `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("ops: %w", err)
	}
	defer rows.Close()
	var out []Op
	for rows.Next() {
		var op Op
		var payload string
		var created string
		if err := rows.Scan(&op.ID, &op.AccountID, &op.Kind, &payload, &op.Attempts, &created); err != nil {
			return nil, err
		}
		op.CreatedAt, err = ParseTime(created)
		if err != nil {
			return nil, err
		}
		op.Payload = []byte(payload)
		out = append(out, op)
	}
	return out, rows.Err()
}

// DeleteOp removes a replayed action; its messages take the server's flags
// again.
func (t *Tx) DeleteOp(ctx context.Context, id int64) error {
	_, err := t.ExecContext(ctx, `DELETE FROM pending_ops WHERE id = ?`, id)
	return err
}

// FailOp marks an action the server refused; it is not retried, and its
// messages take the server's flags again.
func (t *Tx) FailOp(ctx context.Context, id int64, reason string) error {
	_, err := t.ExecContext(ctx, `UPDATE pending_ops SET state = 'failed', attempts = attempts + 1, last_error = ? WHERE id = ?`, reason, id)
	return err
}

// DeferOp keeps a queued action for a later replay, moving next_try_at and
// counting the attempt.
func (t *Tx) DeferOp(ctx context.Context, id int64, next time.Time) error {
	_, err := t.ExecContext(ctx, `UPDATE pending_ops SET next_try_at = ?, attempts = attempts + 1 WHERE id = ?`,
		FormatTime(next), id)
	return err
}

// FlagChange sets or clears flags; nil fields are left alone. A Color above
// 0 also flags the message; clearing Flagged also clears the color.
type FlagChange struct {
	Seen     *bool
	Flagged  *bool
	Answered *bool
	Color    *int
}

// ChangeFlags applies c to messages and returns the IDs whose flags changed.
func (t *Tx) ChangeFlags(ctx context.Context, ids []int64, c FlagChange) ([]int64, error) {
	var changed []int64
	for _, id := range ids {
		var seen, flagged, answered bool
		var color int
		err := t.QueryRowContext(ctx, `SELECT seen, flagged, answered, flag_color FROM messages WHERE id = ?`, id).Scan(&seen, &flagged, &answered, &color)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("message %d: %w", id, ErrNotFound)
		}
		if err != nil {
			return nil, err
		}
		ns, nf, na, nc := seen, flagged, answered, color
		if c.Seen != nil {
			ns = *c.Seen
		}
		if c.Answered != nil {
			na = *c.Answered
		}
		if c.Flagged != nil {
			nf = *c.Flagged
			if nf && nc == 0 {
				nc = 1
			}
		}
		if c.Color != nil {
			nc = *c.Color
			nf = nc > 0
		}
		if !nf {
			nc = 0
		}
		if ns == seen && nf == flagged && na == answered && nc == color {
			continue
		}
		if _, err := t.ExecContext(ctx, `UPDATE messages SET seen = ?, flagged = ?, answered = ?, flag_color = ? WHERE id = ?`,
			bit(ns), bit(nf), bit(na), nc, id); err != nil {
			return nil, err
		}
		changed = append(changed, id)
	}
	return changed, nil
}

// Membership is a message's place in one mailbox.
type Membership struct {
	MessageID   int64
	AccountID   int64
	MailboxID   int64
	MailboxPath string
	Role        api.MailboxRole
	UID         uint32 // 0 for a label or while a local move is pending
	Pending     bool
}

// Memberships returns the mailboxes holding each message, in message order.
func (t *Tx) Memberships(ctx context.Context, ids []int64) ([]Membership, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := t.QueryContext(ctx, `SELECT mm.message_id, mb.account_id, mb.id, mb.path, mb.role, COALESCE(mm.uid, 0), mm.pending
		FROM message_mailbox mm JOIN mailboxes mb ON mb.id = mm.mailbox_id
		WHERE mm.message_id IN (`+strings.TrimSuffix(strings.Repeat("?, ", len(ids)), ", ")+`)
		ORDER BY mm.message_id, mb.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Membership
	for rows.Next() {
		var m Membership
		var uid int64
		if err := rows.Scan(&m.MessageID, &m.AccountID, &m.MailboxID, &m.MailboxPath, &m.Role, &uid, &m.Pending); err != nil {
			return nil, err
		}
		m.UID = uint32(uid)
		out = append(out, m)
	}
	return out, rows.Err()
}

// MoveMembership moves a message from one mailbox to another locally,
// leaving its UID unknown until the server reports it. The row's added_at
// restarts: the message is new in the mailbox it comes to (ADR-0051).
func (t *Tx) MoveMembership(ctx context.Context, messageID, from, to int64) error {
	_, err := t.ExecContext(ctx, `UPDATE message_mailbox SET mailbox_id = ?, uid = NULL, modseq = NULL, pending = 1, added_at = ?
		WHERE message_id = ? AND mailbox_id = ?`, to, FormatTime(t.Now()), messageID, from)
	return err
}

// SetMembership records a message's mailbox and UID once the server
// confirmed a move (uid 0 leaves it unknown), clearing pending. A row that
// comes to another mailbox restarts its added_at, as MoveMembership's does;
// one that stays keeps the time it had (ADR-0051).
func (t *Tx) SetMembership(ctx context.Context, messageID, mailboxID int64, uid uint32) error {
	var u any
	if uid != 0 {
		u = int64(uid)
	}
	_, err := t.ExecContext(ctx, `UPDATE message_mailbox SET
		added_at = CASE WHEN mailbox_id = ? THEN added_at ELSE ? END,
		mailbox_id = ?, uid = ?, pending = 0 WHERE message_id = ? AND pending = 1`,
		mailboxID, FormatTime(t.Now()), mailboxID, u, messageID)
	return err
}

// MarkDeleted hides messages locally until an expunge is confirmed.
func (t *Tx) MarkDeleted(ctx context.Context, ids []int64) error {
	for _, id := range ids {
		if _, err := t.ExecContext(ctx, `UPDATE messages SET deleted = 1 WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

// ForgetFlagState makes the next reconcile pass of a mailbox fetch every
// flag, so local state the server refused is replaced by the server's.
func (t *Tx) ForgetFlagState(ctx context.Context, mailboxID int64) error {
	_, err := t.ExecContext(ctx, `UPDATE mailboxes SET highestmodseq = 0, server_count = NULL WHERE id = ?`, mailboxID)
	return err
}

// QueuedOp reloads an action after earlier actions may have changed it.
func (d *DB) QueuedOp(ctx context.Context, id int64) (Op, error) {
	ops, err := d.queryOps(ctx, `WHERE id = ? AND state = 'queued'`, id)
	if err != nil {
		return Op{}, err
	}
	if len(ops) == 0 {
		return Op{}, ErrNotFound
	}
	return ops[0], nil
}

// OpsAfter returns the mailbox-message actions following a move, in replay
// order. Use the writer so actions queued while MOVE was on the wire are
// included in the same transaction that hands off its result.
func (t *Tx) OpsAfter(ctx context.Context, accountID, id int64) ([]Op, error) {
	rows, err := t.QueryContext(ctx, `SELECT id, kind, payload_json FROM pending_ops
		WHERE account_id = ? AND id > ? AND state = 'queued' AND kind IN ('move', 'copy', 'expunge', 'flags', 'labels') ORDER BY id`, accountID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ops []Op
	for rows.Next() {
		op := Op{AccountID: accountID}
		if err := rows.Scan(&op.ID, &op.Kind, &op.Payload); err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

// RewriteOp updates the payload and covered messages of a dependent action.
func (t *Tx) RewriteOp(ctx context.Context, id int64, payload any, messages []int64) error {
	if len(messages) == 0 {
		return t.DeleteOp(ctx, id)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := t.ExecContext(ctx, `UPDATE pending_ops SET payload_json = ? WHERE id = ?`, string(data), id); err != nil {
		return err
	}
	if _, err := t.ExecContext(ctx, `DELETE FROM pending_op_messages WHERE op_id = ?`, id); err != nil {
		return err
	}
	for _, m := range messages {
		// A reconcile may have discarded a row of a renumbered mailbox;
		// its queued payload still owns the immutable message fingerprint.
		if _, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO pending_op_messages (op_id, message_id)
			SELECT ?, id FROM messages WHERE id = ?`, id, m); err != nil {
			return err
		}
	}
	return nil
}

// HasQueuedOp reports whether a queued action of one kind covers a message.
func (t *Tx) HasQueuedOp(ctx context.Context, messageID int64, kind string) (bool, error) {
	var queued bool
	err := t.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pending_op_messages pm JOIN pending_ops p ON p.id = pm.op_id
		WHERE pm.message_id = ? AND p.kind = ? AND p.state = 'queued')`, messageID, kind).Scan(&queued)
	return queued, err
}
