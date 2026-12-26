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
