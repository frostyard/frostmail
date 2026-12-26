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

// ViewFilter selects the messages of a view (api.ViewQuery). Zero fields do
// not filter.
type ViewFilter struct {
	AccountID int64
	// Accounts, when not nil, keeps only these accounts' messages, whatever
	// else the filter says. An
	// empty, non-nil list keeps none.
	Accounts  []int64
	MailboxID int64
	Unread    *bool // true: unseen only; false: seen only
	Flagged   *bool
	Role      string // a mailbox role (api.MailboxRole), in any account
	Threads   bool   // one row per thread: its newest matching non-draft
	// Keep lists messages that match even when Unread does not: the rows of
	// an open view, which stay when they are read (or marked unread).
	Keep []int64

	// A search (docs/specs/search.md), as internal/search parses it.
	Match         string    // FTS5 expression every message must match
	Exclude       string    // FTS5 expression no message may match
	HasAttachment *bool     // has:attachment
	After, Before time.Time // arrival in [After, Before)
	Roles         []string  // in: any of these mailbox roles

	// Conditions (ADR-0023), compiled each time the view is computed so
	// relative dates move along; checked with CheckConditions first.
	Conditions *api.Conditions
	// Filter is more conditions that must also hold (the filter bar's).
	Filter *api.Conditions
	// SmartMailboxID lists a smart mailbox, read each time so an edit
	// shows at the next recompute; an unknown one lists nothing.
	SmartMailboxID int64

	// Sort orders the rows by an api.ViewSort other than date; Ascending
	// puts the lowest first. Ties keep viewOrder.
	Sort      string
	Ascending bool
}

// sortKeys are the SQL of each api.ViewSort, over messages m.
var sortKeys = map[string]string{
	"date":        `m.list_date`,
	"from":        `lower(CASE WHEN m.from_name <> '' THEN m.from_name ELSE m.from_addr END)`,
	"to":          `lower(COALESCE(NULLIF(json_extract(m.to_json, '$[0].name'), ''), json_extract(m.to_json, '$[0].addr'), ''))`,
	"subject":     `lower(m.subject_norm)`,
	"size":        `m.size`,
	"flags":       `m.flagged * 8 + m.flag_color`,
	"unread":      `1 - m.seen`,
	"attachments": `m.has_attachments`,
}

// orderOf is a filter's ORDER BY: its sort key, then viewOrder.
func orderOf(f ViewFilter) string {
	key, ok := sortKeys[f.Sort]
	if !ok || f.Sort == "date" && !f.Ascending {
		return viewOrder
	}
	dir := " DESC"
	if f.Ascending {
		dir = " ASC"
	}
	return key + dir + ", " + viewOrder
}

// viewOrder is the order every view lists messages in: newest first by
// list date (the internal date, or the time a Remind Me reminder fired;
// ADR-0025), then the Date header, then ID. Servers that stamp a batch of
// appended messages with one arrival time still list them by sent date.
const viewOrder = `m.list_date DESC, COALESCE(m.date_hdr, '') DESC, m.id DESC`

// draftLocation tests the Drafts role as well as the stored IMAP Draft flag:
// some servers identify drafts only by mailbox membership.
const draftLocation = ` OR EXISTS (SELECT 1 FROM message_mailbox dm JOIN mailboxes db ON db.id = dm.mailbox_id
	WHERE db.role = 'drafts' AND dm.message_id = `

const viewDraft = `(m.draft = 1` + draftLocation + `m.id))`
const summaryDraft = `(messages.draft = 1` + draftLocation + `messages.id))`
const rowDraft = `(r.draft = 1` + draftLocation + `r.id))`

// ViewIDs returns the IDs of the messages matching f in viewOrder. Deleted messages never match; every other
// condition is added only for the filter fields that are set. The
// mailbox filter uses EXISTS, not a JOIN, so a message in several
// mailboxes appears once. Match and Exclude are FTS5 expressions over
// messages_fts; dates bound the arrival (internal) date. Role, and any of
// Roles, keep only messages in a mailbox of that role, in any account.
// Keep's messages pass the Unread condition but every other.
// Threads keeps a thread's newest matching non-draft message. Drafts and
// unthreaded messages each keep a row of their own, in the view's order.
func (d *DB) ViewIDs(ctx context.Context, f ViewFilter) ([]int64, error) {
	where, args, err := d.viewWhere(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("view ids: %w", err)
	}
	return queryIDs(ctx, d.db, "view ids", viewIDsSQL(f, where), args...)
}

func viewIDsSQL(f ViewFilter, where string) string {
	query := `SELECT m.id FROM messages m WHERE ` + where + ` ORDER BY ` + orderOf(f)
	if f.Threads {
		// A draft never replaces or changes the order of a conversation row.
		query = `SELECT t.id FROM (SELECT m.id AS id, ROW_NUMBER() OVER (PARTITION BY
			CASE WHEN ` + viewDraft + ` THEN -m.id ELSE COALESCE(m.thread_id, -m.id) END` +
			` ORDER BY ` + viewOrder + `) AS rn FROM messages m WHERE ` + where + `) t` +
			` JOIN messages m ON m.id = t.id WHERE t.rn = 1 ORDER BY ` + orderOf(f)
	}
	return query
}

// CountView counts the messages f lists, and the unread ones among them;
// messages, not threads (Threads is ignored).
func (d *DB) CountView(ctx context.Context, f ViewFilter) (total, unread int, err error) {
	where, args, err := d.viewWhere(ctx, f)
	if err != nil {
		return 0, 0, fmt.Errorf("count view: %w", err)
	}
	err = d.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(m.seen = 0), 0) FROM messages m WHERE `+where, args...).
		Scan(&total, &unread)
	if err != nil {
		return 0, 0, fmt.Errorf("count view: %w", err)
	}
	return total, unread, nil
}

// inboxUnreadSQL counts the unread messages in every inbox. Its conditions
// are literal, so the planner uses the messages_unseen index (migration 20).
const inboxUnreadSQL = `SELECT COUNT(*) FROM messages m
	WHERE m.seen = 0 AND m.deleted = 0
	AND EXISTS (SELECT 1 FROM message_mailbox mm JOIN mailboxes mb ON mb.id = mm.mailbox_id
		WHERE mm.message_id = m.id AND mb.role = 'inbox')`

// InboxUnread counts unread messages in every inbox for the app's All
// Inboxes count and launcher badge.
func (d *DB) InboxUnread(ctx context.Context) (int, error) {
	var n int
	if err := d.db.QueryRowContext(ctx, inboxUnreadSQL).Scan(&n); err != nil {
		return 0, fmt.Errorf("inbox unread: %w", err)
	}
	return n, nil
}

// viewWhere is the condition over messages m that a view filter makes.
func (d *DB) viewWhere(ctx context.Context, f ViewFilter) (string, []any, error) {
	conds := []string{"m.deleted = 0"}
	var args []any
	if f.AccountID != 0 {
		conds = append(conds, "m.account_id = ?")
		args = append(args, f.AccountID)
	}
	if f.Accounts != nil {
		ids, err := json.Marshal(f.Accounts)
		if err != nil {
			return "", nil, err
		}
		conds = append(conds, "m.account_id IN (SELECT value FROM json_each(?))")
		args = append(args, string(ids))
	}
	if f.MailboxID != 0 {
		conds = append(conds, `EXISTS (SELECT 1 FROM message_mailbox mm WHERE mm.message_id = m.id AND mm.mailbox_id = ?)`)
		args = append(args, f.MailboxID)
	}
	if f.Unread != nil && len(f.Keep) > 0 {
		keep, err := json.Marshal(f.Keep)
		if err != nil {
			return "", nil, err
		}
		conds = append(conds, "(m.seen = ? OR m.id IN (SELECT value FROM json_each(?)))")
		args = append(args, bit(!*f.Unread), string(keep))
	} else if f.Unread != nil {
		conds = append(conds, "m.seen = ?")
		args = append(args, bit(!*f.Unread))
	}
	if f.Flagged != nil {
		conds = append(conds, "m.flagged = ?")
		args = append(args, bit(*f.Flagged))
	}
	if f.Match != "" {
		conds = append(conds, "m.id IN (SELECT rowid FROM messages_fts WHERE messages_fts MATCH ?)")
		args = append(args, f.Match)
	}
	if f.Exclude != "" {
		conds = append(conds, "m.id NOT IN (SELECT rowid FROM messages_fts WHERE messages_fts MATCH ?)")
		args = append(args, f.Exclude)
	}
	if f.HasAttachment != nil {
		conds = append(conds, "m.has_attachments = ?")
		args = append(args, bit(*f.HasAttachment))
	}
	if !f.After.IsZero() {
		conds = append(conds, "m.internal_date >= ?")
		args = append(args, FormatTime(f.After))
	}
	if !f.Before.IsZero() {
		conds = append(conds, "m.internal_date < ?")
		args = append(args, FormatTime(f.Before))
	}
	for _, roles := range [][]string{{f.Role}, f.Roles} {
		if len(roles) == 0 || roles[0] == "" {
			continue
		}
		conds = append(conds, `EXISTS (SELECT 1 FROM message_mailbox mm JOIN mailboxes mb ON mb.id = mm.mailbox_id
			WHERE mm.message_id = m.id AND mb.role IN (`+inPlace(len(roles))+`))`)
		for _, r := range roles {
			args = append(args, r)
		}
	}
	for _, c := range []*api.Conditions{f.Conditions, f.Filter} {
		if c == nil {
			continue
		}
		p, err := CompileConditions(*c, d.Now(), time.Local)
		if err != nil {
			return "", nil, err
		}
		conds = append(conds, p.SQL)
		args = append(args, p.Args...)
	}
	if f.SmartMailboxID != 0 {
		sql, sargs, err := d.smartWhere(ctx, f.SmartMailboxID)
		if err != nil {
			return "", nil, err
		}
		conds = append(conds, sql)
		args = append(args, sargs...)
	}
	return strings.Join(conds, " AND "), args, nil
}

// smartWhere is a smart mailbox's condition: its conditions, and unless it
// includes them, no message in a Trash or Sent mailbox.
func (d *DB) smartWhere(ctx context.Context, id int64) (string, []any, error) {
	s, err := d.SmartMailbox(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return "0", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	p, err := CompileConditions(s.Conditions, d.Now(), time.Local)
	if err != nil {
		return "", nil, err
	}
	sql, args := p.SQL, p.Args
	var out []any
	if !s.IncludeTrash {
		out = append(out, string(api.MailboxRoleTrash))
	}
	if !s.IncludeSent {
		out = append(out, string(api.MailboxRoleSent))
	}
	if len(out) > 0 {
		sql += ` AND NOT EXISTS (SELECT 1 FROM message_mailbox mm JOIN mailboxes mb ON mb.id = mm.mailbox_id
			WHERE mm.message_id = m.id AND mb.role IN (` + inPlace(len(out)) + `))`
		args = append(args, out...)
	}
	return sql, args, nil
}

// FilterIDs returns those of ids, ascending, that f lists (Threads and
// Keep aside): what a smart mailbox or a scope takes of new mail.
func (d *DB) FilterIDs(ctx context.Context, f ViewFilter, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	f.Threads, f.Keep = false, nil
	where, args, err := d.viewWhere(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("filter ids: %w", err)
	}
	in, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("filter ids: %w", err)
	}
	return queryIDs(ctx, d.db, "filter ids", `SELECT m.id FROM messages m WHERE m.id IN (SELECT value FROM json_each(?)) AND `+
		where+` ORDER BY m.id`, append([]any{string(in)}, args...)...)
}

// MissingMessageIDs returns the IDs whose message rows no longer exist.
// A message still stored outside a view is not missing.
func (d *DB) MissingMessageIDs(ctx context.Context, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	in, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("missing message ids: %w", err)
	}
	return queryIDs(ctx, d.db, "missing message ids", `SELECT i.value FROM json_each(?) i
		WHERE NOT EXISTS (SELECT 1 FROM messages m WHERE m.id = i.value) ORDER BY i.key`, string(in))
}

// ThreadUnread counts unread non-drafts in each row's conversation within f's
// scope, ignoring its unread condition. Draft rows have no conversation unread
// count. Missing message IDs are omitted.
func (d *DB) ThreadUnread(ctx context.Context, f ViewFilter, ids []int64) (map[int64]int64, error) {
	out := make(map[int64]int64, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	f.Unread, f.Keep, f.Threads = nil, nil, false
	where, args, err := d.viewWhere(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("thread unread: %w", err)
	}
	in, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("thread unread: %w", err)
	}
	bind := append(append(append([]any(nil), args...), args...), string(in))
	rows, err := d.db.QueryContext(ctx, `SELECT r.id, CASE WHEN `+rowDraft+` THEN 0 WHEN r.thread_id IS NULL THEN
		(SELECT COUNT(*) FROM messages m WHERE m.id = r.id AND m.seen = 0 AND `+where+`)
		ELSE (SELECT COUNT(*) FROM messages m WHERE m.thread_id = r.thread_id AND m.seen = 0 AND NOT `+viewDraft+` AND `+where+`)
		END FROM messages r WHERE r.id IN (SELECT value FROM json_each(?))`, bind...)
	if err != nil {
		return nil, fmt.Errorf("thread unread: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, count int64
		if err := rows.Scan(&id, &count); err != nil {
			return nil, fmt.Errorf("thread unread: %w", err)
		}
		out[id] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("thread unread: %w", err)
	}
	return out, nil
}

// Summary is a message list row (api.MessageSummary).
type Summary struct {
	ID             int64
	AccountID      int64
	MailboxIDs     []int64
	ThreadID       int64 // 0 until threaded
	Subject        string
	From           Address
	Date           time.Time // the Date header, else the internal date
	Preview        string
	Flags          Flags
	HasAttachments bool
	Size           int64
	EditableDraft  bool      // false while a send is pending or accepted
	DraftMessageID string    // a saved copy keeps its Message-ID across saves
	ThreadCount    int64     // non-drafts in the thread; 1 for a standalone row
	RemindAt       time.Time // a pending Remind Me reminder; zero for none
	Muted          bool      // the conversation is muted (ADR-0028)
}

// API returns the wire summary, without view-specific fields.
func (s Summary) API() api.MessageSummary {
	var deleted *bool
	if s.Flags.Deleted {
		deleted = new(true)
	}
	var remindAt *time.Time
	if !s.RemindAt.IsZero() {
		at := s.RemindAt
		remindAt = &at
	}
	var muted *bool
	if s.Muted {
		muted = &s.Muted
	}
	var draftMessageID *string
	if s.DraftMessageID != "" {
		draftMessageID = &s.DraftMessageID
	}
	var editableDraft *bool
	if s.Flags.Draft {
		editableDraft = &s.EditableDraft
	}
	return api.MessageSummary{
		RemindAt: remindAt, Muted: muted, Deleted: deleted,
		ID: s.ID, AccountID: s.AccountID, MailboxIDs: s.MailboxIDs, ThreadID: s.ThreadID,
		Subject: s.Subject, From: api.Address{Name: s.From.Name, Address: s.From.Addr}, Date: s.Date,
		Preview: s.Preview, HasAttachments: s.HasAttachments, Size: s.Size,
		ThreadCount: s.ThreadCount, EditableDraft: editableDraft,
		DraftMessageID: draftMessageID,
		Flags: api.Flags{
			Seen: s.Flags.Seen, Flagged: s.Flags.Flagged, Answered: s.Flags.Answered,
			Forwarded: s.Flags.Forwarded, Draft: s.Flags.Draft, FlagColor: int64(s.Flags.Color),
		},
	}
}

// MessageDetail is everything about a message except its body.
type MessageDetail struct {
	Summary
	To              []Address
	Cc              []Address
	ReplyTo         []Address
	MessageID       string
	InReplyTo       string
	References      []string
	ListID          string
	ListUnsubscribe string
	AuthResults     string // the first Authentication-Results header
	Parts           []Part
	BlobID          string // the raw message in the blob store; "" until fetched
	DisplayBlobID   string // its display copy in the blob store (ADR-0037); "" until fetched
}

// Location is where to fetch a message from on the server.
type Location struct {
	AccountID   int64
	MailboxID   int64
	MailboxPath string
	UID         uint32
}

// summaryCols are the columns scanSummary reads, in order, against the
// unaliased messages table. The outbox also keeps sent entries: a copy that
// still lingers in Drafts after acceptance must not be opened as a new draft.
const summaryCols = `id, account_id, thread_id, subject, from_name, from_addr,
	date_hdr, internal_date, preview, has_attachments, size,
	seen, flagged, answered, forwarded, ` + summaryDraft + `, deleted, flag_color, keywords_json,
	CASE WHEN ` + summaryDraft + ` THEN 1 ELSE COALESCE(thread_sizes.mail_count, 1) END,
	(SELECT r.remind_at FROM message_reminders r WHERE r.message_id = messages.id),
	COALESCE((SELECT t.muted FROM threads t WHERE t.id = messages.thread_id), 0),
	CASE WHEN ` + summaryDraft + ` THEN NOT EXISTS (SELECT 1 FROM outbox o WHERE o.account_id = messages.account_id
		AND o.state <> 'failed' AND messages.msgid_hdr <> ''
		AND COALESCE(o.draft_msgid_hdr, o.msgid_hdr) = messages.msgid_hdr) ELSE 0 END,
	CASE WHEN ` + summaryDraft + ` THEN messages.msgid_hdr ELSE '' END`

// summaryQuery counts each requested thread once, even when the caller
// reads every reply in that thread. The IDs are constrained before grouping
// so that a page of list rows does not recount the rest of the mailbox.
func summaryQuery(cols, predicate string) string {
	return `WITH wanted AS MATERIALIZED (SELECT id, thread_id FROM messages WHERE id ` + predicate + `),
		thread_sizes AS MATERIALIZED (
			SELECT m.thread_id AS tid, COUNT(*) AS mail_count FROM messages m
			WHERE m.thread_id IN (SELECT DISTINCT thread_id FROM wanted WHERE thread_id IS NOT NULL)
			AND m.deleted = 0 AND NOT ` + viewDraft + ` GROUP BY m.thread_id
		) SELECT ` + cols + ` FROM messages LEFT JOIN thread_sizes ON thread_sizes.tid = messages.thread_id
		WHERE id IN (SELECT id FROM wanted)`
}

// rowScanner is satisfied by *sql.Rows and *sql.Row.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanSummary scans summaryCols from row, plus extra destinations for any
// columns the caller added after them. thread_id NULL reads as 0; date_hdr
// NULL falls back to internal_date, both through ParseTime; Keywords is
// nil when the stored JSON array is empty.
func scanSummary(row rowScanner, extra ...any) (Summary, error) {
	var (
		s        Summary
		threadID sql.NullInt64
		dateHdr  sql.NullString
		internal string
		keywords string
		remindAt sql.NullString
	)
	dest := append([]any{&s.ID, &s.AccountID, &threadID, &s.Subject, &s.From.Name, &s.From.Addr,
		&dateHdr, &internal, &s.Preview, &s.HasAttachments, &s.Size,
		&s.Flags.Seen, &s.Flags.Flagged, &s.Flags.Answered, &s.Flags.Forwarded,
		&s.Flags.Draft, &s.Flags.Deleted, &s.Flags.Color, &keywords, &s.ThreadCount, &remindAt, &s.Muted, &s.EditableDraft, &s.DraftMessageID}, extra...)
	if err := row.Scan(dest...); err != nil {
		return Summary{}, err
	}
	if remindAt.Valid {
		at, err := ParseTime(remindAt.String)
		if err != nil {
			return Summary{}, fmt.Errorf("reminder of message %d: %w", s.ID, err)
		}
		s.RemindAt = at
	}
	s.ThreadID = threadID.Int64
	dateStr := internal
	if dateHdr.Valid {
		dateStr = dateHdr.String
	}
	date, err := ParseTime(dateStr)
	if err != nil {
		return Summary{}, err
	}
	s.Date = date
	kw, err := decodeStrings(keywords)
	if err != nil {
		return Summary{}, fmt.Errorf("keywords of message %d: %w", s.ID, err)
	}
	s.Flags.Keywords = kw
	return s, nil
}

// decodeStrings decodes a stored JSON array, returning nil when it is
// empty so callers keep nil fields.
func decodeStrings(col string) ([]string, error) {
	var out []string
	if err := json.Unmarshal([]byte(col), &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// decodeAddresses decodes a stored JSON address array, returning nil when
// it is empty.
func decodeAddresses(col string) ([]Address, error) {
	var out []Address
	if err := json.Unmarshal([]byte(col), &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// inPlace builds the "?, ?, …" placeholder list for n values.
func inPlace(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// Summaries returns the summaries of ids in the order given, skipping IDs
// that do not exist. Each summary carries the message's mailbox IDs in
// ascending order. No IDs returns an empty slice without querying.
func (d *DB) Summaries(ctx context.Context, ids []int64) ([]Summary, error) {
	if len(ids) == 0 {
		return []Summary{}, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	placeholders := inPlace(len(ids))
	rows, err := d.db.QueryContext(ctx, summaryQuery(summaryCols, `IN (`+placeholders+`)`), args...)
	if err != nil {
		return nil, fmt.Errorf("summaries: %w", err)
	}
	defer rows.Close()
	byID := make(map[int64]Summary, len(ids))
	for rows.Next() {
		s, err := scanSummary(rows)
		if err != nil {
			return nil, fmt.Errorf("summaries: %w", err)
		}
		byID[s.ID] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("summaries: %w", err)
	}
	mrows, err := d.db.QueryContext(ctx, `SELECT message_id, mailbox_id FROM message_mailbox
		WHERE message_id IN (`+placeholders+`) ORDER BY message_id, mailbox_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("summary mailboxes: %w", err)
	}
	defer mrows.Close()
	for mrows.Next() {
		var msgID, mailboxID int64
		if err := mrows.Scan(&msgID, &mailboxID); err != nil {
			return nil, fmt.Errorf("summary mailboxes: %w", err)
		}
		s := byID[msgID]
		s.MailboxIDs = append(s.MailboxIDs, mailboxID)
		byID[msgID] = s
	}
	if err := mrows.Err(); err != nil {
		return nil, fmt.Errorf("summary mailboxes: %w", err)
	}
	out := make([]Summary, 0, len(ids))
	for _, id := range ids {
		if s, ok := byID[id]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// ThreadMessageIDs returns the IDs of a thread's messages that are not
// deleted, oldest first (internal date, then the Date header, then ID).
// The slice is empty, never nil, when the thread exists but holds no such
// message. A thread with no such ID is ErrNotFound.
func (d *DB) ThreadMessageIDs(ctx context.Context, threadID int64) ([]int64, error) {
	var one int64
	err := d.db.QueryRowContext(ctx, `SELECT 1 FROM threads WHERE id = ?`, threadID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("thread messages %d: %w", threadID, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("thread messages %d: %w", threadID, err)
	}
	rows, err := d.db.QueryContext(ctx, `SELECT id FROM messages
		WHERE thread_id = ? AND deleted = 0
		ORDER BY internal_date ASC, COALESCE(date_hdr, '') ASC, id ASC`, threadID)
	if err != nil {
		return nil, fmt.Errorf("thread messages %d: %w", threadID, err)
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("thread messages %d: %w", threadID, err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// messageDetailCols are the columns scanMessageDetail reads: a message's
// summary columns, then the rest of its headers. As summaryCols, they are
// written against the unaliased messages table.
const messageDetailCols = summaryCols + `,
	to_json, cc_json, reply_to_json, msgid_hdr, in_reply_to, refs_json,
	list_id, list_unsubscribe, auth_results, blob_sha, display_sha`

// scanMessageDetail reads one row of messageDetailCols: the message's
// summary plus its address lists (nil when empty), header identifiers,
// list headers and blob ID ("" when NULL). Its mailbox IDs and parts come
// from other queries (mailboxIDsOf, messageParts).
func scanMessageDetail(row rowScanner) (MessageDetail, error) {
	var (
		m                   MessageDetail
		toJSON, ccJSON      string
		replyJSON, refsJSON string
		blobSHA, displaySHA sql.NullString
	)
	s, err := scanSummary(row, &toJSON, &ccJSON, &replyJSON, &m.MessageID, &m.InReplyTo,
		&refsJSON, &m.ListID, &m.ListUnsubscribe, &m.AuthResults, &blobSHA, &displaySHA)
	if err != nil {
		return MessageDetail{}, err
	}
	m.Summary = s
	m.BlobID = blobSHA.String
	m.DisplayBlobID = displaySHA.String
	if m.To, err = decodeAddresses(toJSON); err != nil {
		return MessageDetail{}, fmt.Errorf("to of message %d: %w", m.ID, err)
	}
	if m.Cc, err = decodeAddresses(ccJSON); err != nil {
		return MessageDetail{}, fmt.Errorf("cc of message %d: %w", m.ID, err)
	}
	if m.ReplyTo, err = decodeAddresses(replyJSON); err != nil {
		return MessageDetail{}, fmt.Errorf("reply-to of message %d: %w", m.ID, err)
	}
	if m.References, err = decodeStrings(refsJSON); err != nil {
		return MessageDetail{}, fmt.Errorf("refs of message %d: %w", m.ID, err)
	}
	return m, nil
}

// completeMessage adds what messageDetailCols does not hold: the message's
// mailbox IDs and its parts ordered by path (nil when none).
func (d *DB) completeMessage(ctx context.Context, m MessageDetail) (MessageDetail, error) {
	mbs, err := d.mailboxIDsOf(ctx, m.ID)
	if err != nil {
		return MessageDetail{}, err
	}
	m.MailboxIDs = mbs
	parts, err := d.messageParts(ctx, m.ID)
	if err != nil {
		return MessageDetail{}, err
	}
	m.Parts = parts
	return m, nil
}

// GetMessage returns one message's details: its summary plus its address
// lists (nil when empty), header identifiers, list headers, blob ID (""
// when NULL) and parts ordered by path (nil when none). A missing row is
// ErrNotFound.
func (d *DB) GetMessage(ctx context.Context, id int64) (MessageDetail, error) {
	m, err := scanMessageDetail(d.db.QueryRowContext(ctx,
		summaryQuery(messageDetailCols, `= ?`), id))
	if errors.Is(err, sql.ErrNoRows) {
		return MessageDetail{}, ErrNotFound
	}
	if err != nil {
		return MessageDetail{}, fmt.Errorf("get message %d: %w", id, err)
	}
	return d.completeMessage(ctx, m)
}

// GetMessages returns the details of ids in the order given, as GetMessage
// gives them, skipping IDs that do not exist. It runs 3 queries whatever
// the number of IDs: the messages' rows, their mailbox IDs and their
// parts. The IDs go in as 1 JSON array (json_each), so their number never
// meets SQLite's limit on bound variables. No IDs returns an empty slice
// without querying.
func (d *DB) GetMessages(ctx context.Context, ids []int64) ([]MessageDetail, error) {
	if len(ids) == 0 {
		return []MessageDetail{}, nil
	}
	in, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("get messages: %w", err)
	}
	const inIDs = `(SELECT value FROM json_each(?))`
	rows, err := d.db.QueryContext(ctx, summaryQuery(messageDetailCols, `IN `+inIDs), string(in))
	if err != nil {
		return nil, fmt.Errorf("get messages: %w", err)
	}
	defer rows.Close()
	byID := make(map[int64]MessageDetail, len(ids))
	for rows.Next() {
		m, err := scanMessageDetail(rows)
		if err != nil {
			return nil, fmt.Errorf("get messages: %w", err)
		}
		byID[m.ID] = m
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get messages: %w", err)
	}
	mrows, err := d.db.QueryContext(ctx, `SELECT message_id, mailbox_id FROM message_mailbox
		WHERE message_id IN `+inIDs+` ORDER BY message_id, mailbox_id`, string(in))
	if err != nil {
		return nil, fmt.Errorf("messages' mailboxes: %w", err)
	}
	defer mrows.Close()
	for mrows.Next() {
		var msgID, mailboxID int64
		if err := mrows.Scan(&msgID, &mailboxID); err != nil {
			return nil, fmt.Errorf("messages' mailboxes: %w", err)
		}
		// A row of a message the first query did not see (stored since) is
		// left out, so no message comes back with only its mailboxes.
		if m, ok := byID[msgID]; ok {
			m.MailboxIDs = append(m.MailboxIDs, mailboxID)
			byID[msgID] = m
		}
	}
	if err := mrows.Err(); err != nil {
		return nil, fmt.Errorf("messages' mailboxes: %w", err)
	}
	prows, err := d.db.QueryContext(ctx, `SELECT message_id, path, content_type, charset, encoding,
		disposition, filename, content_id, size FROM parts WHERE message_id IN `+inIDs+`
		ORDER BY message_id, path`, string(in))
	if err != nil {
		return nil, fmt.Errorf("messages' parts: %w", err)
	}
	defer prows.Close()
	for prows.Next() {
		var msgID int64
		var p Part
		if err := prows.Scan(&msgID, &p.Path, &p.ContentType, &p.Charset, &p.Encoding,
			&p.Disposition, &p.Filename, &p.ContentID, &p.Size); err != nil {
			return nil, fmt.Errorf("messages' parts: %w", err)
		}
		if m, ok := byID[msgID]; ok {
			m.Parts = append(m.Parts, p)
			byID[msgID] = m
		}
	}
	if err := prows.Err(); err != nil {
		return nil, fmt.Errorf("messages' parts: %w", err)
	}
	out := make([]MessageDetail, 0, len(ids))
	for _, id := range ids {
		if m, ok := byID[id]; ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// MessageCopy is a stored message with a given Message-ID, and the roles
// of the mailboxes holding it.
type MessageCopy struct {
	ID        int64
	AccountID int64
	Roles     []string
}

// MessagesByMessageID lists the stored messages whose Message-ID header,
// without angle brackets, is msgid, in the order they were stored.
func (d *DB) MessagesByMessageID(ctx context.Context, msgid string) ([]MessageCopy, error) {
	// From accounts, so each account's lookup uses messages_msgid.
	rows, err := d.db.QueryContext(ctx, `SELECT m.id, m.account_id, COALESCE(mb.role, '')
		FROM accounts a JOIN messages m ON m.account_id = a.id AND m.msgid_hdr = ?
		LEFT JOIN message_mailbox mm ON mm.message_id = m.id
		LEFT JOIN mailboxes mb ON mb.id = mm.mailbox_id
		ORDER BY m.id`, msgid)
	if err != nil {
		return nil, fmt.Errorf("messages by message-id: %w", err)
	}
	defer rows.Close()
	var out []MessageCopy
	for rows.Next() {
		var id, account int64
		var role string
		if err := rows.Scan(&id, &account, &role); err != nil {
			return nil, fmt.Errorf("messages by message-id: %w", err)
		}
		if len(out) == 0 || out[len(out)-1].ID != id {
			out = append(out, MessageCopy{ID: id, AccountID: account})
		}
		if role != "" {
			last := &out[len(out)-1]
			last.Roles = append(last.Roles, role)
		}
	}
	return out, rows.Err()
}

// mailboxIDsOf returns the IDs of the mailboxes holding a message,
// ascending.
func (d *DB) mailboxIDsOf(ctx context.Context, id int64) ([]int64, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT mailbox_id FROM message_mailbox WHERE message_id = ? ORDER BY mailbox_id`, id)
	if err != nil {
		return nil, fmt.Errorf("mailboxes of message %d: %w", id, err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var mbID int64
		if err := rows.Scan(&mbID); err != nil {
			return nil, fmt.Errorf("mailboxes of message %d: %w", id, err)
		}
		ids = append(ids, mbID)
	}
	return ids, rows.Err()
}

// messageParts returns a message's parts ordered by path, nil when none.
func (d *DB) messageParts(ctx context.Context, id int64) ([]Part, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT path, content_type, charset, encoding,
		disposition, filename, content_id, size FROM parts WHERE message_id = ? ORDER BY path`, id)
	if err != nil {
		return nil, fmt.Errorf("parts of message %d: %w", id, err)
	}
	defer rows.Close()
	var parts []Part
	for rows.Next() {
		var p Part
		if err := rows.Scan(&p.Path, &p.ContentType, &p.Charset, &p.Encoding,
			&p.Disposition, &p.Filename, &p.ContentID, &p.Size); err != nil {
			return nil, fmt.Errorf("parts of message %d: %w", id, err)
		}
		parts = append(parts, p)
	}
	return parts, rows.Err()
}

// MessageLocation returns where a message can be fetched from: the
// membership with a non-NULL uid and the lowest mailbox ID, joined to its
// mailbox path. None is ErrNotFound.
func (d *DB) MessageLocation(ctx context.Context, id int64) (Location, error) {
	var loc Location
	err := d.db.QueryRowContext(ctx, `SELECT b.account_id, mm.mailbox_id, b.path, mm.uid
		FROM message_mailbox mm JOIN mailboxes b ON b.id = mm.mailbox_id
		WHERE mm.message_id = ? AND mm.uid IS NOT NULL
		ORDER BY mm.mailbox_id LIMIT 1`, id).
		Scan(&loc.AccountID, &loc.MailboxID, &loc.MailboxPath, &loc.UID)
	if errors.Is(err, sql.ErrNoRows) {
		return Location{}, ErrNotFound
	}
	if err != nil {
		return Location{}, fmt.Errorf("message location %d: %w", id, err)
	}
	return loc, nil
}

// SetDisplay records that a message's display copy (ADR-0037) is stored
// in the blob store under blobID. A missing message is ErrNotFound.
func (t *Tx) SetDisplay(ctx context.Context, id int64, blobID string) error {
	res, err := t.ExecContext(ctx, `UPDATE messages SET display_sha = ? WHERE id = ?`, blobID, id)
	if err != nil {
		return fmt.Errorf("set display copy %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set display copy %d: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// PrefetchCandidates are the newest messages of an account, at most
// limit, that arrived at or after since, are in its INBOX or from a VIP,
// can be fetched (a mailbox holds them by UID), and have neither their
// whole body nor a display copy stored (ADR-0037).
func (d *DB) PrefetchCandidates(ctx context.Context, accountID int64, since time.Time, limit int) ([]int64, error) {
	return queryIDs(ctx, d.db, "prefetch candidates", `SELECT m.id FROM messages m
		WHERE m.account_id = ? AND m.internal_date >= ? AND m.deleted = 0
		  AND m.blob_sha IS NULL AND m.display_sha IS NULL
		  AND (EXISTS (SELECT 1 FROM message_mailbox mm JOIN mailboxes b ON b.id = mm.mailbox_id
		               WHERE mm.message_id = m.id AND b.role = 'inbox')
		       OR lower(m.from_addr) IN (SELECT address FROM vips))
		  AND EXISTS (SELECT 1 FROM message_mailbox mm WHERE mm.message_id = m.id AND mm.uid IS NOT NULL)
		ORDER BY m.internal_date DESC, m.id DESC LIMIT ?`,
		accountID, since.UTC().Format(TimeFormat), limit)
}

// SetBody records that a message's raw body is stored in the blob store
// under blobID, moving body_state to 'full'. A missing message is
// ErrNotFound.
func (t *Tx) SetBody(ctx context.Context, id int64, blobID string) error {
	res, err := t.ExecContext(ctx, `UPDATE messages SET blob_sha = ?, body_state = 'full' WHERE id = ?`, blobID, id)
	if err != nil {
		return fmt.Errorf("set body %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set body %d: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
