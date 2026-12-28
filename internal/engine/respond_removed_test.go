package engine_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
)

const launchUID = "launch@example.com"

func inviteCopy(seq int, moved bool) []byte {
	src := request("REQUEST", seq, "ATTENDEE;PARTSTAT=ACCEPTED:mailto:user@dav.test")
	if moved {
		src = strings.Replace(src, "T140000Z\r\nDTEND:20261015T150000Z", "T160000Z\r\nDTEND:20261015T170000Z", 1)
	}
	return []byte(strings.Replace(src, "METHOD:REQUEST\r\n", "", 1))
}

func TestOlderInvitationDoesNotRecreateRemovedCopy(t *testing.T) {
	for _, removal := range []string{"object", "collection"} {
		t.Run(removal, func(t *testing.T) {
			e := newInviteEnv(t)
			ctx := t.Context()
			old := e.mail(t, request("REQUEST", 2, userLine))
			meetingCal := e.dav.Calendar("meetings", "Meetings", "")
			href := meetingCal + "launch.ics"
			e.dav.Put(href, inviteCopy(3, true))
			e.pass(t)
			inv := e.invitation(t, old)
			if inv.EventID == nil || !inv.Outdated || inv.CanRespond {
				t.Fatalf("older invitation with the current copy present: %+v", inv)
			}
			if removal == "collection" {
				e.dav.RemoveCollection(meetingCal)
			} else {
				e.dav.Delete(href)
			}
			e.pass(t)
			paths := e.dav.Paths(e.work)

			if inv := e.invitation(t, old); inv.EventID != nil || !inv.Outdated || inv.CanRespond {
				t.Errorf("older invitation after removal: event ID %v, outdated %v, can respond %v", inv.EventID, inv.Outdated, inv.CanRespond)
			}
			if _, err := e.c.Calendar().Respond(ctx, &api.CalendarRespondParams{MessageID: &old, Answer: api.PartStatAccepted}); code(err) != api.CodeConflict || !strings.Contains(err.Error(), "the calendar had a later version") {
				t.Errorf("accepting the old invitation: want a conflict about the removed later version, got %v", err)
			}
			e.pass(t)
			rows, err := e.srv.DB.EventsByUID(ctx, e.acct, launchUID)
			if err != nil || len(rows) != 0 {
				t.Errorf("stored events after the old answer: %+v, %v", rows, err)
			}
			if got := e.dav.Paths(e.work); !slices.Equal(got, paths) {
				t.Errorf("server objects after the old answer: %q, want %q", got, paths)
			}
			if items, _ := e.outbox(t); len(items) != 0 {
				t.Errorf("accepting the old invitation queued %d replies", len(items))
			}
		})
	}
}

func TestInvitationCanBeAcceptedAfterRemoval(t *testing.T) {
	for _, tc := range []struct {
		name       string
		seq        int
		moved      bool
		userDelete bool
	}{
		{name: "current", seq: 3},
		{name: "same sequence with a different time", seq: 3, moved: true},
		{name: "newer", seq: 4, moved: true},
		{name: "synced sequence bump only", seq: 2},
		{name: "user deleted a moved copy", seq: 2, moved: true, userDelete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newInviteEnv(t)
			id := e.mail(t, request("REQUEST", tc.seq, userLine))
			href := e.work + "launch.ics"
			e.dav.Put(href, inviteCopy(3, tc.moved))
			e.pass(t)
			if tc.userDelete {
				// A previous sync removal must not mask the user's later deletion.
				e.dav.Delete(href)
				e.pass(t)
				e.dav.Put(href, inviteCopy(3, tc.moved))
				e.pass(t)
				inv := e.invitation(t, id)
				if inv.EventID == nil {
					t.Fatal("missing calendar copy")
				}
				if _, err := e.c.Calendar().Delete(t.Context(), &api.CalendarDeleteParams{ID: *inv.EventID}); err != nil {
					t.Fatal(err)
				}
			} else {
				e.dav.Delete(href)
			}
			e.pass(t)
			assertAcceptAfterRemoval(t, e, id, tc.seq)
		})
	}
}

func TestInvitationCanBeAcceptedAfterLocalSequenceBumpAndDelete(t *testing.T) {
	e := newInviteEnv(t)
	ctx := t.Context()
	id := e.mail(t, request("REQUEST", 2, userLine))
	e.dav.Put(e.work+"launch.ics", inviteCopy(2, false))
	e.pass(t)
	inv := e.invitation(t, id)
	if inv.EventID == nil {
		t.Fatal("missing calendar copy")
	}
	eventID := *inv.EventID
	w, err := e.c.Calendar().Update(ctx, &api.CalendarUpdateParams{ID: eventID, Fields: api.EventFields{Alarms: []int64{10}}})
	if err != nil {
		t.Fatal(err)
	}
	e.pass(t)
	if err := e.c.Calendar().Restore(ctx, &api.CalendarRestoreParams{RestoreID: w.RestoreID}); err != nil {
		t.Fatal(err)
	}
	e.pass(t)
	if inv := e.invitation(t, id); !inv.Outdated || inv.EventID == nil {
		t.Fatalf("Undo did not raise the calendar copy's sequence: %+v", inv)
	} else if _, err := e.c.Calendar().Delete(ctx, &api.CalendarDeleteParams{ID: *inv.EventID}); err != nil {
		t.Fatal(err)
	}
	e.pass(t)
	assertAcceptAfterRemoval(t, e, id, 2)
}

func assertAcceptAfterRemoval(t *testing.T, e *inviteEnv, id int64, seq int) {
	t.Helper()
	if inv := e.invitation(t, id); inv.EventID != nil || inv.Outdated || !inv.CanRespond {
		t.Errorf("invitation after removal: event ID %v, outdated %v, can respond %v", inv.EventID, inv.Outdated, inv.CanRespond)
	}
	e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	e.pass(t)
	want := "SEQUENCE:" + itoa(seq) + "\r\n"
	if got := e.serverCopy(t, launchUID); !strings.Contains(got, "DTSTART:20261015T140000Z") || !strings.Contains(got, want) {
		t.Errorf("the new calendar copy: %s", got)
	}
	if _, replies := e.outbox(t); len(replies) != 1 || !strings.Contains(replies[0], strings.TrimSpace(want)) {
		t.Errorf("the new reply: %q", replies)
	}
}

func TestUndoRaisedCopyIsNotRemovalEvidence(t *testing.T) {
	for _, removal := range []string{"object", "collection"} {
		t.Run(removal, func(t *testing.T) {
			e := newInviteEnv(t)
			ctx := t.Context()
			id := e.mail(t, request("REQUEST", 3, userLine))
			meetingCal := e.dav.Calendar("meetings", "Meetings", "")
			href := meetingCal + "launch.ics"
			e.dav.Put(href, inviteCopy(2, true))
			e.pass(t)
			inv := e.invitation(t, id)
			if inv.EventID == nil {
				t.Fatal("missing calendar copy")
			}
			w, err := e.c.Calendar().Update(ctx, &api.CalendarUpdateParams{ID: *inv.EventID, Fields: api.EventFields{Alarms: []int64{10}}})
			if err != nil {
				t.Fatal(err)
			}
			e.pass(t)
			// The organizer sends the meeting back to its original hour.
			// Undo restores the earlier time at a new, locally raised sequence.
			e.dav.Put(href, inviteCopy(3, false))
			e.pass(t)
			if err := e.c.Calendar().Restore(ctx, &api.CalendarRestoreParams{RestoreID: w.RestoreID}); err != nil {
				t.Fatal(err)
			}
			e.pass(t)
			got := e.serverCopy(t, launchUID)
			if !strings.Contains(got, "SEQUENCE:4\r\n") || !strings.Contains(got, "DTSTART:20261015T160000Z") {
				t.Fatalf("server did not get the raised, differently timed copy:\n%s", got)
			}
			// Pull the raised copy back through normal calendar sync too.
			e.dav.Put(href, []byte(strings.Replace(got, "SUMMARY:Launch review", "SUMMARY:Launch review (room confirmed)", 1)))
			e.pass(t)
			if removal == "collection" {
				e.dav.RemoveCollection(meetingCal)
			} else {
				e.dav.Delete(href)
			}
			e.pass(t)
			assertAcceptAfterRemoval(t, e, id, 3)
		})
	}
}
