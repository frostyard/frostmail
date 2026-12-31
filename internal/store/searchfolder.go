package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/frostyard/frostmail/api"
)

// SearchFolder is a read-only snapshot of a real IMAP folder and the
// applied window of the mailbox supplying its local mail (All Mail for Gmail
// labels, the folder itself otherwise). LastSync is zero until the window
// has been applied, including after a window change.
type SearchFolder struct {
	Path              string
	IMAP              ServerConfig
	Auth              api.AuthKind
	GmailLabel        bool
	SyncDays          int
	LastSync          time.Time
	WindowMailboxID   int64
	WindowUIDValidity uint32
}

func (d *DB) SearchFolder(ctx context.Context, accountID, mailboxID int64) (SearchFolder, error) {
	var f SearchFolder
	var at sql.NullString
	// Gmail sync uses the first All Mail by path. Read the folder and
	// its window in one snapshot; labels themselves have no sync state.
	err := d.db.QueryRowContext(ctx, `SELECT m.path, a.imap_host, a.imap_port, a.imap_tls,
		a.imap_username, a.auth, m.is_gmail_label, a.sync_days,
		CASE WHEN w.selectable AND w.server_count IS NOT NULL THEN w.last_sync_at END,
		COALESCE(w.id, 0), COALESCE(w.uidvalidity, 0)
		FROM mailboxes m JOIN accounts a ON m.account_id = a.id
		LEFT JOIN mailboxes w ON w.id = CASE WHEN m.is_gmail_label THEN (
			SELECT id FROM mailboxes WHERE account_id = a.id AND role = 'all' ORDER BY path LIMIT 1
		) ELSE m.id END
		WHERE a.id = ? AND m.id = ? AND m.selectable`, accountID, mailboxID).
		Scan(&f.Path, &f.IMAP.Host, &f.IMAP.Port, &f.IMAP.TLS, &f.IMAP.Username,
			&f.Auth, &f.GmailLabel, &f.SyncDays, &at, &f.WindowMailboxID, &f.WindowUIDValidity)
	if errors.Is(err, sql.ErrNoRows) {
		return SearchFolder{}, ErrNotFound
	}
	if err != nil {
		return SearchFolder{}, fmt.Errorf("read search folder: %w", err)
	}
	if at.Valid {
		f.LastSync, err = ParseTime(at.String)
		if err != nil {
			return SearchFolder{}, err
		}
	}
	return f, nil
}
