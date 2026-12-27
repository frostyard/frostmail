package pimsync

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/calendar"
	"github.com/frostyard/frostmail/internal/providers"
	"github.com/frostyard/frostmail/internal/store"
	"github.com/frostyard/frostmail/internal/vcardx"
)

// errNotThere is why a copy is kept of an item whose creation the server
// answered without an error.
var errNotThere = errors.New("the server took the item, but did not have it afterwards")

// declined reports whether obj is an invitation the user declined, whole,
// in Outlook, which takes it off the calendar itself: nothing is lost.
func (p *pass) declined(obj store.Object) bool {
	if obj.Kind != store.ObjectVEvent || !providers.ForKind(p.acct.Kind).DAV.Graph {
		return false
	}
	events, err := calendar.Parse(obj.Raw, calendar.Options{Local: p.m.cfg.Local, UserEmails: p.userEmails})
	return err == nil && slices.ContainsFunc(events, func(e calendar.Event) bool { return e.RecurrenceID == "" && e.PartStat == "declined" })
}

// finishTx is a transaction that finishes a change, and can keep a copy.
type finishTx struct {
	*store.Tx
	noCopy bool // keepCopy does nothing
	copied bool // keepCopy stored a copy, or failed to
}

// finishing runs fn in a transaction. One with a copy that fails runs again
// without it: a copy never keeps a change from finishing, or the queue
// would send it again. A savepoint around the copy is not enough: SQLite
// can roll the whole transaction back when the disk is full, and the copy
// can take the room a later step or the commit needs.
func (p *pass) finishing(ctx context.Context, op store.PIMOp, fn func(*finishTx) error) error {
	copied := false
	run := func(noCopy bool) error {
		return p.m.db.Tx(ctx, func(tx *store.Tx) error {
			f := &finishTx{Tx: tx, noCopy: noCopy}
			err := fn(f)
			copied = f.copied
			return err
		})
	}
	err := run(false)
	if err == nil || !copied {
		return err
	}
	if again := run(true); again != nil {
		return again
	}
	p.m.log.Warn("no copy kept of an item that was not saved", "account", p.acct.ID, "href", op.Href, "err", err)
	return nil
}

// keepCopy stores a copy of the new object op could not create, for the
// user, before the object is removed here (ADR-0080). An object that is
// gone already, deleted by the user, has none. An error ends the
// transaction, which finishing runs again without the copy.
func (p *pass) keepCopy(ctx context.Context, tx *finishTx, op store.PIMOp, why error) error {
	if tx.noCopy {
		return nil
	}
	obj, err := tx.ObjectByHref(ctx, op.CollectionID, op.Href)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	tx.copied = true
	if err != nil {
		return err
	}
	col, err := tx.GetCollection(ctx, op.CollectionID)
	if err != nil {
		return err
	}
	c := store.KeptCopy{AccountID: op.AccountID, Collection: col.Name, Source: obj.Raw}
	if why != nil {
		c.Reason = why.Error()
	}
	// A source that does not parse is kept without a title or a date.
	opts := calendar.Options{Local: p.m.cfg.Local}
	switch {
	case col.Kind == api.CollectionKindAddressbook:
		c.Kind = api.KeptKindContact
		if card, err := vcardx.Parse(obj.Raw); err == nil {
			c.Title = card.DisplayName()
		}
	case obj.Kind == store.ObjectGTask:
		c.Kind = api.KeptKindTask
		c.Source, c.Title, c.Date = googleTaskSource(obj, p.m.db.Now())
	case col.Kind == api.CollectionKindTasklist:
		c.Kind = api.KeptKindTask
		if todo, err := calendar.ParseTodo(obj.Raw, opts); err == nil {
			c.Title, c.Date = todo.Summary, todo.Due
		}
	default:
		c.Kind = api.KeptKindEvent
		if events, err := calendar.Parse(obj.Raw, opts); err == nil && len(events) > 0 {
			// The series, not a changed occurrence written before it.
			event := events[max(0, slices.IndexFunc(events, func(e calendar.Event) bool { return e.RecurrenceID == "" }))]
			c.Title, c.Date = event.Summary, store.FormatTime(event.Start)
			if event.AllDay {
				c.Date = event.Start.Format(time.DateOnly)
			}
		}
	}
	return tx.KeepCopy(ctx, c)
}

// googleTaskSource is a Google task stored here as a VTODO with its title,
// notes and due date.
func googleTaskSource(obj store.Object, now time.Time) (source []byte, title, due string) {
	var task struct {
		Title string `json:"title"`
		Notes string `json:"notes"`
		Due   string `json:"due"`
	}
	_ = json.Unmarshal(obj.Raw, &task) // maild's own JSON
	due = task.Due
	if len(due) > len(time.DateOnly) {
		due = due[:len(time.DateOnly)]
	}
	// iCalendar text has one line break; a bare carriage return would go.
	breaks := strings.NewReplacer("\r\n", "\n", "\r", "\n")
	task.Title, task.Notes = breaks.Replace(task.Title), breaks.Replace(task.Notes)
	return calendar.NewTodo(obj.UID, calendar.TodoChange{Summary: &task.Title, Description: &task.Notes, Due: &due}, "", now), task.Title, due
}
