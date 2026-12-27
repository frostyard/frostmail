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

// keepCopy stores a copy of the new object op could not create, for the
// user, before the object is removed here (ADR-0080). An object that is
// gone already, deleted by the user, has none.
func (p *pass) keepCopy(ctx context.Context, tx *store.Tx, op store.PIMOp, why error) error {
	obj, err := tx.ObjectByHref(ctx, op.CollectionID, op.Href)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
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
