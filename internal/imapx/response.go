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

// WithReadSilence bounds gaps between transport reads, not the length of a
// pass or response. Only read commands consult it. Zero restores the default
// deadlines; use that for reads after a write that must not be replayed.
func WithReadSilence(ctx context.Context, silence time.Duration) context.Context {
	return context.WithValue(ctx, readSilenceKey{}, silence)
}

// responseConn lets a read pass replace go-imap's fixed per-response and
// literal deadlines with a sliding one. Outside that scope it passes the
// client's deadlines through unmodified. This wraps the same transport for
// cleartext and TLS, including when go-imap layers STARTTLS over it.
type responseConn struct {
	net.Conn
	mu        sync.Mutex
	deadline  time.Time // last deadline from go-imap, restored after the command
	silence   time.Duration
	stalled   bool // a timeout in a read pass makes this connection unusable
	budget    int  // maximum bytes, zero when unlimited
	read      int
	budgetHit bool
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

func (c *responseConn) extendBudget(budget int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.budget = budget
}

func (c *responseConn) budgetExceeded() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.budgetHit
}

func (c *responseConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	if c.silence > 0 && !c.stalled {
		_ = c.Conn.SetReadDeadline(time.Now().Add(c.silence))
	}
	limited := c.budget > 0
	if limited {
		left := c.budget - c.read
		if left <= 0 {
			c.budgetHit = true
			c.mu.Unlock()
			return 0, ErrArchiveReadLimit
		}
		p = p[:min(len(p), left)]
	}
	c.mu.Unlock()
	n, err := c.Conn.Read(p)
	if limited || errors.Is(err, os.ErrDeadlineExceeded) {
		c.mu.Lock()
		if limited {
			c.read += n
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			c.stalled = c.stalled || c.silence > 0
		}
		c.mu.Unlock()
	}
	return n, err
}
