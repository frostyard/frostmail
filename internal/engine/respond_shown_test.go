package engine_test

import (
	"strings"
	"sync/atomic"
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

// testClock is a clock a test moves while maild's background work reads it.
type testClock struct{ ns atomic.Int64 }

func (c *testClock) now() time.Time          { return time.Unix(0, c.ns.Load()).UTC() }
func (c *testClock) advance(d time.Duration) { c.ns.Add(int64(d)) }

func newClockedInviteEnv(t *testing.T) (*inviteEnv, *testClock) {
	t.Helper()
	clock := &testClock{}
	clock.advance(time.Duration(time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC).UnixNano()))
	return newInviteEnvWith(t, rpctest.Options{UndoDelay: time.Hour, Now: clock.now}), clock
}

// sendLastReply marks the reply queued last as sent.
func (e *inviteEnv) sendLastReply(t *testing.T) {
	t.Helper()
	items, _ := e.outbox(t)
	if len(items) == 0 {
		t.Fatal("no reply to send")
	}
	if err := e.srv.DB.Tx(t.Context(), func(tx *store.Tx) error {
		id := items[len(items)-1].ID
		if err := tx.MoveOutbox(t.Context(), id, "queued", "sending"); err != nil {
			return err
		}
		return tx.MoveOutbox(t.Context(), id, "sending", "sent")
	}); err != nil {
		t.Fatal(err)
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
	e, clock := newClockedInviteEnv(t)
	accepted := &api.InvitationAnswered{Answer: api.PartStatAccepted, At: clock.now()}
	id := e.mail(t, request("REQUEST", 1, userLine))
	other := e.mail(t, request("REQUEST", 2, userLine))
	ev := e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	e.sendLastReply(t)

	// A repeat, from this mail or another, changes and sends nothing.
	clock.advance(24 * time.Hour)
	e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	e.respond(t, &api.CalendarRespondParams{MessageID: &other, Answer: api.PartStatAccepted})
	e.checkAnswered(t, "after a repeat", id, accepted)
	e.checkAnswered(t, "another mail about the meeting", other, nil)

	// A later change in the calendar overtakes the answer, not the history.
	e.respond(t, &api.CalendarRespondParams{EventID: &ev.ID, Answer: api.PartStatDeclined})
	e.checkAnswered(t, "after an answer from the calendar", id, accepted)
	if inv := e.invitation(t, id); inv.Answer == nil || *inv.Answer != api.PartStatDeclined {
		t.Errorf("the current answer = %v, want declined", inv.Answer)
	}

	e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatTentative})
	e.checkAnswered(t, "after another answer", id, &api.InvitationAnswered{Answer: api.PartStatTentative, At: clock.now()})
}

func TestAnsweredMailAfterUndoSend(t *testing.T) {
	e, clock := newClockedInviteEnv(t)
	id := e.mail(t, request("REQUEST", 1, userLine))
	other := e.mail(t, request("REQUEST", 1, userLine))
	accept := &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted}
	ev := e.respond(t, accept)
	// Repeats while the only reply still waits do not outlive it.
	e.respond(t, accept)
	e.respond(t, &api.CalendarRespondParams{MessageID: &other, Answer: api.PartStatAccepted})
	e.cancelLastReply(t)
	e.checkAnswered(t, "after Undo Send", id, nil)
	e.checkAnswered(t, "the other mail after Undo Send", other, nil)

	clock.advance(24 * time.Hour)
	e.respond(t, accept) // queues a fresh reply
	e.checkAnswered(t, "accepted again", id, &api.InvitationAnswered{Answer: api.PartStatAccepted, At: clock.now()})

	// Another answer takes the waiting reply back, and is undone itself.
	e.respond(t, &api.CalendarRespondParams{EventID: &ev.ID, Answer: api.PartStatDeclined})
	e.cancelLastReply(t)
	if items, _ := e.outbox(t); len(items) != 0 {
		t.Fatalf("outbox = %+v, want no reply", items)
	}
	e.checkAnswered(t, "with no reply left", id, nil)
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
