package store

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/frostyard/frostmail/api"
)

// followUpDismissed is whether a dismissal of message m is stored: of its
// Message-ID in its account or, without one, of its row.
const followUpDismissed = `EXISTS (SELECT 1 FROM dismissed_follow_ups f
 WHERE f.account_id = m.account_id AND f.msgid_hdr = m.msgid_hdr AND (m.msgid_hdr <> '' OR f.message_id = m.id))`

// DismissFollowUps stores, or takes back, that the user no longer waits for
// an answer to messageIDs. It changes nothing of the messages. ErrNotFound
// when one of them does not exist; a dismissal can still be taken back by
// the ID it was made with when that row is gone. It returns the IDs it
// changed: those whose message was not dismissed, or not taken back,
// already. It writes for these alone, and emits api.MessageFollowUpChanged
// for each of their accounts.
func (t *Tx) DismissFollowUps(ctx context.Context, messageIDs []int64, dismissed bool) ([]int64, error) {
	in, err := json.Marshal(messageIDs)
	if err != nil {
		return nil, fmt.Errorf("dismiss follow-ups: %w", err)
	}
	// m is what messageIDs name.
	named := `WITH m AS (SELECT account_id, msgid_hdr, id FROM messages WHERE id IN (SELECT value FROM json_each(?1))`
	if !dismissed {
		named += ` UNION SELECT account_id, msgid_hdr, message_id FROM dismissed_follow_ups
			WHERE message_id IN (SELECT value FROM json_each(?1))`
	}
	named += `) `
	// pending picks from m the messages that are not yet as asked.
	const pending = ` FROM m WHERE ` + followUpDismissed + ` <> ?2`
	var missing bool
	if err := t.QueryRowContext(ctx, named+`SELECT EXISTS (SELECT 1 FROM json_each(?1)
		WHERE value NOT IN (SELECT id FROM m))`, string(in)).Scan(&missing); err != nil {
		return nil, fmt.Errorf("dismiss follow-ups: %w", err)
	}
	if missing {
		return nil, ErrNotFound
	}
	// Before the change: the rows it deletes can be all that names an account.
	accounts, err := queryIDs(ctx, t, "dismiss follow-ups", named+`SELECT DISTINCT account_id`+pending+` ORDER BY account_id`, string(in), dismissed)
	if err != nil {
		return nil, err
	}
	changed, err := queryIDs(ctx, t, "dismiss follow-ups", named+`SELECT DISTINCT id`+pending+` ORDER BY id`, string(in), dismissed)
	if err != nil {
		return nil, err
	}
	if len(changed) == 0 {
		return nil, nil
	}
	q := `INSERT INTO dismissed_follow_ups (account_id, msgid_hdr, message_id) SELECT account_id, msgid_hdr, id` + pending
	if !dismissed {
		q = `DELETE FROM dismissed_follow_ups AS f WHERE EXISTS (SELECT 1 FROM m
			WHERE f.account_id = m.account_id AND f.msgid_hdr = m.msgid_hdr AND (m.msgid_hdr <> '' OR f.message_id = m.id))`
	}
	if _, err := t.ExecContext(ctx, named+q, string(in), dismissed); err != nil {
		return nil, fmt.Errorf("dismiss follow-ups: %w", err)
	}
	for _, id := range accounts {
		if err := t.Emit(ctx, api.MessageFollowUpChanged{AccountID: id}); err != nil {
			return nil, err
		}
	}
	return changed, nil
}
