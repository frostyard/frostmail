package engine_test

import (
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
)

func TestRespondAfterUndoSend(t *testing.T) {
	e := newInviteEnv(t)
	messageID := e.mail(t, request("REQUEST", 1, userLine))
	params := &api.CalendarRespondParams{MessageID: &messageID, Answer: api.PartStatAccepted}
	accepted := e.respond(t, params)
	e.pass(t) // Undo Send does not undo the already synced calendar change.
	items, _ := e.outbox(t)
	if len(items) != 1 {
		t.Fatalf("first Accept queued %d replies, want one", len(items))
	}
	old := items[0].ID
	if _, err := e.c.Outbox().Cancel(t.Context(), &api.OutboxCancelParams{ID: old}); err != nil {
		t.Fatal(err)
	}
	if inv := e.invitation(t, messageID); inv.Answer == nil || *inv.Answer != api.PartStatAccepted {
		t.Errorf("Undo Send cleared the calendar answer: %+v", inv)
	}
	again := e.respond(t, params)
	e.respond(t, &api.CalendarRespondParams{EventID: &accepted.ID, Answer: api.PartStatAccepted})
	items, cals := e.outbox(t)
	if again.ID != accepted.ID || len(items) != 1 || items[0].ID == old || len(cals) != 1 ||
		!strings.Contains(string(unfold([]byte(cals[0]))), "PARTSTAT=ACCEPTED:mailto:user@dav.test") {
		t.Fatalf("Accept after Undo Send and a repeat: event %d, replies %+v %q; want same event and one new Accept", again.ID, items, cals)
	}
}

func TestRespondUndoingANoteKeepsTheFirstReply(t *testing.T) {
	e := newInviteEnv(t)
	id := e.mail(t, request("REQUEST", 1, userLine))
	ev := e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	p := &api.CalendarRespondParams{EventID: &ev.ID, Answer: api.PartStatAccepted, Comment: ptr("See you there")}
	e.respond(t, p)
	items, _ := e.outbox(t)
	if len(items) != 2 {
		t.Fatalf("outbox has %d replies, want the first Accept and the note", len(items))
	}
	first := items[0].ID
	if _, err := e.c.Outbox().Cancel(t.Context(), &api.OutboxCancelParams{ID: items[1].ID}); err != nil {
		t.Fatal(err)
	}
	p.Comment = nil
	e.respond(t, p)
	if items, _ := e.outbox(t); len(items) != 1 || items[0].ID != first {
		t.Errorf("outbox = %+v; want only the original Accept", items)
	}
}

func TestRespondAfterUndoSendUsesTheInvitationBeingAnswered(t *testing.T) {
	e := newInviteEnv(t)
	first := e.mail(t, request("REQUEST", 1, userLine))
	e.respond(t, &api.CalendarRespondParams{MessageID: &first, Answer: api.PartStatAccepted})
	e.pass(t)
	items, _ := e.outbox(t)
	if len(items) != 1 {
		t.Fatalf("first Accept queued %d replies, want one", len(items))
	}
	if _, err := e.c.Outbox().Cancel(t.Context(), &api.OutboxCancelParams{ID: items[0].ID}); err != nil {
		t.Fatal(err)
	}
	moved := e.mail(t, strings.NewReplacer("DTSTART:20261015T140000Z", "DTSTART:20261015T160000Z",
		"DTEND:20261015T150000Z", "DTEND:20261015T170000Z").Replace(request("REQUEST", 2, userLine)))
	e.respond(t, &api.CalendarRespondParams{MessageID: &moved, Answer: api.PartStatAccepted})
	e.pass(t)
	if copy := e.serverCopy(t, "launch@example.com"); !strings.Contains(copy, "DTSTART:20261015T140000Z\r\n") {
		t.Errorf("resending the reply rewrote the stored meeting: %s", copy)
	}
	_, cals := e.outbox(t)
	if len(cals) != 1 {
		t.Fatalf("Accept after the move queued %d replies, want one", len(cals))
	}
	cal := string(unfold([]byte(cals[0])))
	if !strings.Contains(cal, "SEQUENCE:2\r\n") || !strings.Contains(cal, "DTSTART:20261015T160000Z\r\n") ||
		!strings.Contains(cal, "PARTSTAT=ACCEPTED:mailto:user@dav.test") {
		t.Errorf("reply to the moved invitation =\n%s", cal)
	}
}

func TestRespondKeepsRepliesToDifferentOccurrences(t *testing.T) {
	e := newInviteEnv(t)
	invite := request("REQUEST", 1, userLine)
	first := e.mail(t, invite)
	second := e.mail(t, strings.Replace(invite, "BEGIN:VEVENT\r\n", "BEGIN:VEVENT\r\nRECURRENCE-ID:20261016T140000Z\r\n", 1))
	e.respond(t, &api.CalendarRespondParams{MessageID: &first, Answer: api.PartStatDeclined})
	e.respond(t, &api.CalendarRespondParams{MessageID: &second, Answer: api.PartStatAccepted})
	_, cals := e.outbox(t)
	if len(cals) != 2 || !strings.Contains(cals[0], "PARTSTAT=DECLINED") || strings.Contains(cals[0], "RECURRENCE-ID:") ||
		!strings.Contains(cals[1], "PARTSTAT=ACCEPTED") || !strings.Contains(cals[1], "RECURRENCE-ID:20261016T140000Z") {
		t.Fatalf("replies to the meeting and its occurrence = %q; want both answers", cals)
	}
}
