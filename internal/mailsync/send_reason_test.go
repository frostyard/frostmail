package mailsync_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/emersion/go-smtp"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
)

// The stored reason survives outbox.list, including its original diagnostic.
func TestOutboxSendReasons(t *testing.T) {
	for _, tc := range []struct {
		name        string
		state       api.OutboxState
		unreachable bool
		detail      string
	}{
		{"no connection", api.OutboxStateQueued, true, "connection refused"},
		{"421 reply", api.OutboxStateQueued, false, "SMTP error 421: Please try again later"},
		{"sign-in refused", api.OutboxStateFailed, false, "SMTP error 535: bad credentials"},
		{"recipient refused", api.OutboxStateFailed, false, "SMTP error 550: No such user"},
		{"TLS alert", api.OutboxStateQueued, false, "remote error: tls: internal error"},
		{"keyring socket", api.OutboxStateQueued, false, "secrets: no Secret Service: dial tcp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig
			cfg.SendRetry = time.Hour // leave the first failure in the Outbox
			opts := rpctest.Options{Sync: &cfg}
			var smtpConfig *api.ServerConfig
			var keyring *sendTestKeyring
			switch tc.name {
			case "no connection":
				ln, s := outboxReasonListener(t, api.TLSModeInsecure)
				if err := ln.Close(); err != nil {
					t.Fatal(err)
				}
				smtpConfig = s
			case "sign-in refused":
				smtpConfig = smtpxtest.Start(t, "different-test-password").Config(imapxtest.Username)
			case "TLS alert":
				ln, s := outboxReasonListener(t, api.TLSModeTLS)
				smtpConfig = s
				go func() {
					if c, err := ln.Accept(); err == nil {
						tlsConn := tls.Server(c, &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
							return nil, errors.New("fixture rejects TLS negotiation")
						}})
						defer tlsConn.Close()
						_ = tlsConn.HandshakeContext(t.Context())
					}
				}()
			case "keyring socket":
				keyring = &sendTestKeyring{Store: secrets.NewFile(filepath.Join(t.TempDir(), "secrets.json"))}
				opts.Secrets = keyring
			}

			h := newSendHarnessConfigured(t, imapxtest.StartMemFull(t), api.AccountKindIMAP, opts, smtpConfig)
			if keyring != nil {
				keyring.fail.Store(true)
			}
			switch tc.name {
			case "421 reply":
				h.smtp.RefuseRecipients(&smtp.SMTPError{Code: 421, EnhancedCode: smtp.EnhancedCode{4, 3, 2}, Message: "Please try again later"})
			case "recipient refused":
				h.smtp.RefuseRecipients(&smtp.SMTPError{Code: 550, EnhancedCode: smtp.EnhancedCode{5, 1, 1}, Message: "No such user"})
			}
			d := h.draft(tc.name, []api.Address{bob}, nil, nil)
			ctx := t.Context()
			begin := time.Now()
			item, err := h.c.Draft().Send(ctx, &api.DraftSendParams{ID: d.ID})
			if err != nil {
				t.Fatal(err)
			}
			h.waitOutbox(item.ID, api.OutboxStateSending)
			h.waitOutbox(item.ID, tc.state)
			items, err := h.c.Outbox().List(ctx, &api.OutboxListParams{})
			if err != nil || len(items) != 1 {
				t.Fatalf("outbox = %+v, %v", items, err)
			}
			got := items[0]
			if got.ID != item.ID || got.State != tc.state || got.Attempts != 1 || got.DeliveryUnknown != nil {
				t.Fatalf("unexpected outbox row: %+v", got)
			}
			if unreachable := got.ServerUnreachable != nil && *got.ServerUnreachable; unreachable != tc.unreachable {
				t.Errorf("serverUnreachable = %t, want %t", unreachable, tc.unreachable)
			}
			if got.Error == nil {
				t.Fatal("outbox has no diagnostic")
			}
			if !strings.Contains(*got.Error, tc.detail) || strings.ContainsRune(*got.Error, '\x00') {
				t.Errorf("outbox diagnostic = %q, want it to retain %q without the stored marker", *got.Error, tc.detail)
			}
			if tc.state == api.OutboxStateQueued {
				if got.SendAt == nil || got.SendAt.Before(begin.Add(cfg.SendRetry)) || got.SendAt.After(time.Now().Add(cfg.SendRetry)) {
					t.Errorf("send time = %v, want one retry interval after the attempt", got.SendAt)
				}
			} else if got.SendAt != nil {
				t.Errorf("failed row has a retry time: %v", got.SendAt)
			}
		})
	}
}

func outboxReasonListener(t *testing.T, mode api.TLSMode) (net.Listener, *api.ServerConfig) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	addr := ln.Addr().(*net.TCPAddr)
	return ln, &api.ServerConfig{Host: addr.IP.String(), Port: int64(addr.Port), TLS: mode, Username: imapxtest.Username}
}

type sendTestKeyring struct {
	secrets.Store
	fail atomic.Bool
}

func (s *sendTestKeyring) Get(ctx context.Context, key string) (string, error) {
	if s.fail.Load() {
		return "", fmt.Errorf("%w: %w", secrets.ErrUnavailable, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED})
	}
	return s.Store.Get(ctx, key)
}
