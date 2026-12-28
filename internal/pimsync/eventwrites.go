package pimsync

import (
	"context"
	"errors"

	"github.com/frostyard/frostmail/internal/calendar"
	"github.com/frostyard/frostmail/internal/davx"
	"github.com/frostyard/frostmail/internal/store"
)

// The calendar's side of the replay (ADR-0030; docs/design/pim.md,
// Editing): an event put the server refused is applied again when it
// still fits, and a move's delete waits for its put.

// refusedPut handles an event put the server refused: a 412 on an edit
// is applied again to the server's version when it fits; anything else
// leaves the server's version and tells the app.
func (p *pass) refusedPut(ctx context.Context, c objectServer, op store.PIMOp, err error) result {
	payload, edit := ParseEventPayload(op.Payload)
	precondition := errors.Is(err, davx.ErrPrecondition)
	if precondition && edit && !payload.Whole {
		return p.reapplyEvent(ctx, c, op, payload, err)
	}
	p.m.log.Warn("event change refused", "account", p.acct.ID, "href", op.Href, "err", err)
	reason := "refused"
	if precondition {
		reason = "changed"
	}
	return result{verdict: refused, err: err, reason: reason, server: serverCopy(ctx, c, op)}
}

// serverCopy is the server's version of what a refused put would have
// replaced, so that it replaces the local one at once: a later listing
// would not fetch it, its ETag being the one the local copy already has.
// It is nil for a creation, or when the server does not answer.
func serverCopy(ctx context.Context, c objectServer, op store.PIMOp) *davx.Object {
	if op.IfMatch == "" {
		return nil
	}
	server, err := c.Get(ctx, op.Href)
	if err != nil {
		return nil
	}
	return &server
}

// reapplyEvent is reapply for an event edit.
func (p *pass) reapplyEvent(ctx context.Context, c objectServer, op store.PIMOp, payload EventPayload, because error) result {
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
		if err := p.m.db.TxDurable(ctx, func(tx *store.Tx) error {
			return RecordEventSequences(ctx, tx, op.AccountID, op.AccountID, server.Data, raw, p.m.cfg.Local)
		}); err != nil {
			return notRead(err)
		}
		w, err := c.Put(ctx, op.Href, raw, davx.Calendars, server.ETag)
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

// backFromMove drops the delete a refused creation's move waits for, and
// lists the calendar it left in full again, which brings the event back.
func backFromMove(ctx context.Context, tx *store.Tx, op store.PIMOp) error {
	if op.Kind != "put" || op.IfMatch != "" {
		return nil
	}
	cols, err := tx.DropDeletesAfter(ctx, op.ID)
	if err != nil {
		return err
	}
	for _, col := range cols {
		if err := tx.SetCollectionSync(ctx, col, "", ""); err != nil {
			return err
		}
	}
	return nil
}

// eventOf is the summary and event (the master's row) of the object an
// op writes; the summary of a delete comes from its payload.
func (p *pass) eventOf(ctx context.Context, op store.PIMOp) (string, *int64) {
	payload, _ := ParseEventPayload(op.Payload)
	if op.ObjectID == nil {
		return payload.Summary, nil
	}
	obj, err := p.m.db.GetObject(ctx, *op.ObjectID)
	if err != nil {
		return payload.Summary, nil
	}
	events, err := p.m.db.EventsByUID(ctx, p.acct.ID, obj.UID)
	if err != nil {
		return payload.Summary, nil
	}
	for _, e := range events {
		if e.ObjectID == obj.ID && e.RecurrenceID == "" {
			return e.Summary, &e.ID
		}
	}
	if events, err := calendar.Parse(obj.Raw, calendar.Options{}); err == nil && len(events) > 0 {
		return events[0].Summary, nil
	}
	return payload.Summary, nil
}

// deleteEvent writes an event's delete. A move's delete waits while the
// put to the other calendar is queued, and is dropped, the event coming
// back here, if the server refused that put. A 412 or another refusal
// brings the server's version back; a 404 is a delete already done.
func (p *pass) deleteEvent(ctx context.Context, c objectServer, col store.Collection, op store.PIMOp) (result, error) {
	payload, _ := ParseEventPayload(op.Payload)
	if _, queued, err := p.m.db.PIMOpState(ctx, op.ID); err != nil || !queued {
		return result{}, err // dropped earlier in this pass, with the move's refused put
	}
	if payload.After != 0 {
		state, queued, err := p.m.db.PIMOpState(ctx, payload.After)
		if err != nil {
			return result{}, err
		}
		if queued && state != "failed" {
			return result{}, nil
		}
		if queued {
			return result{verdict: refused, err: errMove, reason: "refused"}, nil
		}
	}
	err := c.Delete(ctx, op.Href, op.IfMatch)
	switch {
	case err == nil || errors.Is(err, davx.ErrNotFound):
		return result{verdict: confirmed}, nil
	case errors.Is(err, davx.ErrPrecondition):
		p.refusal(col.Kind, err)
		return result{verdict: refused, err: err, reason: "changed"}, nil
	case refusal(err):
		p.refusal(col.Kind, err)
		return result{verdict: refused, err: err, reason: "refused"}, nil
	}
	return notWritten(err), nil
}

// errMove ends a move's delete whose put failed for good.
var errMove = errors.New("pimsync: the move to the other calendar failed")
