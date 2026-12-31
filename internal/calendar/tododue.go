package calendar

import (
	"errors"
	"fmt"
	"time"

	"github.com/frostyard/frostmail/internal/contentline"
)

const todoDate = "20060102"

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
		return nil, errors.New("cannot reschedule a task with an unreadable start")
	}
	due := todoDueTemplate(r, todo.Prop("DUE"), start, startTime)
	moved, dueTime, ok := dueOnLocalDay(r, due, date)
	if !ok {
		return nil, errors.New("cannot keep the task's due time on the chosen day")
	}
	edits := todoFieldEdits(todo, "DUE", moved.Encode(eol), at)
	// RFC 5545 §3.8.2.3: DUE must be strictly later than DTSTART.
	if hasStart && !startTime.instant.Before(dueTime.instant) {
		if todoHasRecurrence(r.calendar, todo) {
			return nil, errors.New("cannot move the start of a repeating task")
		}
		movedStart := *start
		dayInStartZone := dueTime.instant.In(startTime.zone)
		movedStart.Value = dayInStartZone.Format(todoDate) + start.Value[len(todoDate):]
		if stamp, ok := r.read(&movedStart); !ok || !stamp.instant.Before(dueTime.instant) {
			movedStart.Value = dayInStartZone.AddDate(0, 0, -1).Format(todoDate) + start.Value[len(todoDate):]
		}
		if stamp, ok := r.read(&movedStart); !ok || !stamp.instant.Before(dueTime.instant) {
			return nil, errors.New("cannot move the task's start before its due time")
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
