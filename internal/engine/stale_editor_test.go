package engine

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/davtest"
)

// An editor sends, with the fields it saves, what it showed for them. These
// tests hold the promise of docs/design/calendar-write-states.md, PR 3: when
// one of those fields was changed elsewhere since, the save is refused and
// writes nothing. "Elsewhere" is a change on the server that a sync pass
// brought here while the editor was open.

const (
	shownEvent = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\nBEGIN:VEVENT\r\nUID:review\r\n" +
		"DTSTAMP:20261001T000000Z\r\nDTSTART:20261025T140000Z\r\nDTEND:20261025T150000Z\r\n" +
		"SUMMARY:Review\r\nLOCATION:Room 4\r\nDESCRIPTION:Bring notes\r\n" +
		"BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT10M\r\nEND:VALARM\r\n" +
		"END:VEVENT\r\nEND:VCALENDAR\r\n"
	shownSeries = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\nBEGIN:VEVENT\r\nUID:standup\r\n" +
		"DTSTAMP:20261001T000000Z\r\nDTSTART:20261025T090000Z\r\nDTEND:20261025T091500Z\r\n" +
		"RRULE:FREQ=DAILY;COUNT=7\r\nSUMMARY:Standup\r\nLOCATION:Room 4\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	shownCard = "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:ann\r\nFN:Ann Smith\r\nN:Smith;Ann;;;\r\nORG:Contoso\r\n" +
		"NOTE:Met in May\r\nEMAIL;TYPE=WORK:ann@example.com\r\nPHOTO;ENCODING=b;TYPE=JPEG:b25l\r\nEND:VCARD\r\n"
	shownTodo = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\nBEGIN:VTODO\r\nUID:call\r\n" +
		"DTSTAMP:20261001T000000Z\r\nSUMMARY:Call Ann\r\nDESCRIPTION:About May\r\nDUE;VALUE=DATE:20261026\r\n" +
		"END:VTODO\r\nEND:VCALENDAR\r\n"
)

const shownOccurrence = "2026-10-26T09:00:00.000Z" // the series' second

type staleEditorEnv struct {
	*raceEnv
	href string
	id   int64 // the object
}

// openedEditor is an account that has the object an editor opened.
func openedEditor(t *testing.T, coll, name, src string) *staleEditorEnv {
	t.Helper()
	e := &staleEditorEnv{raceEnv: newRaceEnv(t)}
	e.href = coll + name
	e.dav.Put(e.href, []byte(src))
	e.pass()
	for _, collection := range []int64{e.book, e.cal, e.list} {
		if obj, err := e.db.ObjectByHref(t.Context(), collection, e.href); err == nil {
			e.id = obj.ID
		}
	}
	if e.id == 0 {
		t.Fatalf("%s was not synced", e.href)
	}
	return e
}

// elsewhere is another client's change, and the pass that brings it here.
func (e *staleEditorEnv) elsewhere(from, to string) {
	e.t.Helper()
	data, _, ok := e.dav.Object(e.href)
	if !ok || !bytes.Contains(data, []byte(from)) {
		e.t.Fatalf("%s on the server has no %q:\n%s", e.href, from, data)
	}
	e.dav.Put(e.href, bytes.Replace(data, []byte(from), []byte(to), 1))
	e.pass()
}

// wantRefused checks that the save failed with a conflict that names the
// field, and left the copy here, the queue and the server as they were.
func (e *staleEditorEnv) wantRefused(before []byte, err error, field string) {
	e.t.Helper()
	var rpc *api.Error
	if !errors.As(err, &rpc) || rpc.Code != api.CodeConflict {
		e.t.Fatalf("a stale save = %v; want a conflict", err)
	}
	if !strings.Contains(rpc.Message, field) {
		e.t.Errorf("the refusal %q does not name the %s", rpc.Message, field)
	}
	if now := e.wantLocal(e.id); !bytes.Equal(now.Raw, before) {
		e.t.Errorf("a refused save changed the copy here:\n%s", now.Raw)
	}
	if ops := e.ops(); len(ops) != 0 {
		e.t.Errorf("a refused save queued %+v", ops)
	}
}

func (e *staleEditorEnv) raw() []byte { return e.wantLocal(e.id).Raw }

// shownFieldsOf is what an editor shows of an event for every field.
func shownFieldsOf(ev *api.CalendarEvent) *api.EventFields {
	rule := ""
	for line := range strings.Lines(ev.Recurrence) {
		if r, ok := strings.CutPrefix(line, "RRULE:"); ok {
			rule = strings.TrimSpace(r)
		}
	}
	invitees := []api.Invitee{}
	for _, a := range ev.Attendees {
		if !a.IsUser {
			invitees = append(invitees, api.Invitee{Email: a.Email, Role: &a.Role})
		}
	}
	return &api.EventFields{Summary: &ev.Summary, Location: &ev.Location, Description: &ev.Description,
		AllDay: &ev.AllDay, Start: &ev.Start, End: &ev.End, TimeZone: &ev.TimeZone, StartDate: &ev.StartDate,
		EndDate: &ev.EndDate, Rrule: &rule, Alarms: ev.Alarms, Transparent: &ev.Transparent,
		CalendarID: &ev.CalendarID, Attendees: invitees}
}

func (e *staleEditorEnv) openEvent(recurrenceID *string) *api.CalendarEvent {
	e.t.Helper()
	ev, err := e.calendar.Event(e.t.Context(), &api.CalendarEventParams{ID: eventOf(e.t, e.raceEnv, e.id), RecurrenceID: recurrenceID})
	if err != nil {
		e.t.Fatal(err)
	}
	return ev
}

func TestStaleEventSaveIsRefused(t *testing.T) {
	const home = davtest.CalendarsHome + "work/"
	tests := []struct {
		name, from, to, field string
		mine                  func(ev *api.CalendarEvent) api.EventFields
	}{
		{"title", "SUMMARY:Review", "SUMMARY:Review of May", "title",
			func(*api.CalendarEvent) api.EventFields { return api.EventFields{Summary: pointerTo("My review")} }},
		{"location", "LOCATION:Room 4", "LOCATION:Room 9", "location",
			func(*api.CalendarEvent) api.EventFields { return api.EventFields{Location: pointerTo("Room 1")} }},
		{"notes", "DESCRIPTION:Bring notes", "DESCRIPTION:Bring slides", "notes",
			func(*api.CalendarEvent) api.EventFields { return api.EventFields{Description: pointerTo("Mine")} }},
		{"end", "DTEND:20261025T150000Z", "DTEND:20261025T160000Z", "time",
			func(ev *api.CalendarEvent) api.EventFields {
				start, end := ev.Start.Add(-3600e9), ev.End.Add(-3600e9)
				return api.EventFields{AllDay: pointerTo(false), Start: &start, End: &end, TimeZone: pointerTo("UTC")}
			}},
		{"repeat", "SUMMARY:Review", "RRULE:FREQ=WEEKLY\r\nSUMMARY:Review", "repeat",
			func(*api.CalendarEvent) api.EventFields { return api.EventFields{Rrule: pointerTo("FREQ=DAILY")} }},
		{"alerts", "TRIGGER:-PT10M", "TRIGGER:-PT30M", "alerts",
			func(*api.CalendarEvent) api.EventFields { return api.EventFields{Alarms: []int64{5}} }},
		{"show as", "SUMMARY:Review", "TRANSP:TRANSPARENT\r\nSUMMARY:Review", "show as",
			func(*api.CalendarEvent) api.EventFields { return api.EventFields{Transparent: pointerTo(true)} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := openedEditor(t, home, "review.ics", shownEvent)
			opened := e.openEvent(nil)
			e.elsewhere(tt.from, tt.to)
			before := e.raw()
			p := &api.CalendarUpdateParams{ID: opened.ID, Fields: tt.mine(opened), Shown: shownFieldsOf(opened)}
			if tt.name == "repeat" { // it repeats now, so a change names an occurrence
				p.RecurrenceID, p.Scope = pointerTo("2026-10-25T14:00:00.000Z"), pointerTo(api.EventScopeAll)
			}
			_, err := e.calendar.Update(t.Context(), p)
			e.wantRefused(before, err, tt.field)
			e.passAfterWrite()
			e.wantServer(e.href, tt.to)
		})
	}
}

// A different field changed elsewhere is no reason to refuse: both changes
// are kept, as before (ADR-0030).
func TestSaveKeepsAnotherFieldChangedElsewhere(t *testing.T) {
	ctx := t.Context()
	t.Run("event", func(t *testing.T) {
		e := openedEditor(t, davtest.CalendarsHome+"work/", "review.ics", shownEvent)
		opened := e.openEvent(nil)
		e.elsewhere("LOCATION:Room 4", "LOCATION:Room 9")
		if _, err := e.calendar.Update(ctx, &api.CalendarUpdateParams{ID: opened.ID,
			Fields: api.EventFields{Summary: pointerTo("My review")}, Shown: shownFieldsOf(opened)}); err != nil {
			t.Fatal(err)
		}
		e.passAfterWrite()
		e.wantServer(e.href, "SUMMARY:My review")
		e.wantServer(e.href, "LOCATION:Room 9")
	})
	t.Run("contact", func(t *testing.T) {
		e := openedEditor(t, davtest.ContactsHome+"default/", "ann.vcf", shownCard)
		e.elsewhere("NOTE:Met in May", "NOTE:Met in June")
		if _, err := e.people.Update(ctx, &api.PeopleUpdateParams{ID: e.id, Fields: api.ContactFields{Organization: pointerTo("Mine")},
			Shown: &api.ContactFields{Organization: pointerTo("Contoso")}}); err != nil {
			t.Fatal(err)
		}
		e.passAfterWrite()
		e.wantServer(e.href, "ORG:Mine")
		e.wantServer(e.href, "NOTE:Met in June")
	})
	t.Run("task", func(t *testing.T) {
		e := openedEditor(t, davtest.CalendarsHome+"todo/", "call.ics", shownTodo)
		e.elsewhere("SUMMARY:Call Ann", "SUMMARY:Call Bob")
		if _, err := e.tasks.Update(ctx, &api.TasksUpdateParams{ID: e.id, Notes: pointerTo("Mine"),
			Shown: &api.TaskShown{Notes: pointerTo("About May")}}); err != nil {
			t.Fatal(err)
		}
		e.passAfterWrite()
		e.wantServer(e.href, "DESCRIPTION:Mine")
		e.wantServer(e.href, "SUMMARY:Call Bob")
	})
}

// An occurrence of a series is compared as the editor showed it, in every
// scope: its own times, and its own values once it has any.
func TestStaleOccurrenceSaveIsRefused(t *testing.T) {
	const home = davtest.CalendarsHome + "work/"
	override := "END:VEVENT\r\nBEGIN:VEVENT\r\nUID:standup\r\nDTSTAMP:20261001T000000Z\r\n" +
		"RECURRENCE-ID:20261026T090000Z\r\nDTSTART:20261026T090000Z\r\nDTEND:20261026T091500Z\r\n" +
		"SUMMARY:Standup with Bob\r\nLOCATION:Room 4\r\nEND:VEVENT\r\nEND:VCALENDAR"
	for _, scope := range []api.EventScope{api.EventScopeThis, api.EventScopeFuture, api.EventScopeAll} {
		for name, change := range map[string][2]string{
			"the series": {"SUMMARY:Standup", "SUMMARY:Daily"},
			"only it":    {"END:VEVENT\r\nEND:VCALENDAR", override},
		} {
			t.Run(string(scope)+" after "+name+" changed", func(t *testing.T) {
				e := openedEditor(t, home, "standup.ics", shownSeries)
				opened := e.openEvent(pointerTo(shownOccurrence))
				e.elsewhere(change[0], change[1])
				before := e.raw()
				_, err := e.calendar.Update(t.Context(), &api.CalendarUpdateParams{ID: opened.ID,
					RecurrenceID: &opened.RecurrenceID, Scope: &scope,
					Fields: api.EventFields{Summary: pointerTo("Mine")}, Shown: shownFieldsOf(opened)})
				e.wantRefused(before, err, "title")
			})
		}
		t.Run(string(scope)+" with nothing changed", func(t *testing.T) {
			e := openedEditor(t, home, "standup.ics", shownSeries)
			opened := e.openEvent(pointerTo(shownOccurrence))
			start, end := opened.Start.Add(3600e9), opened.End.Add(3600e9)
			if _, err := e.calendar.Update(t.Context(), &api.CalendarUpdateParams{ID: opened.ID,
				RecurrenceID: &opened.RecurrenceID, Scope: &scope, Shown: shownFieldsOf(opened),
				Fields: api.EventFields{Summary: pointerTo("Mine"), AllDay: pointerTo(false), Start: &start, End: &end,
					TimeZone: pointerTo("UTC")}}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStaleContactSaveIsRefused(t *testing.T) {
	const home = davtest.ContactsHome + "default/"
	tests := []struct {
		name, from, to, field string
		mine, shown           api.ContactFields
	}{
		{"company", "ORG:Contoso", "ORG:Fabrikam", "company",
			api.ContactFields{Organization: pointerTo("Mine")}, api.ContactFields{Organization: pointerTo("Contoso")}},
		{"last name", "N:Smith;Ann;;;", "N:Jones;Ann;;;", "last name",
			api.ContactFields{FamilyName: pointerTo("Mine")}, api.ContactFields{FamilyName: pointerTo("Smith")}},
		{"note", "NOTE:Met in May", "NOTE:Met in June", "note",
			api.ContactFields{Note: pointerTo("Mine")}, api.ContactFields{Note: pointerTo("Met in May")}},
		{"an email added", "END:VCARD", "EMAIL;TYPE=HOME:ann@home.example\r\nEND:VCARD", "email",
			api.ContactFields{Emails: []api.LabeledValue{}},
			api.ContactFields{Emails: []api.LabeledValue{{Label: "work", Value: "ann@example.com"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := openedEditor(t, home, "ann.vcf", shownCard)
			e.elsewhere(tt.from, tt.to)
			before := e.raw()
			_, err := e.people.Update(t.Context(), &api.PeopleUpdateParams{ID: e.id, Fields: tt.mine, Shown: &tt.shown})
			e.wantRefused(before, err, tt.field)
			e.passAfterWrite()
			e.wantServer(e.href, tt.to)
		})
	}
}

func TestStalePhotoSaveIsRefused(t *testing.T) {
	photo := func(s string) *api.Photo {
		return &api.Photo{ContentType: "image/jpeg", Data: base64.StdEncoding.EncodeToString([]byte(s))}
	}
	for name, mine := range map[string]*api.Photo{"replaced": photo("mine"), "removed": nil} {
		t.Run(name, func(t *testing.T) {
			e := openedEditor(t, davtest.ContactsHome+"default/", "ann.vcf", shownCard)
			e.elsewhere("b25l", "dHdv")
			before := e.raw()
			_, err := e.people.SetPhoto(t.Context(), &api.PeopleSetPhotoParams{ID: e.id, Photo: mine, Shown: &api.ShownPhoto{Photo: photo("one")}})
			e.wantRefused(before, err, "photo")
			if _, err := e.people.SetPhoto(t.Context(), &api.PeopleSetPhotoParams{ID: e.id, Photo: mine, Shown: &api.ShownPhoto{Photo: photo("two")}}); err != nil {
				t.Errorf("a save over the photo it showed = %v", err)
			}
		})
	}
	t.Run("added where the editor showed none", func(t *testing.T) {
		e := openedEditor(t, davtest.ContactsHome+"default/", "ann.vcf", strings.Replace(shownCard, "PHOTO;ENCODING=b;TYPE=JPEG:b25l\r\n", "", 1))
		e.elsewhere("END:VCARD", "PHOTO;ENCODING=b;TYPE=JPEG:dHdv\r\nEND:VCARD")
		before := e.raw()
		_, err := e.people.SetPhoto(t.Context(), &api.PeopleSetPhotoParams{ID: e.id, Photo: photo("mine"), Shown: &api.ShownPhoto{}})
		e.wantRefused(before, err, "photo")
	})
}

func TestStaleTaskSaveIsRefused(t *testing.T) {
	tests := []struct {
		name, from, to string
		p              api.TasksUpdateParams
	}{
		{"title", "SUMMARY:Call Ann", "SUMMARY:Call Bob",
			api.TasksUpdateParams{Title: pointerTo("Mine"), Shown: &api.TaskShown{Title: pointerTo("Call Ann")}}},
		{"notes", "DESCRIPTION:About May", "DESCRIPTION:About June",
			api.TasksUpdateParams{Notes: pointerTo("Mine"), Shown: &api.TaskShown{Notes: pointerTo("About May")}}},
		{"due date", "DUE;VALUE=DATE:20261026", "DUE;VALUE=DATE:20261027",
			api.TasksUpdateParams{Due: pointerTo(""), Shown: &api.TaskShown{Due: pointerTo("2026-10-26")}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := openedEditor(t, davtest.CalendarsHome+"todo/", "call.ics", shownTodo)
			e.elsewhere(tt.from, tt.to)
			before := e.raw()
			tt.p.ID = e.id
			_, err := e.tasks.Update(t.Context(), &tt.p)
			e.wantRefused(before, err, tt.name)
			e.passAfterWrite()
			e.wantServer(e.href, tt.to)
		})
	}
}

// A save that says what it showed for only some of its fields could write
// over the others unseen, so it is an error of the client.
func TestShownMustCoverTheFieldsSaved(t *testing.T) {
	ctx := t.Context()
	invalid := func(t *testing.T, err error) {
		t.Helper()
		var rpc *api.Error
		if !errors.As(err, &rpc) || rpc.Code != api.CodeInvalidParams {
			t.Errorf("a save without the shown value = %v; want invalidParams", err)
		}
	}
	t.Run("event", func(t *testing.T) {
		e := openedEditor(t, davtest.CalendarsHome+"work/", "review.ics", shownEvent)
		opened := e.openEvent(nil)
		_, err := e.calendar.Update(ctx, &api.CalendarUpdateParams{ID: opened.ID, Fields: api.EventFields{Summary: pointerTo("Mine")},
			Shown: &api.EventFields{Location: pointerTo("Room 4")}})
		invalid(t, err)
		start, end := opened.Start.Add(3600e9), opened.End.Add(3600e9)
		_, err = e.calendar.Update(ctx, &api.CalendarUpdateParams{ID: opened.ID, Fields: api.EventFields{AllDay: pointerTo(false),
			Start: &start, End: &end, TimeZone: pointerTo("UTC")}, Shown: &api.EventFields{Start: &opened.Start}})
		invalid(t, err)
	})
	t.Run("contact", func(t *testing.T) {
		e := openedEditor(t, davtest.ContactsHome+"default/", "ann.vcf", shownCard)
		_, err := e.people.Update(ctx, &api.PeopleUpdateParams{ID: e.id, Fields: api.ContactFields{Note: pointerTo("Mine")}, Shown: &api.ContactFields{}})
		invalid(t, err)
	})
	t.Run("task", func(t *testing.T) {
		e := openedEditor(t, davtest.CalendarsHome+"todo/", "call.ics", shownTodo)
		_, err := e.tasks.Update(ctx, &api.TasksUpdateParams{ID: e.id, Notes: pointerTo("Mine"), Shown: &api.TaskShown{}})
		invalid(t, err)
	})
}

// A client that does not say what it showed writes as before.
func TestSaveWithoutShownWritesAsBefore(t *testing.T) {
	e := openedEditor(t, davtest.CalendarsHome+"todo/", "call.ics", shownTodo)
	e.elsewhere("SUMMARY:Call Ann", "SUMMARY:Call Bob")
	if _, err := e.tasks.Update(t.Context(), &api.TasksUpdateParams{ID: e.id, Title: pointerTo("Mine")}); err != nil {
		t.Fatal(err)
	}
	e.passAfterWrite()
	e.wantServer(e.href, "SUMMARY:Mine")
}
