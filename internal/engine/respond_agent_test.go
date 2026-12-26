package engine_test

import (
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

// asKind makes the env's account one of kind's, whose provider profile
// decides who tells the organizer (ADR-0022).
func (e *inviteEnv) asKind(t *testing.T, kind api.AccountKind) {
	t.Helper()
	if err := e.srv.DB.Tx(t.Context(), func(tx *store.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE accounts SET kind = ? WHERE id = ?`, kind, e.acct)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

const agentOrganizer = "ORGANIZER;CN=Maria Lopez;SCHEDULE-AGENT=CLIENT:mailto:maria@example.com"

// TestRespondMailsWhatICloudWillNot: iCloud schedules only for copies its
// own scheduling delivered. An emailed invitation accepted here is
// answered by mail, and its new copy leaves scheduling to the client, so
// changing the answer later mails again.
func TestRespondMailsWhatICloudWillNot(t *testing.T) {
	e := newInviteEnv(t)
	e.asKind(t, api.AccountKindICloud)
	id := e.mail(t, request("REQUEST", 1, userLine))
	ev := e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	items, cals := e.outbox(t)
	if len(items) != 1 || len(cals) != 1 || strings.Contains(cals[0], "SCHEDULE-") ||
		!strings.Contains(cals[0], "PARTSTAT=ACCEPTED") {
		t.Fatalf("outbox = %+v, %q", items, cals)
	}
	e.pass(t)
	copyOf := e.serverCopy(t, "launch@example.com")
	if !strings.Contains(copyOf, agentOrganizer) || strings.Count(copyOf, "SCHEDULE-AGENT") != 1 ||
		!strings.Contains(copyOf, "PARTSTAT=ACCEPTED") {
		t.Errorf("the server's copy:\n%s", copyOf)
	}
	e.respond(t, &api.CalendarRespondParams{EventID: &ev.ID, Answer: api.PartStatTentative})
	items, cals = e.outbox(t)
	if len(items) != 1 || strings.Contains(cals[0], "SCHEDULE-") || !strings.Contains(cals[0], "PARTSTAT=TENTATIVE") {
		t.Errorf("after changing the answer: %+v, %q", items, cals)
	}
	e.pass(t)
	if copyOf := e.serverCopy(t, "launch@example.com"); strings.Count(copyOf, "SCHEDULE-AGENT=CLIENT") != 1 {
		t.Errorf("the server's copy:\n%s", copyOf)
	}
}

// TestRespondLeavesGoogleItsCopies: Google tells the organizer about a
// copy a client creates; nothing is mailed and the copy is the server's to
// schedule.
func TestRespondLeavesGoogleItsCopies(t *testing.T) {
	e := newInviteEnv(t)
	e.asKind(t, api.AccountKindGmail)
	id := e.mail(t, request("REQUEST", 1, userLine))
	e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	if items, _ := e.outbox(t); len(items) != 0 {
		t.Errorf("mailed a reply Google sends: %+v", items)
	}
	e.pass(t)
	if copyOf := e.serverCopy(t, "launch@example.com"); strings.Contains(copyOf, "SCHEDULE-AGENT") {
		t.Errorf("the server's copy:\n%s", copyOf)
	}
}

// TestRespondThroughICloudsOwnCopy: a copy iCloud's scheduling put in the
// calendar is answered by its put alone.
func TestRespondThroughICloudsOwnCopy(t *testing.T) {
	e := newInviteEnv(t)
	e.asKind(t, api.AccountKindICloud)
	e.dav.Put(e.work+"launch.ics", []byte(strings.Replace(request("REQUEST", 1, userLine), "METHOD:REQUEST\r\n", "", 1)))
	e.pass(t)
	id := e.mail(t, request("REQUEST", 1, userLine))
	e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	if items, _ := e.outbox(t); len(items) != 0 {
		t.Errorf("mailed a reply iCloud sends: %+v", items)
	}
	e.pass(t)
	if copyOf := e.serverCopy(t, "launch@example.com"); strings.Contains(copyOf, "SCHEDULE-AGENT") ||
		!strings.Contains(copyOf, "PARTSTAT=ACCEPTED") {
		t.Errorf("the server's copy:\n%s", copyOf)
	}
}

// TestRespondTwiceAnswersOnce: a second Accept, as from a double click,
// finds the copy the first created and changes nothing: one reply. A note
// is extra content; a different answer supersedes the queued replies.
func TestRespondTwiceAnswersOnce(t *testing.T) {
	e := newInviteEnv(t)
	e.asKind(t, api.AccountKindICloud)
	id := e.mail(t, request("REQUEST", 1, userLine))
	first := e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	again := e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted})
	if again.ID != first.ID || again.Answer == nil || *again.Answer != api.PartStatAccepted {
		t.Errorf("again = %+v, first %+v", again, first)
	}
	if items, _ := e.outbox(t); len(items) != 1 {
		t.Fatalf("replies = %d, want 1", len(items))
	}
	e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatAccepted, Comment: ptr("See you there")})
	if items, cals := e.outbox(t); len(items) != 2 || !strings.Contains(cals[1], "See you there") {
		t.Fatalf("replies after adding a note = %d %q", len(items), cals)
	}
	e.respond(t, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatTentative})
	if items, cals := e.outbox(t); len(items) != 1 || !strings.Contains(cals[0], "PARTSTAT=TENTATIVE") {
		t.Errorf("replies after changing the answer = %d %q", len(items), cals)
	}
}
