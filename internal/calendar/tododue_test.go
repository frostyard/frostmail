package calendar

import (
	"strings"
	"testing"
)

func TestPatchTodoDueSchedule(t *testing.T) {
	t.Setenv("TZ", "America/New_York")
	for _, tc := range []struct{ name, day, before, after string }{
		{
			name: "move timed start too", day: "2026-03-07",
			before: "DTSTART:20260310T190000\r\nDUE:20260311T180000\r\n",
			after:  "DTSTART:20260306T190000\r\nDUE:20260307T180000\r\n",
		},
		{
			name: "keep timed due without a start", day: "2026-03-10",
			before: "DUE;VALUE=DATE-TIME:20260307T033000Z\r\n",
			after:  "DUE;VALUE=DATE-TIME:20260311T033000Z\r\n",
		},
		{
			name: "date equal to start", day: "2026-03-07",
			before: "DTSTART;VALUE=DATE:20260307\r\nDUE;VALUE=DATE:20260308\r\n",
			after:  "DTSTART;VALUE=DATE:20260306\r\nDUE;VALUE=DATE:20260307\r\n",
		},
		{
			name: "keep recurrence when start stays put", day: "2026-03-08",
			before: "DTSTART;VALUE=DATE:20260306\r\nRRULE:FREQ=WEEKLY\r\nDUE;VALUE=DATE:20260307\r\n",
			after:  "DTSTART;VALUE=DATE:20260306\r\nRRULE:FREQ=WEEKLY\r\nDUE;VALUE=DATE:20260308\r\n",
		},
		{
			name:   "clear due without moving start",
			before: "DTSTART:20260306T190000\r\nDUE:20260307T180000\r\n",
			after:  "DTSTART:20260306T190000\r\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const head = "BEGIN:VCALENDAR\r\nBEGIN:VTODO\r\nUID:reschedule\r\n" +
				"DTSTAMP:20261009T143000Z\r\nLAST-MODIFIED:20261009T143000Z\r\n"
			const tail = "X-KEEP:folded\r\n line\r\nEND:VTODO\r\nEND:VCALENDAR\r\n"
			change := TodoChange{Due: &tc.day}
			got := patch(t, head+tc.before+tail, change)
			if want := head + tc.after + tail; got != want {
				t.Errorf("patch = %q; want %q", got, want)
			}
			read, err := ParseTodo([]byte(got), Options{Local: LocalZone()})
			if err != nil || read.Due != tc.day {
				t.Errorf("indexed day = %q, %v; want %q", read.Due, err, tc.day)
			}
			if again := patch(t, got, change); again != got {
				t.Errorf("applying the same day again changed the schedule: %q", again)
			}
		})
	}
}

func TestPatchTodoDoesNotReanchorRecurrence(t *testing.T) {
	for _, tc := range []struct{ name, rule, override string }{
		{name: "rule", rule: "RRULE:FREQ=WEEKLY;BYDAY=FR\r\n"},
		{name: "override", override: "BEGIN:VTODO\r\nUID:series\r\nRECURRENCE-ID;VALUE=DATE:20260313\r\nEND:VTODO\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "BEGIN:VCALENDAR\r\nBEGIN:VTODO\r\nUID:series\r\nDTSTART;VALUE=DATE:20260306\r\n" +
				"DUE;VALUE=DATE:20260307\r\n" + tc.rule + "END:VTODO\r\n" + tc.override + "END:VCALENDAR\r\n"
			got, err := PatchTodo([]byte(src), TodoChange{Due: ptrTo("2026-03-05")}, patchNow)
			if err == nil || !strings.Contains(err.Error(), "repeating task") || got != nil {
				t.Errorf("moving the start of a series = %q, %v; want refusal", got, err)
			}
		})
	}
}
