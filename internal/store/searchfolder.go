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
// window its last completed sync used. LastSync is zero during first sync
// or after a window change, until the new window has been applied.
type SearchFolder struct {
	Path        string
	IMAP        ServerConfig
	Auth        api.AuthKind
	SyncDays    int
	LastSync    time.Time
	UIDValidity uint32
}

func (d *DB) SearchFolder(ctx context.Context, accountID, mailboxID int64) (SearchFolder, error) {
	var f SearchFolder
	var at sql.NullString
	var validity sql.NullInt64
	err := d.db.QueryRowContext(ctx, `SELECT m.path, a.imap_host, a.imap_port, a.imap_tls,
		a.imap_username, a.auth, a.sync_days,
		CASE WHEN m.server_count IS NOT NULL THEN m.last_sync_at END, m.uidvalidity
		FROM mailboxes m JOIN accounts a ON m.account_id = a.id
		WHERE a.id = ? AND m.id = ? AND m.selectable`, accountID, mailboxID).
		Scan(&f.Path, &f.IMAP.Host, &f.IMAP.Port, &f.IMAP.TLS, &f.IMAP.Username,
			&f.Auth, &f.SyncDays, &at, &validity)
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
	f.UIDValidity = uint32(validity.Int64)
	return f, nil
}
