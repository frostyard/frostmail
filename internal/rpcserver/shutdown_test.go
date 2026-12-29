package rpcserver_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpcserver"
	"github.com/frostyard/frostmail/internal/rpctest"
)

// rpc.shutdown answers its caller first and then stops the server: the
// caller has its result, and Serve returns after it.
func TestShutdownAnswersThenStops(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	select {
	case <-srv.Stopped():
		t.Fatal("the server stopped before rpc.shutdown")
	default:
	}
	if err := c.RPC().Shutdown(t.Context(), &api.RPCShutdownParams{}); err != nil {
		t.Fatalf("rpc.shutdown = %v; want its result", err)
	}
	<-srv.Stopped() // Serve returned: the listener closed and every connection ended
	if c2, _, err := api.Dial(t.Context(), srv.Socket, "late"); err == nil {
		_ = c2.Close()
		t.Fatal("the socket answers after rpc.shutdown")
	}
}

// Caller metadata is not an input to the local protocol. Rejected hellos
// must not open the gate, and the reported caller stays local even when the
// client name resembles a former caller kind.
func TestHelloOnlyNegotiatesLocalProtocol(t *testing.T) {
	srv := rpctest.Start(t)
	r := dialRaw(t, srv.Socket)
	for _, extra := range []string{`"caller":"session"`, `"scope":"account=*;write;send"`} {
		r.send(`{"jsonrpc":"2.0","id":1,"method":"rpc.hello","params":{"protocol":1,"client":"agent",` + extra + `}}`)
		if got := r.recv(); !strings.Contains(got, `"code":-32602`) {
			t.Fatalf("hello with %s = %s, want invalidParams", extra, got)
		}
		r.send(`{"jsonrpc":"2.0","id":2,"method":"rpc.shutdown"}`)
		if got := r.recv(); !strings.Contains(got, `"code":1004`) {
			t.Fatalf("shutdown after rejected hello = %s, want notReady", got)
		}
	}
	r.send(`{"jsonrpc":"2.0","id":3,"method":"rpc.hello","params":{"protocol":1,"client":"agent"}}`)
	if got := r.recv(); got != `{"jsonrpc":"2.0","id":3,"result":{"protocol":1,"server":"maild rpctest","caller":"local"}}` {
		t.Fatalf("hello = %s, want local caller and no session metadata", got)
	}
}

// A server with no Shutdown function cannot be stopped by a call.
func TestShutdownWithoutAHookIsUnavailable(t *testing.T) {
	s := rpcserver.New(rpcserver.Options{})
	if err := s.Shutdown(t.Context(), &api.RPCShutdownParams{}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("Shutdown = %v; want unavailable", err)
	}
}

func TestHelloReportsTheBuildWhenKnown(t *testing.T) {
	hello := func(srv *rpctest.Server) *api.Hello {
		t.Helper()
		c, h, err := api.Dial(t.Context(), srv.Socket, "rpctest")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return h
	}
	h := hello(rpctest.StartWith(t, rpctest.Options{Build: "abc123"}))
	if h.Build == nil || *h.Build != "abc123" {
		t.Fatalf("hello build = %v; want abc123", h.Build)
	}
	h = hello(rpctest.Start(t))
	if h.Build != nil {
		t.Fatalf("hello build = %q; want none", *h.Build)
	}
}
