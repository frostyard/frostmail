//go:build integration && linux

package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
)

func TestEventStartSegmentTyping(t *testing.T) {
	fixture := serveLiveContact(t)
	id := addLiveCalendar(t, fixture.db, fixture.accountID)
	for _, allDay := range []bool{true, false} {
		t.Run(fmt.Sprintf("allDay=%t", allDay), func(t *testing.T) {
			start := time.Date(2026, 10, 15, 17, 0, 0, 0, time.Local)
			w := openLiveEvent(t, "event-new-segments", map[string]any{
				"kind": "new", "calendarId": id, "allDay": allDay,
				"start": start, "end": start.Add(90 * time.Minute),
				"startDate": "2026-10-15", "endDate": "2026-10-17",
			})
			const startDate = `document.querySelector('input[aria-label="Start date"]')`
			const startTime = `document.querySelector('input[aria-label="Start time"]')`
			const fields = `return Object.fromEntries([...document.querySelectorAll('input[type=date], input[type=time]')]
				.map(i => [i.getAttribute('aria-label'), i.value]))`
			check := func(date, endDate, time, endTime string) {
				t.Helper()
				want := fmt.Sprintf(`{"Start date":%q,"End date":%q}`, date, endDate)
				if !allDay {
					want = fmt.Sprintf(`{"Start date":%q,"Start time":%q,"End date":%q,"End time":%q}`, date, time, endDate, endTime)
				}
				waitFor(t, "the start and end fields to show "+want, func() bool {
					return askIn(t, w, fields) == want
				})
			}
			checkDate := func(date, nextDay string) {
				t.Helper()
				end := date
				if allDay {
					end = nextDay
				}
				check(date, end, "17:00", "18:30")
			}
			checkDate("2026-10-15", "2026-10-16")
			raise(w)
			waitFor(t, "the event editor to have keyboard focus", func() bool {
				return askIn(t, w, `return document.hasFocus()`) == "true"
			})
			askIn(t, w, startDate+`.focus(); return true`)
			if !allDay {
				xdotool(t, "key", "BackSpace")
				check("", "2026-10-15", "17:00", "18:30")
				const errorShown = `return document.body.textContent.includes('Enter a start date')`
				if askIn(t, w, errorShown) != "false" {
					t.Fatal("clearing Start date showed an error before Save")
				}
				askIn(t, w, `document.querySelector('button[type=submit]').click(); return true`)
				waitFor(t, "Save to ask for a start date", func() bool { return askIn(t, w, errorShown) == "true" })
				xdotool(t, "key", "1")
				checkDate("2026-01-15", "2026-01-16")
				xdotool(t, "key", "0")
				checkDate("2026-10-15", "2026-10-16")
				xdotool(t, "key", "Left")
			}
			for _, segment := range []struct {
				arrow string
				steps [][3]string
			}{
				{"Right", nil},
				{"Right", [][3]string{
					{"2", "0002-10-15", "0002-10-16"}, {"0", "0020-10-15", "0020-10-16"},
					{"2", "0202-10-15", "0202-10-16"}, {"7", "2027-10-15", "2027-10-16"},
				}},
				{"Left", [][3]string{{"2", "2027-10-02", "2027-10-03"}, {"7", "2027-10-27", "2027-10-28"}}},
				{"Left", [][3]string{{"1", "2027-01-27", "2027-01-28"}, {"2", "2027-12-27", "2027-12-28"}}},
			} {
				xdotool(t, "key", segment.arrow)
				for _, step := range segment.steps {
					xdotool(t, "key", step[0])
					checkDate(step[1], step[2])
				}
			}
			if !allDay {
				askIn(t, w, startTime+`.focus(); return true`)
				xdotool(t, "key", "1")
				var hour string
				waitFor(t, "the first hour digit", func() bool {
					hour = askIn(t, w, `return `+startTime+`.value`)
					return hour == `"13:00"` || hour == `"01:00"`
				})
				if hour == `"13:00"` {
					check("2027-12-27", "2027-12-27", "13:00", "14:30")
					xdotool(t, "key", "1")
					check("2027-12-27", "2027-12-28", "23:00", "00:30")
				} else {
					check("2027-12-27", "2027-12-27", "01:00", "02:30")
					xdotool(t, "key", "1")
					check("2027-12-27", "2027-12-27", "11:00", "12:30")
				}
			}
		})
	}
}

// readEventFields reads values only; the editor gets its changes from real keys.
func readEventFields(t *testing.T, w application.Window, want string) {
	t.Helper()
	var got string
	defer func() {
		if t.Failed() {
			t.Logf("last event fields: %s", got)
		}
	}()
	waitFor(t, "event fields "+want, func() bool {
		got = askIn(t, w, `return Object.fromEntries([...document.querySelectorAll('input[type=date],input[type=time],select[aria-label="Repeat"]')]
			.map(e => [e.getAttribute('aria-label'), e.selectedOptions?.[0]?.textContent ?? e.value]))`)
		return got == want
	})
}

func focusEventField(t *testing.T, w application.Window, name string) {
	t.Helper()
	if got := askIn(t, w, fmt.Sprintf(`const e = document.querySelector('[aria-label="'+%q+'"]');
		e.focus(); return e === document.activeElement`, name)); got != "true" {
		t.Fatalf("could not focus %s: %s", name, got)
	}
}

func TestEventStartEditKeepsExplicitEndDate(t *testing.T) {
	fixture := serveLiveContact(t)
	id := addLiveCalendar(t, fixture.db, fixture.accountID)
	w := openLiveEvent(t, "event-new-end-date", map[string]any{
		"kind": "new", "calendarId": id, "allDay": true,
		"startDate": "2026-10-15", "endDate": "2026-10-16",
	})
	liveMenuWindow(t, w)
	check := func(start, end string) {
		t.Helper()
		readEventFields(t, w, fmt.Sprintf(`{"Start date":%q,"End date":%q,"Repeat":"Never"}`, start, end))
	}
	check("2026-10-15", "2026-10-15")
	focusEventField(t, w, "Start date")
	xdotool(t, "key", "BackSpace")
	check("", "2026-10-15")
	focusEventField(t, w, "End date")
	xdotool(t, "key", "Up")
	check("", "2026-11-15")
	focusEventField(t, w, "Start date")
	xdotool(t, "key", "1")
	check("2026-01-15", "2026-11-15")
	xdotool(t, "key", "1")
	check("2026-11-15", "2026-11-15")

	// A single step in the next edit uses the duration on screen then.
	focusEventField(t, w, "End date")
	xdotool(t, "key", "Up")
	check("2026-11-15", "2026-12-15")
	focusEventField(t, w, "Start date")
	xdotool(t, "key", "Down")
	check("2026-10-15", "2026-11-14")
}

func TestEventStartEditUsesOriginalRepeatRule(t *testing.T) {
	fixture := serveLiveContact(t)
	id := addLiveCalendar(t, fixture.db, fixture.accountID)
	allDay := true
	date, end, rule := "2026-02-24", "2026-02-26", "FREQ=MONTHLY;BYDAY=-1TU"
	created, err := fixture.client.Calendar().Create(t.Context(), &api.CalendarCreateParams{
		CalendarID: &id,
		Fields:     api.EventFields{AllDay: &allDay, StartDate: &date, EndDate: &end, Rrule: &rule},
	})
	if err != nil || created.Event == nil {
		t.Fatalf("create the recurring event: %v", err)
	}
	w := openLiveEvent(t, fmt.Sprintf("event-%d", created.Event.ID), map[string]any{"kind": "edit", "id": created.Event.ID})
	liveMenuWindow(t, w)
	check := func(date, end, repeat string) {
		t.Helper()
		readEventFields(t, w, fmt.Sprintf(`{"Start date":%q,"End date":%q,"Repeat":%q}`, date, end, repeat))
	}
	check("2026-02-24", "2026-02-25", "Every month on the last Tuesday")
	focusEventField(t, w, "Start date")
	xdotool(t, "key", "BackSpace")
	check("", "2026-02-25", "Every month on the last Tuesday")
	xdotool(t, "key", "1")
	check("2026-01-24", "2026-01-25", "Every month on the fourth Saturday")
	xdotool(t, "key", "1")
	check("2026-11-24", "2026-11-25", "Every month on the last Tuesday")

	// Tab from month to day stays inside the same date input.
	focusEventField(t, w, "Repeat")
	focusEventField(t, w, "Start date")
	xdotool(t, "key", "1")
	check("2026-01-24", "2026-01-25", "Every month on the fourth Saturday")
	xdotool(t, "key", "Tab", "2", "5")
	check("2026-01-25", "2026-01-26", "Every month on the last Sunday")
}

func TestEventStartEditKeepsOnlyEditedEndField(t *testing.T) {
	fixture := serveLiveContact(t)
	id := addLiveCalendar(t, fixture.db, fixture.accountID)
	for _, tc := range []struct {
		name, endField, startMonth, endMonth, startClock, endClock string
	}{
		{"end time, September", "End time", "09", "09", "17:00", "19:30"},
		{"end time, November", "End time", "11", "11", "17:00", "19:30"},
		{"end date only", "End date", "11", "12", "18:00", "19:30"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Date(2026, 10, 15, 17, 0, 0, 0, time.Local)
			w := openLiveEvent(t, "event-new-end-field", map[string]any{
				"kind": "new", "calendarId": id, "start": start, "end": start.Add(90 * time.Minute),
			})
			wid := liveMenuWindow(t, w)
			check := func(date, clock, endDate, endClock string) {
				t.Helper()
				readEventFields(t, w, fmt.Sprintf(`{"Start date":%q,"Start time":%q,"End date":%q,"End time":%q,"Repeat":"Never"}`, date, clock, endDate, endClock))
			}
			check("2026-10-15", "17:00", "2026-10-15", "18:30")
			focusEventField(t, w, "Start date")
			xdotool(t, "key", "BackSpace")
			check("", "17:00", "2026-10-15", "18:30")
			if tc.endField == "End date" {
				focusEventField(t, w, "End date")
				xdotool(t, "key", "Up", "Up")
				check("", "17:00", "2026-12-15", "18:30")
				focusEventField(t, w, "Start time")
				xdotool(t, "key", "Up")
				check("", "18:00", "2026-12-15", "18:30")
			} else {
				liveMenuClick(t, w, wid, `input[aria-label="End time"]`, "1")
				xdotool(t, "key", "Up")
				check("", "17:00", "2026-10-15", "19:30")
			}
			focusEventField(t, w, "Start date")
			xdotool(t, "key", tc.startMonth[:1], tc.startMonth[1:])
			check("2026-"+tc.startMonth+"-15", tc.startClock, "2026-"+tc.endMonth+"-15", tc.endClock)
			waitFor(t, "Save to be available without date errors", func() bool {
				return askIn(t, w, `return !document.querySelector('button[type=submit]').disabled &&
					!document.querySelector('input[aria-invalid=true]')`) == "true"
			})
		})
	}
}

func TestEventStartEditKeepsEndDateAcrossAllDayToggle(t *testing.T) {
	fixture := serveLiveContact(t)
	id := addLiveCalendar(t, fixture.db, fixture.accountID)
	start := time.Date(2026, 10, 15, 17, 0, 0, 0, time.Local)
	w := openLiveEvent(t, "event-new-end-across-all-day", map[string]any{
		"kind": "new", "calendarId": id, "start": start, "end": start.Add(90 * time.Minute),
	})
	wid := liveMenuWindow(t, w)
	check := func(clock, endDate, endClock string) {
		t.Helper()
		readEventFields(t, w, fmt.Sprintf(`{"Start date":"2026-10-15","Start time":%q,"End date":%q,"End time":%q,"Repeat":"Never"}`, clock, endDate, endClock))
	}
	const allDay = `input[aria-label="All-day"]`
	const december = "2026-12-15"
	check("17:00", "2026-10-15", "18:30")
	focusEventField(t, w, "Start time")
	xdotool(t, "key", "BackSpace")
	check("", "2026-10-15", "18:30")
	liveMenuClick(t, w, wid, allDay, "1")
	readEventFields(t, w, `{"Start date":"2026-10-15","End date":"2026-10-15","Repeat":"Never"}`)
	focusEventField(t, w, "End date")
	xdotool(t, "key", "1", "2")
	readEventFields(t, w, `{"Start date":"2026-10-15","End date":"2026-12-15","Repeat":"Never"}`)
	liveMenuClick(t, w, wid, allDay, "1")
	check("", december, "18:30")
	focusEventField(t, w, "Start time")
	xdotool(t, "key", "1", "1", "Right", "0", "0", "Right", "a")
	check("11:00", december, "12:30")
}

func TestEventStartEditKeepsExplicitEndTime(t *testing.T) {
	fixture := serveLiveContact(t)
	id := addLiveCalendar(t, fixture.db, fixture.accountID)
	start := time.Date(2026, 10, 15, 17, 0, 0, 0, time.Local)
	w := openLiveEvent(t, "event-new-end-time", map[string]any{
		"kind": "new", "calendarId": id, "start": start, "end": start.Add(90 * time.Minute),
	})
	liveMenuWindow(t, w)
	check := func(start, endDate, endTime string) {
		t.Helper()
		readEventFields(t, w, fmt.Sprintf(`{"Start date":"2026-10-15","Start time":%q,"End date":%q,"End time":%q,"Repeat":"Never"}`, start, endDate, endTime))
	}
	check("17:00", "2026-10-15", "18:30")
	focusEventField(t, w, "Start time")
	xdotool(t, "key", "BackSpace")
	check("", "2026-10-15", "18:30")
	focusEventField(t, w, "End time")
	xdotool(t, "key", "Up")
	check("", "2026-10-15", "19:30")
	focusEventField(t, w, "Start time")
	xdotool(t, "key", "1")
	var hour string
	waitFor(t, "the first hour digit", func() bool {
		hour = askIn(t, w, `return document.querySelector('[aria-label="Start time"]').value`)
		return hour == `"13:00"` || hour == `"01:00"`
	})
	want, endDate := "11:00", "2026-10-15"
	if hour == `"13:00"` {
		want, endDate = "23:00", "2026-10-16"
	}
	t.Logf("start after first hour digit: %s; expecting %s after the second", hour, want)
	xdotool(t, "key", "1")
	check(want, endDate, "19:30")
}
