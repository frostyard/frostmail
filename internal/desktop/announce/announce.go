// Package announce names notification IDs, reads presses, and selects fresh reminders.
// The Wails client (cmd/frostmail-wails) uses it. A hidden page in Lodge announces
// due calendar reminders as notifications. A visible page shows only the window's notice.
package announce

import (
	"strconv"
	"strings"

	"github.com/frostyard/frostmail/api"
)

const reminderPrefix = "reminders/"

// Press is what a pressed notification opens.
type Press struct {
	Message   int64 // the message's ID; 0, with Reminders false, opens All Inboxes
	Reminders bool  // the calendar reminders
}

// MessageID returns the notification ID for a message or All Inboxes (0).
func MessageID(origin string, message int64) string {
	return origin + "/" + strconv.FormatInt(message, 10)
}

// ReminderID returns the notification ID for a calendar reminder.
func ReminderID(origin, reminder string) string {
	return origin + "/" + reminderPrefix + reminder
}

// ParsePress reads a notification ID from the given origin.
func ParsePress(id, origin string) (Press, bool) {
	prefix, rest, ok := strings.Cut(id, "/")
	if !ok || prefix != origin {
		return Press{}, false
	}
	if reminder, ok := strings.CutPrefix(rest, reminderPrefix); ok && reminder != "" {
		return Press{Reminders: true}, true
	}
	message, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || message < 0 {
		return Press{}, false
	}
	return Press{Message: message}, true
}

// Route returns the client route for the press.
func (p Press) Route() string {
	if p.Reminders {
		return "/reminders"
	}
	if p.Message > 0 {
		return "/message/" + strconv.FormatInt(p.Message, 10)
	}
	return "/"
}

// ReminderNote returns the title and body of a reminder notification.
func ReminderNote(r api.Reminder) (title, body string) {
	title = r.Summary
	if title == "" {
		title = "(no title)"
	}
	body = "Reminder"
	if r.Location != "" {
		body += " · " + r.Location
	}
	return title, body
}

// Reminders remembers the IDs of reminders already returned. Its zero value is ready to use.
type Reminders struct {
	seen map[string]struct{}
}

// Fresh returns previously unseen reminders with nonempty IDs when the page is hidden.
func (r *Reminders) Fresh(hidden bool, rows []api.Reminder) []api.Reminder {
	if !hidden {
		return nil
	}
	var fresh []api.Reminder
	for _, row := range rows {
		if row.ID == "" {
			continue
		}
		if _, ok := r.seen[row.ID]; ok {
			continue
		}
		if r.seen == nil {
			r.seen = make(map[string]struct{})
		}
		r.seen[row.ID] = struct{}{}
		fresh = append(fresh, row)
	}
	return fresh
}
