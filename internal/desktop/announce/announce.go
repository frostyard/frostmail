// Package announce names notification IDs and selects fresh reminders.
// The Wails client (cmd/frostmail-wails) uses it. A hidden window can announce
// due reminders as notifications; a visible one shows its own notice.
package announce

import (
	"strconv"

	"github.com/frostyard/frostmail/api"
)

const reminderPrefix = "reminders/"

// MessageID returns the notification ID for a message or All Inboxes (0).
func MessageID(origin string, message int64) string {
	return origin + "/" + strconv.FormatInt(message, 10)
}

// ReminderID returns the notification ID for a calendar reminder.
func ReminderID(origin, reminder string) string {
	return origin + "/" + reminderPrefix + reminder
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
