package store

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
)

// DraftContent is what a compose window edits (api.DraftContent).
type DraftContent struct {
	IdentityID int64     `json:"identityId"`
	To         []Address `json:"to"`
	Cc         []Address `json:"cc"`
	Bcc        []Address `json:"bcc"`
	Subject    string    `json:"subject"`
	HTML       string    `json:"html"`
}

// DraftAttachment is a file attached to a draft, kept in the blob store.
type DraftAttachment struct {
	ID          int64
	BlobID      string
	Filename    string
	ContentType string
	Size        int64
}

// Draft is a message being written (docs/design/send.md, Drafts).
type Draft struct {
	ID          int64
	AccountID   int64
	Kind        string // new, reply, replyall, forward
	SourceID    int64  // the message replied to or forwarded; 0 for none
	Content     DraftContent
	Attachments []DraftAttachment // in the order they were added
	MessageID   string            // without angle brackets; the sent message keeps it
	InReplyTo   string
	References  []string
	ServerUID   uint32    // the copy in the Drafts mailbox; 0 before the first save
	SavedAt     time.Time // when that copy was written; zero before the first save
	// ServerMailbox and ServerUIDValidity bind ServerUID to the mailbox and
	// the UIDVALIDITY it was saved in (ADR-0065); 0 when not known.
	ServerMailbox     int64
	ServerUIDValidity uint32
	UpdatedAt         time.Time
	CreatedAt         time.Time
}

// DraftCopy names a draft's server copy: a UID within 1 UIDVALIDITY of 1
// mailbox (ADR-0065).
type DraftCopy struct {
	Mailbox     int64
	UIDValidity uint32
	UID         uint32
}

// Bound reports whether the copy is known in full. maild deletes only a
// bound copy: a UID alone can name another message.
func (c DraftCopy) Bound() bool { return c.Mailbox != 0 && c.UIDValidity != 0 && c.UID != 0 }

// ServerCopy is the draft's server copy, bound or not.
func (d Draft) ServerCopy() DraftCopy {
	return DraftCopy{Mailbox: d.ServerMailbox, UIDValidity: d.ServerUIDValidity, UID: d.ServerUID}
}

// draftCols are the drafts columns scanDraft reads, in order.
const draftCols = `id, account_id, kind, source_id, content_json, msgid_hdr, in_reply_to,
	refs_json, server_uid, saved_at, updated_at, created_at, server_mailbox, server_uidvalidity`

// draftSelect is the base SELECT for a full draft row.
const draftSelect = `SELECT ` + draftCols + ` FROM drafts`

// CreateDraft stores a new draft with created_at and updated_at set to the
// transaction clock truncated to the millisecond; d.ID, ServerUID and
// SavedAt are ignored. It returns the stored draft as GetDraft reads it,
// with the new ID.
func (t *Tx) CreateDraft(ctx context.Context, d Draft) (Draft, error) {
	now := FormatTime(t.Now().Truncate(time.Millisecond))
	content, err := json.Marshal(d.Content)
	if err != nil {
		return Draft{}, fmt.Errorf("create draft: %w", err)
	}
	refs, err := marshalRefs(d.References)
	if err != nil {
		return Draft{}, fmt.Errorf("create draft: %w", err)
	}
	var id int64
	err = t.QueryRowContext(ctx, `INSERT INTO drafts (account_id, kind, source_id, content_json,
		msgid_hdr, in_reply_to, refs_json, updated_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		d.AccountID, d.Kind, nullInt64(d.SourceID), string(content),
		d.MessageID, d.InReplyTo, refs, now, now).Scan(&id)
	if err != nil {
		return Draft{}, fmt.Errorf("create draft: %w", err)
	}
	return getDraftRow(ctx, t, id)
}

// GetDraft returns one draft with its attachments in insertion order (by
// ID), nil attachments when there are none. A missing draft is an error
// wrapping ErrNotFound.
func (d *DB) GetDraft(ctx context.Context, id int64) (Draft, error) {
	return getDraftRow(ctx, d.db, id)
}

// ListDrafts lists the drafts of an account (every account when accountID
// is 0), newest updated_at first, then higher ID first, each with its
// attachments.
func (d *DB) ListDrafts(ctx context.Context, accountID int64) ([]Draft, error) {
	query := draftSelect
	var args []any
	if accountID != 0 {
		query += ` WHERE account_id = ?`
		args = append(args, accountID)
	}
	query += ` ORDER BY updated_at DESC, id DESC`
	drafts, err := queryDrafts(ctx, d.db, query, args...)
	if err != nil {
		return nil, err
	}
	if err := attachDrafts(ctx, d.db, drafts); err != nil {
		return nil, err
	}
	return drafts, nil
}

// UnsavedDrafts lists, as ListDrafts does, the drafts no stored message of
// their account holds (none has their Message-ID) and the Outbox does not
// hold (no queued, sending or failed row): those a Drafts mailbox lists
// as not yet saved until their server copy arrives (docs/design/send.md).
func (d *DB) UnsavedDrafts(ctx context.Context, accountID int64) ([]Draft, error) {
	query := draftSelect + ` WHERE NOT EXISTS (SELECT 1 FROM messages m
 WHERE m.account_id = drafts.account_id AND m.msgid_hdr = drafts.msgid_hdr AND m.deleted = 0)
 AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.draft_id = drafts.id AND o.state IN ('queued', 'sending', 'failed'))`
	var args []any
	if accountID != 0 {
		query += ` AND account_id = ?`
		args = append(args, accountID)
	}
	query += ` ORDER BY updated_at DESC, id DESC`
	drafts, err := queryDrafts(ctx, d.db, query, args...)
	if err != nil {
		return nil, err
	}
	if err := attachDrafts(ctx, d.db, drafts); err != nil {
		return nil, err
	}
	return drafts, nil
}

// UpdateDraftContent replaces a draft's content, sets updated_at to the
// transaction clock (see bumpUpdatedAt) and returns the draft as stored. A
// missing draft is an error wrapping ErrNotFound.
func (t *Tx) UpdateDraftContent(ctx context.Context, id int64, c DraftContent) (Draft, error) {
	content, err := json.Marshal(c)
	if err != nil {
		return Draft{}, fmt.Errorf("update draft %d: %w", id, err)
	}
	now := FormatTime(t.Now().Truncate(time.Millisecond))
	res, err := t.ExecContext(ctx, `UPDATE drafts SET content_json = ?, `+bumpUpdatedAt+` WHERE id = ?`,
		string(content), now, now, id)
	if err != nil {
		return Draft{}, fmt.Errorf("update draft %d: %w", id, err)
	}
	if err := oneRow(res, fmt.Sprintf("update draft %d", id)); err != nil {
		return Draft{}, err
	}
	return getDraftRow(ctx, t, id)
}

// DeleteDraft returns the draft as it was, attachments and server copy
// included, then deletes it; its attachments go with it through the
// foreign key cascade. A missing draft is an error wrapping ErrNotFound.
func (t *Tx) DeleteDraft(ctx context.Context, id int64) (Draft, error) {
	dr, err := getDraftRow(ctx, t, id)
	if err != nil {
		return Draft{}, err
	}
	if _, err := t.ExecContext(ctx, `DELETE FROM drafts WHERE id = ?`, id); err != nil {
		return Draft{}, fmt.Errorf("delete draft %d: %w", id, err)
	}
	return dr, nil
}

// AddDraftAttachment attaches a stored blob to a draft and returns it with
// its new ID.
func (t *Tx) AddDraftAttachment(ctx context.Context, draftID int64, a DraftAttachment) (DraftAttachment, error) {
	var id int64
	err := t.QueryRowContext(ctx, `INSERT INTO draft_attachments (draft_id, blob_id, filename,
		content_type, size) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		draftID, a.BlobID, a.Filename, a.ContentType, a.Size).Scan(&id)
	if err != nil {
		return DraftAttachment{}, fmt.Errorf("add draft attachment: %w", err)
	}
	a.ID = id
	return a, nil
}

// RemoveDraftAttachment deletes an attachment only if it belongs to the
// given draft; otherwise, or when it is missing, it returns an error
// wrapping ErrNotFound.
func (t *Tx) RemoveDraftAttachment(ctx context.Context, draftID, attachmentID int64) error {
	res, err := t.ExecContext(ctx, `DELETE FROM draft_attachments WHERE id = ? AND draft_id = ?`,
		attachmentID, draftID)
	if err != nil {
		return fmt.Errorf("remove draft attachment %d: %w", attachmentID, err)
	}
	if err := oneRow(res, fmt.Sprintf("draft attachment %d", attachmentID)); err != nil {
		return err
	}
	return nil
}

// DraftsToSave lists the account's drafts (every account when accountID is
// 0) whose updated_at is at or before quietBefore and whose server copy is
// missing or older than the content, oldest updated_at first, then lower
// ID, each with its attachments.
func (d *DB) DraftsToSave(ctx context.Context, accountID int64, quietBefore time.Time) ([]Draft, error) {
	query := draftSelect + ` WHERE updated_at <= ? AND (saved_at IS NULL OR saved_at < updated_at)`
	args := []any{FormatTime(quietBefore)}
	if accountID != 0 {
		query += ` AND account_id = ?`
		args = append(args, accountID)
	}
	query += ` ORDER BY updated_at ASC, id ASC`
	drafts, err := queryDrafts(ctx, d.db, query, args...)
	if err != nil {
		return nil, err
	}
	if err := attachDrafts(ctx, d.db, drafts); err != nil {
		return nil, err
	}
	return drafts, nil
}

// SetDraftServerCopy records a draft's server copy UID and the time it was
// written, with no mailbox and no UIDVALIDITY: a copy maild never deletes.
// A missing draft is an error wrapping ErrNotFound.
func (t *Tx) SetDraftServerCopy(ctx context.Context, id int64, uid uint32, savedAt time.Time) error {
	return t.SetDraftServerCopyIn(ctx, id, DraftCopy{UID: uid}, savedAt)
}

// SetDraftServerCopyIn records a draft's server copy, with the mailbox and
// the UIDVALIDITY its UID belongs to, and the time it was written. A
// missing draft is an error wrapping ErrNotFound.
func (t *Tx) SetDraftServerCopyIn(ctx context.Context, id int64, c DraftCopy, savedAt time.Time) error {
	res, err := t.ExecContext(ctx, `UPDATE drafts SET server_uid = ?, server_mailbox = ?,
		server_uidvalidity = ?, saved_at = ? WHERE id = ?`,
		c.UID, nullInt64(c.Mailbox), nullInt64(int64(c.UIDValidity)), FormatTime(savedAt.Truncate(time.Millisecond)), id)
	if err != nil {
		return fmt.Errorf("set draft server copy %d: %w", id, err)
	}
	if err := oneRow(res, fmt.Sprintf("draft %d", id)); err != nil {
		return err
	}
	return nil
}

// getDraftRow reads one draft by ID with its attachments, closing the
// drafts rows before loading them. A missing draft wraps ErrNotFound.
func getDraftRow(ctx context.Context, q querier, id int64) (Draft, error) {
	drafts, err := queryDrafts(ctx, q, draftSelect+` WHERE id = ? LIMIT 1`, id)
	if err != nil {
		return Draft{}, err
	}
	if len(drafts) == 0 {
		return Draft{}, fmt.Errorf("draft %d: %w", id, ErrNotFound)
	}
	dr := drafts[0]
	atts, err := loadDraftAttachments(ctx, q, id)
	if err != nil {
		return Draft{}, err
	}
	dr.Attachments = atts
	return dr, nil
}

// queryDrafts runs a drafts query and returns every row scanned, closing
// the rows before returning.
func queryDrafts(ctx context.Context, q querier, query string, args ...any) ([]Draft, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("drafts: %w", err)
	}
	defer rows.Close()
	var out []Draft
	for rows.Next() {
		dr, err := scanDraft(rows)
		if err != nil {
			return nil, fmt.Errorf("drafts: %w", err)
		}
		out = append(out, dr)
	}
	return out, rows.Err()
}

// attachDrafts loads each draft's attachments, after the drafts rows are
// closed.
func attachDrafts(ctx context.Context, q querier, drafts []Draft) error {
	for i := range drafts {
		atts, err := loadDraftAttachments(ctx, q, drafts[i].ID)
		if err != nil {
			return err
		}
		drafts[i].Attachments = atts
	}
	return nil
}

// loadDraftAttachments returns a draft's attachments in insertion order
// (by ID), nil when there are none.
func loadDraftAttachments(ctx context.Context, q querier, draftID int64) ([]DraftAttachment, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, blob_id, filename, content_type, size
		FROM draft_attachments WHERE draft_id = ? ORDER BY id`, draftID)
	if err != nil {
		return nil, fmt.Errorf("attachments of draft %d: %w", draftID, err)
	}
	defer rows.Close()
	var out []DraftAttachment
	for rows.Next() {
		var a DraftAttachment
		if err := rows.Scan(&a.ID, &a.BlobID, &a.Filename, &a.ContentType, &a.Size); err != nil {
			return nil, fmt.Errorf("attachments of draft %d: %w", draftID, err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// scanDraft scans draftCols from a row into a Draft.
func scanDraft(row rowScanner) (Draft, error) {
	var (
		dr          Draft
		sourceID    sql.NullInt64
		contentJSON string
		refsJSON    string
		serverUID   sql.NullInt64
		serverBox   sql.NullInt64
		serverValid sql.NullInt64
		savedAt     sql.NullString
		updatedAt   string
		createdAt   string
	)
	if err := row.Scan(&dr.ID, &dr.AccountID, &dr.Kind, &sourceID, &contentJSON,
		&dr.MessageID, &dr.InReplyTo, &refsJSON, &serverUID, &savedAt, &updatedAt, &createdAt,
		&serverBox, &serverValid); err != nil {
		return Draft{}, err
	}
	dr.SourceID = sourceID.Int64
	dr.ServerUID = uint32(serverUID.Int64)
	dr.ServerMailbox = serverBox.Int64
	dr.ServerUIDValidity = uint32(serverValid.Int64)
	if err := json.Unmarshal([]byte(contentJSON), &dr.Content); err != nil {
		return Draft{}, fmt.Errorf("content of draft %d: %w", dr.ID, err)
	}
	refs, err := decodeStrings(refsJSON)
	if err != nil {
		return Draft{}, fmt.Errorf("refs of draft %d: %w", dr.ID, err)
	}
	dr.References = refs
	var perr error
	if dr.UpdatedAt, perr = ParseTime(updatedAt); perr != nil {
		return Draft{}, fmt.Errorf("updated_at of draft %d: %w", dr.ID, perr)
	}
	if dr.CreatedAt, perr = ParseTime(createdAt); perr != nil {
		return Draft{}, fmt.Errorf("created_at of draft %d: %w", dr.ID, perr)
	}
	if savedAt.Valid {
		if dr.SavedAt, perr = ParseTime(savedAt.String); perr != nil {
			return Draft{}, fmt.Errorf("saved_at of draft %d: %w", dr.ID, perr)
		}
	}
	return dr, nil
}

// marshalRefs encodes References as a JSON array, "[]" when empty.
func marshalRefs(refs []string) (string, error) {
	if refs == nil {
		refs = []string{}
	}
	b, err := json.Marshal(refs)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// nullInt64 returns nil for 0 so a zero value is stored as NULL.
func nullInt64(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// oneRow reports ErrNotFound when a statement affected no rows.
func oneRow(res sql.Result, what string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if n == 0 {
		return fmt.Errorf("%s: %w", what, ErrNotFound)
	}
	return nil
}

// RecordDraftMove records that draft.move replaced draft oldID with draft
// newID (ADR-0065). Call it before oldID is deleted: the IDs that moved to
// oldID earlier then name newID too, so each old ID names the draft that
// holds its content now.
func (t *Tx) RecordDraftMove(ctx context.Context, oldID, newID int64) error {
	if _, err := t.ExecContext(ctx, `UPDATE draft_moves SET new_id = ? WHERE new_id = ?`, newID, oldID); err != nil {
		return fmt.Errorf("record draft move %d: %w", oldID, err)
	}
	if _, err := t.ExecContext(ctx, `INSERT OR REPLACE INTO draft_moves (old_id, new_id) VALUES (?, ?)`, oldID, newID); err != nil {
		return fmt.Errorf("record draft move %d: %w", oldID, err)
	}
	return nil
}

// MovedDraft returns the ID of the draft that holds a moved draft's
// content now. It wraps ErrNotFound when id was never moved, or when that
// draft is gone (deleted or sent: its rows go with it).
func (t *Tx) MovedDraft(ctx context.Context, id int64) (int64, error) {
	var next int64
	err := t.QueryRowContext(ctx, `SELECT new_id FROM draft_moves WHERE old_id = ?`, id).Scan(&next)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("draft %d was not moved: %w", id, ErrNotFound)
	}
	if err != nil {
		return 0, fmt.Errorf("moved draft %d: %w", id, err)
	}
	return next, nil
}
