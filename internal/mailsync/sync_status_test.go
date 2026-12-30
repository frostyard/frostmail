package mailsync_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/store"
)

func TestFirstSyncFailureReportsErrorClass(t *testing.T) {
	for _, tc := range []struct {
		name     string
		dial     func(*testing.T) imapx.DialOptions
		password string
		phase    api.SyncPhase
		class    api.ErrorClass
	}{
		{"wrong password", func(t *testing.T) imapx.DialOptions { return imapxtest.StartMem(t).DialOptions() }, "wrong", api.SyncPhaseUnauthorized, api.ErrorClassAuth},
		{"untrusted certificate", untrustedIMAPAddress, imapxtest.Password, api.SyncPhaseOffline, api.ErrorClassTLS},
		{"unreachable server", closedIMAPAddress, imapxtest.Password, api.SyncPhaseOffline, api.ErrorClassNetwork},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.dial(t)
			// Read the failure snapshot before the next scheduled attempt.
			cfg := testConfig
			cfg.MinBackoff = time.Minute
			h := newHarnessWith(t, opts, "", cfg)
			h.waitPhase(api.SyncPhaseUnauthorized) // the account's initial wait for a password
			ctx := t.Context()
			if err := h.c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: h.acct, Password: tc.password}); err != nil {
				t.Fatal(err)
			}
			assertClass := func(s api.SyncStatus) {
				t.Helper()
				if s.ErrorClass == nil || *s.ErrorClass != tc.class || s.Phase != tc.phase || s.LastSyncAt != nil {
					t.Errorf("first sync status = %+v, want phase %q and error class %q before a successful pass", s, tc.phase, tc.class)
				}
			}
			assertClass(h.waitPhase(tc.phase))
			ss, err := h.c.Sync().Status(ctx, &api.SyncStatusParams{AccountID: &h.acct})
			if err != nil || len(ss) != 1 {
				t.Fatalf("sync.status = %v, %v; want one account", ss, err)
			}
			assertClass(ss[0])
		})
	}
}

func TestInterruptedIMAPReplyKeepsFailureClassDuringRetry(t *testing.T) {
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	accept := func() *net.TCPConn {
		t.Helper()
		if err := ln.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		conn, err := ln.AcceptTCP()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}

	cfg := testConfig
	cfg.MinBackoff = time.Minute // retry on demand, not on a racing timer
	opts := imapAddress(ln.Addr().(*net.TCPAddr).AddrPort(), api.TLSModeInsecure)
	h := newHarnessWith(t, opts, "", cfg)
	// Let the original actor wait for a password before storing one, so only
	// the replacement actor can reach the listener.
	h.waitPhase(api.SyncPhaseUnauthorized)
	ctx := t.Context()
	if err := h.c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: h.acct, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	first := accept()
	if err := first.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(first, "* OK [CAPABILITY IMAP4rev1] ready\r\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(first).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	// Reset the connection mid-response. The IMAP parser wraps this read
	// error as opaque text, so it is unknown, not a secret-store failure.
	if _, err := io.WriteString(first, "* "); err != nil {
		t.Fatal(err)
	}
	if err := first.SetLinger(0); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	want := api.ErrorClassInternal
	assertClass := func(s api.SyncStatus) {
		t.Helper()
		if s.ErrorClass == nil || *s.ErrorClass != want {
			t.Errorf("%s sync status = %+v, want error class %q", s.Phase, s, want)
		}
	}
	assertClass(h.waitPhase(api.SyncPhaseOffline))

	if err := h.c.Sync().Now(ctx, &api.SyncNowParams{AccountID: h.acct}); err != nil {
		t.Fatal(err)
	}
	_ = accept() // keep the retry waiting for its greeting until cleanup
	assertClass(h.waitPhase(api.SyncPhaseConnecting))
	ss, err := h.c.Sync().Status(ctx, &api.SyncStatusParams{AccountID: &h.acct})
	if err != nil || len(ss) != 1 || ss[0].Phase != api.SyncPhaseConnecting {
		t.Fatalf("retry sync.status = %v, %v; want one connecting account", ss, err)
	}
	assertClass(ss[0])
}

type unreadablePassword struct {
	secrets.Store
	cause error
}

func (s unreadablePassword) Get(ctx context.Context, key string) (string, error) {
	if strings.HasSuffix(key, "/password") {
		return "", fmt.Errorf("read password: %w", s.cause)
	}
	return s.Store.Get(ctx, key)
}

func TestSyncDistinguishesSecretStoreFailures(t *testing.T) {
	for _, cause := range []error{secrets.ErrNoKeyring, secrets.ErrDismissed, secrets.ErrUnavailable, secrets.ErrUnseal} {
		t.Run(cause.Error(), func(t *testing.T) {
			sec := unreadablePassword{Store: secrets.NewFile(filepath.Join(t.TempDir(), "secrets.json")), cause: cause}
			cfg := testConfig
			srv := rpctest.StartWith(t, rpctest.Options{Sync: &cfg, Secrets: sec})
			c, ctx := srv.Dial(t), t.Context()
			if _, err := c.Events().Subscribe(ctx, nil); err != nil {
				t.Fatal(err)
			}
			opts := closedIMAPAddress(t)
			server := api.ServerConfig{Host: opts.Host, Port: int64(opts.Port), TLS: opts.TLS, Username: opts.Username}
			a, err := c.Account().Create(ctx, &api.AccountCreateParams{
				Kind: api.AccountKindIMAP, Email: "test@mailtest.test", Auth: api.AuthKindPassword, IMAP: &server, SMTP: &server,
			})
			if err != nil {
				t.Fatal(err)
			}
			h := &harness{t: t, srv: srv, c: c, acct: a.ID}
			if s := h.waitPhase(api.SyncPhaseOffline); s.ErrorClass == nil || *s.ErrorClass != api.ErrorClassSecretstore {
				t.Errorf("sync status = %+v, want a secret-store failure", s)
			}
		})
	}
}

// The local HTTPS server provides an untrusted certificate. IMAP must reject
// it during TLS verification, before either side sends any application data.
func untrustedIMAPAddress(t *testing.T) imapx.DialOptions {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().(*net.TCPAddr).AddrPort()
	return imapAddress(addr, api.TLSModeTLS)
}

func closedIMAPAddress(t *testing.T) imapx.DialOptions {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr).AddrPort()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return imapAddress(addr, api.TLSModeInsecure)
}

func imapAddress(addr netip.AddrPort, mode api.TLSMode) imapx.DialOptions {
	return imapx.DialOptions{Host: addr.Addr().String(), Port: int(addr.Port()), TLS: mode, Username: imapxtest.Username}
}

func TestGetMailReportsAStalledReplyAndRecovers(t *testing.T) {
	t.Run("before reply", func(t *testing.T) { checkGetMailStall(t, "") })
	t.Run("mid reply", func(t *testing.T) { checkGetMailStall(t, "* LI") })
}

func checkGetMailStall(t *testing.T, partial string) {
	t.Helper()
	server := newSyncWire(t)
	h := server.start(t, 300*time.Millisecond)
	first := server.login(t)
	first.reply(t, first.command(t, "LIST")+" OK listed\r\n")
	h.waitPhase(api.SyncPhaseIdle)

	h.getMail()
	// Already signed in. Keep the connection open without completing the reply.
	first.command(t, "LIST")
	if partial != "" {
		first.reply(t, partial)
	}
	h.waitPhase(api.SyncPhaseListing)
	if s := h.waitPhase(api.SyncPhaseOffline); s.ErrorClass == nil || *s.ErrorClass != api.ErrorClassTimeout {
		t.Fatalf("stall status = %+v, want offline/timeout", s)
	}

	h.getMail()
	second := server.login(t)
	second.reply(t, second.command(t, "LIST")+" OK listed\r\n")
	if s := h.waitPhase(api.SyncPhaseIdle); s.ErrorClass != nil || s.Error != nil || s.LastSyncAt == nil {
		t.Fatalf("recovered status = %+v, want idle and no failure", s)
	}
}

func TestGetMailTimesOutBeforeReplayingAQueuedReadMark(t *testing.T) {
	server := newSyncWire(t)
	const limit = 300 * time.Millisecond
	h := server.start(t, limit)
	first := server.login(t)
	const list = "* LIST () \"/\" INBOX\r\n"
	const selectInbox = "* 1 EXISTS\r\n* OK [UIDVALIDITY 1] valid\r\n* OK [UIDNEXT 2] next\r\n"
	first.reply(t, list+first.command(t, "LIST")+" OK listed\r\n")
	first.reply(t, selectInbox+first.command(t, "SELECT")+" OK selected\r\n")
	first.reply(t, "* SEARCH 1\r\n"+first.command(t, "UID SEARCH")+" OK found\r\n")
	first.reply(t, "* 1 FETCH (UID 1 FLAGS () INTERNALDATE \"30-Dec-2026 12:00:00 +0000\" RFC822.SIZE 42 ENVELOPE (NIL \"Fixture\" NIL NIL NIL NIL NIL NIL NIL \"<fixture@x.test>\"))\r\n"+
		first.command(t, "UID FETCH")+" OK fetched\r\n")
	h.waitPhase(api.SyncPhaseIdle)

	inbox := h.inbox().ID
	id := h.ids(inbox)["Fixture"]
	if id == 0 {
		t.Fatal("missing fixture message")
	}
	ctx := t.Context()
	var opID int64
	// Persist the mark without waking the actor; Get Mail must run the replay.
	if err := h.srv.DB.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.ChangeFlags(ctx, []int64{id}, store.FlagChange{Seen: new(true)}); err != nil {
			return err
		}
		var err error
		opID, err = tx.QueueOp(ctx, h.acct, "flags", map[string]any{
			"messages": []int64{id}, "add": []string{`\Seen`},
			"at": []map[string]int64{{"mailbox": inbox, "message": id, "uid": 1, "validity": 1}},
		}, []int64{id})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	h.getMail()
	first.command(t, "SELECT") // leave the first replay read unanswered
	if s := h.waitPhase(api.SyncPhaseOffline); s.ErrorClass == nil || *s.ErrorClass != api.ErrorClassTimeout {
		t.Fatalf("replay stall status = %+v, want offline/timeout", s)
	}
	if ops, err := h.srv.DB.QueuedOps(ctx, h.acct, "flags"); err != nil || len(ops) != 1 || ops[0].ID != opID {
		t.Fatalf("queued flag ops after stall = %+v, %v; want op %d", ops, err, opID)
	}

	h.getMail()
	second := server.login(t)
	second.reply(t, selectInbox+second.command(t, "SELECT")+" OK selected\r\n")
	second.reply(t, "* 1 FETCH (UID 1 FLAGS ())\r\n"+second.command(t, "UID FETCH")+" OK proved\r\n")
	storeTag := second.command(t, `UID STORE 1 +FLAGS.SILENT (\Seen)`)
	// A write reply can take longer than the new limit. The next command must
	// be LIST, not a retry of STORE; the same op must not replay after LIST.
	<-time.After(2 * limit)
	second.reply(t, storeTag+" OK stored\r\n")
	second.reply(t, list+second.command(t, "LIST")+" OK listed\r\n")
	second.reply(t, selectInbox+second.command(t, "SELECT")+" OK selected\r\n")
	second.reply(t, "* 1 FETCH (UID 1 FLAGS (\\Seen))\r\n"+second.command(t, "UID FETCH")+" OK fetched\r\n")
	if s := h.waitPhase(api.SyncPhaseIdle); s.ErrorClass != nil || s.Error != nil || s.LastSyncAt == nil {
		t.Fatalf("recovered status = %+v, want idle and no failure", s)
	}
	if ops, err := h.srv.DB.QueuedOps(ctx, h.acct, "flags"); err != nil || len(ops) != 0 {
		t.Fatalf("queued flag ops after recovery = %+v, %v; want none", ops, err)
	}
}

func (h *harness) getMail() {
	h.t.Helper()
	if err := h.c.Sync().Now(h.t.Context(), &api.SyncNowParams{AccountID: h.acct}); err != nil {
		h.t.Fatal(err)
	}
}

type syncWire struct {
	ln   *net.TCPListener
	opts imapx.DialOptions
}

func newSyncWire(t *testing.T) syncWire {
	t.Helper()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return syncWire{ln: ln, opts: imapAddress(ln.Addr().(*net.TCPAddr).AddrPort(), api.TLSModeInsecure)}
}

func (s syncWire) start(t *testing.T, limit time.Duration) *harness {
	t.Helper()
	cfg := testConfig
	cfg.MinBackoff = time.Minute // retry on demand
	cfg.ReadSilence = limit
	h := newHarnessWith(t, s.opts, "", cfg)
	// Only the replacement actor should reach the scripted listener.
	h.waitPhase(api.SyncPhaseUnauthorized)
	if err := h.c.Account().SetPassword(t.Context(), &api.AccountSetPasswordParams{ID: h.acct, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	return h
}

func (s syncWire) login(t *testing.T) syncWireConn {
	t.Helper()
	if err := s.ln.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := s.ln.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	c := syncWireConn{conn, bufio.NewReader(conn)}
	c.reply(t, "* OK [CAPABILITY IMAP4rev1] ready\r\n")
	c.reply(t, c.command(t, "LOGIN")+" OK [CAPABILITY IMAP4rev1] signed in\r\n")
	c.reply(t, "* CAPABILITY IMAP4rev1\r\n"+c.command(t, "CAPABILITY")+" OK capabilities\r\n")
	return c
}

type syncWireConn struct {
	conn *net.TCPConn
	r    *bufio.Reader
}

func (c syncWireConn) command(t *testing.T, verb string) string {
	t.Helper()
	line, err := c.r.ReadString('\n')
	if err != nil {
		t.Fatalf("read %s: %v", verb, err)
	}
	tag, rest, ok := strings.Cut(strings.TrimSpace(line), " ")
	if !ok || (rest != verb && !strings.HasPrefix(rest, verb+" ")) {
		t.Fatalf("read %q, want %s", line, verb)
	}
	return tag
}

func (c syncWireConn) reply(t *testing.T, data string) {
	t.Helper()
	if _, err := io.WriteString(c.conn, data); err != nil {
		t.Fatal(err)
	}
}

func TestReadSilenceAllowsSlowLiteralQuietIdleAndDelayedCopy(t *testing.T) {
	server := newSyncWire(t)
	const limit = time.Second
	ctx := imapx.WithReadSilence(t.Context(), limit)
	idling := make(chan struct{})
	wake := make(chan struct{})
	body := strings.Repeat("some mail\r\n", 500)
	done := make(chan error, 1)
	go func() {
		opts := server.opts
		opts.Password = imapxtest.Password
		s, err := imapx.Open(ctx, opts)
		if err != nil {
			done <- err
			return
		}
		defer s.Close()
		if _, err := s.Select(ctx, "INBOX"); err != nil {
			done <- err
			return
		}
		got, err := s.FetchRaw(ctx, 1)
		if err == nil && string(got) != body {
			err = fmt.Errorf("fetched %d bytes, want all %d body bytes", len(got), len(body))
		}
		if err != nil {
			done <- err
			return
		}
		if err := s.Idle(ctx, wake, time.Minute, func() { close(idling) }); err != nil {
			done <- err
			return
		}
		_, err = s.Copy(ctx, []uint32{1}, "Archive")
		done <- err
	}()
	c := server.login(t)
	c.reply(t, "* 1 EXISTS\r\n* OK [UIDVALIDITY 1] valid\r\n"+c.command(t, "SELECT")+" OK selected\r\n")
	fetch := c.command(t, "UID FETCH")
	c.reply(t, fmt.Sprintf("* 1 FETCH (UID 1 BODY[] {%d}\r\n", len(body)))
	// The literal lasts longer than the limit, but no gap does.
	for offset := 0; offset < len(body); offset += len(body) / 6 {
		select {
		case err := <-done:
			t.Fatalf("literal did not finish: %v", err)
		case <-time.After(limit / 4):
		}
		c.reply(t, body[offset:min(offset+len(body)/6, len(body))])
	}
	c.reply(t, ")\r\n"+fetch+" OK fetched\r\n")
	idle := c.command(t, "IDLE")
	c.reply(t, "+ idling\r\n")
	select {
	case <-idling:
	case err := <-done:
		t.Fatalf("did not enter IDLE: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("did not enter IDLE")
	}
	select {
	case err := <-done:
		t.Fatalf("quiet IDLE ended before wake: %v", err)
	case <-time.After(limit + limit/4):
	}
	close(wake)
	if line, err := c.r.ReadString('\n'); line != "DONE\r\n" || err != nil {
		t.Fatalf("leaving IDLE: %q, %v; want DONE", line, err)
	}
	c.reply(t, idle+" OK finished IDLE\r\n")
	copyTag := c.command(t, "UID COPY")
	// COPY may already have happened. The sync read limit must not make
	// its slow acknowledgement into an ambiguous failure.
	select {
	case err := <-done:
		t.Fatalf("copy ended before its reply: %v", err)
	case <-time.After(limit + limit/4):
	}
	c.reply(t, copyTag+" OK copied\r\n")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("COPY did not finish after its reply")
	}
	c.reply(t, "* BYE finished\r\n"+c.command(t, "LOGOUT")+" OK logged out\r\n")
}
