package imapx

import (
	"context"
	"errors"
	"net"
	"os"
	"sync"
	"time"
)

type readSilenceKey struct{}

// WithReadSilence bounds gaps between response bytes for commands in a read
// pass, not the length of the pass or of any one response. Use it only for
// reads: a lost reply is not proof that the server did not apply a write.
func WithReadSilence(ctx context.Context, silence time.Duration) context.Context {
	return context.WithValue(ctx, readSilenceKey{}, silence)
}

// responseConn lets a read pass replace go-imap's fixed per-response and
// literal deadlines with a sliding one. Outside that scope it passes the
// client's deadlines through unmodified. This wraps the same transport for
// cleartext and TLS, including when go-imap layers STARTTLS over it.
type responseConn struct {
	net.Conn
	mu       sync.Mutex
	deadline time.Time // last deadline from go-imap, restored after the command
	silence  time.Duration
	stalled  bool // a timeout in a read pass makes this connection unusable
}

func (c *responseConn) start(silence time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.silence = silence
	if !c.stalled {
		// The decoder may already be blocked before the command was sent.
		_ = c.Conn.SetReadDeadline(time.Now().Add(silence))
	}
}

func (c *responseConn) finish() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.silence = 0
	if !c.stalled {
		_ = c.Conn.SetReadDeadline(c.deadline)
	}
	return c.stalled
}

func (c *responseConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = t
	if c.silence > 0 || c.stalled {
		return nil
	}
	return c.Conn.SetReadDeadline(t)
}

func (c *responseConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	if c.silence > 0 && !c.stalled {
		_ = c.Conn.SetReadDeadline(time.Now().Add(c.silence))
	}
	c.mu.Unlock()
	n, err := c.Conn.Read(p)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		c.mu.Lock()
		c.stalled = c.stalled || c.silence > 0
		c.mu.Unlock()
	}
	return n, err
}
