//go:build integration && linux

package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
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
	attach      chan<- api.DraftAttachParams
	alreadyGone bool
	deleting    func(context.Context)
	updating    func(context.Context)
	updates     atomic.Int32
	deletes     atomic.Int32
}

func (r *closeDraftRPC) Dispatch(ctx context.Context, method string, params jsontext.Value) (any, error) {
	switch method {
	case "rpc.hello", "events.subscribe":
		return struct{}{}, nil
	case "draft.get":
		var p struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		return api.Draft{ID: p.ID, AccountID: 1, Kind: api.DraftKindReply, Attachments: []api.DraftAttachment{},
			Content: api.DraftContent{IdentityID: 1, Subject: "Re: Plans", HTML: "<p><br></p><blockquote><p>Saturday?</p></blockquote>",
				To: []api.Address{{Name: "Ann", Address: "ann@example.test"}}, Cc: []api.Address{}, Bcc: []api.Address{}}}, nil
	case "draft.attach":
		return r.attachDropped(ctx, params)
	case "draft.update":
		r.updates.Add(1)
		if r.updating != nil {
			r.updating(ctx)
		}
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
	serveLiveCompose(t, rpc)
	return openLiveReply(t, 1)
}

func serveLiveCompose(t *testing.T, rpc *closeDraftRPC) {
	t.Helper()
	ready(t)
	server := jsonrpc.NewServer[api.ErrorCode](jsonrpc.ServerOptions{})
	srv := rpctest.Serve(t, func(ctx context.Context, ln net.Listener) error { return server.Serve(ctx, ln, rpc, nil) })
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
}

func openLiveReply(t *testing.T, id int64) application.Window {
	t.Helper()
	name := fmt.Sprintf("compose-%d", id)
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
	if err := live.host.openCompose(id, true, nil); err != nil {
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

func TestQuitBroadcastWithTwoComposeWindows(t *testing.T) {
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	rpc := &closeDraftRPC{updating: func(ctx context.Context) {
		select {
		case <-release:
		case <-ctx.Done():
		}
	}}
	serveLiveCompose(t, rpc)
	t.Cleanup(unblock)
	windows := []application.Window{openLiveReply(t, 1), openLiveReply(t, 2)}
	t.Cleanup(func() {
		unblock()
		for _, w := range windows {
			w.Close()
		}
		// Close is asynchronous; don't leave windows for the next live test
		// to count or target with xdotool.
		waitFor(t, "both compose windows to leave Wails", func() bool {
			for _, w := range windows {
				if _, open := live.app.Window.GetByName(w.Name()); open {
					return false
				}
			}
			return true
		})
	})
	for _, w := range windows {
		// Capture QuitSaved calls at the runtime binding boundary so we can
		// observe every reply without ending the shared GTK test process.
		if got := askIn(t, w, `window.liveQuit = { events: 0, answers: [] };
			const dispatch = window._wails.dispatchWailsEvent;
			window._wails.dispatchWailsEvent = (event) => {
				if (event.name === 'frostmail:quitting') window.liveQuit.events++;
				dispatch(event);
			};
			const fetchRuntime = window.fetch;
			window.fetch = (url, init) => {
				const args = typeof init?.body === 'string' ? JSON.parse(init.body).args : undefined;
				if (args?.methodName !== 'main.Shell.QuitSaved') return fetchRuntime(url, init);
				window.liveQuit.answers.push(args.args[0]);
				return Promise.resolve(Response.json(null));
			};
			const subject = document.querySelector('[aria-label="Subject"]');
			subject.focus();
			subject.select();
			return document.execCommand('insertText', false, 'Edited before Quit');`); got != "true" {
			t.Fatalf("could not edit %s: %s", w.Name(), got)
		}
	}
	// This is how host.quit sends the event: every editor gets both emits.
	for _, w := range windows {
		w.EmitEvent(eventQuitting)
	}
	waitFor(t, "both edited drafts to reach maild", func() bool { return rpc.updates.Load() >= 2 })
	for _, w := range windows {
		got := askIn(t, w, `while (window.liveQuit.events < 2) {
			await new Promise(resolve => requestAnimationFrame(resolve));
		}
		return window.liveQuit;`)
		if got != `{"events":2,"answers":[]}` {
			t.Errorf("%s answered Quit before maild saved its draft: %s", w.Name(), got)
		}
	}
	unblock()
	for _, w := range windows {
		got := askIn(t, w, `while (window.liveQuit.answers.length < 2) {
			await new Promise(resolve => requestAnimationFrame(resolve));
		}
		return window.liveQuit.answers;`)
		if got != `[true,true]` {
			t.Errorf("%s did not give both events the successful save result: %s", w.Name(), got)
		}
	}
	if updates, deletes := rpc.updates.Load(), rpc.deletes.Load(); updates != 2 || deletes != 0 {
		t.Errorf("Quit performed updates=%d deletes=%d; want one save per window and no deletes", updates, deletes)
	}
}
