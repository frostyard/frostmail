package engine_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/calendar"
	"github.com/frostyard/frostmail/internal/store"
)

func TestRescheduleSyncedTask(t *testing.T) {
	t.Setenv("TZ", "UTC")
	for _, tc := range []struct {
		name, schedule, day, want string
		zone, wantConflict        string
	}{
		{
			name: "timed across daylight saving",
			schedule: "DTSTART;TZID=America/New_York:20260306T220000\r\n" +
				"DUE;TZID=America/New_York:20260307T233000\r\n",
			// March 9 at 23:30 in New York is March 10 in Frostmail's zone.
			day: "2026-03-10",
			want: "DTSTART;TZID=America/New_York:20260306T220000\r\n" +
				"DUE;TZID=America/New_York:20260309T233000\r\n",
		},
		{
			name:     "date before start",
			schedule: "DTSTART;VALUE=DATE:20260309\r\nDUE;VALUE=DATE:20260311\r\n",
			day:      "2026-03-08",
			want:     "DTSTART;VALUE=DATE:20260307\r\nDUE;VALUE=DATE:20260308\r\n",
		},
		{
			name:     "due replaces duration",
			schedule: "DTSTART:20260306T173000Z\r\nDURATION:P2D\r\n",
			day:      "2026-03-10",
			want:     "DTSTART:20260306T173000Z\r\nDUE:20260310T173000Z\r\n",
		},
		{
			name:         "start of a repeating task",
			schedule:     "DTSTART;VALUE=DATE:20260309\r\nDUE;VALUE=DATE:20260311\r\nRRULE:FREQ=WEEKLY\r\n",
			day:          "2026-03-08",
			wantConflict: "choose a later due date so the repeating task can keep its start date",
		},
		{
			name:         "unreadable start",
			schedule:     "DTSTART:unknown\r\nDUE:20260311T180000Z\r\n",
			day:          "2026-03-08",
			wantConflict: "fix the task's invalid start date in your calendar before changing its due date",
		},
		{
			name:         "skipped local day",
			zone:         "Pacific/Apia",
			schedule:     "DUE:20111229T180000Z\r\n",
			day:          "2011-12-30",
			wantConflict: "choose another date to keep the task's due time",
		},
		{
			name:         "no representable start before due",
			schedule:     "DTSTART:20260310T190000Z\r\nDUE:20260311T180000Z\r\n",
			day:          "0000-01-01",
			wantConflict: "choose a later due date so the task can start before it is due",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.zone != "" {
				t.Setenv("TZ", tc.zone)
			}
			srv, client, _, home := tasksServer(t)
			ctx := t.Context()
			const head = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\nBEGIN:VTODO\r\n" +
				"UID:reschedule\r\nSUMMARY:Synced task\r\nX-KEEP:original\r\n"
			const end = "END:VTODO\r\nEND:VCALENDAR\r\n"
			const etag = `"original"`
			raw := []byte(head + tc.schedule + end)
			parsed, err := calendar.ParseTodo(raw, calendar.Options{Local: calendar.LocalZone()})
			if err != nil {
				t.Fatal(err)
			}
			var id int64
			if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
				id, err = tx.PutObject(ctx, store.Object{CollectionID: home.ID, Href: "/h/task.ics",
					Kind: store.ObjectVTodo, UID: parsed.UID, Raw: raw, ETag: etag})
				if err != nil {
					return err
				}
				return tx.IndexTask(ctx, id, store.TaskRow{UID: parsed.UID, Title: parsed.Summary, Due: parsed.Due})
			}); err != nil {
				t.Fatal(err)
			}

			got, err := client.Tasks().Update(ctx, &api.TasksUpdateParams{
				ID: id, Due: &tc.day, Shown: &api.TaskShown{Due: &parsed.Due},
			})
			if tc.wantConflict != "" {
				var rpc *api.Error
				if !errors.As(err, &rpc) || rpc.Code != api.CodeConflict || rpc.Message != tc.wantConflict {
					t.Fatalf("reschedule = %+v, %v; want conflict %q", got, err, tc.wantConflict)
				}
				obj, err := srv.DB.GetObject(ctx, id)
				if err != nil || string(obj.Raw) != string(raw) || obj.ETag != etag {
					t.Errorf("refused edit changed the source: %+v, %v", obj, err)
				}
				stored, err := client.Tasks().Get(ctx, &api.TasksGetParams{ID: id})
				if err != nil || stored.Due != parsed.Due {
					t.Errorf("task after refusal = %+v, %v; want due %s", stored, err, parsed.Due)
				}
				ops, err := srv.DB.DuePIMOps(ctx, home.AccountID, srv.DB.Now())
				if err != nil || len(ops) != 0 {
					t.Errorf("pending writes after refusal = %+v, %v; want none", ops, err)
				}
				return
			}
			if err != nil || got.Due != tc.day {
				t.Fatalf("rescheduled task = %+v, %v; want due %s", got, err, tc.day)
			}
			obj, err := srv.DB.GetObject(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			var schedule strings.Builder
			for line := range strings.SplitSeq(string(obj.Raw), "\r\n") {
				if strings.HasPrefix(line, "DTSTART") || strings.HasPrefix(line, "DUE") || strings.HasPrefix(line, "DURATION") {
					schedule.WriteString(line + "\r\n")
				}
			}
			if schedule.String() != tc.want {
				t.Errorf("stored schedule = %q; want %q", schedule.String(), tc.want)
			}
			if !strings.Contains(string(obj.Raw), "X-KEEP:original\r\n") {
				t.Error("unrelated property changed")
			}
			ops, err := srv.DB.DuePIMOps(ctx, home.AccountID, srv.DB.Now())
			if err != nil || len(ops) != 1 || ops[0].Kind != "put" || ops[0].IfMatch != etag || ops[0].Href != obj.Href {
				t.Errorf("conditional put = %+v, %v", ops, err)
			}
		})
	}
}
