package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/frostyard/frostmail/api"
)

// RemoteImageSender returns the message's sender, normalized like blocked
// addresses, and the provider's Authentication-Results for this message.
func (d *DB) RemoteImageSender(ctx context.Context, id int64) (address, authResults string, err error) {
	err = d.db.QueryRowContext(ctx, `SELECT from_addr, auth_results FROM messages WHERE id = ?`, id).Scan(&address, &authResults)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("remote image sender: %w", err)
	}
	return strings.ToLower(strings.TrimSpace(address)), authResults, nil
}

// RemoteImagePolicy reads the choice and block status of a normalized address.
func (d *DB) RemoteImagePolicy(ctx context.Context, address string) (api.RemoteImagePolicy, bool, error) {
	var policy api.RemoteImagePolicy
	var blocked bool
	err := d.db.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT policy FROM remote_image_policies WHERE address = ?1), 'default'),
		EXISTS(SELECT 1 FROM blocked WHERE address = ?1)`, address).Scan(&policy, &blocked)
	if err != nil {
		return "", false, fmt.Errorf("remote image policy: %w", err)
	}
	return policy, blocked, nil
}

// SetRemoteImagePolicy saves the choice for a normalized address or clears it
// when the user chooses the default.
func (t *Tx) SetRemoteImagePolicy(ctx context.Context, address string, policy api.RemoteImagePolicy) error {
	var err error
	if policy == api.RemoteImagePolicyDefault {
		_, err = t.ExecContext(ctx, `DELETE FROM remote_image_policies WHERE address = ?`, address)
	} else {
		_, err = t.ExecContext(ctx, `INSERT INTO remote_image_policies (address, policy) VALUES (?, ?)
			ON CONFLICT (address) DO UPDATE SET policy = excluded.policy`, address, policy)
	}
	if err != nil {
		return fmt.Errorf("set remote image policy: %w", err)
	}
	return nil
}
