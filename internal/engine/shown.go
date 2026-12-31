package engine

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
	"github.com/frostyard/frostmail/internal/vcardx"
)

// An editor's save says, in shown, what the editor showed for the fields it
// sets (ADR-0081). shownCheck compares those values with the copy here, and
// err refuses the save when one differs. Every comparison is made with what
// was read no earlier than the object the write patches: the write starts
// again when that object is replaced (retryWrite), so nothing a pass brings
// in between is written over.
type shownCheck struct {
	what    string   // the thing saved, such as "event"
	missing string   // a field that is set and not shown
	changed []string // the fields that differ, in words
}

// field compares one field: whether the save sets it, whether shown has it,
// and whether both are the same here.
func (s *shownCheck) field(name string, set, shown bool, same func() bool) {
	switch {
	case !set:
	case !shown:
		s.missing = cmp.Or(s.missing, name)
	case !same():
		s.changed = append(s.changed, name)
	}
}

// err is the refusal: invalidParams for a save that does not say what it
// showed for each of its fields, conflict for a stale one.
func (s *shownCheck) err() error {
	if s.missing != "" {
		return api.InvalidParams("shown lacks the %s, which the change sets", s.missing)
	}
	if len(s.changed) == 0 {
		return nil
	}
	return api.Conflict("the %s of this %s changed after you opened it, so this save was refused and changed nothing; look at the new value before you save again",
		strings.Join(s.changed, " and the "), s.what)
}

// shownValue compares a field that one pointer holds.
func shownValue[T comparable](s *shownCheck, name string, set, shown *T, here T) {
	s.field(name, set != nil, shown != nil, func() bool { return *shown == here })
}

// shownList compares a list that a save replaces as a whole.
func shownList[T comparable](s *shownCheck, name string, set, shown, here []T) {
	s.field(name, set != nil, shown != nil, func() bool { return slices.Equal(shown, here) })
}

// checkEventShown compares an event's save with the event here, which is
// read after its object (t.obj).
func (c calendarService) checkEventShown(ctx context.Context, t eventTarget, p *api.CalendarUpdateParams) error {
	if p.Shown == nil {
		return nil
	}
	here, err := c.shownEvent(ctx, t, p.RecurrenceID)
	if err != nil {
		return err
	}
	return compareEvent(p.Fields, *p.Shown, here)
}

// compareEvent compares every field of f that is set.
func compareEvent(f, shown api.EventFields, here api.CalendarEvent) error {
	s := &shownCheck{what: "event"}
	shownValue(s, "title", f.Summary, shown.Summary, here.Summary)
	shownValue(s, "location", f.Location, shown.Location, here.Location)
	shownValue(s, "notes", f.Description, shown.Description, here.Description)
	s.times(f, shown, here)
	shownValue(s, "repeat", f.Rrule, shown.Rrule, eventRule(here.Recurrence))
	shownList(s, "alerts", f.Alarms, shown.Alarms, here.Alarms)
	shownValue(s, "show as", f.Transparent, shown.Transparent, here.Transparent)
	shownValue(s, "calendar", f.CalendarID, shown.CalendarID, here.CalendarID)
	s.field("invitees", f.Attendees != nil, shown.Attendees != nil, func() bool {
		return slices.Equal(inviteeKeys(shown.Attendees), attendeeKeys(here.Attendees))
	})
	return s.err()
}

// times compares an event's times as one field: a save sets them together,
// and a new start means nothing without the end and the zone it was made
// from.
func (s *shownCheck) times(f, shown api.EventFields, here api.CalendarEvent) {
	set := f.AllDay != nil || f.Start != nil || f.End != nil || f.TimeZone != nil || f.StartDate != nil || f.EndDate != nil
	allDay := shown.AllDay != nil && *shown.AllDay
	has := shown.AllDay != nil && (allDay && shown.StartDate != nil && shown.EndDate != nil ||
		!allDay && shown.Start != nil && shown.End != nil && shown.TimeZone != nil)
	s.field("time", set, has, func() bool {
		if allDay {
			return here.AllDay && *shown.StartDate == here.StartDate && *shown.EndDate == here.EndDate
		}
		return !here.AllDay && shown.Start.Equal(here.Start) && shown.End.Equal(here.End) && *shown.TimeZone == here.TimeZone
	})
}

// shownEvent is the event as calendar.event gives it now for what the
// editor opened. An occurrence that has values of its own by now is read
// with them: the editor may have opened it when it had the series'.
func (c calendarService) shownEvent(ctx context.Context, t eventTarget, recurrenceID *string) (api.CalendarEvent, error) {
	id, occurrence := t.row.ID, ""
	if t.series && recurrenceID != nil && *recurrenceID != t.row.RecurrenceID {
		occurrence = *recurrenceID
		rows, err := c.DB.EventsByUID(ctx, t.row.AccountID, t.row.UID)
		if err != nil {
			return api.CalendarEvent{}, err
		}
		for _, r := range rows {
			if r.ObjectID == t.obj.ID && r.RecurrenceID == occurrence {
				id, occurrence = r.ID, ""
			}
		}
	}
	row, err := c.DB.Event(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return api.CalendarEvent{}, errObjectChanged // a pass took it since the object was read
	}
	if err != nil {
		return api.CalendarEvent{}, err
	}
	if occurrence != "" {
		if row, _, err = occurrenceOf(row, occurrence); err != nil {
			return api.CalendarEvent{}, err
		}
	}
	return calendarEventAPI(row, t.emails), nil
}

// eventRule is the RRULE value of an event's recurrence lines, or "".
func eventRule(recurrence string) string {
	for line := range strings.Lines(recurrence) {
		if rule, ok := strings.CutPrefix(line, "RRULE:"); ok {
			return strings.TrimSpace(rule)
		}
	}
	return ""
}

// inviteeKeys and attendeeKeys are who is invited, and as what, in one
// order. An answer or a name is not the editor's to change, so a new one is
// no difference.
func inviteeKeys(invitees []api.Invitee) []string {
	out := make([]string, 0, len(invitees))
	for _, i := range invitees {
		role := api.AttendeeRoleRequired
		if i.Role != nil {
			role = *i.Role
		}
		out = append(out, strings.ToLower(strings.TrimSpace(i.Email))+" "+string(role))
	}
	slices.Sort(out)
	return out
}

func attendeeKeys(attendees []api.Attendee) []string {
	var invitees []api.Invitee
	for _, a := range attendees {
		if !a.IsUser {
			invitees = append(invitees, api.Invitee{Email: a.Email, Role: &a.Role})
		}
	}
	return inviteeKeys(invitees)
}

// checkContactShown compares a contact's save with the object it patches.
func checkContactShown(obj store.Object, p *api.PeopleUpdateParams, now time.Time) error {
	if p.Shown == nil {
		return nil
	}
	card, err := vcardx.Parse(obj.Raw)
	if err != nil {
		return err
	}
	here := contactFromCard(card)
	if compareContact(p.Fields, *p.Shown, p.Unshown, here) == nil {
		return nil
	}
	shown, unshown := asWritten(obj.Raw, *p.Shown, now)
	unshown = valueOf(p.Unshown) + " " + unshown
	return compareContact(p.Fields, shown, &unshown, here)
}

// asWritten is shown as it reads once it is in the card. An editor that
// goes on after a save shows what it sent, and a card can give that back
// another way: a trimmed label, an address given twice only once. The second
// line of such an address is what the card then has unshown.
func asWritten(raw []byte, shown api.ContactFields, now time.Time) (api.ContactFields, string) {
	f, err := fieldsOf(shown)
	if err != nil {
		return shown, ""
	}
	written, err := vcardx.Patch(raw, f, now)
	if err != nil {
		return shown, ""
	}
	card, err := vcardx.Parse(written)
	if err != nil {
		return shown, ""
	}
	c := contactFromCard(card)
	// Infer hidden email lines only when the editor sent enough rows to
	// account for them. Patching an unchanged, coalesced list leaves the
	// server's extra lines alone; those lines are not evidence of our save.
	emailsAsSent := len(card.Emails) == len(shown.Emails)
	set(&shown.GivenName, c.GivenName)
	set(&shown.FamilyName, c.FamilyName)
	set(&shown.Nickname, c.Nickname)
	set(&shown.Organization, c.Organization)
	set(&shown.Title, c.Title)
	set(&shown.Birthday, c.Birthday)
	set(&shown.Note, c.Note)
	setList(&shown.Emails, c.Emails)
	setList(&shown.Phones, c.Phones)
	setList(&shown.URLs, c.URLs)
	setList(&shown.Addresses, c.Addresses)
	if digest := card.Unshown["EMAIL"]; emailsAsSent && digest != "" {
		return shown, "EMAIL:" + digest
	}
	return shown, ""
}

// set and setList replace a field that is there.
func set(field **string, value string) {
	if *field != nil {
		*field = &value
	}
}

func setList[T any](field *[]T, value []T) {
	if *field != nil {
		*field = value
	}
}

// unshownFields is a contact's Unshown: the properties of its fields that
// say more than the fields do, as "NOTE:digest", or nil. Its photo has its
// own, in ContactPhoto.
func unshownFields(card *vcardx.Card) *string {
	var out []string
	for name, digest := range card.Unshown {
		if name != "PHOTO" {
			out = append(out, name+":"+digest)
		}
	}
	if len(out) == 0 {
		return nil
	}
	slices.Sort(out)
	joined := strings.Join(out, " ")
	return &joined
}

// unshown compares what a save of a field replaces and no editor can show:
// it must be as it was when the editor got the contact. Where there is none
// now there is nothing to lose.
func (s *shownCheck) unshown(name string, set bool, property string, was, here *string) {
	if !set || slices.Contains(s.changed, name) {
		return
	}
	for _, entry := range strings.Fields(valueOf(here)) {
		if strings.HasPrefix(entry, property+":") && !slices.Contains(strings.Fields(valueOf(was)), entry) {
			s.changed = append(s.changed, name)
		}
	}
}

// compareContact compares every field of f that is set.
func compareContact(f, shown api.ContactFields, unshown *string, here api.Contact) error {
	s := &shownCheck{what: "contact"}
	shownValue(s, "first name", f.GivenName, shown.GivenName, here.GivenName)
	shownValue(s, "last name", f.FamilyName, shown.FamilyName, here.FamilyName)
	shownValue(s, "nickname", f.Nickname, shown.Nickname, here.Nickname)
	shownValue(s, "company", f.Organization, shown.Organization, here.Organization)
	shownValue(s, "job title", f.Title, shown.Title, here.Title)
	shownList(s, "email addresses", f.Emails, shown.Emails, here.Emails)
	shownList(s, "phone numbers", f.Phones, shown.Phones, here.Phones)
	shownList(s, "addresses", f.Addresses, shown.Addresses, here.Addresses)
	shownList(s, "URLs", f.URLs, shown.URLs, here.URLs)
	shownValue(s, "birthday", f.Birthday, shown.Birthday, here.Birthday)
	shownValue(s, "note", f.Note, shown.Note, here.Note)
	for _, field := range []struct {
		name     string
		set      bool
		property string
	}{
		{"first name", f.GivenName != nil, "N"}, {"last name", f.FamilyName != nil, "N"},
		{"nickname", f.Nickname != nil, "NICKNAME"}, {"company", f.Organization != nil, "ORG"},
		{"job title", f.Title != nil, "TITLE"}, {"email addresses", f.Emails != nil, "EMAIL"},
		{"birthday", f.Birthday != nil, "BDAY"},
		{"note", f.Note != nil, "NOTE"},
	} {
		s.unshown(field.name, field.set, field.property, unshown, here.Unshown)
	}
	return s.err()
}

// checkPhotoShown compares the photo an editor showed with the one the
// contact has: its own, which the save replaces with every other entry the
// contact has. The person's can be that of another of their contacts.
func checkPhotoShown(obj store.Object, shown *api.ContactPhoto) error {
	if shown == nil {
		return nil
	}
	here, err := contactPhotoOf(obj.Raw)
	if err != nil {
		return err
	}
	s := &shownCheck{what: "contact"}
	s.field("photo", true, true, func() bool {
		return valueOf(shown.Photo) == valueOf(here.Photo) && valueOf(shown.Link) == valueOf(here.Link)
	})
	s.unshown("photo", true, "PHOTO", shown.Unshown, here.Unshown)
	return s.err()
}

func valueOf[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// contactPhotoOf is a card's own photo.
func contactPhotoOf(raw []byte) (api.ContactPhoto, error) {
	card, err := vcardx.Parse(raw)
	if err != nil {
		return api.ContactPhoto{}, err
	}
	var out api.ContactPhoto
	if len(card.Photo.Data) > 0 {
		out.Photo = &api.Photo{ContentType: card.Photo.Type, Data: base64.StdEncoding.EncodeToString(card.Photo.Data)}
	}
	if card.Photo.URI != "" {
		out.Link = &card.Photo.URI
	}
	if digest := card.Unshown["PHOTO"]; digest != "" {
		unshown := "PHOTO:" + digest
		out.Unshown = &unshown
	}
	return out, nil
}

// checkTaskShown compares a task's save with the task here, which is read
// after its object.
func (t tasksService) checkTaskShown(ctx context.Context, p *api.TasksUpdateParams) error {
	if p.Shown == nil {
		return nil
	}
	row, err := t.DB.Task(ctx, p.ID)
	if errors.Is(err, store.ErrNotFound) {
		return errObjectChanged // a pass took it since the object was read
	}
	if err != nil {
		return err
	}
	return compareTask(p, t.task(ctx, row))
}

// compareTask compares every field of p that is set.
func compareTask(p *api.TasksUpdateParams, here api.Task) error {
	s := &shownCheck{what: "task"}
	shownValue(s, "title", p.Title, p.Shown.Title, here.Title)
	shownValue(s, "notes", p.Notes, p.Shown.Notes, here.Notes)
	shownValue(s, "due date", p.Due, p.Shown.Due, here.Due)
	shownValue(s, "completion", p.Completed, p.Shown.Completed, here.Completed)
	return s.err()
}
