package calendar

import (
	"fmt"
	"time"

	"github.com/frostyard/frostmail/internal/contentline"
)

const todoDate = "20060102"

// TodoDueRefusal means the due day cannot be set without breaking the task's
// schedule. Its message tells the user what to do instead.
type TodoDueRefusal string

func (e TodoDueRefusal) Error() string { return string(e) }

func todoDueEdits(r timeReader, todo *contentline.Component, day string, at int, eol string) ([]contentline.Edit, error) {
	if day == "" {
		return todoFieldEdits(todo, "DUE", "", at), nil
	}
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, fmt.Errorf("read due day: %w", err)
	}
	start := todo.Prop("DTSTART")
	startTime, hasStart := r.read(start)
	if start != nil && !hasStart {
		return nil, TodoDueRefusal("fix the task's invalid start date in your calendar before changing its due date")
	}
	due := todoDueTemplate(r, todo.Prop("DUE"), start, startTime)
	moved, dueTime, ok := dueOnLocalDay(r, due, date)
	if !ok {
		return nil, TodoDueRefusal("choose another date to keep the task's due time")
	}
	edits := todoFieldEdits(todo, "DUE", moved.Encode(eol), at)
	// RFC 5545 §3.8.2.3: DUE must be strictly later than DTSTART.
	if hasStart && !startTime.instant.Before(dueTime.instant) {
		if todoHasRecurrence(r.calendar, todo) {
			return nil, TodoDueRefusal("choose a later due date so the repeating task can keep its start date")
		}
		movedStart := *start
		dayInStartZone := dueTime.instant.In(startTime.zone)
		movedStart.Value = dayInStartZone.Format(todoDate) + start.Value[len(todoDate):]
		if stamp, ok := r.read(&movedStart); !ok || !stamp.instant.Before(dueTime.instant) {
			movedStart.Value = dayInStartZone.AddDate(0, 0, -1).Format(todoDate) + start.Value[len(todoDate):]
		}
		if stamp, ok := r.read(&movedStart); !ok || !stamp.instant.Before(dueTime.instant) {
			return nil, TodoDueRefusal("choose a later due date so the task can start before it is due")
		}
		edits = append(edits, todoFieldEdits(todo, "DTSTART", movedStart.Encode(eol), at)...)
	}
	// DURATION and DUE are mutually exclusive on a VTODO.
	return append(edits, todoFieldEdits(todo, "DURATION", "", at)...), nil
}

// Keep the existing due time and its representation when possible; for a
// newly due timed task, take the clock and zone from DTSTART instead.
func todoDueTemplate(r timeReader, due, start *contentline.Prop, startTime eventTime) contentline.Prop {
	if dueTime, ok := r.read(due); ok && (start == nil || dueTime.allDay == startTime.allDay) {
		return *due
	}
	if start != nil && !startTime.allDay {
		p := contentline.Prop{Name: "DUE", Value: start.Value}
		for _, q := range start.Params {
			if q.Name == "TZID" || q.Name == "VALUE" {
				p.Params = append(p.Params, q)
			}
		}
		return p
	}
	return contentline.Prop{Name: "DUE", Value: "20000101", Params: []contentline.Param{{Name: "VALUE", Values: []string{"DATE"}}}}
}

// Use wall dates rather than adding 24-hour intervals across clock changes.
// A zoned due time can fall on a different civil day in Frostmail's zone.
func dueOnLocalDay(r timeReader, due contentline.Prop, date time.Time) (contentline.Prop, eventTime, bool) {
	clock := due.Value[len(todoDate):]
	for _, offset := range [...]int{0, -1, 1, -2, 2} {
		due.Value = date.AddDate(0, 0, offset).Format(todoDate) + clock
		if stamp, ok := r.read(&due); ok && (stamp.allDay || stamp.instant.In(r.local).Format(time.DateOnly) == date.Format(time.DateOnly)) {
			return due, stamp, true
		}
	}
	return contentline.Prop{}, eventTime{}, false
}

// Moving DTSTART can shift a recurrence set or detach its overrides; a
// due-day edit does not know how to change the series or its exceptions.
func todoHasRecurrence(cal, todo *contentline.Component) bool {
	for _, p := range todo.Props {
		switch p.Name {
		case "RRULE", "RDATE", "EXDATE", "EXRULE", "RECURRENCE-ID":
			return true
		}
	}
	for _, child := range cal.ChildrenNamed("VTODO") {
		if child != todo && propertyValue(child, "UID") == propertyValue(todo, "UID") {
			return true
		}
	}
	return false
}
