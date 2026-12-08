package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/compose"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/store"
)

// Move replaces the draft so work already holding the old ID cannot
// write into the new account. An in-flight APPEND can only schedule
// cleanup on its original account, just as for a discarded draft.
func (d drafts) Move(ctx context.Context, p *api.DraftMoveParams) (*api.Draft, error) {
	var out store.Draft
	var source int64
	err := d.DB.Tx(ctx, func(tx *store.Tx) error {
		old, err := tx.GetDraft(ctx, p.ID)
		if errors.Is(err, store.ErrNotFound) {
			out, err = tx.MovedDraft(ctx, p.ID, p.AccountID)
			return err
		}
		if err != nil {
			return err
		}
		if old.Kind != string(api.DraftKindNew) || old.AccountID == p.AccountID {
			return api.InvalidParams("move requires a new message and a different account")
		}
		acct, err := tx.GetAccount(ctx, p.AccountID)
		if err != nil {
			return apiError(err, fmt.Sprintf("account %d", p.AccountID))
		}
		if acct.ReadOnly {
			return api.Conflict("account %d is read-only", acct.ID)
		}
		ident, err := checkDraftContent(ctx, tx, acct.ID, p.Content)
		if err != nil {
			return err
		}
		if err := clearFailedSends(ctx, tx, old.ID); err != nil {
			return err
		}
		out, err = tx.MoveDraft(ctx, old.ID, store.Draft{
			AccountID: acct.ID, Kind: old.Kind, Content: draftContent(p.Content),
			MessageID: compose.NewMessageID(ident.Email),
		})
		if err != nil {
			return err
		}
		source = old.AccountID
		if err := mailsync.QueueMovedDraftDeletions(ctx, tx, source, old); err != nil {
			return err
		}
		if err := tx.Emit(ctx, api.DraftChanged{ID: old.ID, AccountID: source, Deleted: true}); err != nil {
			return err
		}
		return tx.Emit(ctx, api.DraftChanged{ID: out.ID, AccountID: out.AccountID})
	})
	if err != nil {
		return nil, apiError(err, fmt.Sprintf("draft %d", p.ID))
	}
	if source != 0 {
		if d.Sync != nil {
			d.Sync.Kick(source)
		}
		d.draftsChanged(out.AccountID)
	}
	result := toAPIDraft(out)
	return &result, nil
}
