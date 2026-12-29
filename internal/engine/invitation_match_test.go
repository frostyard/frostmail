package engine_test

import (
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
)

func TestInvitationAndRespondMatchTheSameOccurrence(t *testing.T) {
	e := newInviteEnv(t)
	series := request("REQUEST", 4, "ATTENDEE;PARTSTAT=TENTATIVE:mailto:user@dav.test")
	series = strings.NewReplacer("METHOD:REQUEST\r\n", "", "END:VEVENT\r\n", "RRULE:FREQ=DAILY;COUNT=2\r\nEND:VEVENT\r\n").Replace(series)
	occurrence := func(seq int, attendee string) string {
		return strings.NewReplacer("BEGIN:VEVENT\r\n", "BEGIN:VEVENT\r\nRECURRENCE-ID:20261016T140000Z\r\n",
			"DTSTART:20261015", "DTSTART:20261016", "DTEND:20261015", "DTEND:20261016").Replace(request("REQUEST", seq, attendee))
	}
	override := occurrence(2, "ATTENDEE;PARTSTAT=ACCEPTED:mailto:user@dav.test")
	_, override, ok := strings.Cut(override, "BEGIN:VEVENT\r\n")
	if !ok {
		t.Fatal("fixture has no override")
	}
	series = strings.Replace(series, "END:VCALENDAR\r\n", "BEGIN:VEVENT\r\n"+override, 1)
	e.dav.Put(e.work+"launch.ics", []byte(series))
	e.pass(t)

	fresh := e.mail(t, occurrence(2, userLine))
	card := e.invitation(t, fresh)
	key := card.Event.RecurrenceID
	if key == "" || card.EventID == nil || card.Outdated || !card.CanRespond || card.Answer == nil || *card.Answer != api.PartStatAccepted {
		t.Fatalf("the higher-sequence master must not make the current occurrence outdated: %+v", card)
	}
	old := e.mail(t, occurrence(1, userLine))
	if stale := e.invitation(t, old); stale.EventID == nil || *stale.EventID != *card.EventID || !stale.Outdated || stale.CanRespond {
		t.Errorf("the older mail should show the same occurrence as outdated: %+v", stale)
	}
	p := &api.CalendarRespondParams{MessageID: &old, RecurrenceID: &key, Answer: api.PartStatDeclined}
	if _, err := e.c.Calendar().Respond(t.Context(), p); code(err) != api.CodeConflict {
		t.Fatalf("responding to the older mail should conflict, got %v", err)
	}
	if items, _ := e.outbox(t); len(items) != 0 {
		t.Fatalf("the rejected response queued %d replies", len(items))
	}

	p.MessageID = &fresh
	answered := e.respond(t, p)
	if answered.ID != *card.EventID || answered.RecurrenceID != key || answered.Answer == nil || *answered.Answer != api.PartStatDeclined {
		t.Errorf("the answer must patch the occurrence shown on the card: %+v", answered)
	}
	master := e.invitation(t, e.mail(t, request("REQUEST", 4, userLine)))
	if master.EventID == nil || *master.EventID == answered.ID || master.Answer == nil || *master.Answer != api.PartStatTentative {
		t.Errorf("the answer must leave the series untouched: %+v", master)
	}
}
