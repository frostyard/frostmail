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
