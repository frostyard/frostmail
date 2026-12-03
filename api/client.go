package api

import (
	"context"
	"fmt"
	"net"

	"github.com/frostyard/lodge/kit/jsonrpc"
)

// The wire limits and types (jsonrpc).
const (
	MaxMessageSize = jsonrpc.MaxMessageSize
	EventBuffer    = jsonrpc.EventBuffer
	EventMethod    = jsonrpc.EventMethod
)

// ErrEventsOverflow means the caller stopped reading Client.Notifications.
var ErrEventsOverflow = jsonrpc.ErrEventsOverflow

// Frame is one JSON-RPC 2.0 message in either direction.
type Frame = jsonrpc.Frame[ErrorCode]

// Client is a maild connection. It is safe for concurrent use; calls are
// multiplexed by request ID.
type Client struct {
	*jsonrpc.Client[ErrorCode]
}

// Dial connects to the maild socket (a named pipe on Windows) and
// completes rpc.hello.
func Dial(ctx context.Context, socketPath, clientName string) (*Client, *Hello, error) {
	conn, err := dialSocket(ctx, socketPath)
	if err != nil {
		return nil, nil, fmt.Errorf("connect to maild: %w", err)
	}
	c := NewClient(conn)
	h, err := c.RPC().Hello(ctx, &RPCHelloParams{Protocol: Protocol, Client: clientName})
	if err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	return c, h, nil
}

// DialConn connects to the maild socket (a named pipe on Windows) and says
// nothing on it: for a client that speaks JSON-RPC somewhere else, as the
// Wails client's page does, and sends rpc.hello itself.
func DialConn(ctx context.Context, socketPath string) (net.Conn, error) {
	conn, err := dialSocket(ctx, socketPath)
	if err != nil {
		return nil, fmt.Errorf("connect to maild: %w", err)
	}
	return conn, nil
}

// NewClient starts a client on an established connection. The caller must
// call rpc.hello before anything else; Dial does.
func NewClient(conn net.Conn) *Client {
	return &Client{jsonrpc.NewClientWith[ErrorCode](conn, jsonrpc.ClientOptions{Name: "maild"})}
}
