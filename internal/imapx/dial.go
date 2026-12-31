// Package imapx is frostmail's only door to IMAP. It wraps the patched
// go-imap v2 client in third_party/go-imap (docs/adr/0004-go-imap-fork.md),
// so sync code never imports go-imap directly and the fork stays replaceable.
package imapx

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/oauth"

	"mime"
)

// ErrAuth means the server rejected the credentials. Retrying with the same
// password will not help.
var ErrAuth = errors.New("imapx: login rejected")

// ErrUnavailable means the server accepted the credentials but cannot open
// the mailbox now, so a later login can succeed: the response code
// UNAVAILABLE (RFC 5530), or Outlook's "User is authenticated but not
// connected.", which it answers while the mailbox's backend is away.
var ErrUnavailable = errors.New("imapx: mailbox unavailable")

// ErrReadOnly means a read-only session was asked to change the server.
var ErrReadOnly = errors.New("imapx: the session is read-only")

// DialOptions says how to reach and log in to one IMAP server.
type DialOptions struct {
	Host     string
	Port     int
	TLS      api.TLSMode
	Username string
	Password string
	// OAuth makes Password an OAuth access token, sent with AUTHENTICATE
	// XOAUTH2 instead of LOGIN.
	OAuth bool
	// ReadOnly opens mailboxes with EXAMINE, and the session refuses every
	// command that would change the server with ErrReadOnly.
	ReadOnly bool

	// InsecureSkipVerify accepts any certificate; only for test servers
	// with self-signed certificates.
	InsecureSkipVerify bool
	// Trace, when set, receives the session's lines with their direction
	// and credentials redacted (trace.go); a Closer is closed with the
	// connection. STARTTLS connections are not traced.
	Trace io.Writer
	// Timeout bounds connecting and logging in; zero means 30s.
	Timeout    time.Duration
	readBudget int // nonzero bounds transport reads on a disposable archive connection
	// OnUpdate, if set, is called from the connection's reader for every
	// unsolicited EXISTS, EXPUNGE or FETCH. It must not block.
	OnUpdate func()
	// Log, if set, receives what the session skips: a message whose
	// BODYSTRUCTURE the parser rejected is logged with the structure's
	// shape, its strings masked.
	Log *slog.Logger
}

// Dial connects, secures the connection as opts.TLS says, and logs in.
func Dial(ctx context.Context, opts DialOptions) (*imapclient.Client, error) {
	c, _, err := dial(ctx, opts)
	return c, err
}

func dial(ctx context.Context, opts DialOptions) (*imapclient.Client, *responseConn, error) {
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	addr := net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port))
	tlsConfig := &tls.Config{ServerName: opts.Host, InsecureSkipVerify: opts.InsecureSkipVerify} //nolint:gosec // opt-in for test servers
	copts := &imapclient.Options{
		TLSConfig:   tlsConfig,
		WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader},
	}
	if f := opts.OnUpdate; f != nil {
		copts.UnilateralDataHandler = &imapclient.UnilateralDataHandler{
			Expunge: func(uint32) { f() },
			Mailbox: func(d *imapclient.UnilateralDataMailbox) {
				if d.NumMessages != nil {
					f()
				}
			},
			Fetch: func(*imapclient.FetchMessageData) { f() },
		}
	}

	var d net.Dialer
	var conn net.Conn
	var err error
	switch opts.TLS {
	case api.TLSModeTLS:
		td := tls.Dialer{NetDialer: &d, Config: tlsConfig}
		conn, err = td.DialContext(ctx, "tcp", addr)
	case api.TLSModeStartTLS, api.TLSModeInsecure:
		conn, err = d.DialContext(ctx, "tcp", addr)
	default:
		return nil, nil, fmt.Errorf("imap %s: unknown TLS mode %q", addr, opts.TLS)
	}
	if err != nil {
		closeTrace(opts.Trace)
		return nil, nil, fmt.Errorf("imap %s: %w", addr, err)
	}
	switch {
	case opts.Trace == nil:
	case opts.TLS == api.TLSModeStartTLS:
		closeTrace(opts.Trace) // not traced
	default:
		conn = &traceConn{Conn: conn, t: newTrace(opts.Trace)}
	}
	wire := &responseConn{Conn: conn, budget: opts.readBudget}
	conn = wire
	// Stop the greeting, STARTTLS and LOGIN when the context ends.
	stop := context.AfterFunc(ctx, func() {
		if opts.readBudget > 0 {
			_ = conn.Close()
		} else {
			_ = conn.SetDeadline(time.Now())
		}
	})
	defer stop()

	var c *imapclient.Client
	if opts.TLS == api.TLSModeStartTLS {
		c, err = imapclient.NewStartTLS(conn, copts)
		if err != nil {
			_ = conn.Close()
			return nil, nil, fmt.Errorf("imap %s: starttls: %w", addr, err)
		}
	} else {
		c = imapclient.New(conn, copts)
	}
	if err := login(c, opts); err != nil {
		_ = c.Close()
		var imapErr *imap.Error
		if errors.As(err, &imapErr) && imapErr.Type == imap.StatusResponseTypeNo {
			if unavailable(imapErr) {
				return nil, nil, fmt.Errorf("imap %s: login: %w: %w", addr, ErrUnavailable, err)
			}
			return nil, nil, fmt.Errorf("imap %s: login: %w: %w", addr, ErrAuth, err)
		}
		return nil, nil, fmt.Errorf("imap %s: login: %w", addr, err)
	}
	if !stop() {
		_ = c.Close()
		return nil, nil, fmt.Errorf("imap %s: %w", addr, ctx.Err())
	}
	return c, wire, nil
}

// unavailable reports whether a refused login is the server's trouble, not
// the credentials'.
func unavailable(e *imap.Error) bool {
	return e.Code == imap.ResponseCodeUnavailable ||
		strings.Contains(strings.ToLower(e.Text), "authenticated but not connected")
}

// IsServerError reports whether err is, or wraps, a NO or BAD reply of
// the server (an *imap.Error).
func IsServerError(err error) bool {
	_, ok := errors.AsType[*imap.Error](err)
	return ok
}

// IsNo reports whether err is, or wraps, a NO reply (not a BAD).
func IsNo(err error) bool {
	e, ok := errors.AsType[*imap.Error](err)
	return ok && e.Type == imap.StatusResponseTypeNo
}

// ResponseCode returns the response code of the server's NO or BAD in err
// ("" when it gave none), and whether err holds such a response at all. It
// never returns the response's text (internal/activity, ADR-0055).
func ResponseCode(err error) (string, bool) {
	e, ok := errors.AsType[*imap.Error](err)
	if !ok {
		return "", false
	}
	return string(e.Code), true
}

// login signs in with LOGIN, or AUTHENTICATE XOAUTH2 for OAuth; a refused
// token carries the server's failure details.
func login(c *imapclient.Client, opts DialOptions) error {
	if !opts.OAuth {
		return c.Login(opts.Username, opts.Password).Wait()
	}
	sc := oauth.SASL(opts.Username, opts.Password)
	if err := c.Authenticate(sc); err != nil {
		if details := sc.Err(); details != nil {
			return fmt.Errorf("%w (%w)", err, details)
		}
		return err
	}
	return nil
}
