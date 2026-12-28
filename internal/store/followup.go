package store

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/frostyard/frostmail/api"
)

// followUpKey is a message's key in dismissed_follow_ups: its account, and
// its Message-ID or, without one, its row ID.
const followUpKey = `m.account_id, m.msgid_hdr, CASE m.msgid_hdr WHEN '' THEN m.id ELSE 0 END`

// followUpDismissed is whether a dismissal of message m is stored.
const followUpDismissed = `EXISTS (SELECT 1 FROM dismissed_follow_ups f
 WHERE (f.account_id, f.msgid_hdr, f.message_id) = (` + followUpKey + `))`

// DismissFollowUps stores, or takes back, that the user no longer waits for
// an answer to messageIDs, and emits api.MessageFollowUpChanged for each of
// their accounts. It changes nothing of the messages. ErrNotFound when one
// of them does not exist.
func (t *Tx) DismissFollowUps(ctx context.Context, messageIDs []int64, dismissed bool) error {
	in, err := json.Marshal(messageIDs)
	if err != nil {
		return fmt.Errorf("dismiss follow-ups: %w", err)
	}
	var missing bool
	if err := t.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM json_each(?)
		WHERE value NOT IN (SELECT id FROM messages))`, string(in)).Scan(&missing); err != nil {
		return fmt.Errorf("dismiss follow-ups: %w", err)
	}
	if missing {
		return ErrNotFound
	}
	const keys = `SELECT ` + followUpKey + ` FROM messages m WHERE m.id IN (SELECT value FROM json_each(?))`
	q := `INSERT OR IGNORE INTO dismissed_follow_ups (account_id, msgid_hdr, message_id) ` + keys
	if !dismissed {
		q = `DELETE FROM dismissed_follow_ups WHERE (account_id, msgid_hdr, message_id) IN (` + keys + `)`
	}
	if _, err := t.ExecContext(ctx, q, string(in)); err != nil {
		return fmt.Errorf("dismiss follow-ups: %w", err)
	}
	accounts, err := queryIDs(ctx, t, "dismiss follow-ups", `SELECT DISTINCT account_id FROM messages
		WHERE id IN (SELECT value FROM json_each(?)) ORDER BY account_id`, string(in))
	if err != nil {
		return err
	}
	for _, id := range accounts {
		if err := t.Emit(ctx, api.MessageFollowUpChanged{AccountID: id}); err != nil {
			return err
		}
	}
	return nil
}
