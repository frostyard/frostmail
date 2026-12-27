package pimsync

import (
	"context"
	"errors"
	"time"

	"github.com/frostyard/frostmail/internal/davx"
	"github.com/frostyard/frostmail/internal/store"
)

// reapplyAttempts bounds how often a contact edit is applied again to a
// server version that keeps changing under it.
const reapplyAttempts = 3

// restoresKept is how long a write's restore stays (ADR-0032).
const restoresKept = 24 * time.Hour

// reapply handles a contact edit the server refused with 412 (ADR-0030):
// when another client left the properties it touches alone, it is applied
// again to the server's version and written on that ETag; otherwise the
// server's version stands and the app hears so.
func (p *pass) reapply(ctx context.Context, c objectServer, op store.PIMOp, payload ContactPayload, because error) result {
	for range reapplyAttempts {
		server, err := c.Get(ctx, op.Href)
		if errors.Is(err, davx.ErrNotFound) {
			return result{verdict: refused, err: because, reason: "deleted"}
		}
		if err != nil {
			return notRead(err)
		}
		if !payload.Fits(server.Data) {
			return result{verdict: refused, err: because, reason: "changed", server: &server}
		}
		raw, err := payload.Apply(server.Data, p.m.db.Now())
		if err != nil {
			return result{verdict: refused, err: because, reason: "changed", server: &server}
		}
		w, err := c.Put(ctx, op.Href, raw, davx.AddressBooks, server.ETag)
		if errors.Is(err, davx.ErrPrecondition) {
			continue
		}
		if err != nil {
			return notWritten(err)
		}
		written := davx.Object{Href: op.Href, ETag: w.ETag, Data: raw}
		if w.ETag == "" {
			if written, err = c.Get(ctx, op.Href); err != nil {
				return result{verdict: unclear, err: err}
			}
		}
		return result{verdict: confirmed, server: &written}
	}
	return result{verdict: refused, err: because, reason: "changed"}
}

// dropOldRestores removes the restores older than a day.
func (p *pass) dropOldRestores(ctx context.Context) error {
	return p.m.db.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.DropRestoresBefore(ctx, p.m.db.Now().Add(-restoresKept))
		return err
	})
}
