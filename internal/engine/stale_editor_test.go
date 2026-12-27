package engine

import (
	"bytes"
	"encoding/base64"
	"errors"
	"reflect"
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
			_, err := e.people.SetPhoto(t.Context(), &api.PeopleSetPhotoParams{ID: e.id, Photo: mine, Shown: &api.ContactPhoto{Photo: photo("one")}})
			e.wantRefused(before, err, "photo")
			if _, err := e.people.SetPhoto(t.Context(), &api.PeopleSetPhotoParams{ID: e.id, Photo: mine, Shown: &api.ContactPhoto{Photo: photo("two")}}); err != nil {
				t.Errorf("a save over the photo it showed = %v", err)
			}
		})
	}
	t.Run("added where the editor showed none", func(t *testing.T) {
		e := openedEditor(t, davtest.ContactsHome+"default/", "ann.vcf", strings.Replace(shownCard, "PHOTO;ENCODING=b;TYPE=JPEG:b25l\r\n", "", 1))
		e.elsewhere("END:VCARD", "PHOTO;ENCODING=b;TYPE=JPEG:dHdv\r\nEND:VCARD")
		before := e.raw()
		_, err := e.people.SetPhoto(t.Context(), &api.PeopleSetPhotoParams{ID: e.id, Photo: photo("mine"), Shown: &api.ContactPhoto{}})
		e.wantRefused(before, err, "photo")
	})
}

// A save of a field replaces all that the card says of it, also what no
// editor shows: a second note, a second photo, a birthday that is no date. A
// change there refuses the save too, and one that was there all along does not.
func TestStaleSaveOverWhatTheEditorCannotShowIsRefused(t *testing.T) {
	const photo = "PHOTO;ENCODING=b;TYPE=JPEG:"
	ctx := t.Context()
	mine := &api.Photo{ContentType: "image/jpeg", Data: "bWluZQ=="}
	for _, tt := range []struct{ name, extra, from, to, field string }{
		{"second photo changed", photo + "dHdv\r\n", "dHdv", "bmV3ZXI=", "photo"},
		{"second photo added", "", "END:VCARD", photo + "bmV3ZXI=\r\nEND:VCARD", "photo"},
		{"first of two notes changed", "NOTE:Shown\r\n", "Met in May", "Met in June", "note"},
		{"first note added", "", "NOTE:Met in May", "NOTE:Newer\r\nNOTE:Met in May", "note"},
		{"birthday in words", "BDAY;VALUE=text:circa 1800\r\n", "circa 1800", "circa 1900", "birthday"},
		{"an address's second line", "EMAIL;TYPE=HOME:Ann@example.com\r\n", "TYPE=HOME:Ann@", "TYPE=CELL:Ann@", "email addresses"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := openedEditor(t, davtest.ContactsHome+"default/", "ann.vcf", strings.Replace(shownCard, "END:VCARD", tt.extra+"END:VCARD", 1))
			// save is an editor's save over what it opened.
			save := func(c api.Contact, p *api.ContactPhoto) error {
				if tt.field == "photo" {
					_, err := e.people.SetPhoto(ctx, &api.PeopleSetPhotoParams{ID: e.id, Photo: mine, Shown: p})
					return err
				}
				all := api.ContactFields{Note: &c.Note, Birthday: &c.Birthday, Emails: c.Emails}
				var f, shown api.ContactFields
				switch tt.field {
				case "note":
					f.Note, shown.Note = pointerTo("Mine"), all.Note
				case "birthday":
					f.Birthday, shown.Birthday = pointerTo("1970-01-02"), all.Birthday
				default:
					f.Emails, shown.Emails = []api.LabeledValue{}, all.Emails
				}
				_, err := e.people.Update(ctx, &api.PeopleUpdateParams{ID: e.id, Fields: f, Shown: &shown, Unshown: c.Unshown})
				return err
			}
			open := func() (api.Contact, *api.ContactPhoto) {
				t.Helper()
				person, err := e.db.PersonOfContact(ctx, e.id)
				if err != nil {
					t.Fatal(err)
				}
				got, err := e.people.Get(ctx, &api.PeopleGetParams{ID: person.ID})
				if err != nil {
					t.Fatal(err)
				}
				own, err := e.people.ContactPhoto(ctx, &api.PeopleContactPhotoParams{ID: e.id})
				if err != nil {
					t.Fatal(err)
				}
				return got.Contacts[0], own
			}
			c, p := open()
			e.elsewhere(tt.from, tt.to)
			before := e.raw()
			e.wantRefused(before, save(c, p), tt.field)
			e.passAfterWrite()
			e.wantServer(e.href, tt.to)
			if err := save(open()); err != nil {
				t.Errorf("a save over what the contact has now = %v", err)
			}
		})
	}
}

// A person's cards each have a photo, and the person's is that of the first.
// A save replaces the photo of the card that is edited, so that is the one
// an editor shows and the one compared.
func TestStalePhotoOfALinkedCardIsRefused(t *testing.T) {
	const home = davtest.ContactsHome + "default/"
	ctx := t.Context()
	mine := &api.Photo{ContentType: "image/jpeg", Data: "bWluZQ=="}
	second := func(photo string) string {
		return strings.NewReplacer("UID:ann", "UID:ann2", "PHOTO;ENCODING=b;TYPE=JPEG:b25l\r\n", photo).Replace(shownCard)
	}
	for _, tt := range []struct{ name, photo, from, to string }{
		{"replaced", "PHOTO;ENCODING=b;TYPE=JPEG:Zmlyc3Q=\r\n", "Zmlyc3Q=", "bmV3ZXI="},
		{"added", "", "END:VCARD", "PHOTO;ENCODING=b;TYPE=JPEG:bmV3ZXI=\r\nEND:VCARD"},
		{"linked to another", "PHOTO;VALUE=uri:https://x.test/1.jpg\r\n", "x.test/1.jpg", "x.test/2.jpg"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := openedEditor(t, home, "ann.vcf", shownCard)
			first := e.id
			e.href = home + "ann2.vcf"
			e.dav.Put(e.href, []byte(second(tt.photo)))
			e.pass()
			obj, err := e.db.ObjectByHref(ctx, e.book, e.href)
			if err != nil {
				t.Fatal(err)
			}
			e.id = obj.ID
			a, errA := e.db.PersonOfContact(ctx, first)
			b, errB := e.db.PersonOfContact(ctx, e.id)
			if errA != nil || errB != nil || a.ID != b.ID {
				t.Fatalf("the cards are not one person's: %+v %v, %+v %v", a, errA, b, errB)
			}
			opened, err := e.people.ContactPhoto(ctx, &api.PeopleContactPhotoParams{ID: e.id})
			if err != nil {
				t.Fatal(err)
			}
			e.elsewhere(tt.from, tt.to)
			before := e.raw()
			_, err = e.people.SetPhoto(ctx, &api.PeopleSetPhotoParams{ID: e.id, Photo: mine, Shown: opened})
			e.wantRefused(before, err, "photo")
			now, err := e.people.ContactPhoto(ctx, &api.PeopleContactPhotoParams{ID: e.id})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.people.SetPhoto(ctx, &api.PeopleSetPhotoParams{ID: e.id, Photo: mine, Shown: now}); err != nil {
				t.Errorf("a save over the card's own photo = %v", err)
			}
		})
	}
}

// An editor that goes on after a save shows what it sent, which the card may
// give back another way. That is no change from elsewhere.
func TestSaveOverTheEditorsOwnSave(t *testing.T) {
	ctx := t.Context()
	e := openedEditor(t, davtest.ContactsHome+"default/", "ann.vcf", shownCard)
	sent := api.ContactFields{Organization: pointerTo(" Mine "), Emails: []api.LabeledValue{
		{Label: "work", Value: "ann@example.com"}, {Label: "home", Value: "Ann@example.com"}}}
	shown := &api.ContactFields{Organization: pointerTo("Contoso"), Emails: []api.LabeledValue{{Label: "work", Value: "ann@example.com"}}}
	if _, err := e.people.Update(ctx, &api.PeopleUpdateParams{ID: e.id, Fields: sent, Shown: shown}); err != nil {
		t.Fatal(err)
	}
	again := api.ContactFields{Organization: pointerTo("Mine again"), Emails: []api.LabeledValue{}}
	if _, err := e.people.Update(ctx, &api.PeopleUpdateParams{ID: e.id, Fields: again, Shown: &sent}); err != nil {
		t.Errorf("a save over the editor's own = %v", err)
	}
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
		{"completion", "SUMMARY:Call Ann", "STATUS:COMPLETED\r\nSUMMARY:Call Ann",
			api.TasksUpdateParams{Title: pointerTo("Mine"), Completed: pointerTo(false),
				Shown: &api.TaskShown{Title: pointerTo("Call Ann"), Completed: pointerTo(false)}}},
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

// Every field that an update can set is compared: one added to the API
// without its comparison fails here.
func TestEveryFieldOfAnUpdateIsCompared(t *testing.T) {
	check := func(name string, params any, compare func(params any) error) {
		typ := reflect.TypeOf(params)
		for i := range typ.NumField() {
			field := typ.Field(i)
			if field.Name == "ID" || field.Name == "Shown" {
				continue
			}
			p := reflect.New(typ)
			if field.Type.Kind() == reflect.Slice {
				p.Elem().Field(i).Set(reflect.MakeSlice(field.Type, 0, 0))
			} else {
				p.Elem().Field(i).Set(reflect.New(field.Type.Elem()))
			}
			var rpc *api.Error
			if err := compare(p.Elem().Interface()); !errors.As(err, &rpc) || rpc.Code != api.CodeInvalidParams {
				t.Errorf("a %s save that sets %s and does not show it = %v; want invalidParams", name, field.Name, err)
			}
		}
	}
	check("event", api.EventFields{}, func(f any) error {
		return compareEvent(f.(api.EventFields), api.EventFields{}, api.CalendarEvent{})
	})
	check("contact", api.ContactFields{}, func(f any) error {
		return compareContact(f.(api.ContactFields), api.ContactFields{}, nil, api.Contact{})
	})
	check("task", api.TasksUpdateParams{}, func(p any) error {
		params := p.(api.TasksUpdateParams)
		params.Shown = &api.TaskShown{}
		return compareTask(&params, api.Task{})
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
