package pimsync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/davx"
	"github.com/frostyard/frostmail/internal/graph"
	"github.com/frostyard/frostmail/internal/providers"
	"github.com/frostyard/frostmail/internal/store"
)

// replay writes the account's due changes to the server before the pass
// reads (docs/design/pim.md, Writes). A read-only account never writes.
func (p *pass) replay(ctx context.Context, services []store.Service) error {
	if p.acct.ReadOnly {
		return nil
	}
	if err := p.dropOldRestores(ctx); err != nil {
		return err
	}
	ops, err := p.m.db.DuePIMOps(ctx, p.acct.ID, p.m.db.Now())
	if err != nil {
		return err
	}
	for _, op := range ops {
		if err := p.replayOne(ctx, op, services); err != nil {
			return err
		}
	}
	return nil
}

// replayOne writes one change and finishes it. It returns only what ends
// the pass.
func (p *pass) replayOne(ctx context.Context, op store.PIMOp, services []store.Service) error {
	col, err := p.m.db.GetCollection(ctx, op.CollectionID)
	if errors.Is(err, store.ErrNotFound) {
		return p.finish(ctx, col, op, result{verdict: confirmed})
	}
	if err != nil {
		return err
	}
	send := p.sendObject
	if col.Kind == api.CollectionKindTasklist && strings.HasPrefix(op.Kind, "tasks.") {
		send = p.sendGoogleTask
	}
	r, err := send(ctx, op, col, services)
	if err != nil {
		return err
	}
	return p.finish(ctx, col, op, r)
}

// sendObject writes one put or delete of an event, a contact or a CalDAV
// task. Its error ends the pass.
func (p *pass) sendObject(ctx context.Context, op store.PIMOp, col store.Collection, services []store.Service) (result, error) {
	kind, service := davx.AddressBooks, api.ServiceKindContacts
	switch col.Kind {
	case api.CollectionKindCalendar:
		kind, service = davx.Calendars, api.ServiceKindCalendar
	case api.CollectionKindTasklist:
		kind, service = davx.Calendars, api.ServiceKindTasks
	}
	svc, ok := enabledService(services, service)
	if !ok || p.scope(service) != nil {
		return result{}, nil // waits until the service is on and signed in
	}
	var c objectServer
	if providers.ForKind(p.acct.Kind).DAV.Graph {
		gc, err := p.graphClient()
		if err != nil {
			return result{}, err
		}
		c = graphObjects{p: p, c: gc, col: col, op: op}
	} else {
		home, err := p.home(ctx, svc, kind)
		if err != nil {
			return notRead(err), nil
		}
		c = home
	}
	switch op.Kind {
	case "put":
		return p.put(ctx, c, kind, col, op)
	case "delete":
		if col.Kind == api.CollectionKindCalendar {
			return p.deleteEvent(ctx, c, col, op)
		}
		err := c.Delete(ctx, op.Href, op.IfMatch)
		if err != nil && kind == davx.AddressBooks && refusal(err) {
			p.refusal(col.Kind, err)
			return result{verdict: refused, err: err, reason: "changed"}, nil
		}
		if err != nil {
			return notWritten(err), nil
		}
		return result{verdict: confirmed}, nil
	}
	return notRead(fmt.Errorf("pimsync: no replay for %q", op.Kind)), nil
}

// objectServer is where a collection's objects are read and written by
// href: a DAV server, or Microsoft Graph through graphObjects, which takes
// and gives the sources maild derives (ADR-0040).
type objectServer interface {
	Get(ctx context.Context, href string) (davx.Object, error)
	Put(ctx context.Context, href string, data []byte, kind davx.Kind, ifMatch string) (davx.Written, error)
	Delete(ctx context.Context, href, ifMatch string) error
}

func enabledService(services []store.Service, kind api.ServiceKind) (store.Service, bool) {
	for _, s := range services {
		if s.Service == kind && s.Enabled {
			return s, true
		}
	}
	return store.Service{}, false
}

// put writes an object as stored here, conditional on op.IfMatch.
func (p *pass) put(ctx context.Context, c objectServer, kind davx.Kind, col store.Collection, op store.PIMOp) (result, error) {
	if op.ObjectID == nil {
		return result{verdict: confirmed}, nil
	}
	obj, err := p.m.db.GetObject(ctx, *op.ObjectID)
	if errors.Is(err, store.ErrNotFound) {
		return result{verdict: confirmed}, nil
	}
	if err != nil {
		return result{}, err
	}
	var w davx.Written
	var handled bool
	if g, ok := c.(graphObjects); ok && g.contacts() && op.IfMatch == "" {
		if op.Answer != "" {
			return result{}, g.resumeContactCreate(ctx, obj)
		}
		if next, projectErr := graph.ProjectContact(obj.Raw); projectErr == nil && len(next.Photo) == 0 {
			handled = true
			a, postErr := g.c.CreateContactAnswer(ctx, col.Href, next.Fields)
			switch {
			case postErr != nil:
				err = davError(postErr)
			case a.Status == http.StatusAccepted:
				w.Href = a.ID // the ordinary put/read-back path
			default:
				return result{}, g.keepContactAnswer(ctx, obj, a)
			}
		}
	}
	if !handled {
		w, err = c.Put(ctx, op.Href, obj.Raw, kind, op.IfMatch)
	}
	if err != nil && col.Kind == api.CollectionKindCalendar && refusal(err) {
		p.refusal(col.Kind, err)
		return p.refusedPut(ctx, c, op, err), nil
	}
	if err != nil {
		if payload, edit := ParseContactPayload(op.Payload); edit && kind == davx.AddressBooks && refusal(err) {
			p.refusal(col.Kind, err)
			if errors.Is(err, davx.ErrPrecondition) && !payload.Whole {
				return p.reapply(ctx, c, op, payload, err), nil
			}
			reason := "refused"
			if errors.Is(err, davx.ErrPrecondition) {
				reason = "changed"
			}
			return result{verdict: refused, err: err, reason: reason, server: serverCopy(ctx, c, op)}, nil
		}
		return notWritten(err), nil
	}
	r := result{verdict: confirmed, sent: &obj, left: w}
	if w.Href != op.Href {
		_, err := p.m.db.ObjectByHref(ctx, col.ID, w.Href)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return result{}, err
		}
		r.there = err == nil
	}
	if w.ETag == "" || r.there {
		got, err := c.Get(ctx, w.Href)
		switch {
		case errors.Is(err, davx.ErrNotFound):
			// The server took the change and has no object since: Outlook
			// removes an invitation the user declined.
			r.gone = true
		case err != nil:
			return result{verdict: unclear, err: err}, nil
		default:
			r.server = &got
		}
	}
	return r, nil
}
