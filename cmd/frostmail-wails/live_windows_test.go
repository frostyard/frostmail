//go:build integration && windows

package main

import (
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// liveOrigin is where Wails serves the app's pages on Windows.
const liveOrigin = "http://wails.localhost/"

// liveSocket is a pipe no maild listens at. It is never the user's own
// pipe, which a real install's maild holds.
func liveSocket(string) string {
	return `\\.\pipe\frostmail-live-` + strconv.Itoa(os.Getpid())
}

// liveSetup leaves a handler of the policy off when FROSTMAIL_LIVE_SKIP
// names it: the runs that prove each handler is what refuses.
func liveSetup() {
	skip := os.Getenv("FROSTMAIL_LIVE_SKIP")
	native.skip.navigation = strings.Contains(skip, "navigation")
	native.skip.newWindow = strings.Contains(skip, "newwindow")
	native.skip.request = strings.Contains(skip, "request")
	native.skip.later = strings.Contains(skip, "later")
	native.skip.field = strings.Contains(skip, "field")
}

// wvGetBrowserProcessID is ICoreWebView2's method that gives the id of the
// web view's browser process.
const wvGetBrowserProcessID = 37

// browserOf is the main window's web view and the id of its browser
// process. A window between 2 web views gives an error.
func browserOf(w application.Window) (view unsafe.Pointer, pid uint32, err error) {
	application.InvokeSync(func() {
		view, err = webViewOf(w)
		if err != nil {
			return
		}
		out := new(uint32)
		err = comCall(view, wvGetBrowserProcessID, uintptr(unsafe.Pointer(out)))
		runtime.KeepAlive(out)
		pid = *out
	})
	return view, pid, err
}

// The methods that give a web view's settings, and of ICoreWebView2Settings
// the one that tells whether the developer tools are on (WebView2.h).
const (
	wvGetSettings                 = 3
	settingsGetAreDevToolsEnabled = 11
)

// developerTools reads from a window's web view whether the engine's
// developer tools are on: WebView2's AreDevToolsEnabled, which puts
// "Inspect" in every menu of the web view's own and opens the tools on
// F12.
func developerTools(w application.Window) (on bool, what string, err error) {
	application.InvokeSync(func() {
		var view unsafe.Pointer
		view, err = webViewOf(w)
		if err != nil {
			return
		}
		settings := new(unsafe.Pointer)
		err = comCall(view, wvGetSettings, uintptr(unsafe.Pointer(settings)))
		runtime.KeepAlive(settings)
		if err != nil || *settings == nil {
			err = errors.Join(err, errors.New("the web view gave no settings"))
			return
		}
		defer func() { _ = comCall(*settings, comReleaseMethod) }()
		enabled := new(int32)
		err = comCall(*settings, settingsGetAreDevToolsEnabled, uintptr(unsafe.Pointer(enabled)))
		runtime.KeepAlive(enabled)
		on = *enabled != 0
	})
	return on, "WebView2's AreDevToolsEnabled", err
}

// press clicks the middle of the main window's page through WebView2's
// own input (the DevTools protocol's Input.dispatchMouseEvent, called on
// the web view): a press the web view takes as the user's. It needs no
// pointer of the desktop's, so it presses a window that is not in front.
func press(t *testing.T) {
	t.Helper()
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	steps := []string{
		`{"type":"mouseMoved","x":300,"y":300,"button":"none"}`,
		`{"type":"mousePressed","x":300,"y":300,"button":"left","buttons":1,"clickCount":1}`,
		`{"type":"mouseReleased","x":300,"y":300,"button":"left","buttons":0,"clickCount":1}`,
	}
	results := make(chan uintptr, len(steps))
	var failed error
	application.InvokeSync(func() {
		view, err := webViewOf(w)
		if err != nil {
			failed = err
			return
		}
		method, _ := syscall.UTF16PtrFromString("Input.dispatchMouseEvent")
		for _, step := range steps {
			params, _ := syscall.UTF16PtrFromString(step)
			done := resultHandler(func(code uintptr, _ *uint16) { results <- code })
			err := comCall(view, wvCallDevToolsProtocolMethod,
				uintptr(unsafe.Pointer(method)), uintptr(unsafe.Pointer(params)), uintptr(unsafe.Pointer(done)))
			runtime.KeepAlive(params)
			failed = errors.Join(failed, err)
		}
		runtime.KeepAlive(method)
	})
	if failed != nil {
		t.Fatalf("the press: %v", failed)
	}
	for range steps {
		select {
		case code := <-results:
			if int32(code) < 0 {
				t.Fatalf("the press: HRESULT 0x%08x", uint32(code))
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the press was not taken")
		}
	}
}

// The way to a window's web view goes through fields Wails does not
// export. It finds the main window's, and a Wails that names a field
// otherwise is an error that names the field: never a window that quietly
// has no policy.
func TestTheWebViewIsFound(t *testing.T) {
	ready(t)
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	var view unsafe.Pointer
	var err, wrong error
	application.InvokeSync(func() {
		view, err = webViewOf(w)
		_, wrong = webViewAt(w, "impl", "chromium", "webview2")
	})
	if err != nil || view == nil {
		t.Fatalf("the main window's web view: %v, %v", view, err)
	}
	if wrong == nil || errors.Is(wrong, errNoWebView) || !strings.Contains(wrong.Error(), `"webview2"`) {
		t.Errorf("a field Wails does not have gave %v, want an error that names it", wrong)
	}
	native.mu.Lock()
	on := native.views[w.ID()]
	native.mu.Unlock()
	if on.view != view {
		t.Errorf("the policy is on the web view %v, and the window's is %v", on.view, view)
	}
	t.Logf("the main window's web view is at %v, with the policy's registrations %d, %d, %d and %d", view, on.top, on.frame, on.newWindow, on.request)
}

// Wails makes a window a new web view when the browser process of its web
// view has exited. The new one refuses what the first refused: a link
// still opens outside and makes no window, and the window still loads only
// the app. The browser process is the test's own: its data is in the
// test's folder, and no other app's web view is in it. It runs last: it
// ends the web view the other tests use.
func TestTheNextWebViewRefusesToo(t *testing.T) {
	ready(t)
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	first, pid, err := browserOf(w)
	if err != nil || pid == 0 {
		t.Fatalf("the web view's browser process: %d, %v", pid, err)
	}
	browser, err := os.FindProcess(int(pid))
	if err != nil {
		t.Fatal(err)
	}
	ended := time.Now()
	if err := browser.Kill(); err != nil {
		t.Fatalf("end the browser process %d: %v", pid, err)
	}
	var next unsafe.Pointer
	var nextPID uint32
	waitFor(t, "the window's new web view", func() bool {
		view, now, err := browserOf(w)
		next, nextPID = view, now
		return err == nil && now != 0 && now != pid
	})
	t.Logf("the browser process %d was ended; %d ms later the window had a web view at %v (the first was at %v) in the browser process %d",
		pid, time.Since(ended).Milliseconds(), next, first, nextPID)
	ready(t)
	native.mu.Lock()
	on := native.views[w.ID()]
	native.mu.Unlock()
	if on.view != next {
		t.Errorf("the policy is on the web view %v, and the window's is %v", on.view, next)
	}
	t.Logf("the policy's registrations on it are %d, %d, %d, %d and %d", on.top, on.frame, on.newWindow, on.request, on.failed)
	t.Run("a link", TestALinkOpensOutsideOnThePress)
	t.Run("the window", TestZTheWindowLoadsOnlyTheApp)
}
