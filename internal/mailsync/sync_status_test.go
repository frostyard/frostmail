package mailsync_test

import (
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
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
