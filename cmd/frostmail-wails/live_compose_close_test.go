//go:build integration && linux

package main

import (
	"context"
	"encoding/json/jsontext"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/jsonrpc"
	rpctest "github.com/frostyard/frostmail/internal/jsonrpc/testutil"
)

// closeDraftRPC supplies a fresh reply and observes its writes across the
// real socket without needing IMAP or a running maild process.
type closeDraftRPC struct {
	alreadyGone bool
	deleting    func(context.Context)
	updates     atomic.Int32
	deletes     atomic.Int32
}

func (r *closeDraftRPC) Dispatch(ctx context.Context, method string, _ jsontext.Value) (any, error) {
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
		if r.deleting != nil {
			r.deleting(ctx)
		}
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
	rpc := &closeDraftRPC{alreadyGone: alreadyGone}
	w := openLiveCompose(t, rpc)
	// Let the page idle past its 500 ms autosave window before asking the
	// desktop to close it, without clicking or editing in the composer.
	if got := askIn(t, w, `await new Promise(resolve => setTimeout(resolve, 750)); return true`); got != "true" {
		t.Fatalf("the editor did not stay open: %s", got)
	}
	w.Close()
	waitFor(t, "the native compose window to close", func() bool { _, ok := live.host.window(w.Name()); return !ok })
	if got := rpc.deletes.Load(); got != 1 {
		t.Errorf("native close discarded the untouched reply %d times; want 1", got)
	}
	if got := rpc.updates.Load(); got != 0 {
		t.Errorf("autosave wrote the untouched reply %d times; want 0", got)
	}
}

func openLiveCompose(t *testing.T, rpc *closeDraftRPC) application.Window {
	t.Helper()
	ready(t)
	server := jsonrpc.NewServer[api.ErrorCode](jsonrpc.ServerOptions{})
	srv := rpctest.Serve(t, func(ctx context.Context, ln net.Listener) error { return server.Serve(ctx, ln, rpc, nil) })
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })

	const name = "compose-1"
	watching := make(chan struct{}, 1)
	off := live.app.Event.On(eventComposeCloseState, func(e *application.CustomEvent) {
		if e.Sender == name && e.Data == "watch" {
			select {
			case watching <- struct{}{}:
			default:
			}
		}
	})
	defer off()
	if err := live.host.openCompose(1, true, nil); err != nil {
		t.Fatal(err)
	}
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
	select {
	case <-watching:
	case <-time.After(8 * time.Second):
		t.Fatal("the compose page did not begin watching for native close")
	}
	return w
}

func TestNativeCloseWithNoComposePageResponse(t *testing.T) {
	rpc := &closeDraftRPC{}
	w := openLiveCompose(t, rpc)
	// The real editor is watching for Close. Drop only the native close
	// event before it reaches that editor, as if its renderer stopped.
	if got := askIn(t, w, `const dispatch = window._wails.dispatchWailsEvent;
		window._wails.dispatchWailsEvent = (event) => {
			if (event.name !== 'frostmail:compose-close') dispatch(event);
		};
		return typeof dispatch === 'function'`); got != "true" {
		t.Fatalf("could not mute the compose page's Close response: %s", got)
	}
	requested := make(chan struct{}, 1)
	offRequest := live.app.Event.On(eventComposeClose, func(e *application.CustomEvent) {
		if e.Sender == w.Name() {
			select {
			case requested <- struct{}{}:
			default:
			}
		}
	})
	t.Cleanup(offRequest)
	closed := liveNativeClosing(t, w)

	w.Close()
	select {
	case <-requested:
	case <-time.After(8 * time.Second):
		t.Fatal("did not see the native close request sent to the editor")
	}
	select {
	case <-closed:
	case <-time.After(8 * time.Second):
		t.Fatal("the native compose window stayed open without a response")
	}
	if _, open := live.host.window(w.Name()); open {
		t.Error("the closed compose window is still registered")
	}
	if updates, deletes := rpc.updates.Load(), rpc.deletes.Load(); updates != 0 || deletes != 0 {
		t.Errorf("the unresponsive editor wrote to maild: updates=%d deletes=%d", updates, deletes)
	}
}

func TestNativeCloseWaitsForRespondingComposer(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	w := openLiveCompose(t, &closeDraftRPC{deleting: func(ctx context.Context) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
	}})
	t.Cleanup(unblock)
	closed := liveNativeClosing(t, w)
	w.Close()
	select {
	case <-started:
	case <-time.After(8 * time.Second):
		t.Fatal("the compose page did not start discarding the draft")
	}
	select {
	case <-closed:
		t.Fatal("the native close timeout ended a responsive editor's pending discard")
	case <-time.After(composeCloseTimeout + 250*time.Millisecond):
	}
	unblock()
	select {
	case <-closed:
	case <-time.After(8 * time.Second):
		t.Fatal("the compose window did not finish closing after discard")
	}
}

func liveNativeClosing(t *testing.T, w application.Window) <-chan struct{} {
	t.Helper()
	closed := make(chan struct{}, 1)
	unlisten := w.OnWindowEvent(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !e.IsCancelled() {
			select {
			case closed <- struct{}{}:
			default:
			}
		}
	})
	t.Cleanup(unlisten)

	return closed
}
