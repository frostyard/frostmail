//go:build integration && linux

package main

import (
	"context"
	"encoding/json/jsontext"
	"net"
	"os"
	"sync/atomic"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/jsonrpc"
	rpctest "github.com/frostyard/frostmail/internal/jsonrpc/testutil"
)

// closeDraftRPC supplies a fresh reply and observes its writes across the
// real socket without needing IMAP or a running maild process.
type closeDraftRPC struct {
	alreadyGone bool
	updates     atomic.Int32
	deletes     atomic.Int32
}

func (r *closeDraftRPC) Dispatch(_ context.Context, method string, _ jsontext.Value) (any, error) {
	switch method {
	case "rpc.hello", "events.subscribe":
		return struct{}{}, nil
	case "draft.get":
		return api.Draft{ID: 1, AccountID: 1, Kind: api.DraftKindReply, Attachments: []api.DraftAttachment{},
			Content: api.DraftContent{IdentityID: 1, Subject: "Re: Plans", HTML: "<p><br></p><blockquote><p>Saturday?</p></blockquote>",
				To: []api.Address{{Name: "Ann", Address: "ann@example.test"}}, Cc: []api.Address{}, Bcc: []api.Address{}}}, nil
	case "draft.update":
		r.updates.Add(1)
		return struct{}{}, nil
	case "draft.delete":
		r.deletes.Add(1)
		if r.alreadyGone {
			return nil, api.NotFound("draft 1 does not exist")
		}
		return nil, nil
	default:
		return []any{}, nil
	}
}

func TestNativeCloseOfUntouchedReply(t *testing.T) {
	t.Run("discard", func(t *testing.T) { testNativeCloseOfUntouchedReply(t, false) })
	t.Run("already gone", func(t *testing.T) { testNativeCloseOfUntouchedReply(t, true) })
}

func testNativeCloseOfUntouchedReply(t *testing.T, alreadyGone bool) {
	t.Helper()
	ready(t)
	rpc := &closeDraftRPC{alreadyGone: alreadyGone}
	server := jsonrpc.NewServer[api.ErrorCode](jsonrpc.ServerOptions{})
	srv := rpctest.Serve(t, func(ctx context.Context, ln net.Listener) error { return server.Serve(ctx, ln, rpc, nil) })
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })

	if err := live.host.openCompose(1, true, nil); err != nil {
		t.Fatal(err)
	}
	const name = "compose-1"
	w, ok := live.host.window(name)
	if !ok {
		t.Fatal("no compose window")
	}
	t.Cleanup(func() {
		if _, ok := live.host.window(name); ok {
			w.Close()
		}
	})
	waitFor(t, "the live compose editor and its prefilled reply", func() bool {
		if !w.IsVisible() {
			return false
		}
		return askIn(t, w, `return window.__frostmailComposeFresh === true &&
			document.querySelector('[aria-label="Subject"]')?.value === 'Re: Plans' &&
			document.querySelector('[aria-label="Message body"]')?.textContent.includes('Saturday?')`) == "true"
	})
	// Let the page idle past its 500 ms autosave window before asking the
	// desktop to close it, without clicking or editing in the composer.
	if got := askIn(t, w, `await new Promise(resolve => setTimeout(resolve, 750)); return true`); got != "true" {
		t.Fatalf("the editor did not stay open: %s", got)
	}
	w.Close()
	waitFor(t, "the native compose window to close", func() bool { _, ok := live.host.window(name); return !ok })
	if got := rpc.deletes.Load(); got != 1 {
		t.Errorf("native close discarded the untouched reply %d times; want 1", got)
	}
	if got := rpc.updates.Load(); got != 0 {
		t.Errorf("autosave wrote the untouched reply %d times; want 0", got)
	}
}
