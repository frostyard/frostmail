package api

import (
	"context"

	"github.com/frostyard/frostmail/internal/jsonrpc"
)

// Conn is the client connection a request arrived on, for services that
// keep per-connection state, such as views.
type Conn interface {
	// Notify sends a transient event to this connection only.
	Notify(Event) error
	// Done is closed when the connection ends.
	Done() <-chan struct{}
}

// ConnFrom returns the connection a request arrived on, or nil.
func ConnFrom(ctx context.Context) Conn {
	if c := jsonrpc.ConnFrom(ctx); c != nil {
		return rpcConn{c}
	}
	return nil
}

// rpcConn is the server's connection as a Conn.
type rpcConn struct{ *jsonrpc.Conn }

// Notify sends ev as a transient event.
func (c rpcConn) Notify(ev Event) error {
	env, err := NewEnvelope(0, ev)
	if err != nil {
		return err
	}
	return c.Conn.Notify(EventMethod, env)
}
