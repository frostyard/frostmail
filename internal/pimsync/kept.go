package pimsync

import (
	"cmp"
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
	p.m.log.Warn("no copy kept of an item that was not saved", "account", p.acct.ID, "href", op.Href, "err", err)
	return run(true)
}

// keepCopy stores a notice of a change that failed for good, with a copy of
// the item as it is here (ADR-0080). It comes before the item is removed or
// replaced by the server's. An item that is gone already, deleted by the
// user, has none. An error ends the transaction, which finishing runs again
// without the copy.
func (p *pass) keepCopy(ctx context.Context, tx *finishTx, op store.PIMOp, why error) error {
	if tx.noCopy || errors.Is(why, errMove) {
		return nil
	}
	c, err := p.m.describe(ctx, tx.Tx, op)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	tx.copied = true
	if err != nil {
		return err
	}
	if why != nil {
		c.Reason = why.Error()
	}
	return tx.KeepCopy(ctx, c)
}

// describe is op's item as the user is told of it, or store.ErrNotFound
// when it is not here. A source that does not parse has no title or date.
func (m *Manager) describe(ctx context.Context, tx *store.Tx, op store.PIMOp) (store.KeptCopy, error) {
	col, err := tx.GetCollection(ctx, op.CollectionID)
	if err != nil {
		return store.KeptCopy{}, err
	}
	c := store.KeptCopy{AccountID: op.AccountID, Collection: col.Name, Kind: api.KeptKindEvent, Change: api.KeptChangeEdit}
	switch col.Kind {
	case api.CollectionKindAddressbook:
		c.Kind = api.KeptKindContact
	case api.CollectionKindTasklist:
		c.Kind = api.KeptKindTask
	}
	switch {
	case strings.HasSuffix(op.Kind, "delete"):
		var item struct {
			Summary string `json:"summary"`
			Name    string `json:"name"` // a contact's
		}
		_ = json.Unmarshal([]byte(op.Payload), &item)
		c.Change, c.Title = api.KeptChangeDelete, cmp.Or(item.Summary, item.Name)
		return c, nil
	case op.Kind == "tasks.insert" || op.Kind == "put" && op.IfMatch == "":
		c.Change = api.KeptChangeCreate
	}
	if op.ObjectID == nil {
		return c, store.ErrNotFound
	}
	obj, err := tx.GetObject(ctx, *op.ObjectID)
	if err != nil {
		return c, err
	}
	c.Source = obj.Raw
	opts := calendar.Options{Local: m.cfg.Local}
	switch {
	case c.Kind == api.KeptKindContact:
		if card, err := vcardx.Parse(obj.Raw); err == nil {
			c.Title = card.DisplayName()
		}
	case obj.Kind == store.ObjectGTask:
		waiting, err := tx.WaitingPIMOps(ctx, op.AccountID)
		if err != nil {
			return c, err
		}
		// Google's answer to an earlier edit, stored here, lacks op's and the later ones.
		var edits []string
		for _, o := range append([]store.PIMOp{op}, waiting...) {
			if o.Kind == "tasks.patch" && o.ID >= op.ID && o.ObjectID != nil && *o.ObjectID == obj.ID {
				edits = append(edits, o.Payload)
			}
		}
		c.Source, c.Title, c.Date = googleTaskSource(obj, m.db.Now(), edits...)
	case c.Kind == api.KeptKindTask:
		if todo, err := calendar.ParseTodo(obj.Raw, opts); err == nil {
			c.Title, c.Date = todo.Summary, todo.Due
		}
	default:
		if events, err := calendar.Parse(obj.Raw, opts); err == nil && len(events) > 0 {
			// The series, not a changed occurrence written before it.
			event := events[max(0, slices.IndexFunc(events, func(e calendar.Event) bool { return e.RecurrenceID == "" }))]
			c.Title, c.Date = event.Summary, store.FormatTime(event.Start)
			if event.AllDay {
				c.Date = event.Start.Format(time.DateOnly)
			}
		}
	}
	return c, nil
}

// TaskTitle is a task object's title, for the payload of its delete.
func TaskTitle(obj store.Object) string {
	if obj.Kind == store.ObjectGTask {
		_, title, _ := googleTaskSource(obj, time.Time{})
		return title
	}
	todo, _ := calendar.ParseTodo(obj.Raw, calendar.Options{})
	return todo.Summary
}

// watchLate tells of late changes until ctx ends. It is no account's loop:
// a change can wait because its account's loop cannot write, or has none.
func (m *Manager) watchLate(ctx context.Context) {
	tick := time.NewTicker(m.cfg.LateCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if err := m.tellLate(ctx); err != nil && ctx.Err() == nil {
			m.log.Warn("late changes not told", "err", err)
		}
	}
}

// tellLate stores a notice for each change that has waited Config.Late. It
// sends nothing and leaves the queue as it is; the notice goes with the
// change (store.Tx.DonePIMOp).
func (m *Manager) tellLate(ctx context.Context) error {
	return m.db.Tx(ctx, func(tx *store.Tx) error {
		ops, err := tx.LatePIMOps(ctx, m.db.Now().Add(-m.cfg.Late))
		if err != nil {
			return err
		}
		for _, op := range ops {
			c, err := m.describe(ctx, tx, op)
			if errors.Is(err, store.ErrNotFound) {
				continue // nothing is left to write
			}
			if err != nil {
				return err
			}
			c.OpID, c.Reason, c.Source = op.ID, op.LastError, nil
			if err := tx.KeepCopy(ctx, c); err != nil {
				return err
			}
		}
		return nil
	})
}

// errListGone is why the changes waiting in a list failed.
var errListGone = errors.New("the server no longer lists its calendar, address book or task list")

// replaceCollections stores the server's lists of a kind, and makes the one
// at defaultHref, when set, the default. A list that is gone takes its
// waiting changes with it: each item's oldest is kept a copy of.
func (p *pass) replaceCollections(ctx context.Context, kind api.CollectionKind, list []store.RemoteCollection, defaultHref string) ([]store.Collection, error) {
	var cols []store.Collection
	err := p.finishing(ctx, store.PIMOp{}, func(tx *finishTx) error {
		ops, err := tx.WaitingPIMOps(ctx, p.acct.ID)
		if err != nil {
			return err
		}
		told := map[int64]bool{}
		for _, op := range ops {
			col, err := tx.GetCollection(ctx, op.CollectionID)
			if err != nil {
				return err
			}
			listed := slices.ContainsFunc(list, func(c store.RemoteCollection) bool { return c.Href == col.Href })
			if col.Kind != kind || listed || op.ObjectID == nil || told[*op.ObjectID] {
				continue
			}
			told[*op.ObjectID] = true
			if err := p.keepCopy(ctx, tx, op, errListGone); err != nil {
				return err
			}
		}
		if cols, err = tx.ReplaceCollections(ctx, p.acct.ID, kind, list); err != nil || defaultHref == "" {
			return err
		}
		_, err = tx.UseServerDefault(ctx, p.acct.ID, kind, defaultHref)
		return err
	})
	return cols, err
}

// googleTaskSource is a Google task stored here, with edits (each a
// store.TaskChange) in it, as a VTODO with its title, notes, due date and
// whether it is completed.
func googleTaskSource(obj store.Object, now time.Time, edits ...string) (source []byte, title, due string) {
	var task struct {
		Title  string `json:"title"`
		Notes  string `json:"notes"`
		Due    string `json:"due"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(obj.Raw, &task) // maild's own JSON
	completed := task.Status == "completed"
	change := store.TaskChange{Title: &task.Title, Notes: &task.Notes, Due: &task.Due, Completed: &completed}
	for _, edit := range edits {
		_ = json.Unmarshal([]byte(edit), &change) // through its pointers
	}
	due = task.Due
	if len(due) > len(time.DateOnly) {
		due = due[:len(time.DateOnly)]
	}
	// iCalendar text has one line break; a bare carriage return would go.
	breaks := strings.NewReplacer("\r\n", "\n", "\r", "\n")
	task.Title, task.Notes = breaks.Replace(task.Title), breaks.Replace(task.Notes)
	return calendar.NewTodo(obj.UID, calendar.TodoChange{Summary: &task.Title, Description: &task.Notes, Due: &due, Completed: &completed}, "", now), task.Title, due
}
