package announce_test

import (
	"slices"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/desktop/announce"
)

func TestFresh(t *testing.T) {
	first := api.Reminder{ID: "7/alarm/2", Summary: "First"}
	second := api.Reminder{ID: "3/alarm/1", Summary: "Second"}
	rows := []api.Reminder{first, second}
	type call struct {
		hidden bool
		rows   []api.Reminder
		want   []api.Reminder
	}
	for _, tt := range []struct {
		name  string
		calls []call
	}{
		{"hidden", []call{{true, rows, rows}}},
		{"visible remembers nothing", []call{{false, rows, nil}, {true, rows, rows}}},
		{"no repeat", []call{
			{true, rows, rows},
			{true, rows, nil},
			{true, []api.Reminder{first, {ID: "9/alarm/1"}, second}, []api.Reminder{{ID: "9/alarm/1"}}},
		}},
		{"empty rows", []call{{true, []api.Reminder{}, nil}}},
		{"nil rows", []call{{true, nil, nil}}},
		{"duplicate and empty IDs", []call{
			{true, []api.Reminder{first, {ID: first.ID, Summary: "Duplicate"}, {Summary: "No ID"}, second}, rows},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var reminders announce.Reminders
			for i, call := range tt.calls {
				got := reminders.Fresh(call.hidden, call.rows)
				if (got == nil) != (call.want == nil) || !slices.Equal(got, call.want) {
					t.Errorf("call %d: Fresh = %#v, want %#v", i+1, got, call.want)
				}
			}
		})
	}
}

func TestNotificationID(t *testing.T) {
	const origin = "o"
	for _, tt := range []struct {
		name string
		id   string
		want string
	}{
		{"all inboxes", announce.MessageID(origin, 0), "o/0"},
		{"message", announce.MessageID(origin, 42), "o/42"},
		{"reminder with slashes", announce.ReminderID(origin, "7/alarm/2"), "o/reminders/7/alarm/2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.id != tt.want {
				t.Errorf("notification ID = %q, want %q", tt.id, tt.want)
			}
		})
	}
}
