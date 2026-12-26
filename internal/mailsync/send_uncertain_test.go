package mailsync_test

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-smtp"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/itip"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
	"github.com/frostyard/frostmail/internal/store"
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

func (h *sendHarness) sendDraft(d api.Draft) *api.OutboxItem {
	h.t.Helper()
	item, err := h.c.Draft().Send(h.t.Context(), &api.DraftSendParams{ID: d.ID})
	if err != nil {
		h.t.Fatal(err)
	}
	return item
}

func (h *sendHarness) fileSent(raw []byte) {
	h.t.Helper()
	if _, err := h.mem.User.Append("Sent", bytes.NewReader(raw), &imap.AppendOptions{}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *sendHarness) retry(id int64) {
	h.t.Helper()
	if err := h.c.Outbox().Retry(h.t.Context(), &api.OutboxRetryParams{ID: id}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *sendHarness) edit(d api.Draft) api.DraftContent {
	h.t.Helper()
	content := d.Content
	content.To = []api.Address{carol}
	content.Subject = "New message"
	content.HTML = "<p>New text</p>"
	if _, err := h.c.Draft().Update(h.t.Context(), &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
		h.t.Fatal(err)
	}
	return content
}

func TestEditedSendDoesNotMatchOldSentCopy(t *testing.T) {
	h := newUncertainHarness(t, api.AccountKindGmail)
	ctx := t.Context()
	h.smtp.LoseNextDataReply(nil)
	d := h.draft("Original message", []api.Address{bob}, nil, nil)
	old := h.sendDraft(d)
	h.checkUnconfirmed(old.ID, d.ID, 1)
	if _, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID}); !isCode(err, api.CodeConflict) {
		t.Fatalf("sending the unchanged unconfirmed draft = %v; want conflict directing the user to Outbox", err)
	}
	h.fileSent(h.smtp.Messages()[0].Data)
	want := h.edit(d)
	release := h.smtp.Hold()
	t.Cleanup(func() { release(false) })
	fresh := h.sendDraft(d)
	h.smtp.WaitHeld(t, 1, 10*time.Second)
	if err := h.c.Outbox().Dismiss(ctx, &api.OutboxDismissParams{ID: fresh.ID}); !isCode(err, api.CodeConflict) {
		t.Fatalf("dismissing an in-flight submission = %v; want conflict", err)
	}
	// Cut the second connection before the server accepts the edited mail.
	if err := h.c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: h.acct, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	release(false)
	h.waitTerminal(fresh.ID)
	rows, err := h.c.Outbox().List(ctx, &api.OutboxListParams{})
	if err != nil || len(rows) != 2 || rows[0].ID != old.ID || rows[0].DraftID != nil || rows[0].DeliveryUnknown == nil ||
		rows[1].ID != fresh.ID || rows[1].DeliveryUnknown == nil || !*rows[1].DeliveryUnknown {
		t.Fatalf("outbox = %+v, %v; want both warnings, with the draft on the new one", rows, err)
	}
	draft, err := h.c.Draft().Get(ctx, &api.DraftGetParams{ID: d.ID})
	if err != nil || draft.Content.HTML != want.HTML || !slices.Equal(draft.Content.To, want.To) {
		t.Fatalf("edited draft = %+v, %v", draft, err)
	}
	if got := h.smtp.Messages(); len(got) != 1 || !slices.Equal(got[0].To, []string{bob.Address}) {
		t.Errorf("SMTP accepted %+v, want only the original delivery", got)
	}
}

func TestRetryFindsLateSentCopyAndKeepsNewerDraft(t *testing.T) {
	for _, mode := range []string{"versioned", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			h := newUncertainHarness(t, api.AccountKindGmail)
			h.smtp.LoseNextDataReply(nil)
			d := h.draft("Late copy", []api.Address{bob}, nil, nil)
			item := h.sendDraft(d)
			h.checkUnconfirmed(item.ID, d.ID, 1)
			if mode == "legacy" {
				// Simulate a row queued before draft versions were recorded.
				if err := h.srv.DB.Tx(t.Context(), func(tx *store.Tx) error {
					_, err := tx.ExecContext(t.Context(), `UPDATE outbox SET draft_version = NULL WHERE id = ?`, item.ID)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			h.fileSent(h.smtp.Messages()[0].Data)
			want := h.edit(d)
			h.retry(item.ID)
			h.waitOutbox(item.ID, api.OutboxStateSent)
			if n := len(h.smtp.Messages()); n != 1 {
				t.Errorf("SMTP accepted %d messages, want one (Sent copy arrived before retry)", n)
			}
			draft, err := h.c.Draft().Get(t.Context(), &api.DraftGetParams{ID: d.ID})
			if err != nil || draft.Content.HTML != want.HTML {
				t.Fatalf("newer draft = %+v, %v", draft, err)
			}
			// It is a usable draft again, not pinned to the sent outbox row.
			h.sendDraft(*draft)
		})
	}
}

func (h *sendHarness) waitTerminal(id int64) {
	h.t.Helper()
	h.waitFor(10*time.Second, "outbox outcome", func(_ api.EventEnvelope, ev api.Event) bool {
		o, ok := ev.(api.OutboxChanged)
		return ok && o.ID == id && !o.Deleted && (o.State == api.OutboxStateFailed || o.State == api.OutboxStateSent)
	})
}

func TestRetryRefusalKeepsDeliveryWarning(t *testing.T) {
	for _, code := range []int{451, 550} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			h := newSendHarness(t, 0)
			h.smtp.LoseNextDataReply(nil)
			d := h.draft("Retry refusal", []api.Address{bob}, nil, nil)
			item := h.sendDraft(d)
			h.checkUnconfirmed(item.ID, d.ID, 1)
			h.smtp.RefuseNextData(&smtp.SMTPError{Code: code, Message: "refused after DATA"})
			h.retry(item.ID)
			h.waitTerminal(item.ID)
			rows, err := h.c.Outbox().List(t.Context(), &api.OutboxListParams{})
			if err != nil || len(rows) != 1 || rows[0].State != api.OutboxStateFailed || rows[0].DeliveryUnknown == nil || !*rows[0].DeliveryUnknown {
				t.Fatalf("outbox after refusal = %+v, %v; want the original delivery warning", rows, err)
			}
			if n := len(h.smtp.Messages()); n != 1 {
				t.Errorf("SMTP accepted %d messages, want one", n)
			}
		})
	}
}

func TestMaildRestartRecoversInterruptedSubmission(t *testing.T) {
	ctx := t.Context()
	data := t.TempDir()
	h := newSendHarnessIn(t, 0, imapxtest.StartMemFull(t), api.AccountKindGmail, data)
	release := h.smtp.Hold()
	t.Cleanup(func() { release(false) })
	d := h.draft("Interrupted by shutdown", []api.Address{bob}, nil, nil)
	item := h.sendDraft(d)
	h.smtp.WaitHeld(t, 1, 10*time.Second)
	row, err := h.srv.DB.GetOutbox(ctx, item.ID)
	if err != nil || row.State != "sending" {
		t.Fatalf("before restart = %+v, %v; want a durable sending claim", row, err)
	}
	h.srv.Stop()
	// The provider could accept the message after maild disconnected.
	release(true)
	accepted := h.smtp.WaitMessages(t, 1, 10*time.Second)
	h.fileSent(accepted[0].Data)
	srv := rpctest.StartWith(t, rpctest.Options{Sync: &testConfig, DataDir: data})
	c := srv.Dial(t)
	// Replay durable changes from before dial: recovery can complete immediately.
	if _, err := c.Events().Subscribe(ctx, &api.EventsSubscribeParams{SinceSeq: new(int64)}); err != nil {
		t.Fatal(err)
	}
	restarted := &sendHarness{harness: &harness{t: t, srv: srv, c: c, acct: h.acct}, mem: h.mem, smtp: h.smtp}
	restarted.waitFor(5*time.Second, "recovered outbox", func(_ api.EventEnvelope, ev api.Event) bool {
		o, ok := ev.(api.OutboxChanged)
		return ok && o.ID == item.ID && o.State == api.OutboxStateSent
	})
	if n := len(h.smtp.Messages()); n != 1 {
		t.Errorf("SMTP accepted %d messages after restart, want one", n)
	}
	if _, err := c.Draft().Get(ctx, &api.DraftGetParams{ID: d.ID}); !isCode(err, api.CodeNotFound) {
		t.Errorf("draft of confirmed send = %v; want notFound", err)
	}
}

func newListSendHarness(t *testing.T) (*sendHarness, int64) {
	t.Helper()
	raw := "From: List <list@x.test>\r\nTo: ann@x.test\r\nSubject: Newsletter\r\n" +
		"Message-ID: <source@x.test>\r\nList-Id: <list.x.test>\r\nList-Unsubscribe: <mailto:leave@x.test>\r\n\r\nNews.\r\n"
	return newMessageSendHarness(t, raw)
}

func newMessageSendHarness(t *testing.T, raw string) (*sendHarness, int64) {
	t.Helper()
	mem := imapxtest.StartMemFull(t)
	if _, err := mem.User.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	h := newSendHarnessKind(t, 0, mem, api.AccountKindGmail)
	inbox := h.inbox()
	v, err := h.c.View().Open(t.Context(), &api.ViewOpenParams{Query: api.ViewQuery{MailboxID: &inbox.ID}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.c.View().Close(t.Context(), &api.ViewCloseParams{ID: v.ID})
	rows, err := h.c.View().Range(t.Context(), &api.ViewRangeParams{ID: v.ID, Start: 0, End: v.Count})
	if err != nil || len(rows) != 1 {
		t.Fatalf("inbox = %+v, %v", rows, err)
	}
	return h, rows[0].ID
}

func TestLostRedirectReplyFindsResentMessageID(t *testing.T) {
	h, sourceID := newListSendHarness(t)
	h.smtp.LoseNextDataReply(func(m smtpxtest.Message) {
		if _, err := h.mem.User.Append("Sent", bytes.NewReader(m.Data), &imap.AppendOptions{}); err != nil {
			t.Error(err)
		}
	})
	item, err := h.c.Message().Redirect(t.Context(), &api.MessageRedirectParams{ID: sourceID, To: []api.Address{bob}})
	if err != nil {
		t.Fatal(err)
	}
	h.waitTerminal(item.ID)
	if states := h.outboxStates(item.ID); !slices.Equal(states, []api.OutboxState{"queued", "sending", "sent"}) {
		t.Errorf("redirect states = %v, want queued, sending, sent based on Resent-Message-ID", states)
	}
	msgs := h.smtp.Messages()
	if len(msgs) != 1 || !slices.Equal(copyHeaderValues(msgs[0].Data, "Message-ID"), []string{"<source@x.test>"}) ||
		len(copyHeaderValues(msgs[0].Data, "Resent-Message-ID")) != 1 {
		t.Errorf("SMTP didn't receive exactly one redirect preserving the original ID: %+v", msgs)
	}
}

func TestDismissUnconfirmedMessagesWithoutDraft(t *testing.T) {
	for _, method := range []string{"redirect", "unsubscribe"} {
		t.Run(method, func(t *testing.T) {
			h, sourceID := newListSendHarness(t)
			ctx := t.Context()
			h.smtp.LoseNextDataReply(nil)
			var id int64
			if method == "redirect" {
				item, err := h.c.Message().Redirect(ctx, &api.MessageRedirectParams{ID: sourceID, To: []api.Address{bob}})
				if err != nil {
					t.Fatal(err)
				}
				id = item.ID
			} else {
				if _, err := h.c.Message().Unsubscribe(ctx, &api.MessageUnsubscribeParams{ID: sourceID, Method: "mail"}); err != nil {
					t.Fatal(err)
				}
				out, err := h.c.Outbox().List(ctx, &api.OutboxListParams{})
				if err != nil || len(out) != 1 {
					t.Fatalf("outbox = %+v, %v", out, err)
				}
				id = out[0].ID
			}
			h.waitOutbox(id, api.OutboxStateFailed)
			rows, err := h.c.Outbox().List(ctx, &api.OutboxListParams{})
			if err != nil || len(rows) != 1 || rows[0].DraftID != nil || rows[0].DeliveryUnknown == nil || !*rows[0].DeliveryUnknown {
				t.Fatalf("outbox = %+v, %v; want a draftless warning", rows, err)
			}
			wantState := api.OutboxStateFailed
			if method == "unsubscribe" {
				// A retry that is still queued has not sent anything. Without
				// a writable actor it stays queued until the user dismisses it.
				if _, err := h.c.Account().Update(ctx, &api.AccountUpdateParams{ID: h.acct, ReadOnly: new(true)}); err != nil {
					t.Fatal(err)
				}
				h.retry(id)
				if _, err := h.c.Outbox().Cancel(ctx, &api.OutboxCancelParams{ID: id}); !isCode(err, api.CodeConflict) {
					t.Fatalf("cancel of queued unconfirmed retry = %v, want conflict", err)
				}
				wantState = api.OutboxStateQueued
			}
			if err := h.c.Outbox().Dismiss(ctx, &api.OutboxDismissParams{ID: id}); err != nil {
				t.Fatal(err)
			}
			h.waitFor(5*time.Second, "dismissal event", func(_ api.EventEnvelope, ev api.Event) bool {
				o, ok := ev.(api.OutboxChanged)
				return ok && o.ID == id && o.State == wantState && o.Deleted
			})
			if rows, err = h.c.Outbox().List(ctx, &api.OutboxListParams{}); err != nil || len(rows) != 0 {
				t.Errorf("outbox after dismissal = %+v, %v; want empty", rows, err)
			}
			if n := len(h.smtp.Messages()); n != 1 || len(h.serverMessages("Sent")) != 0 {
				t.Errorf("dismissal submitted another message or filed a Sent copy (SMTP accepted %d)", n)
			}
		})
	}
}

func newInvitationSendHarness(t *testing.T) (*sendHarness, int64) {
	t.Helper()
	raw := "From: Bob <bob@x.test>\r\nTo: ann@x.test\r\nSubject: Invitation\r\n" +
		"Message-ID: <invite@x.test>\r\nMIME-Version: 1.0\r\nContent-Type: text/calendar; method=REQUEST\r\n\r\n" +
		strings.Join([]string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Frostmail//Test//EN", "METHOD:REQUEST",
			"BEGIN:VEVENT", "UID:review@x.test", "DTSTAMP:20261226T120000Z", "DTSTART:20270102T130000Z",
			"DTEND:20270102T140000Z", "SUMMARY:Review", "ORGANIZER:mailto:bob@x.test",
			"ATTENDEE;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:ann@x.test", "END:VEVENT", "END:VCALENDAR", ""}, "\r\n")
	return newMessageSendHarness(t, raw)
}

func TestDismissUnconfirmedInvitationAnswer(t *testing.T) {
	h, id := newInvitationSendHarness(t)
	ctx := t.Context()
	h.smtp.LoseNextDataReply(nil)
	if _, err := h.c.Calendar().Respond(ctx, &api.CalendarRespondParams{MessageID: &id, Answer: api.PartStatDeclined}); err != nil {
		t.Fatal(err)
	}
	rows, err := h.c.Outbox().List(ctx, &api.OutboxListParams{})
	if err != nil || len(rows) != 1 {
		t.Fatalf("outbox = %+v, %v; want one invitation reply", rows, err)
	}
	replyID := rows[0].ID
	h.waitOutbox(replyID, api.OutboxStateFailed)
	rows, err = h.c.Outbox().List(ctx, &api.OutboxListParams{})
	if err != nil || len(rows) != 1 || rows[0].DraftID != nil || rows[0].DeliveryUnknown == nil || !*rows[0].DeliveryUnknown {
		t.Fatalf("outbox = %+v, %v; want a draftless warning", rows, err)
	}
	if err := h.c.Outbox().Dismiss(ctx, &api.OutboxDismissParams{ID: replyID}); err != nil {
		t.Fatal(err)
	}
	if rows, err = h.c.Outbox().List(ctx, &api.OutboxListParams{}); err != nil || len(rows) != 0 {
		t.Errorf("outbox after dismissal = %+v, %v; want empty", rows, err)
	}
	msgs := h.smtp.Messages()
	if len(msgs) != 1 || !slices.Equal(msgs[0].To, []string{bob.Address}) || len(h.serverMessages("Sent")) != 0 {
		t.Fatalf("want one invitation reply and no Sent copy; SMTP accepted %+v", msgs)
	}
	cal, err := itip.FromMessage(msgs[0].Data)
	if err != nil || !bytes.Contains(cal, []byte("METHOD:REPLY")) || !bytes.Contains(cal, []byte("PARTSTAT=DECLINED")) {
		t.Errorf("SMTP sent an invalid invitation reply: %s, %v", cal, err)
	}
}
