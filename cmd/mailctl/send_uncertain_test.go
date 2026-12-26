package main

import (
	"strconv"
	"time"

	"github.com/frostyard/frostmail/api"
	"strings"
	"testing"
)

func TestSendWaitReportsUnknownDelivery(t *testing.T) {
	e := newSendEnv(t, 0)
	e.smtp.LoseNextDataReply(nil)
	out, err := runWithStdin(t, "Hello", "--socket", e.srv.Socket, "send", "--to", "bob@x.test", "--wait")
	if err == nil || !strings.Contains(err.Error(), "may have been sent") || strings.Contains(err.Error(), "not sent") {
		t.Fatalf("send = %v\n%s, want a warning without claiming non-delivery", err, out)
	}
}

func TestSendWaitTimeoutWhileSMTPHoldsCompletedData(t *testing.T) {
	e := newSendEnv(t, 0)
	release := e.smtp.Hold()
	t.Cleanup(func() { release(false) })
	out, err := runWithStdin(t, "Hello", "--socket", e.srv.Socket, "send", "--to", "bob@x.test", "--wait", "--timeout", "2s")
	if err == nil || !strings.Contains(err.Error(), "not confirmed") || strings.Contains(err.Error(), "not sent") {
		t.Errorf("send = %v\n%s, want unknown delivery after timeout", err, out)
	}
	e.smtp.WaitHeld(t, 1, time.Second)
	rows, err := e.c.Outbox().List(t.Context(), &api.OutboxListParams{})
	if err != nil || len(rows) != 1 || rows[0].State != api.OutboxStateSending {
		t.Fatalf("outbox = %+v, %v, want one pending SMTP reply", rows, err)
	}
	release(true)
	e.waitOutbox(t, rows[0].ID, api.OutboxStateSent)
}

func TestMailctlReportsAndDismissesUnconfirmedSubmission(t *testing.T) {
	e := newSendEnv(t, 0)
	e.smtp.LoseNextDataReply(nil)
	_, err := runWithStdin(t, "Hello", "--socket", e.srv.Socket, "send", "--to", "bob@x.test", "--wait")
	if err == nil || !strings.Contains(err.Error(), "may have been sent") {
		t.Fatalf("send = %v, want an unconfirmed outcome", err)
	}
	out, err := runWithStdin(t, "", "--socket", e.srv.Socket, "activity")
	if err != nil || !strings.Contains(out, "message may have been sent") || strings.Contains(out, "send failed") {
		t.Errorf("activity = %q, %v, want a delivery warning instead of a failure", out, err)
	}
	rows, err := e.c.Outbox().List(t.Context(), &api.OutboxListParams{})
	if err != nil || len(rows) != 1 || rows[0].DraftID == nil {
		t.Fatalf("outbox = %+v, %v", rows, err)
	}
	id, draftID := rows[0].ID, *rows[0].DraftID
	out, err = runWithStdin(t, "", "--socket", e.srv.Socket, "outbox", "dismiss", strconv.FormatInt(id, 10))
	if err != nil || !strings.Contains(out, "dismissed delivery warning") {
		t.Fatalf("dismiss = %q, %v", out, err)
	}
	if rows, err = e.c.Outbox().List(t.Context(), &api.OutboxListParams{}); err != nil || len(rows) != 0 {
		t.Errorf("outbox after dismissal = %+v, %v; want empty", rows, err)
	}
	if _, err := e.c.Draft().Get(t.Context(), &api.DraftGetParams{ID: draftID}); err != nil {
		t.Errorf("draft not kept: %v", err)
	}
	if n := len(e.smtp.Messages()); n != 1 {
		t.Errorf("SMTP accepted %d messages, want one", n)
	}
}
