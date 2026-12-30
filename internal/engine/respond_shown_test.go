package engine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

// checkAnswered checks what the mail says of the answer given from it.
func (e *inviteEnv) checkAnswered(t *testing.T, what string, id int64, want *api.InvitationAnswered) {
	t.Helper()
	got := e.invitation(t, id).Answered
	if (got == nil) != (want == nil) || got != nil && (got.Answer != want.Answer || !got.At.Equal(want.At)) {
		t.Errorf("%s: the mail tells of %+v, want %+v", what, got, want)
	}
}

func (e *inviteEnv) cancelLastReply(t *testing.T) {
	t.Helper()
	items, _ := e.outbox(t)
	if len(items) == 0 {
		t.Fatal("no reply to undo")
	}
	if _, err := e.c.Outbox().Cancel(t.Context(), &api.OutboxCancelParams{ID: items[len(items)-1].ID}); err != nil {
		t.Fatal(err)
	}
}

func TestAnsweredMailTellsOfItsAnswerAfterARestart(t *testing.T) {
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	opts := rpctest.Options{DataDir: t.TempDir(), UndoDelay: time.Hour, Now: func() time.Time { return now }}
	e := newInviteEnvWith(t, opts)
	accepted := e.mail(t, request("REQUEST", 1, userLine))
	other := e.mail(t, request("REQUEST", 1, userLine)) // another copy of the same mail
	declined := e.mail(t, strings.ReplaceAll(request("REQUEST", 1, userLine), "launch@", "other@"))
	e.checkAnswered(t, "before an answer", accepted, nil)
	e.respond(t, &api.CalendarRespondParams{MessageID: &accepted, Answer: api.PartStatAccepted})
	e.respond(t, &api.CalendarRespondParams{MessageID: &declined, Answer: api.PartStatDeclined})

	e.srv.Stop()
	e.srv = rpctest.StartWith(t, opts)
	e.c = e.srv.Dial(t)
	e.checkAnswered(t, "accepted", accepted, &api.InvitationAnswered{Answer: api.PartStatAccepted, At: now})
	e.checkAnswered(t, "declined, with no calendar copy", declined, &api.InvitationAnswered{Answer: api.PartStatDeclined, At: now})
	e.checkAnswered(t, "the other copy", other, nil)
}

func TestAnsweredMailKeepsWhatHappened(t *testing.T) {
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	e := newInviteEnvWith(t, rpctest.Options{UndoDelay: time.Hour, Now: func() time.Time { return now }})
	first := now
	id := e.mail(t, request("REQUEST", 1, userLine))
	ev := e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})

	// A repeat changes and sends nothing.
	now = now.Add(24 * time.Hour)
	e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	accepted := &api.InvitationAnswered{Answer: api.PartStatAccepted, At: first}
	e.checkAnswered(t, "after a repeat", id, accepted)
	if items, _ := e.outbox(t); len(items) != 1 {
		t.Errorf("a repeat left %d replies, want one", len(items))
	}

	// A later change in the calendar overtakes the answer, not the history.
	e.respond(t, &api.CalendarRespondParams{EventID: &ev.ID, Answer: api.PartStatDeclined})
	e.checkAnswered(t, "after an answer from the calendar", id, accepted)
	if inv := e.invitation(t, id); inv.Answer == nil || *inv.Answer != api.PartStatDeclined {
		t.Errorf("the current answer = %v, want declined", inv.Answer)
	}

	e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatTentative})
	e.checkAnswered(t, "after another answer", id, &api.InvitationAnswered{Answer: api.PartStatTentative, At: now})

	// An answer the calendar has already is still given from this mail.
	later := e.mail(t, request("REQUEST", 2, userLine))
	e.checkAnswered(t, "another mail about the meeting", later, nil)
	e.respond(t, &api.CalendarRespondParams{MessageID: &later, Answer: api.PartStatTentative})
	e.checkAnswered(t, "that mail, answered", later, &api.InvitationAnswered{Answer: api.PartStatTentative, At: now})
}

func TestAnsweredMailAfterUndoSend(t *testing.T) {
	now := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	e := newInviteEnvWith(t, rpctest.Options{UndoDelay: time.Hour, Now: func() time.Time { return now }})
	id := e.mail(t, request("REQUEST", 1, userLine))
	decline := &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatDeclined}
	e.respond(t, decline)
	e.cancelLastReply(t)
	e.checkAnswered(t, "after Undo Send", id, nil)

	want := &api.InvitationAnswered{Answer: api.PartStatDeclined, At: now}
	e.respond(t, decline)
	now = now.Add(24 * time.Hour)
	e.respond(t, decline) // a decline without a stored copy is mailed again
	e.cancelLastReply(t)
	e.checkAnswered(t, "after undoing only the second decline", id, want)

	// Accepting retires the waiting decline: nothing is left once it is undone.
	accept := &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted}
	e.respond(t, accept)
	e.cancelLastReply(t)
	e.checkAnswered(t, "after undoing the changed answer", id, nil)
	e.respond(t, accept)
	e.checkAnswered(t, "accepted again", id, &api.InvitationAnswered{Answer: api.PartStatAccepted, At: now})
}

func TestAnsweringOnlyAnotherOccurrenceIsNotTheMailsAnswer(t *testing.T) {
	e := newInviteEnv(t)
	series := request("REQUEST", 1, userLine)
	_, vevent, _ := strings.Cut(series, "BEGIN:VEVENT\r\n")
	vevent, _, _ = strings.Cut(vevent, "END:VEVENT")
	series = strings.Replace(series, "BEGIN:VEVENT\r\n", "BEGIN:VEVENT\r\nRRULE:FREQ=DAILY;COUNT=3\r\n", 1)
	series = strings.Replace(series, "END:VEVENT\r\n", "END:VEVENT\r\nBEGIN:VEVENT\r\nRECURRENCE-ID:20261016T140000Z\r\n"+
		strings.ReplaceAll(vevent, "20261015T", "20261016T")+"END:VEVENT\r\n", 1)
	id := e.mail(t, series)
	key := "2026-10-16T14:00:00.000Z"
	e.respond(t, &api.CalendarRespondParams{MessageID: &id, RecurrenceID: &key, Answer: api.PartStatDeclined})
	if items, _ := e.outbox(t); len(items) != 1 {
		t.Fatalf("declining the occurrence queued %d replies, want one", len(items))
	}
	e.checkAnswered(t, "after declining one occurrence", id, nil)
}

// A message can go while its invitation is answered: the answer stands.
func TestRecordMailAnswerWithoutTheMessage(t *testing.T) {
	e := newInviteEnv(t)
	id := e.mail(t, request("REQUEST", 1, userLine))
	if err := e.srv.DB.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.RecordMailAnswer(t.Context(), id+1, "accepted", 0)
	}); err != nil {
		t.Fatalf("recording for a message that is gone: %v", err)
	}
	if _, ok, err := e.srv.DB.MailAnswer(t.Context(), id+1); ok || err != nil {
		t.Errorf("answer of a message that is gone = %v, %v", ok, err)
	}
}
