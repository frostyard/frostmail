package pimsync

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/davx"
	"github.com/frostyard/frostmail/internal/graph"
	"github.com/frostyard/frostmail/internal/gtasks"
	"github.com/frostyard/frostmail/internal/store"
	"github.com/frostyard/frostmail/internal/vcardx"
)

// verdict is what came of a queued change.
type verdict int

const (
	waiting   verdict = iota // nothing was sent
	confirmed                // the write returned no error, or nothing is left to write
	refused                  // the change is not to be sent again
	trouble                  // any other error
	unclear                  // see notWritten; or the read after a write failed
)

// result is what a provider reports of a queued change.
type result struct {
	verdict verdict
	err     error // what went wrong; nil when confirmed

	// reason is the one calendar.refused or people.refused gives (changed,
	// deleted or refused); without one neither is emitted for this change.
	reason string

	sent   *store.Object // a confirmed change's object, as it was sent
	left   davx.Written  // where the server keeps sent, and its ETag
	there  bool          // an object is already stored here under left.Href
	server *davx.Object  // the server's version
	task   *gtasks.Task  // the same from Google Tasks
	gone   bool          // the server answered not found
}

func notRead(err error) result {
	switch {
	case endsPass(err):
		return result{verdict: trouble, err: err}
	case failsForGood(err):
		return result{verdict: refused, err: err}
	}
	return result{verdict: trouble, err: err}
}

// notWritten is notRead, with trouble made unclear unless err ends the
// pass, is an answer or is a failure to connect.
func notWritten(err error) result {
	r := notRead(err)
	if endsPass(err) || r.verdict == refused || answered(err) {
		return r
	}
	if op, ok := errors.AsType[*net.OpError](err); ok && op.Op == "dial" {
		return r
	}
	r.verdict = unclear
	return r
}

func answered(err error) bool {
	var de *davx.StatusError
	var ge *graph.StatusError
	var te *gtasks.APIError
	return errors.As(err, &de) || errors.As(err, &ge) || errors.As(err, &te) || errors.Is(err, davx.ErrNotFound) ||
		errors.Is(err, davx.ErrPrecondition) || errors.Is(err, graph.ErrDeltaExpired) || errors.Is(err, gtasks.ErrNotFound)
}

// refusal reports whether the server refused a change itself, or Outlook
// cannot store its source.
func refusal(err error) bool {
	var se *davx.StatusError
	var ge *graph.StatusError
	return errors.Is(err, davx.ErrPrecondition) || errors.As(err, &se) && se.Code/100 == 4 ||
		errors.As(err, &ge) && ge.Status/100 == 4 || errors.Is(err, errUnstorable)
}

// failsForGood is refusal, or a 4xx of Google Tasks.
func failsForGood(err error) bool {
	var ae *gtasks.APIError
	return refusal(err) || errors.As(err, &ae) && ae.Status/100 == 4
}

// endsPass reports a refused credential, or a sign-in to do again.
func endsPass(err error) bool {
	return errors.Is(err, davx.ErrUnauthorized) || errors.Is(err, gtasks.ErrUnauthorized) ||
		errors.Is(err, errSignIn) || errors.Is(err, errScope)
}

// finish decides what a change's result does to its queue row and to the
// copy here. It returns only what ends the pass.
func (p *pass) finish(ctx context.Context, col store.Collection, op store.PIMOp, r result) error {
	switch {
	case r.verdict == waiting:
		return nil
	case r.verdict == confirmed:
		return p.finishing(ctx, op, func(tx *finishTx) error {
			done, err := p.keep(ctx, tx, col, op, r)
			if err != nil || !done {
				return err
			}
			return tx.DonePIMOp(ctx, op.ID)
		})
	case r.reason != "":
		return p.giveWay(ctx, col, op, r)
	case endsPass(r.err):
		return r.err
	}
	return p.failed(ctx, op, r.err)
}

// keep stores what a confirmed change left, and reports whether the change
// is done. An object changed here while it was written is not: the change
// goes on from the version the write left, which the waiting changes made
// on the same version follow, and the local source, which has the later
// edits too, stays for the next pass to write.
func (p *pass) keep(ctx context.Context, tx *finishTx, col store.Collection, op store.PIMOp, r result) (bool, error) {
	switch {
	case r.task != nil:
		return true, p.keepGoogleTask(ctx, tx.Tx, col, *r.sent, *r.task)
	case r.sent == nil && r.server == nil:
		return true, nil
	case r.sent == nil:
		return true, p.keepServer(ctx, tx.Tx, col, *r.server)
	}
	if r.gone {
		if op.Kind == "put" && op.IfMatch == "" && !p.declined(*r.sent) {
			if err := p.keepCopy(ctx, tx, op, errNotThere); err != nil {
				return false, err
			}
		}
		if _, err := tx.DeleteObjects(ctx, col.ID, []string{r.sent.Href}); err != nil {
			return false, err
		}
		switch {
		case strings.HasPrefix(op.Kind, "tasks."):
			return true, nil
		case col.Kind == api.CollectionKindAddressbook:
			return true, tx.RelinkPeople(ctx)
		}
		return true, tx.Emit(ctx, api.CalendarChanged{AccountID: p.acct.ID})
	}
	switch {
	case r.there:
		if _, err := tx.DeleteObjects(ctx, col.ID, []string{r.sent.Href}); err != nil {
			return false, err
		}
	case r.left.Href != op.Href:
		if err := tx.SetObjectHref(ctx, r.sent.ID, r.left.Href); err != nil {
			return false, err
		}
	}
	etag := r.left.ETag
	if r.server != nil {
		etag = r.server.ETag
	}
	if !r.there {
		now, err := tx.GetObject(ctx, r.sent.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return false, err
		}
		if err == nil && !bytes.Equal(now.Raw, r.sent.Raw) {
			if err := tx.SetObjectETag(ctx, r.sent.ID, etag); err != nil {
				return false, err
			}
			if raw, ok := p.remotes[r.left.Href]; ok && r.server != nil {
				if err := tx.SetObjectRemote(ctx, r.sent.ID, raw); err != nil {
					return false, err
				}
			}
			_, err := tx.RebasePIMOps(ctx, col.ID, op.Href, op.IfMatch, r.left.Href, etag)
			return false, err
		}
	}
	if r.server == nil {
		return true, tx.SetObjectETag(ctx, r.sent.ID, r.left.ETag)
	}
	return true, p.keepServer(ctx, tx.Tx, col, *r.server)
}

// keepServer stores the server's version here.
func (p *pass) keepServer(ctx context.Context, tx *store.Tx, col store.Collection, server davx.Object) error {
	if err := p.indexDAV(ctx, tx, col, server); err != nil {
		return err
	}
	if col.Kind == api.CollectionKindAddressbook {
		return tx.RelinkPeople(ctx)
	}
	return nil
}

// keepGoogleTask stores a task as Google answered it, under its ID there.
func (p *pass) keepGoogleTask(ctx context.Context, tx *store.Tx, col store.Collection, obj store.Object, task gtasks.Task) error {
	if obj.Href != task.ID {
		if err := tx.SetObjectHref(ctx, obj.ID, task.ID); err != nil {
			return err
		}
		if err := tx.ReparentTasks(ctx, col.ID, obj.Href, task.ID); err != nil {
			return err
		}
	}
	if err := indexGoogleTask(ctx, tx, col.ID, task); err != nil {
		return err
	}
	return tx.Emit(ctx, api.TasksChanged{AccountID: p.acct.ID})
}

// giveWay ends a refused event or contact change, and names it in
// calendar.refused or people.refused.
func (p *pass) giveWay(ctx context.Context, col store.Collection, op store.PIMOp, r result) error {
	event := col.Kind == api.CollectionKindCalendar
	named := p.contactOf
	if event {
		named = p.eventOf
	}
	name, id := named(ctx, op)
	return p.finishing(ctx, op, func(tx *finishTx) error {
		switch {
		case r.server != nil:
			if err := p.indexDAV(ctx, tx.Tx, col, *r.server); err != nil {
				return err
			}
		case r.reason == "deleted" || event && op.IfMatch == "":
			if op.Kind == "put" && op.IfMatch == "" {
				if err := p.keepCopy(ctx, tx, op, r.err); err != nil {
					return err
				}
			}
			if _, err := tx.DeleteObjects(ctx, col.ID, []string{op.Href}); err != nil {
				return err
			}
			id = nil
			if event {
				if err := backFromMove(ctx, tx.Tx, op); err != nil {
					return err
				}
			}
		default:
			if err := tx.SetCollectionSync(ctx, col.ID, "", ""); err != nil {
				return err
			}
		}
		if event {
			if err := tx.Emit(ctx, api.CalendarRefused{AccountID: p.acct.ID, EventID: id, Summary: name, Reason: r.reason}); err != nil {
				return err
			}
			return tx.DonePIMOp(ctx, op.ID)
		}
		if op.Kind != "delete" {
			if err := tx.RelinkPeople(ctx); err != nil {
				return err
			}
		}
		if err := tx.Emit(ctx, api.PeopleRefused{AccountID: p.acct.ID, ContactID: id, Name: name, Reason: r.reason}); err != nil {
			return err
		}
		return tx.DonePIMOp(ctx, op.ID)
	})
}

// contactOf is the name and ID of the contact an op writes; a delete's
// name comes from its payload.
func (p *pass) contactOf(ctx context.Context, op store.PIMOp) (string, *int64) {
	if op.Kind == "delete" {
		var payload ContactPayload
		_ = json.Unmarshal([]byte(op.Payload), &payload)
		return payload.Name, nil
	}
	name := ""
	if op.ObjectID != nil {
		if obj, err := p.m.db.GetObject(ctx, *op.ObjectID); err == nil {
			if card, err := vcardx.Parse(obj.Raw); err == nil {
				name = card.DisplayName()
			}
		}
	}
	return name, op.ObjectID
}

// retryAfter is the wait after each failed attempt; the change fails for
// good after the last.
func retryAfter(attempts int) time.Duration {
	waits := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}
	if attempts >= len(waits) {
		return 0
	}
	return waits[attempts]
}

// failed records a failure on the change.
func (p *pass) failed(ctx context.Context, op store.PIMOp, err error) error {
	p.m.log.Warn("pim change not written", "account", p.acct.ID, "href", op.Href, "err", err)
	var next time.Time
	forGood := failsForGood(err)
	if wait := retryAfter(op.Attempts); !forGood && wait > 0 {
		next = p.m.db.Now().Add(wait)
	}
	if forGood {
		if col, cerr := p.m.db.GetCollection(ctx, op.CollectionID); cerr == nil {
			p.refusal(col.Kind, err)
		}
	}
	return p.finishing(ctx, op, func(tx *finishTx) error {
		if err := tx.RetryPIMOp(ctx, op.ID, next, err.Error()); err != nil {
			return err
		}
		if next.IsZero() && strings.HasPrefix(op.Kind, "tasks.") {
			return p.refusedTask(ctx, tx, op, err)
		}
		if !next.IsZero() || op.Kind != "put" || op.IfMatch != "" {
			return nil
		}
		// A creation that failed for good is removed here, and a copy kept.
		if err := p.keepCopy(ctx, tx, op, err); err != nil {
			return err
		}
		if _, err := tx.DeleteObjects(ctx, op.CollectionID, []string{op.Href}); err != nil {
			return err
		}
		return tx.RelinkPeople(ctx)
	})
}

// refusedTask follows a Google task change that failed for good: a new
// task is removed here, and a copy kept; otherwise the list is listed in
// full at the next pass.
func (p *pass) refusedTask(ctx context.Context, tx *finishTx, op store.PIMOp, why error) error {
	if op.Kind == "tasks.insert" {
		if err := p.keepCopy(ctx, tx, op, why); err != nil {
			return err
		}
		_, err := tx.DeleteObjects(ctx, op.CollectionID, []string{op.Href})
		return err
	}
	return tx.SetCollectionSync(ctx, op.CollectionID, "", "")
}
