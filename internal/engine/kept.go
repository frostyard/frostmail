package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

// Kept implements the kept domain (docs/design/pim.md, Kept copies).
func (e *Engine) Kept() api.KeptService { return kept{e.d} }

type kept struct{ Deps }

func (k kept) List(ctx context.Context, _ *api.KeptListParams) ([]api.KeptCopy, error) {
	rows, err := k.DB.KeptCopies(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.KeptCopy, 0, len(rows))
	for _, c := range rows {
		out = append(out, api.KeptCopy{ID: c.ID, AccountID: c.AccountID, Collection: c.Collection, Kind: c.Kind,
			Change: c.Change, Waiting: c.OpID != 0, HasFile: len(c.Source) > 0,
			Title: c.Title, Date: c.Date, Reason: c.Reason, KeptAt: c.KeptAt})
	}
	return out, nil
}

// Save writes a copy's source to a file the user chose.
func (k kept) Save(ctx context.Context, p *api.KeptSaveParams) error {
	if !filepath.IsAbs(p.Path) {
		return api.InvalidParams("%q is not an absolute path", p.Path)
	}
	c, err := k.DB.KeptCopy(ctx, p.ID)
	if err != nil {
		return apiError(err, fmt.Sprintf("kept copy %d", p.ID))
	}
	if len(c.Source) == 0 {
		return api.InvalidParams("kept copy %d has no file", p.ID)
	}
	if err := os.WriteFile(p.Path, c.Source, 0o600); err != nil {
		return api.InvalidParams("save kept copy %d: %v", p.ID, err)
	}
	return nil
}

func (k kept) Dismiss(ctx context.Context, p *api.KeptDismissParams) error {
	err := k.DB.Tx(ctx, func(tx *store.Tx) error { return tx.DropKeptCopy(ctx, p.ID) })
	return apiError(err, fmt.Sprintf("kept copy %d", p.ID))
}
