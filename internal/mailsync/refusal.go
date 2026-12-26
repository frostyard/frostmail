package mailsync

import (
	"context"
	"maps"
	"slices"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/store"
)

// actionTx reports refusals once per account in the same commit that skips
// or drops the actions. Activity describes only committed refusals.
func (m *Manager) actionTx(ctx context.Context, fn func(*store.Tx, func(int64)) error) error {
	refused := map[int64]bool{}
	err := m.db.Tx(ctx, func(tx *store.Tx) error {
		if err := fn(tx, func(account int64) { refused[account] = true }); err != nil {
			return err
		}
		for _, account := range slices.Sorted(maps.Keys(refused)) {
			if err := tx.Emit(ctx, api.MessageRefused{AccountID: account}); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		for _, account := range slices.Sorted(maps.Keys(refused)) {
			m.cfg.Activity.Record(activity.OfflineChangeDropped(account))
		}
	}
	return err
}
