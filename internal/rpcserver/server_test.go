package rpcserver_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpcserver"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

// rawConn speaks the wire format directly.
type rawConn struct {
	t  *testing.T
	nc net.Conn
	sc *bufio.Scanner
}

func dialRaw(t *testing.T, socket string) *rawConn {
	t.Helper()
	nc, err := dialConn(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = nc.Close() })
	return &rawConn{t: t, nc: nc, sc: bufio.NewScanner(nc)}
}

func (r *rawConn) send(line string) {
	r.t.Helper()
	if _, err := r.nc.Write([]byte(line + "\n")); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rawConn) recv() string {
	r.t.Helper()
	_ = r.nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	if !r.sc.Scan() {
		r.t.Fatalf("no reply: %v", r.sc.Err())
	}
	return r.sc.Text()
}

func TestWireRules(t *testing.T) {
	srv := rpctest.Start(t)
	r := dialRaw(t, srv.Socket)

	r.send(`{"jsonrpc":"2.0","id":1,"method":"account.list"}`)
	if got := r.recv(); !strings.Contains(got, `"code":1004`) || !strings.Contains(got, `"id":1`) {
		t.Fatalf("call before hello = %s, want notReady", got)
	}
	r.send(`{"jsonrpc":"2.0","id":"h","method":"rpc.hello","params":{"protocol":999,"client":"t"}}`)
	if got := r.recv(); !strings.Contains(got, `"code":1003`) {
		t.Fatalf("wrong protocol = %s, want protocolMismatch", got)
	}
	// hello and a pipelined call: the call must see the connection ready.
	r.send(`{"jsonrpc":"2.0","id":2,"method":"rpc.hello","params":{"protocol":1,"client":"t"}}` + "\n" +
		`{"jsonrpc":"2.0","id":3,"method":"mailbox.list"}`)
	if got := r.recv(); got != `{"jsonrpc":"2.0","id":2,"result":{"protocol":1,"server":"maild rpctest","caller":"local"}}` {
		t.Fatalf("hello = %s", got)
	}
	if got := r.recv(); got != `{"jsonrpc":"2.0","id":3,"result":[]}` {
		t.Fatalf("mailbox.list = %s", got)
	}
	for _, tc := range []struct{ req, want string }{
		{`not json`, `"code":-32700`},
		{`{"jsonrpc":"1.0","id":4,"method":"x"}`, `"code":-32600`},
		{`{"jsonrpc":"2.0","id":5,"method":"no.such"}`, `"code":-32601`},
		{`{"jsonrpc":"2.0","id":6,"method":"account.get","params":{}}`, `missing required param \"id\"`},
		{`{"jsonrpc":"2.0","id":7,"method":"account.get","params":{"id":1,"extra":true}}`, `"code":-32602`},
		{`{"jsonrpc":"2.0","id":8,"method":"account.get","params":[1]}`, `params must be an object`},
	} {
		r.send(tc.req)
		if got := r.recv(); !strings.Contains(got, tc.want) {
			t.Errorf("%s -> %s, want %s", tc.req, got, tc.want)
		}
	}
}

func TestEventsResumeAfterReconnect(t *testing.T) {
	srv := rpctest.Start(t)
	ctx := t.Context()
	emit := func(id int64) {
		t.Helper()
		if err := srv.DB.Tx(ctx, func(tx *store.Tx) error { return tx.Emit(ctx, api.AccountChanged{ID: id}) }); err != nil {
			t.Fatal(err)
		}
	}
	emit(1)
	emit(2)

	c := srv.Dial(t)
	since := int64(1)
	sub, err := c.Events().Subscribe(ctx, &api.EventsSubscribeParams{SinceSeq: &since})
	if err != nil || sub.Seq != 2 || sub.Resync {
		t.Fatalf("Subscribe = %+v, %v", sub, err)
	}
	emit(3)
	for _, wantSeq := range []int64{2, 3} {
		select {
		case ev := <-c.Notifications():
			e, err := api.DecodeEvent(ev.Event, ev.Data)
			if err != nil || ev.Seq != wantSeq || e.(api.AccountChanged).ID != wantSeq {
				t.Fatalf("event = %+v (%v), want seq %d", ev, err, wantSeq)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no event seq %d", wantSeq)
		}
	}
	if _, err := c.Events().Subscribe(ctx, nil); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("second subscribe = %v, want conflict", err)
	}
}

func TestListenRejectsLiveSocket(t *testing.T) {
	srv := rpctest.Start(t)
	if _, err := rpcserver.Listen(srv.Socket, nil); err == nil || !strings.Contains(err.Error(), "already listening") {
		t.Fatalf("Listen on a live socket = %v", err)
	}
}

func TestRepeatedHello(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	if _, err := c.RPC().Hello(context.Background(), &api.RPCHelloParams{Protocol: api.Protocol, Client: "again"}); err != nil {
		t.Fatalf("repeated hello: %v", err)
	}
}

// TestAttended: the app is attending while one of its connections that
// subscribed to events is open; other clients do not count.
func TestAttended(t *testing.T) {
	changes := make(chan bool, 4)
	var logged lockedBuffer
	log := slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	srv := rpctest.StartWith(t, rpctest.Options{Log: log, OnAttended: func(a bool) { changes <- a }})
	hello := func(client string) *rawConn {
		r := dialRaw(t, srv.Socket)
		r.send(`{"jsonrpc":"2.0","id":1,"method":"rpc.hello","params":{"protocol":1,"client":"` + client + `"}}`)
		if got := r.recv(); !strings.Contains(got, `"result"`) {
			t.Fatalf("hello = %s", got)
		}
		return r
	}
	subscribe := func(r *rawConn) {
		r.send(`{"jsonrpc":"2.0","id":2,"method":"events.subscribe","params":{}}`)
		if got := r.recv(); !strings.Contains(got, `"result"`) {
			t.Fatalf("subscribe = %s", got)
		}
	}
	cli := hello("mailctl dev")
	subscribe(cli)
	app := hello(rpcserver.AppClient + " 0.1.0")
	if srv.RPC.Attended() {
		t.Error("attended before the app subscribed")
	}
	subscribe(app)
	if got := <-changes; !got || !srv.RPC.Attended() {
		t.Errorf("after the app subscribed: change %v, attended %v", got, srv.RPC.Attended())
	}
	// The debug line reports the number of attended apps.
	if got := logged.String(); !strings.Contains(got, `msg="attended apps" count=1`) {
		t.Errorf("no line of the count after the app subscribed:\n%s", got)
	}
	_ = app.nc.Close()
	select {
	case got := <-changes:
		if got || srv.RPC.Attended() {
			t.Errorf("after the app left: change %v, attended %v", got, srv.RPC.Attended())
		}
		if got := logged.String(); !strings.Contains(got, `msg="attended apps" count=0`) {
			t.Errorf("no line of the count after the app left:\n%s", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no change when the app left")
	}
	_ = cli
}

func TestSessionCallers(t *testing.T) {
	srv := rpctest.Start(t)
	c, h := srv.DialAs(t, api.Caller{Kind: api.CallerKindSession, Login: "e2e@example.com", NodeName: "e2e", Session: "0123456789abcdef"})
	if h.Caller == nil || *h.Caller != api.CallerKindSession {
		t.Fatalf("hello caller = %v, want session", h.Caller)
	}
	if h.Login == nil || *h.Login != "e2e@example.com" || h.NodeName == nil || *h.NodeName != "e2e" || h.DisplayName != nil {
		t.Fatalf("hello = %+v, want the session's login and node, and no display name", h)
	}
	ctx := t.Context()
	if err := c.RPC().Ping(ctx, &api.RPCPingParams{}); err != nil {
		t.Fatalf("rpc.ping: %v", err)
	}
	if _, err := c.Mailbox().List(ctx, &api.MailboxListParams{}); err != nil {
		t.Fatalf("mailbox.list as a session: %v", err)
	}
	// Methods that name files on maild's machine are local only, and answer
	// as a method that does not exist.
	for method, params := range map[string]any{
		"draft.attach": map[string]any{"id": 1, "path": "/etc/passwd"},
		"message.save": map[string]any{"id": 1, "path": "/tmp/x.eml"},
		"kept.save":    map[string]any{"id": 1, "path": "/tmp/x.ics"},
	} {
		if err := c.Call(ctx, method, params, nil); !errors.Is(err, api.ErrMethodNotFound) {
			t.Errorf("%s as a session = %v, want methodNotFound", method, err)
		}
	}

	local := srv.Dial(t)
	if err := local.Call(ctx, "draft.attach", map[string]any{"id": 1, "path": "/nonexistent"}, nil); errors.Is(err, api.ErrMethodNotFound) {
		t.Errorf("draft.attach as local = %v, want it admitted", err)
	}
}

// lockedBuffer is a log's output that a test reads while the server writes.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
