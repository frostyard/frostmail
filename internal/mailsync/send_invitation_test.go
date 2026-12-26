package mailsync_test

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/emersion/go-smtp"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/itip"
)

func (h *sendHarness) respondToInvitation(id int64, answer api.PartStat) int64 {
	h.t.Helper()
	if _, err := h.c.Calendar().Respond(h.t.Context(), &api.CalendarRespondParams{MessageID: &id, Answer: answer}); err != nil {
		h.t.Fatal(err)
	}
	var replyID int64
	h.waitFor(10*time.Second, "invitation reply queued", func(_ api.EventEnvelope, ev api.Event) bool {
		o, ok := ev.(api.OutboxChanged)
		if ok && o.State == api.OutboxStateQueued && !o.Deleted {
			replyID = o.ID
			return true
		}
		return false
	})
	return replyID
}

func TestSupersededInvitationAnswerCannotBeRetried(t *testing.T) {
	h, messageID := newInvitationSendHarness(t)
	h.smtp.RefuseRecipients(&smtp.SMTPError{Code: 550, Message: "recipient refused"})
	accept := h.respondToInvitation(messageID, api.PartStatAccepted)
	h.waitOutbox(accept, api.OutboxStateFailed)
	decline := h.respondToInvitation(messageID, api.PartStatDeclined)
	h.waitOutbox(decline, api.OutboxStateSent)
	if err := h.c.Outbox().Retry(t.Context(), &api.OutboxRetryParams{ID: accept}); err == nil {
		h.waitOutbox(accept, api.OutboxStateSent)
		t.Error("retry sent the superseded Accept")
	} else if !isCode(err, api.CodeNotFound) && !isCode(err, api.CodeConflict) {
		t.Errorf("retry = %v; want the obsolete answer rejected", err)
	}
	msgs := h.smtp.Messages()
	if len(msgs) != 1 || !slices.Equal(msgs[0].To, []string{bob.Address}) {
		t.Fatalf("SMTP accepted %d messages; want just the Decline to the organizer", len(msgs))
	}
	cal, err := itip.FromMessage(msgs[0].Data)
	if err != nil || !bytes.Contains(cal, []byte("PARTSTAT=DECLINED")) {
		t.Errorf("organizer got %s, %v; want Decline", cal, err)
	}
}

func TestSupersededInvitationAnswerIsNotAutomaticallyRetried(t *testing.T) {
	h, messageID := newInvitationSendHarness(t)
	release := h.smtp.Hold()
	t.Cleanup(func() { release(false) })
	accept := h.respondToInvitation(messageID, api.PartStatAccepted)
	h.smtp.WaitHeld(t, 1, 10*time.Second)
	decline := h.respondToInvitation(messageID, api.PartStatDeclined)
	release(false) // temporary refusal after the newer answer was queued
	h.waitOutbox(decline, api.OutboxStateSent)
	items, err := h.c.Outbox().List(t.Context(), &api.OutboxListParams{})
	if err != nil || len(items) != 0 {
		t.Errorf("outbox = %+v, %v; the stale Accept should not be queued for retry", items, err)
	}
	var retired bool
	for _, env := range h.events {
		ev, err := api.DecodeEvent(env.Event, env.Data)
		if o, ok := ev.(api.OutboxChanged); err == nil && ok && o.ID == accept && o.Deleted {
			retired = true
		}
	}
	if !retired {
		t.Error("no outbox deletion event for the superseded Accept")
	}
	if msgs := h.smtp.Messages(); len(msgs) != 1 {
		t.Errorf("SMTP accepted %d messages; want just the Decline", len(msgs))
	}
}
