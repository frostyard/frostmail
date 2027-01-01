//go:build integration && linux

package main

import (
	"fmt"
	"testing"
	"time"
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
