package pimsync

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/davx"
	"github.com/frostyard/frostmail/internal/providers"
	"github.com/frostyard/frostmail/internal/store"
)

// syncDAV reconciles accepted collections and syncs enabled ones in order,
// continuing past collection failures unless the server refuses credentials.
// Address books relink people once, after every collection, even when one
// failed (relinkPeople).
func (p *pass) syncDAV(ctx context.Context, c *davx.Client, kind davx.Kind, collectionKind api.CollectionKind, want func(davx.Collection) bool) (err error) {
	if kind == davx.AddressBooks {
		defer func() { err = cmp.Or(err, p.relinkPeople(ctx)) }()
	}
	remote, err := c.Collections(ctx, kind)
	if err != nil {
		return fmt.Errorf("list dav collections: %w", err)
	}
	byHref := map[string]davx.Collection{}
	var list []store.RemoteCollection
	for _, col := range remote {
		if !want(col) {
			continue
		}
		byHref[col.Href] = col
		list = append(list, store.RemoteCollection{Href: col.Href, Name: collectionName(col.Name, collectionKind),
			Description: col.Description, Color: col.Color, Components: col.Components, ReadOnly: col.ReadOnly})
	}
	var cols []store.Collection
	err = p.m.db.Tx(ctx, func(tx *store.Tx) error {
		var err error
		cols, err = tx.ReplaceCollections(ctx, p.acct.ID, collectionKind, list)
		return err
	})
	if err != nil {
		return fmt.Errorf("replace dav collections: %w", err)
	}
	var first error
	for _, col := range cols {
		server := byHref[col.Href]
		if !col.Enabled || server.CTag != "" && server.CTag == col.CTag && col.SyncedAt != nil {
			continue
		}
		if err := p.syncCollection(ctx, c, kind, col, server); err != nil {
			err = fmt.Errorf("sync dav collection %q: %w", col.Href, err)
			if errors.Is(err, davx.ErrUnauthorized) {
				return err
			}
			if first == nil {
				first = err
			}
		}
	}
	return first
}

// collectionName is a collection's name, or its kind's for one the server
// leaves unnamed (iCloud's address book).
func collectionName(name string, kind api.CollectionKind) string {
	if strings.TrimSpace(name) != "" {
		return name
	}
	switch kind {
	case api.CollectionKindAddressbook:
		return "Contacts"
	case api.CollectionKindCalendar:
		return "Calendar"
	case api.CollectionKindTasklist:
		return "Tasks"
	default:
		return name
	}
}

func (p *pass) syncCollection(ctx context.Context, c *davx.Client, kind davx.Kind, col store.Collection, remote davx.Collection) error {
	etags, err := p.m.db.ObjectETags(ctx, col.ID)
	if err != nil {
		return fmt.Errorf("read object etags: %w", err)
	}
	pending, err := p.m.db.PendingHrefs(ctx, col.ID)
	if err != nil {
		return fmt.Errorf("read pending hrefs: %w", err)
	}
	delta, full, err := listDAV(ctx, c, col, remote.Sync)
	if err != nil {
		return fmt.Errorf("list dav changes: %w", err)
	}
	if providers.ForKind(p.acct.Kind).DAV.ServesDeleted {
		delta = askForDeleted(delta)
	}
	fetch, deleted := davHrefs(delta, full, etags, pending)
	if err := p.fetchDAV(ctx, c, kind, col, fetch); err != nil {
		return err
	}
	if err := p.deleteDAV(ctx, col, deleted); err != nil {
		return err
	}
	return p.m.db.Tx(ctx, func(tx *store.Tx) error {
		return tx.SetCollectionSync(ctx, col.ID, delta.Token, remote.CTag)
	})
}

// listDAV accumulates all pages, discarding a stale token's partial results.
func listDAV(ctx context.Context, c *davx.Client, col store.Collection, sync bool) (davx.Delta, bool, error) {
	if !sync {
		changed, err := c.List(ctx, col.Href)
		return davx.Delta{Changed: changed}, true, err
	}
	token := col.SyncToken
	full := token == ""
	var out davx.Delta
	for {
		delta, err := c.Sync(ctx, col.Href, token)
		if errors.Is(err, davx.ErrInvalidToken) && token != "" {
			token, full, out = "", true, davx.Delta{}
			continue
		}
		if token == "" && refusedSync(err) {
			// Google's CardDAV lists sync-collection among its reports yet
			// refuses one without a token: list the collection instead,
			// every pass, as for a server without sync-collection.
			changed, err := c.List(ctx, col.Href)
			return davx.Delta{Changed: changed}, true, err
		}
		if err != nil {
			return davx.Delta{}, false, err
		}
		out.Changed = append(out.Changed, delta.Changed...)
		out.Deleted = append(out.Deleted, delta.Deleted...)
		out.Token = delta.Token
		if !delta.More {
			return out, full, nil
		}
		if delta.Token == token {
			return davx.Delta{}, false, fmt.Errorf("dav sync pagination did not advance")
		}
		token = delta.Token
	}
}

// refusedSync reports whether a first sync-collection was refused as a
// request the server does not take (400, 405, 501), rather than for the
// credentials, a missing collection or a server failure.
func refusedSync(err error) bool {
	var status *davx.StatusError
	if !errors.As(err, &status) {
		return false
	}
	switch status.Code {
	case http.StatusBadRequest, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return true
	}
	return false
}

// askForDeleted makes the objects a sync calls deleted changes without an
// ETag, which are fetched: the server sends those it still has and
// fetchDAV removes the rest (providers.DAV.ServesDeleted).
func askForDeleted(delta davx.Delta) davx.Delta {
	for _, href := range delta.Deleted {
		delta.Changed = append(delta.Changed, davx.Change{Href: href})
	}
	delta.Deleted = nil
	return delta
}

func davHrefs(delta davx.Delta, full bool, etags map[string]string, pending map[string]bool) (fetch, deleted []string) {
	named := map[string]bool{}
	fetched := map[string]bool{}
	removed := map[string]bool{}
	for _, change := range delta.Changed {
		named[change.Href] = true
		old, exists := etags[change.Href]
		if !pending[change.Href] && !fetched[change.Href] && (!exists || change.ETag == "" || old != change.ETag) {
			fetch = append(fetch, change.Href)
			fetched[change.Href] = true
		}
	}
	for _, href := range delta.Deleted {
		if !pending[href] && !removed[href] {
			deleted = append(deleted, href)
			removed[href] = true
		}
	}
	if full {
		for href := range etags {
			if !named[href] && !pending[href] && !removed[href] {
				deleted = append(deleted, href)
			}
		}
	}
	return fetch, deleted
}

func (p *pass) fetchDAV(ctx context.Context, c *davx.Client, kind davx.Kind, col store.Collection, hrefs []string) error {
	for start := 0; start < len(hrefs); start += p.m.cfg.Batch {
		batch := hrefs[start:min(start+p.m.cfg.Batch, len(hrefs))]
		objects, missing, err := c.Multiget(ctx, kind, col.Href, batch)
		if err != nil {
			return fmt.Errorf("fetch dav objects: %w", err)
		}
		changed := false
		err = p.m.db.Tx(ctx, func(tx *store.Tx) error {
			for _, o := range objects {
				if err := p.indexDAV(ctx, tx, col, o); err != nil {
					return err
				}
			}
			n, err := tx.DeleteMissingObjects(ctx, col, missing)
			if err != nil {
				return err
			}
			changed = len(objects) > 0 || n > 0
			if changed {
				return p.emitDAV(ctx, tx, col.Kind)
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("store dav batch: %w", err)
		}
		if changed {
			p.markDAVChanged(col.ID)
		}
	}
	return nil
}

func (p *pass) deleteDAV(ctx context.Context, col store.Collection, hrefs []string) error {
	if len(hrefs) == 0 {
		return nil
	}
	changed := false
	err := p.m.db.Tx(ctx, func(tx *store.Tx) error {
		n, err := tx.DeleteMissingObjects(ctx, col, hrefs)
		if err != nil {
			return err
		}
		changed = n > 0
		if changed {
			return p.emitDAV(ctx, tx, col.Kind)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("delete dav objects: %w", err)
	}
	if changed {
		p.markDAVChanged(col.ID)
	}
	return nil
}

// markDAVChanged counts a collection once per pass, after its transaction
// commits, even when its objects span several batches and deletions.
func (p *pass) markDAVChanged(id int64) {
	if p.davChanged == nil {
		p.davChanged = make(map[int64]bool)
	}
	if !p.davChanged[id] {
		p.davChanged[id] = true
		p.changed++
	}
}

// emitDAV records a collection's change in the transaction that made it:
// its event, and for an address book the people index's mark
// (store.Tx.MarkPeopleStale).
func (p *pass) emitDAV(ctx context.Context, tx *store.Tx, kind api.CollectionKind) error {
	switch kind {
	case api.CollectionKindAddressbook:
		if err := tx.MarkPeopleStale(ctx); err != nil {
			return err
		}
		return tx.Emit(ctx, api.PeopleChanged{AccountID: p.acct.ID})
	case api.CollectionKindTasklist:
		return tx.Emit(ctx, api.TasksChanged{AccountID: p.acct.ID})
	default:
		return tx.Emit(ctx, api.CalendarChanged{AccountID: p.acct.ID})
	}
}

// relinkPeople relinks the people index once, in its own transaction, when
// a transaction marked it stale (store.Tx.MarkPeopleStale). A pass's
// batches commit apart and mark it; their pass calls this after its last
// collection, also after a failure. A relink that fails, or a pass cut off
// before it, leaves the durable mark, and the next pass relinks. The
// batches' people.changed came before the relink, so the relink sends its
// own: readers that refreshed early read the index again, linked.
func (p *pass) relinkPeople(ctx context.Context) error {
	stale, err := p.m.db.PeopleStale(ctx)
	if err != nil {
		return fmt.Errorf("read people mark: %w", err)
	}
	if !stale {
		return nil
	}
	err = p.m.db.Tx(ctx, func(tx *store.Tx) error {
		if err := tx.RelinkPeople(ctx); err != nil {
			return err
		}
		return tx.Emit(ctx, api.PeopleChanged{AccountID: p.acct.ID})
	})
	if err != nil {
		return fmt.Errorf("relink people: %w", err)
	}
	return nil
}
