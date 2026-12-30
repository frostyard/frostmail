package mailsync_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net"
	"net/mail"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-smtp"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
	"github.com/frostyard/frostmail/internal/store"
)

// sendHarness is maild with sync on, an IMAP server with UIDPLUS, and an
// SMTP server, for one account ann@x.test.
type sendHarness struct {
	*harness
	mem  *imapxtest.Mem
	smtp *smtpxtest.Server
}

func newSendHarness(t *testing.T, undo time.Duration) *sendHarness {
	t.Helper()
	return newSendHarnessMem(t, undo, imapxtest.StartMemFull(t))
}

// newSendHarnessMem is newSendHarness on mem, for a server without UIDPLUS or
// with a held APPEND.
func newSendHarnessMem(t *testing.T, undo time.Duration, mem *imapxtest.Mem) *sendHarness {
	t.Helper()
	return newSendHarnessKind(t, undo, mem, api.AccountKindIMAP)
}

func newSendHarnessKind(t *testing.T, undo time.Duration, mem *imapxtest.Mem, kind api.AccountKind) *sendHarness {
	t.Helper()
	return newSendHarnessIn(t, undo, mem, kind, "")
}

func newSendHarnessIn(t *testing.T, undo time.Duration, mem *imapxtest.Mem, kind api.AccountKind, data string) *sendHarness {
	t.Helper()
	sm := smtpxtest.Start(t, imapxtest.Password)
	cfg := testConfig
	cfg.DraftQuiet = 20 * time.Millisecond
	cfg.SendRetry = 50 * time.Millisecond
	var log *slog.Logger
	if os.Getenv("FROSTMAIL_TEST_LOG") != "" {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	srv := rpctest.StartWith(t, rpctest.Options{Sync: &cfg, UndoDelay: undo, Log: log, DataDir: data})
	c := srv.Dial(t)
	ctx := t.Context()
	if _, err := c.Events().Subscribe(ctx, nil); err != nil {
		t.Fatal(err)
	}
	o := mem.DialOptions()
	a, err := c.Account().Create(ctx, &api.AccountCreateParams{
		Kind: kind, Email: "ann@x.test", DisplayName: "Ann Example", Auth: api.AuthKindPassword,
		IMAP: &api.ServerConfig{Host: o.Host, Port: int64(o.Port), TLS: o.TLS, Username: o.Username},
		SMTP: sm.Config(imapxtest.Username),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: a.ID, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	h := &sendHarness{harness: &harness{t: t, srv: srv, c: c, acct: a.ID}, mem: mem, smtp: sm}
	h.waitPhase(api.SyncPhaseIdle)
	return h
}

var (
	bob   = api.Address{Name: "Bob", Address: "bob@x.test"}
	carol = api.Address{Name: "", Address: "carol@x.test"}
	dan   = api.Address{Name: "Dan", Address: "dan@x.test"}
)

// draft creates a new draft and fills it.
func (h *sendHarness) draft(subject string, to, cc, bcc []api.Address) api.Draft {
	h.t.Helper()
	ctx := h.t.Context()
	d, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &h.acct})
	if err != nil {
		h.t.Fatal(err)
	}
	content := d.Content
	content.To, content.Cc, content.Bcc = to, cc, bcc
	content.Subject = subject
	content.HTML = "<p>Hello <b>there</b></p>"
	up, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content})
	if err != nil {
		h.t.Fatal(err)
	}
	return *up
}

// waitOutbox waits for an outbox.changed event of one message in a state.
func (h *sendHarness) waitOutbox(id int64, state api.OutboxState) {
	h.t.Helper()
	h.waitFor(10*time.Second, "outbox "+string(state), func(_ api.EventEnvelope, ev api.Event) bool {
		o, ok := ev.(api.OutboxChanged)
		return ok && o.ID == id && o.State == state && !o.Deleted
	})
}

// outboxStates lists the states announced for one message so far.
func (h *sendHarness) outboxStates(id int64) []api.OutboxState {
	var out []api.OutboxState
	for _, env := range h.events {
		ev, err := api.DecodeEvent(env.Event, env.Data)
		if o, ok := ev.(api.OutboxChanged); err == nil && ok && o.ID == id {
			out = append(out, o.State)
		}
	}
	return out
}

// serverMessages returns the raw messages in a mailbox on the IMAP server.
func (h *sendHarness) serverMessages(mailbox string) [][]byte {
	h.t.Helper()
	ctx := h.t.Context()
	s, err := imapx.Open(ctx, h.mem.DialOptions())
	if err != nil {
		h.t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Select(ctx, mailbox); err != nil {
		h.t.Fatal(err)
	}
	uids, err := s.UIDs(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	var out [][]byte
	for _, u := range uids {
		raw, err := s.FetchRaw(ctx, u)
		if errors.Is(err, imapx.ErrNoMessage) {
			continue // expunged while we read (a replaced draft copy)
		}
		if err != nil {
			h.t.Fatal(err)
		}
		out = append(out, raw)
	}
	return out
}

// waitServer checks a mailbox on the IMAP server after every event until
// ok accepts its messages.
func (h *sendHarness) waitServer(mailbox, what string, ok func([][]byte) bool) {
	h.t.Helper()
	if ok(h.serverMessages(mailbox)) {
		return
	}
	h.waitFor(10*time.Second, what, func(api.EventEnvelope, api.Event) bool {
		return ok(h.serverMessages(mailbox))
	})
}

// TestOutboxHandoffsAreSynced: the commits a power loss must not undo (the
// queue row, the claim before SMTP and the server's acceptance) run on the
// synchronous=FULL connection. A trigger records each transition's mode as
// SQLite sees it, so a step moved back to DB.Tx fails here. Marking the row
// sent needs no sync and shows that the ordinary mode is told apart.
func TestOutboxHandoffsAreSynced(t *testing.T) {
	h := newSendHarness(t, time.Millisecond)
	ctx := t.Context()
	err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TABLE test_modes (step TEXT NOT NULL, mode INTEGER NOT NULL);
			CREATE TRIGGER test_insert AFTER INSERT ON outbox BEGIN
				INSERT INTO test_modes SELECT NEW.state, synchronous FROM pragma_synchronous; END;
			CREATE TRIGGER test_update AFTER UPDATE OF state, send_at ON outbox BEGIN
				INSERT INTO test_modes SELECT OLD.state || '>' || NEW.state, synchronous FROM pragma_synchronous; END;
			CREATE TRIGGER test_delete AFTER DELETE ON outbox BEGIN
				INSERT INTO test_modes SELECT OLD.state || '>cancelled', synchronous FROM pragma_synchronous; END`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Send Later keeps the row queued until the test moves its time.
	dr := h.draft("Synced", []api.Address{bob}, nil, nil)
	later := time.Now().Add(time.Hour)
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: dr.ID, SendAt: &later})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.c.Outbox().Cancel(ctx, &api.OutboxCancelParams{ID: item.ID}); err != nil {
		t.Fatal(err)
	}
	if item, err = h.c.Draft().Send(ctx, &api.DraftSendParams{ID: dr.ID, SendAt: &later}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.c.Outbox().Reschedule(ctx, &api.OutboxRescheduleParams{ID: item.ID, SendAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)

	var got []string
	err = h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT step || ' ' || mode FROM test_modes ORDER BY rowid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return err
			}
			got = append(got, s)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	// PRAGMA synchronous: 1 is NORMAL, 2 is FULL.
	want := []string{"queued 2", "queued>cancelled 2", "queued 2", "queued>queued 2",
		"queued>sending 2", "sending>accepted 2", "accepted>sent 1"}
	if !slices.Equal(got, want) {
		t.Fatalf("outbox commits (step, synchronous) = %q, want %q", got, want)
	}
}

func TestSendRemembersSMTPMaxSize(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit int64
		state api.OutboxState
	}{
		{"success", 10_000_000, api.OutboxStateSent},
		{"too large", 10, api.OutboxStateFailed},
		{"none", 0, api.OutboxStateSent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newSendHarness(t, 0)
			h.smtp.SetMaxSize(tc.limit)
			if err := h.srv.DB.Tx(t.Context(), func(tx *store.Tx) error {
				a, err := tx.GetAccount(t.Context(), h.acct)
				if err != nil {
					return err
				}
				return tx.SetSMTPMaxSize(t.Context(), a.ID, a.SMTP, 1_000_000)
			}); err != nil {
				t.Fatal(err)
			}
			d := h.draft("SIZE", []api.Address{bob}, nil, nil)
			item, err := h.c.Draft().Send(t.Context(), &api.DraftSendParams{ID: d.ID})
			if err != nil {
				t.Fatal(err)
			}
			h.waitOutbox(item.ID, tc.state)
			// The best-effort SIZE cache may be updated after acceptance.
			for deadline := time.Now().Add(3 * time.Second); ; {
				a, err := h.srv.DB.GetAccount(t.Context(), h.acct)
				if err != nil {
					t.Fatal(err)
				}
				if a.SMTPMaxSize == tc.limit {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("SMTPMaxSize = %d, want %d", a.SMTPMaxSize, tc.limit)
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
}

func TestSendDeliversAndFilesTheSentCopy(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	d := h.draft("Lunch", []api.Address{bob}, []api.Address{carol}, []api.Address{dan})
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("bring snacks\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	att, err := h.c.Draft().Attach(ctx, &api.DraftAttachParams{ID: d.ID, Path: path})
	if err != nil || att.Filename != "notes.txt" || att.ContentType != "text/plain" || att.Size != 13 {
		t.Fatalf("attach = %+v, %v", att, err)
	}

	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	if item.State != api.OutboxStateQueued || item.SendAt == nil || item.Subject != "Lunch" {
		t.Fatalf("send = %+v", item)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	if got := h.outboxStates(item.ID); !slices.Equal(got, []api.OutboxState{"queued", "sending", "accepted", "sent"}) {
		t.Errorf("states = %v", got)
	}

	msgs := h.smtp.Messages()
	if len(msgs) != 1 {
		t.Fatalf("SMTP server got %d messages, want 1", len(msgs))
	}
	m := msgs[0]
	if m.From != "ann@x.test" || !slices.Equal(m.To, []string{"bob@x.test", "carol@x.test", "dan@x.test"}) {
		t.Errorf("envelope = %s → %v", m.From, m.To)
	}
	head, _, _ := bytes.Cut(m.Data, []byte("\r\n\r\n"))
	for _, want := range []string{"Subject: Lunch", `From: "Ann Example" <ann@x.test>`, `To: "Bob" <bob@x.test>`, "Cc: <carol@x.test>"} {
		if !bytes.Contains(head, []byte(want)) {
			t.Errorf("header lacks %q:\n%s", want, head)
		}
	}
	if bytes.Contains(head, []byte("dan@x.test")) {
		t.Errorf("the sent header names the Bcc recipient:\n%s", head)
	}
	if !bytes.Contains(m.Data, []byte(`filename=notes.txt`)) && !bytes.Contains(m.Data, []byte(`filename="notes.txt"`)) {
		t.Errorf("the attachment is missing")
	}

	sent := h.serverMessages("Sent")
	if len(sent) != 1 || !bytes.Equal(sent[0], m.Data) {
		t.Fatalf("Sent holds %d messages; want the sent one", len(sent))
	}
	if list, err := h.c.Draft().List(ctx, &api.DraftListParams{}); err != nil || len(list) != 0 {
		t.Errorf("drafts after sending = %+v, %v", list, err)
	}
	if list, err := h.c.Outbox().List(ctx, &api.OutboxListParams{}); err != nil || len(list) != 0 {
		t.Errorf("outbox after sending = %+v, %v", list, err)
	}
	got, err := h.c.Address().Suggest(ctx, &api.AddressSuggestParams{Prefix: "bo"})
	if err != nil || len(got) != 1 || got[0] != bob {
		t.Errorf("suggest(bo) = %+v, %v", got, err)
	}
}

func TestSendUsesChosenIdentity(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	const email = "ann-work@x.test"
	alias, err := h.c.Identity().Create(ctx, &api.IdentityCreateParams{AccountID: h.acct, Email: email})
	if err != nil {
		t.Fatal(err)
	}
	d := h.draft("From work", []api.Address{bob}, nil, nil)
	d.Content.IdentityID = alias.ID
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: d.Content}); err != nil {
		t.Fatal(err)
	}
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	msgs := h.smtp.Messages()
	if len(msgs) != 1 {
		t.Fatalf("SMTP server got %d messages, want 1", len(msgs))
	}
	if got := msgs[0].From; got != email {
		t.Errorf("MAIL FROM = %q, want %q", got, email)
	}
	m, err := mail.ReadMessage(bytes.NewReader(msgs[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	from, err := mail.ParseAddress(m.Header.Get("From"))
	if err != nil || from.Address != email {
		t.Errorf("From = %q (%v), want address %q", m.Header.Get("From"), err, email)
	}
}

func TestUndoCancelsASend(t *testing.T) {
	h := newSendHarness(t, time.Hour)
	ctx := t.Context()
	d := h.draft("Oops", []api.Address{bob}, nil, nil)
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID}); !isCode(err, api.CodeConflict) {
		t.Errorf("a second send = %v, want conflict", err)
	}
	back, err := h.c.Outbox().Cancel(ctx, &api.OutboxCancelParams{ID: item.ID})
	if err != nil || back.ID != d.ID || back.Content.Subject != "Oops" {
		t.Fatalf("cancel = %+v, %v", back, err)
	}
	if list, _ := h.c.Outbox().List(ctx, &api.OutboxListParams{}); len(list) != 0 {
		t.Errorf("outbox after undo = %+v", list)
	}
	if _, err := h.c.Outbox().Cancel(ctx, &api.OutboxCancelParams{ID: item.ID}); !isCode(err, api.CodeNotFound) {
		t.Errorf("cancel again = %v, want notFound", err)
	}
	if n := len(h.smtp.Messages()); n != 0 {
		t.Errorf("SMTP server got %d messages", n)
	}
	// The draft can be sent again.
	if _, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID}); err != nil {
		t.Errorf("send after undo: %v", err)
	}
}

func isCode(err error, code api.ErrorCode) bool {
	var e *api.Error
	return errors.As(err, &e) && e.Code == code
}

func TestSendRetriesATemporaryRefusal(t *testing.T) {
	h := newSendHarness(t, 0)
	h.smtp.RefuseRecipients(&smtp.SMTPError{Code: 451, EnhancedCode: smtp.EnhancedCode{4, 2, 1}, Message: "try later"})
	d := h.draft("Later", []api.Address{bob}, nil, nil)
	item, err := h.c.Draft().Send(t.Context(), &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	want := []api.OutboxState{"queued", "sending", "queued", "sending", "accepted", "sent"}
	if got := h.outboxStates(item.ID); !slices.Equal(got, want) {
		t.Errorf("states = %v, want %v", got, want)
	}
	if n := len(h.smtp.Messages()); n != 1 {
		t.Errorf("SMTP server got %d messages, want 1", n)
	}
}

func TestOutboxReportsUnreachableSMTPAndRetries(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	dead := closedIMAPAddress(t)
	config := h.smtp.Config(imapxtest.Username)
	unreachable := *config
	unreachable.Port = int64(dead.Port)
	if _, err := h.c.Account().Update(ctx, &api.AccountUpdateParams{ID: h.acct, SMTP: &unreachable}); err != nil {
		t.Fatal(err)
	}
	d := h.draft("Waiting on SMTP", []api.Address{bob}, nil, nil)
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSending)
	h.waitOutbox(item.ID, api.OutboxStateQueued)
	list, err := h.c.Outbox().List(ctx, &api.OutboxListParams{})
	if err != nil || len(list) != 1 || list[0].ID != item.ID || list[0].Attempts < 1 ||
		list[0].ServerUnreachable == nil || !*list[0].ServerUnreachable ||
		list[0].Error == nil || *list[0].Error != "Frostmail can’t reach the outgoing mail server." {
		t.Fatalf("outbox = %+v, %v; want a retry without a raw diagnostic", list, err)
	}
	if _, err := h.c.Account().Update(ctx, &api.AccountUpdateParams{ID: h.acct, SMTP: config}); err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	list, err = h.c.Outbox().List(ctx, &api.OutboxListParams{})
	if err != nil || len(list) != 0 || len(h.smtp.Messages()) != 1 {
		t.Fatalf("outbox after recovery = %+v, %v; SMTP accepted %d messages", list, err, len(h.smtp.Messages()))
	}
}

func TestPermanentRefusalWaitsForRetry(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	h.smtp.RefuseRecipients(&smtp.SMTPError{Code: 550, EnhancedCode: smtp.EnhancedCode{5, 1, 1}, Message: "no such user"})
	d := h.draft("Hello", []api.Address{bob}, nil, nil)
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateFailed)
	list, err := h.c.Outbox().List(ctx, &api.OutboxListParams{})
	if err != nil || len(list) != 1 || list[0].State != api.OutboxStateFailed || list[0].Error == nil ||
		!strings.Contains(*list[0].Error, "no such user") || list[0].Attempts != 1 {
		t.Fatalf("outbox = %+v, %v", list, err)
	}
	if _, err := h.c.Draft().Get(ctx, &api.DraftGetParams{ID: d.ID}); err != nil {
		t.Errorf("the draft of a failed message is gone: %v", err)
	}
	if err := h.c.Outbox().Retry(ctx, &api.OutboxRetryParams{ID: item.ID}); err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	if n := len(h.smtp.Messages()); n != 1 {
		t.Errorf("SMTP server got %d messages, want 1", n)
	}
	if err := h.c.Outbox().Retry(ctx, &api.OutboxRetryParams{ID: item.ID}); !isCode(err, api.CodeConflict) {
		t.Errorf("retrying a sent message = %v, want conflict", err)
	}
}

func TestDraftCopyIsSavedReplacedAndDeleted(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	subjects := func(raws [][]byte) []string {
		var out []string
		for _, r := range raws {
			for line := range strings.SplitSeq(string(r), "\r\n") {
				if s, ok := strings.CutPrefix(line, "Subject: "); ok {
					out = append(out, s)
				}
			}
		}
		return out
	}
	d := h.draft("First", []api.Address{bob}, nil, []api.Address{dan})
	h.waitServer("Drafts", "the first copy", func(raws [][]byte) bool {
		return slices.Equal(subjects(raws), []string{"First"})
	})
	copyRaw := h.serverMessages("Drafts")[0]
	if !bytes.Contains(copyRaw, []byte("dan@x.test")) {
		t.Errorf("the draft copy lost its Bcc:\n%s", copyRaw)
	}

	content := d.Content
	content.Subject = "Second"
	content.To = append(content.To, api.Address{Address: "half-typed"})
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	h.waitServer("Drafts", "the replaced copy", func(raws [][]byte) bool {
		return slices.Equal(subjects(raws), []string{"Second"})
	})

	if err := h.c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d.ID}); err != nil {
		t.Fatal(err)
	}
	h.waitServer("Drafts", "the copy deleted", func(raws [][]byte) bool { return len(raws) == 0 })
}

func TestUntouchedDraftHasNoServerCopy(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	if _, err := h.c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew}); err != nil {
		t.Fatal(err)
	}
	// A later draft's copy proves the saver ran past the untouched one.
	h.draft("Touched", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "the touched draft's copy", func(raws [][]byte) bool { return len(raws) == 1 })
	if raws := h.serverMessages("Drafts"); !bytes.Contains(raws[0], []byte("Subject: Touched")) {
		t.Fatalf("Drafts holds %q", raws[0])
	}
}

func TestInterruptedSendWithoutSentCopyWaitsForUser(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	release := h.smtp.Hold()
	t.Cleanup(func() { release(false) })
	d := h.draft("Once", []api.Address{bob}, nil, nil)
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.smtp.WaitHeld(t, 1, 10*time.Second)
	// Restart the account mid-send; the server never answers that DATA.
	if err := h.c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: h.acct, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	release(false)
	h.checkUnconfirmed(item.ID, d.ID, 0)
	if err := h.c.Outbox().Retry(ctx, &api.OutboxRetryParams{ID: item.ID}); err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	if n := len(h.smtp.Messages()); n != 1 {
		t.Fatalf("SMTP server got %d messages, want 1", n)
	}
	if n := len(h.serverMessages("Sent")); n != 1 {
		t.Errorf("Sent holds %d messages, want 1", n)
	}
}

func TestInterruptedSendFoundInSentIsNotResent(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	release := h.smtp.Hold()
	d := h.draft("Already", []api.Address{bob}, nil, nil)
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.smtp.WaitHeld(t, 1, 10*time.Second)
	row, err := h.srv.DB.GetOutbox(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The server delivered it and filed it in Sent (as Gmail does), but the
	// answer never reached maild.
	copyRaw := "Message-ID: <" + row.MessageID + ">\r\nSubject: Already\r\n\r\nHello\r\n"
	if _, err := h.mem.User.Append("Sent", strings.NewReader(copyRaw), &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := h.c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: h.acct, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	release(false)
	h.waitOutbox(item.ID, api.OutboxStateSent)
	if n := len(h.smtp.Messages()); n != 0 {
		t.Errorf("SMTP server got %d more messages, want none", n)
	}
	if n := len(h.serverMessages("Sent")); n != 1 {
		t.Errorf("Sent holds %d messages, want 1", n)
	}
	if _, err := h.c.Draft().Get(ctx, &api.DraftGetParams{ID: d.ID}); !isCode(err, api.CodeNotFound) {
		t.Errorf("the draft of a delivered message = %v, want notFound", err)
	}
}

// TestCrashAfterAcceptanceSendsOnce stops maild after the SMTP server
// accepted a message but before its Sent copy was written (IMAP is down),
// then restarts it on the same data: the copy is written once and the
// message is not sent again.
func TestCrashAfterAcceptanceSendsOnce(t *testing.T) {
	mem := imapxtest.StartMemFull(t)
	sm := smtpxtest.Start(t, imapxtest.Password)
	data := t.TempDir()
	cfg := testConfig
	cfg.SendRetry = 50 * time.Millisecond
	ctx := t.Context()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	srv := rpctest.StartWith(t, rpctest.Options{Sync: &cfg, DataDir: data})
	h := &sendHarness{harness: &harness{t: t, srv: srv, c: srv.Dial(t)}, mem: mem, smtp: sm}
	if _, err := h.c.Events().Subscribe(ctx, nil); err != nil {
		t.Fatal(err)
	}
	a, err := h.c.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Email: "ann@x.test", Auth: api.AuthKindPassword,
		IMAP: &api.ServerConfig{Host: "127.0.0.1", Port: int64(deadPort), TLS: api.TLSModeInsecure, Username: imapxtest.Username},
		SMTP: sm.Config(imapxtest.Username),
	})
	if err != nil {
		t.Fatal(err)
	}
	h.acct = a.ID
	if err := h.c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: a.ID, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	d := h.draft("Once only", []api.Address{bob}, nil, nil)
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateAccepted)
	srv.Stop()

	srv2 := rpctest.StartWith(t, rpctest.Options{Sync: &cfg, DataDir: data})
	h2 := &sendHarness{harness: &harness{t: t, srv: srv2, c: srv2.Dial(t), acct: a.ID}, mem: mem, smtp: sm}
	if _, err := h2.c.Events().Subscribe(ctx, nil); err != nil {
		t.Fatal(err)
	}
	o := mem.DialOptions()
	imapCfg := api.ServerConfig{Host: o.Host, Port: int64(o.Port), TLS: o.TLS, Username: o.Username}
	if _, err := h2.c.Account().Update(ctx, &api.AccountUpdateParams{ID: a.ID, IMAP: &imapCfg}); err != nil {
		t.Fatal(err)
	}
	h2.waitOutbox(item.ID, api.OutboxStateSent)
	if n := len(sm.Messages()); n != 1 {
		t.Errorf("SMTP server got %d messages, want 1", n)
	}
	sent := h2.serverMessages("Sent")
	if len(sent) != 1 || !bytes.Equal(sent[0], sm.Messages()[0].Data) {
		t.Errorf("Sent holds %d messages; want the one sent", len(sent))
	}
}

func TestReadOnlyAccountDoesNotSendOrCopyDrafts(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	if _, err := h.c.Account().Update(ctx, &api.AccountUpdateParams{ID: h.acct, ReadOnly: new(true)}); err != nil {
		t.Fatal(err)
	}
	d := h.draft("Kept here", []api.Address{bob}, nil, nil)
	if _, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID}); !isCode(err, api.CodeConflict) {
		t.Fatalf("send from a read-only account = %v, want conflict", err)
	}
	// Writable again, the waiting draft gets its server copy.
	if _, err := h.c.Account().Update(ctx, &api.AccountUpdateParams{ID: h.acct, ReadOnly: new(false)}); err != nil {
		t.Fatal(err)
	}
	h.waitServer("Drafts", "the draft copy", func(raws [][]byte) bool { return len(raws) == 1 })
}

// copyHeaderValues returns every value of key in raw, unfolded and unmerged.
func copyHeaderValues(raw []byte, key string) []string {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	return msg.Header[textproto.CanonicalMIMEHeaderKey(key)]
}

// draftCopyFields reads a draft row's recorded and pending copy fields.
func draftCopyFields(t *testing.T, h *sendHarness, id int64) (uid uint32, path, tag, pendingPath, pendingTag string) {
	t.Helper()
	err := h.srv.DB.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.QueryRowContext(t.Context(), `SELECT server_uid, server_path, server_tag,
			pending_path, pending_tag FROM drafts WHERE id = ?`, id).
			Scan(&uid, &path, &tag, &pendingPath, &pendingTag)
	})
	if err != nil {
		t.Fatal(err)
	}
	return uid, path, tag, pendingPath, pendingTag
}

func TestDraftCopyGetsANewTagEachSave(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	d := h.draft("First", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "the first tagged copy", func(raws [][]byte) bool { return len(raws) == 1 })
	first := h.serverMessages("Drafts")[0]
	tags := copyHeaderValues(first, "X-Frostmail-Copy")
	if len(tags) != 1 || tags[0] == "" {
		t.Fatalf("first copy X-Frostmail-Copy = %q", tags)
	}
	_, path, tag, _, _ := draftCopyFields(t, h, d.ID)
	if path != "Drafts" || tag != tags[0] {
		t.Fatalf("stored copy = path %q tag %q; header %q", path, tag, tags[0])
	}

	content := d.Content
	content.Subject = "Second"
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	h.waitServer("Drafts", "the second tagged copy", func(raws [][]byte) bool {
		secondTags := copyHeaderValues(raws[0], "X-Frostmail-Copy")
		return len(raws) == 1 && len(secondTags) == 1 && secondTags[0] != tags[0]
	})
	second := h.serverMessages("Drafts")[0]
	tags2 := copyHeaderValues(second, "X-Frostmail-Copy")
	if len(tags2) != 1 || tags2[0] == "" || tags2[0] == tags[0] {
		t.Fatalf("second copy X-Frostmail-Copy = %q; first %q", tags2, tags[0])
	}
	_, _, tag2, _, _ := draftCopyFields(t, h, d.ID)
	if tag2 != tags2[0] {
		t.Fatalf("stored tag %q; second header %q", tag2, tags2[0])
	}
}

func TestSentMessageCarriesNoTag(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	d := h.draft("Sent", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "the tagged draft copy", func(raws [][]byte) bool { return len(raws) == 1 })
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	h.waitServer("Sent", "the sent message", func(raws [][]byte) bool { return len(raws) == 1 })
	for name, raw := range map[string][]byte{"SMTP": h.smtp.Messages()[0].Data, "Sent": h.serverMessages("Sent")[0]} {
		if tags := copyHeaderValues(raw, "X-Frostmail-Copy"); len(tags) != 0 {
			t.Errorf("%s message carries X-Frostmail-Copy: %q", name, tags)
		}
	}
}

func TestSaveWithoutUIDPlusBindsOnlyItsOwnCopy(t *testing.T) {
	// Another client saves after the second copy is stored: its UID is higher
	// and its Message-ID contains the draft's, the substring trap of the old
	// search.
	const other = "From: Other <other@x.test>\r\nSubject: Other\r\nMessage-ID: <other-x@y>\r\n" +
		"X-Frostmail-Copy: not-the-drafts\r\n\r\nother\r\n"
	var mem *imapxtest.Mem
	var appends atomic.Int32
	mem = imapxtest.StartMemAfterAppend(t, func() {
		if appends.Add(1) != 2 {
			return
		}
		if _, err := mem.User.Append("Drafts", strings.NewReader(other), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagDraft}}); err != nil {
			t.Errorf("append the other client's copy: %v", err)
		}
	})
	h := newSendHarnessMem(t, 0, mem)
	ctx := t.Context()
	d := h.draft("Mine", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "the first copy", func(raws [][]byte) bool { return len(raws) == 1 })
	if err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE drafts SET msgid_hdr = ? WHERE id = ?`, "x@y", d.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	content := d.Content
	content.Subject = "Mine again"
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	h.waitServer("Drafts", "the second copy", func(raws [][]byte) bool {
		for _, raw := range raws {
			if bytes.Contains(raw, []byte("Subject: Mine again")) {
				return true
			}
		}
		return false
	})
	uid, path, tag, _, _ := draftCopyFields(t, h, d.ID)
	if path != "Drafts" || uid == 0 || tag == "" {
		t.Fatalf("bound copy = path %q uid %d tag %q", path, uid, tag)
	}
	s, err := imapx.Open(ctx, mem.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Select(ctx, "Drafts"); err != nil {
		t.Fatal(err)
	}
	tagUIDs, err := s.SearchHeader(ctx, "X-Frostmail-Copy", tag)
	if err != nil {
		t.Fatal(err)
	}
	headers, err := s.FetchCopyHeaders(ctx, tagUIDs)
	if err != nil {
		t.Fatal(err)
	}
	var own uint32
	for _, header := range headers {
		if len(header.Tags) == 1 && strings.TrimSpace(header.Tags[0]) == tag {
			own = header.UID
		}
	}
	otherUIDs, err := s.SearchMessageID(ctx, "other-x@y")
	if err != nil {
		t.Fatal(err)
	}
	if own == 0 || uid != own {
		t.Fatalf("bound uid %d; uids with the tag = %v, own %d", uid, tagUIDs, own)
	}
	if slices.Contains(otherUIDs, uid) {
		t.Fatalf("bound the other client's uid %d (%v)", uid, otherUIDs)
	}
}

func TestDraftOpenReadsTheCopyTag(t *testing.T) {
	base := "From: Ann <ann@x.test>\r\nTo: bob@x.test\r\nSubject: Saved elsewhere\r\n" +
		"Message-ID: <opened@x.test>\r\nContent-Type: text/plain\r\n"
	for _, tc := range []struct {
		name, extra string
		wantTag     string
		wantCopy    bool
	}{
		{"one tag", "X-Frostmail-Copy: adopted-tag\r\n", "adopted-tag", true},
		{"untagged", "", "", true},
		{"two tags", "X-Frostmail-Copy: one\r\nX-Frostmail-Copy: two\r\n", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newSendHarness(t, 0)
			id := h.deliver("Drafts", base+tc.extra+"\r\nHalf done\r\n", "Saved elsewhere", imap.FlagDraft)
			d, err := h.c.Draft().Open(t.Context(), &api.DraftOpenParams{MessageID: id})
			if err != nil {
				t.Fatal(err)
			}
			uid, path, tag, _, _ := draftCopyFields(t, h, d.ID)
			if tc.wantCopy {
				if uid == 0 || path != "Drafts" || tag != tc.wantTag {
					t.Fatalf("copy = uid %d path %q tag %q; want copied tag %q", uid, path, tag, tc.wantTag)
				}
			} else if uid != 0 || path != "" || tag != "" {
				t.Fatalf("unprovable copy = uid %d path %q tag %q; want none", uid, path, tag)
			}
		})
	}

	t.Run("tagged outside Drafts", func(t *testing.T) {
		h := newSendHarness(t, 0)
		raw := base + "X-Frostmail-Copy: inbox-tag\r\n\r\nHalf done\r\n"
		id := h.deliver("INBOX", raw, "Saved elsewhere")
		d, err := h.c.Draft().Open(t.Context(), &api.DraftOpenParams{MessageID: id})
		if err != nil {
			t.Fatal(err)
		}
		if uid, path, tag, _, _ := draftCopyFields(t, h, d.ID); uid != 0 || path != "" || tag != "" {
			t.Fatalf("a tagged Inbox message adopted uid %d path %q tag %q; want none", uid, path, tag)
		}
	})
}

func TestSaveRecordsAndClearsThePendingCopy(t *testing.T) {
	mem, hold := imapxtest.StartMemHoldingAppends(t)
	h := newSendHarnessMem(t, 0, mem)
	d := h.draft("Pending", []api.Address{bob}, nil, nil)
	select {
	case <-hold.Reached:
	case <-time.After(10 * time.Second):
		t.Fatal("the save never reached APPEND")
	}
	_, path, tag, pendingPath, pendingTag := draftCopyFields(t, h, d.ID)
	if pendingPath != "Drafts" || pendingTag == "" || path != "" || tag != "" {
		t.Fatalf("while held: path %q tag %q pending %q %q", path, tag, pendingPath, pendingTag)
	}
	close(hold.Release)
	// The raw copy can be readable before maild receives APPEND's completion
	// and commits the row; wait for that commit, then keep the server check.
	waitUntil(t, 10*time.Second, "the APPEND commit records the copy and clears pending", func() bool {
		_, p, tg, pp, pt := draftCopyFields(t, h, d.ID)
		return p == "Drafts" && tg != "" && pp == "" && pt == ""
	})
	_, path, tag, pendingPath, pendingTag = draftCopyFields(t, h, d.ID)
	if pendingPath != "" || pendingTag != "" || path != "Drafts" || tag == "" {
		t.Fatalf("after APPEND: path %q tag %q pending %q %q", path, tag, pendingPath, pendingTag)
	}
	h.waitServer("Drafts", "the recorded copy", func(raws [][]byte) bool { return len(raws) == 1 })
}

// queuedCopyOp is the proven copy-deletion payload as a test reads it back.
// Mailbox is the field of the older payload, which the proven one must not
// carry.
type queuedCopyOp struct {
	Path      *string `json:"path"`
	UID       uint32  `json:"uid"`
	MessageID string  `json:"messageId"`
	Tag       string  `json:"tag"`
	Mailbox   *int64  `json:"mailbox"`
}

// hasSubject reports whether raws holds a copy with the subject.
func hasSubject(subject string) func([][]byte) bool {
	return func(raws [][]byte) bool {
		for _, raw := range raws {
			if bytes.Contains(raw, []byte("Subject: "+subject+"\r\n")) {
				return true
			}
		}
		return false
	}
}

// waitHold waits for the held server command to be reached.
func waitHold(t *testing.T, hold *imapxtest.Hold) {
	t.Helper()
	select {
	case <-hold.Reached:
	case <-time.After(10 * time.Second):
		t.Fatal("the server command was never held")
	}
}

// waitCopyOp waits for the account's one queued copy deletion and returns
// its payload.
func waitCopyOp(t *testing.T, h *sendHarness, label string) queuedCopyOp {
	t.Helper()
	ctx := t.Context()
	var p queuedCopyOp
	waitUntil(t, 10*time.Second, label+": the queued copy deletion", func() bool {
		ops, err := h.srv.DB.QueuedOps(ctx, h.acct, "delete")
		if err != nil || len(ops) != 1 {
			return false
		}
		p = queuedCopyOp{}
		return json.Unmarshal(ops[0].Payload, &p) == nil
	})
	return p
}

// waitNoCopyOps waits until the copy deletion has replayed and settled.
func waitNoCopyOps(t *testing.T, h *sendHarness) {
	t.Helper()
	waitUntil(t, 10*time.Second, "the copy deletion to settle", func() bool {
		ops, err := h.srv.DB.QueuedOps(t.Context(), h.acct, "delete")
		return err == nil && len(ops) == 0
	})
}

// wantCopyOp checks a queued payload exactly: the recorded path, UID,
// Message-ID and tag, and no mailbox field.
func wantCopyOp(t *testing.T, got queuedCopyOp, path string, uid uint32, msgid, tag string) {
	t.Helper()
	if got.Mailbox != nil || got.Path == nil || *got.Path != path || got.UID != uid ||
		got.MessageID != msgid || got.Tag != tag {
		t.Fatalf("queued delete payload = %+v; want path %q uid %d message %q tag %q",
			got, path, uid, msgid, tag)
	}
}

// waitRecordedCopy waits until the draft row records its saved copy and
// returns the fields.
func waitRecordedCopy(t *testing.T, h *sendHarness, id int64) (uid uint32, path, tag string) {
	t.Helper()
	waitUntil(t, 10*time.Second, "the draft's recorded copy", func() bool {
		uid, path, tag, _, _ = draftCopyFields(t, h, id)
		return path != "" && tag != "" && uid != 0
	})
	return uid, path, tag
}

// activitySeq is the seq of the newest activity entry.
func activitySeq(h *sendHarness) int64 {
	if recent := h.srv.Activity.Recent(1); len(recent) > 0 {
		return recent[0].Seq
	}
	return 0
}

// waitDraftSave waits for a draft save after seq to finish, so a test arms a
// hold only once the actor is idle.
func waitDraftSave(t *testing.T, h *sendHarness, after int64) {
	t.Helper()
	waitUntil(t, 10*time.Second, "the draft save to finish", func() bool {
		for _, e := range h.srv.Activity.Recent(activity.MaxRecent) {
			if e.Kind == api.ActivityKindDraftsaved && e.Seq > after {
				return true
			}
		}
		return false
	})
}

// draftMessageID reads a draft's Message-ID from its row.
func draftMessageID(t *testing.T, h *sendHarness, id int64) string {
	t.Helper()
	ctx := t.Context()
	var msgid string
	if err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT msgid_hdr FROM drafts WHERE id = ?`, id).Scan(&msgid)
	}); err != nil {
		t.Fatal(err)
	}
	return msgid
}

// TestEveryTriggerQueuesTheProvenOp checks that all four deletions name the
// draft's recorded copy through the proven op, with its exact payload.
func TestEveryTriggerQueuesTheProvenOp(t *testing.T) {
	mem, gates := imapxtest.StartMemFullGated(t)
	h := newSendHarnessMem(t, 0, mem)
	ctx := t.Context()

	// 1. A replaced copy.
	base := activitySeq(h)
	d := h.draft("First", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "the first copy", hasSubject("First"))
	uid, path, tag := waitRecordedCopy(t, h, d.ID)
	waitDraftSave(t, h, base)
	msgid := draftMessageID(t, h, d.ID)
	hold := gates.HoldFetch()
	content := d.Content
	content.Subject = "Second"
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	waitHold(t, hold)
	wantCopyOp(t, waitCopyOp(t, h, "replaced copy"), path, uid, msgid, tag)
	hold.Release()
	waitNoCopyOps(t, h)

	// 2. A copy whose draft was discarded after its APPEND.
	base = activitySeq(h)
	d2 := h.draft("Doomed", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "its first copy", hasSubject("Doomed"))
	msgid2 := draftMessageID(t, h, d2.ID)
	waitDraftSave(t, h, base)
	appendHold := gates.HoldAppend()
	content = d2.Content
	content.Subject = "Doomed again"
	if _, err := h.c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d2.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	waitHold(t, appendHold)
	_, _, _, pendingPath, pendingTag := draftCopyFields(t, h, d2.ID)
	fetchHold := gates.HoldFetch()
	if err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.DeleteDraft(ctx, d2.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	appendHold.Release()
	waitHold(t, fetchHold)
	// The queued UID is the appended copy's own: look it up by its tag while
	// the proof waits.
	s, err := imapx.Open(ctx, mem.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Select(ctx, pendingPath); err != nil {
		t.Fatal(err)
	}
	uids, err := s.SearchHeader(ctx, "X-Frostmail-Copy", pendingTag)
	if err != nil || len(uids) != 1 {
		t.Fatalf("appended copy by tag = %v, %v", uids, err)
	}
	if pendingPath != "Drafts" || pendingTag == "" {
		t.Fatalf("pending copy = path %q tag %q", pendingPath, pendingTag)
	}
	wantCopyOp(t, waitCopyOp(t, h, "discarded during save"), pendingPath, uids[0], msgid2, pendingTag)
	fetchHold.Release()
	waitNoCopyOps(t, h)

	// 3. draft.delete.
	base = activitySeq(h)
	d3 := h.draft("Discarded", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "its copy", hasSubject("Discarded"))
	uid3, path3, tag3 := waitRecordedCopy(t, h, d3.ID)
	waitDraftSave(t, h, base)
	msgid3 := draftMessageID(t, h, d3.ID)
	hold = gates.HoldFetch()
	if err := h.c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d3.ID}); err != nil {
		t.Fatal(err)
	}
	waitHold(t, hold)
	wantCopyOp(t, waitCopyOp(t, h, "draft.delete"), path3, uid3, msgid3, tag3)
	hold.Release()
	waitNoCopyOps(t, h)

	// 4. A sent draft.
	base = activitySeq(h)
	d4 := h.draft("Sent", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "its copy", hasSubject("Sent"))
	uid4, path4, tag4 := waitRecordedCopy(t, h, d4.ID)
	waitDraftSave(t, h, base)
	msgid4 := draftMessageID(t, h, d4.ID)
	hold = gates.HoldFetch()
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d4.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitHold(t, hold)
	wantCopyOp(t, waitCopyOp(t, h, "sent draft"), path4, uid4, msgid4, tag4)
	hold.Release()
	waitNoCopyOps(t, h)
	h.waitOutbox(item.ID, api.OutboxStateSent)
}

// mailboxIDAt returns the ID of the account's mailbox at path.
func (h *sendHarness) mailboxIDAt(path string) int64 {
	h.t.Helper()
	list, err := h.c.Mailbox().List(h.t.Context(), &api.MailboxListParams{AccountID: &h.acct})
	if err != nil {
		h.t.Fatal(err)
	}
	for _, mb := range list {
		if mb.Path == path {
			return mb.ID
		}
	}
	h.t.Fatalf("no %q in %+v", path, list)
	return 0
}

// localSubjects lists the subjects of the account's local mailbox at path.
func (h *sendHarness) localSubjects(path string) []string {
	h.t.Helper()
	return h.subjects(h.mailboxIDAt(path))
}

// waitLocal waits until the local mailbox at path holds subject.
func (h *sendHarness) waitLocal(path, subject string) {
	h.t.Helper()
	waitUntil(h.t, 10*time.Second, subject+" in local "+path, func() bool {
		for _, got := range h.localSubjects(path) {
			if got == subject {
				return true
			}
		}
		return false
	})
}

// TestDiscardForgetsTheProvenCopyLocally: a proven discard removes the local
// Drafts copy before its op settles, so no sync pass is needed to see it go.
func TestDiscardForgetsTheProvenCopyLocally(t *testing.T) {
	mem, gates := imapxtest.StartMemFullGated(t)
	h := newSendHarnessMem(t, 0, mem)
	ctx := t.Context()
	d := h.draft("Discarded", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "the copy", hasSubject("Discarded"))
	h.waitLocal("Drafts", "Discarded")

	hold := gates.HoldFetch()
	if err := h.c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d.ID}); err != nil {
		t.Fatal(err)
	}
	waitHold(t, hold)
	hold.Release()
	waitNoCopyOps(t, h) // the replay is over; the poll interval is minutes away
	if got := h.localSubjects("Drafts"); len(got) != 0 {
		t.Fatalf("local Drafts still holds %q after the proven cleanup", got)
	}
}

// TestSendForgetsTheProvenCopyLocally: a sent draft's proven cleanup removes
// the local Drafts copy at once too.
func TestSendForgetsTheProvenCopyLocally(t *testing.T) {
	mem, gates := imapxtest.StartMemFullGated(t)
	h := newSendHarnessMem(t, 0, mem)
	ctx := t.Context()
	d := h.draft("Sent away", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "the copy", hasSubject("Sent away"))
	h.waitLocal("Drafts", "Sent away")

	hold := gates.HoldFetch()
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitHold(t, hold)
	hold.Release()
	waitNoCopyOps(t, h)
	if got := h.localSubjects("Drafts"); len(got) != 0 {
		t.Fatalf("local Drafts still holds %q after the proven cleanup", got)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
}

// TestProvenCleanupKeepsALocalRowOfAnotherUIDValidity: after a reconcile
// wrote a new UIDVALIDITY, the local UID no longer names the proven copy, so
// the local row stays for that pass to settle.
func TestProvenCleanupKeepsALocalRowOfAnotherUIDValidityAtTheAPI(t *testing.T) {
	h := newSendHarness(t, 0)
	ctx := t.Context()
	d := h.draft("Stale", []api.Address{bob}, nil, nil)
	h.waitServer("Drafts", "the copy", hasSubject("Stale"))
	h.waitLocal("Drafts", "Stale")

	if err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE mailboxes SET uidvalidity = COALESCE(uidvalidity, 0) + 1
			WHERE account_id = ? AND path = 'Drafts'`, h.acct)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.c.Draft().Delete(ctx, &api.DraftDeleteParams{ID: d.ID}); err != nil {
		t.Fatal(err)
	}
	waitNoCopyOps(t, h)
	if got := h.localSubjects("Drafts"); len(got) != 1 {
		t.Fatalf("local Drafts holds %q; want the row of another UIDVALIDITY kept", got)
	}
}

// copyRaw is one draft copy's raw message: msgid without brackets, and the
// tag only when it is not empty.
func copyRaw(msgid, tag, subject string) []byte {
	raw := "From: Ann <ann@x.test>\r\nTo: bob@x.test\r\nSubject: " + subject + "\r\n" +
		"Message-ID: <" + msgid + ">\r\n"
	if tag != "" {
		raw += "X-Frostmail-Copy: " + tag + "\r\n"
	}
	return []byte(raw + "Content-Type: text/plain\r\n\r\nHalf typed\r\n")
}

// stopAfterAppend leaves the state a save leaves when maild stopped after its
// APPEND and before its record: the draft row holds the pending path and tag,
// the APPENDed copy is on the server, and an unrelated message with the same
// Message-ID and no tag sits beside it, so only the tag tells them apart. It
// returns the pending tag.
func stopAfterAppend(t *testing.T, h *sendHarness, id int64) string {
	t.Helper()
	ctx := t.Context()
	msgid := draftMessageID(t, h, id)
	tag := "pending-" + msgid
	s, err := imapx.Open(ctx, h.mem.DialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Append(ctx, "Drafts", copyRaw(msgid, tag, "Stopped save"), []string{`\Draft`}); err != nil {
		t.Fatalf("append the copy a stopped save left: %v", err)
	}
	if _, err := s.Append(ctx, "Drafts", copyRaw(msgid, "", "Unrelated"), []string{`\Draft`}); err != nil {
		t.Fatalf("append the unrelated message: %v", err)
	}
	if err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE drafts SET pending_path = ?, pending_tag = ? WHERE id = ?`,
			"Drafts", tag, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return tag
}

// waitPendingRecovered waits until the orphan a stopped save left is deleted by
// its tag and the unrelated message beside it survives.
func waitPendingRecovered(t *testing.T, h *sendHarness) {
	t.Helper()
	waitUntil(t, 10*time.Second, "the pending copy deleted by its tag, and the unrelated message kept", func() bool {
		raws := h.serverMessages("Drafts")
		return !hasSubject("Stopped save")(raws) && hasSubject("Unrelated")(raws)
	})
}

// TestPendingCopyIsDeletedByTag recovers a copy a stopped save APPENDed
// without recording it (plan 0019 P2-S4, ADR-0065). Each recovery entry
// point finds the orphan by its pending tag alone, deletes it, and keeps the
// untagged message with the draft's own Message-ID that sits beside it.
func TestPendingCopyIsDeletedByTag(t *testing.T) {
	for _, tc := range []struct {
		name    string
		trigger func(t *testing.T, h *sendHarness, id int64)
	}{
		{"actor start", func(t *testing.T, h *sendHarness, _ int64) {
			if err := h.srv.Sync.Restart(t.Context(), h.acct); err != nil {
				t.Fatal(err)
			}
		}},
		{"next save", func(t *testing.T, h *sendHarness, id int64) {
			d, err := h.c.Draft().Get(t.Context(), &api.DraftGetParams{ID: id})
			if err != nil {
				t.Fatal(err)
			}
			content := d.Content
			content.Subject = "Pending again"
			if _, err := h.c.Draft().Update(t.Context(), &api.DraftUpdateParams{ID: id, Content: content}); err != nil {
				t.Fatal(err)
			}
		}},
		{"discard", func(t *testing.T, h *sendHarness, id int64) {
			if err := h.c.Draft().Delete(t.Context(), &api.DraftDeleteParams{ID: id}); err != nil {
				t.Fatal(err)
			}
		}},
		{"send", func(t *testing.T, h *sendHarness, id int64) {
			item, err := h.c.Draft().Send(t.Context(), &api.DraftSendParams{ID: id})
			if err != nil {
				t.Fatal(err)
			}
			h.waitOutbox(item.ID, api.OutboxStateSent)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newSendHarness(t, 0)
			d := h.draft("Pending", []api.Address{bob}, nil, nil)
			h.waitServer("Drafts", "the draft's recorded copy", hasSubject("Pending"))
			waitDraftSave(t, h, 0) // the draft is quiet before the stopped save
			stopAfterAppend(t, h, d.ID)
			tc.trigger(t, h, d.ID)
			waitPendingRecovered(t, h)
			switch tc.name {
			case "actor start", "next save":
				// The row stays; its pending evidence is cleared with the queued op.
				waitUntil(t, 10*time.Second, "the pending pair cleared", func() bool {
					_, _, _, pendingPath, pendingTag := draftCopyFields(t, h, d.ID)
					return pendingPath == "" && pendingTag == ""
				})
				waitNoCopyOps(t, h)
			default:
				waitNoCopyOps(t, h)
			}
		})
	}
}

func TestSentSyncFailureDoesNotFailOrRepeatSend(t *testing.T) {
	mem, refuse := imapxtest.StartMemRefusingSentFetch(t)
	h := newSendHarnessMem(t, 0, mem)
	ctx := t.Context()
	d := h.draft("Copy after reconnect", []api.Address{bob}, nil, nil)
	refuse()
	item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	h.waitFor(5*time.Second, "the Sent header refusal without polling", func(_ api.EventEnvelope, ev api.Event) bool {
		p, ok := ev.(api.SyncProgress)
		return ok && p.Status.AccountID == h.acct && p.Status.Phase == api.SyncPhaseOffline &&
			p.Status.Error != nil && strings.Contains(*p.Status.Error, "Sent headers temporarily unavailable")
	})
	h.waitPhase(api.SyncPhaseIdle) // reconnect syncs the already filed copy
	row, err := h.srv.DB.GetOutbox(ctx, item.ID)
	if err != nil || row.State != "sent" || row.LastError != "" {
		t.Fatalf("outbox after failed sync and reconnect: %+v, %v", row, err)
	}
	if got := h.outboxStates(item.ID); !slices.Equal(got, []api.OutboxState{"queued", "sending", "accepted", "sent"}) {
		t.Errorf("outbox states = %v", got)
	}
	if n := len(h.smtp.Messages()); n != 1 {
		t.Errorf("SMTP got %d messages; want one", n)
	}
	if n := len(h.serverMessages("Sent")); n != 1 {
		t.Errorf("server Sent has %d messages; want one", n)
	}
	sent, err := h.srv.DB.MailboxByRole(ctx, h.acct, api.MailboxRoleSent)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.subjects(sent.ID); !slices.Equal(got, []string{d.Content.Subject}) {
		t.Errorf("local Sent after recovery = %v", got)
	}
}
