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

func TestParsePress(t *testing.T) {
	const origin = "o"
	for _, tt := range []struct {
		name string
		id   string
		want announce.Press
		ok   bool
	}{
		{"all inboxes", "o/0", announce.Press{}, true},
		{"message", "o/42", announce.Press{Message: 42}, true},
		{"reminder", "o/reminders/alarm", announce.Press{Reminders: true}, true},
		{"empty reminder", "o/reminders/", announce.Press{}, false},
		{"negative message", "o/-1", announce.Press{}, false},
		{"not a number", "o/abc", announce.Press{}, false},
		{"foreign origin", "x/42", announce.Press{}, false},
		{"empty ID", "", announce.Press{}, false},
		{"no slash", "o", announce.Press{}, false},
		{"maximum message", "o/9223372036854775807", announce.Press{Message: 9223372036854775807}, true},
		{"message overflow", "o/9223372036854775808", announce.Press{}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, ok := announce.ParsePress(tt.id, origin); got != tt.want || ok != tt.ok {
				t.Errorf("ParsePress(%q, %q) = %+v, %t; want %+v, %t", tt.id, origin, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestNotificationIDRoundTrip(t *testing.T) {
	const origin = "o"
	for _, tt := range []struct {
		name  string
		id    string
		want  string
		press announce.Press
	}{
		{"all inboxes", announce.MessageID(origin, 0), "o/0", announce.Press{}},
		{"message", announce.MessageID(origin, 42), "o/42", announce.Press{Message: 42}},
		{"reminder with slashes", announce.ReminderID(origin, "7/alarm/2"), "o/reminders/7/alarm/2", announce.Press{Reminders: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.id != tt.want {
				t.Errorf("notification ID = %q, want %q", tt.id, tt.want)
			}
			if got, ok := announce.ParsePress(tt.id, origin); got != tt.press || !ok {
				t.Errorf("ParsePress(%q, %q) = %+v, %t; want %+v, true", tt.id, origin, got, ok, tt.press)
			}
		})
	}
}

func TestPressRoute(t *testing.T) {
	for _, tt := range []struct {
		name  string
		press announce.Press
		want  string
	}{
		{"all inboxes", announce.Press{}, "/"},
		{"message", announce.Press{Message: 42}, "/message/42"},
		{"reminders", announce.Press{Reminders: true}, "/reminders"},
		{"reminders take precedence", announce.Press{Message: 42, Reminders: true}, "/reminders"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.press.Route(); got != tt.want {
				t.Errorf("Route = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReminderNote(t *testing.T) {
	for _, tt := range []struct {
		name  string
		row   api.Reminder
		title string
		body  string
	}{
		{"summary and location", api.Reminder{Summary: "Meeting", Location: "Library"}, "Meeting", "Reminder · Library"},
		{"empty summary", api.Reminder{Location: "Library"}, "(no title)", "Reminder · Library"},
		{"empty location", api.Reminder{Summary: "Meeting"}, "Meeting", "Reminder"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if title, body := announce.ReminderNote(tt.row); title != tt.title || body != tt.body {
				t.Errorf("ReminderNote = %q, %q; want %q, %q", title, body, tt.title, tt.body)
			}
		})
	}
}
