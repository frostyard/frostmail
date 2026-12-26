package mailsync_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
)

func newUncertainHarness(t *testing.T, kind api.AccountKind) *sendHarness {
	t.Helper()
	if kind == api.AccountKindMicrosoft {
		return newMicrosoftHarness(t)
	}
	return newSendHarnessKind(t, 0, imapxtest.StartMemFull(t), kind)
}

func TestLostDataReplyWithProviderSentCopy(t *testing.T) {
	for _, tc := range []struct {
		kind    api.AccountKind
		rewrite bool
	}{
		{api.AccountKindGmail, false},
		{api.AccountKindMicrosoft, true},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			h := newUncertainHarness(t, tc.kind)
			h.smtp.LoseNextDataReply(func(m smtpxtest.Message) {
				raw := m.Data
				if tc.rewrite {
					id := copyHeaderValues(raw, "Message-ID")[0]
					raw = bytes.Replace(raw, []byte("Message-ID: "+id+"\r\n"),
						[]byte("Message-ID: <provider@x.test>\r\nX-Microsoft-Original-Message-ID: "+id+"\r\n"), 1)
				}
				if _, err := h.mem.User.Append("Sent", bytes.NewReader(raw), &imap.AppendOptions{}); err != nil {
					t.Errorf("file the provider's copy: %v", err)
				}
			})
			d := h.draft("Only once", []api.Address{bob}, nil, nil)
			item, err := h.c.Draft().Send(t.Context(), &api.DraftSendParams{ID: d.ID})
			if err != nil {
				t.Fatal(err)
			}
			h.waitOutbox(item.ID, api.OutboxStateSent)
			if n := len(h.smtp.Messages()); n != 1 {
				t.Errorf("SMTP accepted %d messages, want 1", n)
			}
			if n := len(h.serverMessages("Sent")); n != 1 {
				t.Errorf("Sent holds %d messages, want 1", n)
			}
			if states := h.outboxStates(item.ID); !slices.Equal(states, []api.OutboxState{"queued", "sending", "sent"}) {
				t.Errorf("outbox states = %v, want queued, sending, sent", states)
			}
		})
	}
}

func TestLostDataReplyWithoutProofWaitsForUser(t *testing.T) {
	for _, kind := range []api.AccountKind{api.AccountKindIMAP, api.AccountKindMicrosoft} {
		t.Run(string(kind), func(t *testing.T) {
			h := newUncertainHarness(t, kind)
			var afterAccept func(smtpxtest.Message)
			if kind == api.AccountKindMicrosoft {
				// IMAP HEADER search is a substring search. This is not the
				// provider's copy even though its header contains our ID.
				afterAccept = func(m smtpxtest.Message) {
					id := copyHeaderValues(m.Data, "Message-ID")[0]
					raw := "Message-ID: <other@x.test>\r\nX-Microsoft-Original-Message-ID: <other@x.test> " + id + "\r\n\r\nOther\r\n"
					if _, err := h.mem.User.Append("Sent", strings.NewReader(raw), &imap.AppendOptions{}); err != nil {
						t.Errorf("file the unrelated copy: %v", err)
					}
				}
			}
			h.smtp.LoseNextDataReply(afterAccept)
			d := h.draft("Unconfirmed", []api.Address{bob}, nil, nil)
			item, err := h.c.Draft().Send(t.Context(), &api.DraftSendParams{ID: d.ID})
			if err != nil {
				t.Fatal(err)
			}
			h.checkUnconfirmed(item.ID, d.ID, 1)
			if err := h.c.Outbox().Retry(t.Context(), &api.OutboxRetryParams{ID: item.ID}); err != nil {
				t.Fatal(err)
			}
			h.waitOutbox(item.ID, api.OutboxStateSent)
			if n := len(h.smtp.Messages()); n != 2 {
				t.Errorf("SMTP accepted %d messages after explicit Retry, want 2", n)
			}
		})
	}
}

func TestLostDataReplyWhenSentCannotBeChecked(t *testing.T) {
	h := newMicrosoftHarness(t)
	h.smtp.LoseNextDataReply(func(smtpxtest.Message) {
		// Leave the running actor alone, but refuse new IMAP logins
		// during the lookup on the submission's lost reply.
		h.mem.Unavailable.Store(100)
	})
	d := h.draft("Unavailable Sent", []api.Address{bob}, nil, nil)
	item, err := h.c.Draft().Send(t.Context(), &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.checkUnconfirmed(item.ID, d.ID, 1)
}

func (h *sendHarness) checkUnconfirmed(id, draftID int64, accepted int) {
	h.t.Helper()
	h.waitFor(10*time.Second, "outbox outcome", func(_ api.EventEnvelope, ev api.Event) bool {
		o, ok := ev.(api.OutboxChanged)
		return ok && o.ID == id && (o.State == api.OutboxStateFailed || o.State == api.OutboxStateSent)
	})
	if states := h.outboxStates(id); !slices.Equal(states, []api.OutboxState{"queued", "sending", "failed"}) {
		h.t.Fatalf("outbox states = %v, want queued, sending, failed", states)
	}
	if n := len(h.smtp.Messages()); n != accepted {
		h.t.Errorf("SMTP accepted %d messages, want %d before explicit Retry", n, accepted)
	}
	list, err := h.c.Outbox().List(h.t.Context(), &api.OutboxListParams{})
	if err != nil || len(list) != 1 || list[0].DeliveryUnknown == nil || !*list[0].DeliveryUnknown ||
		list[0].Error == nil || !strings.Contains(*list[0].Error, "may have been sent") {
		h.t.Fatalf("outbox does not warn of possible delivery: %+v, %v", list, err)
	}
	if _, err := h.c.Draft().Get(h.t.Context(), &api.DraftGetParams{ID: draftID}); err != nil {
		h.t.Errorf("draft was not kept: %v", err)
	}
}
