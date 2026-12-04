//go:build integration && windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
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
	native.skip.menu = strings.Contains(skip, "textmenu")
	native.skip.systemMenu = strings.Contains(skip, "sysmenu")
	// A test's press leaves no menu of a web view open on the desktop.
	native.quietMenus = true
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
func press(t *testing.T) { t.Helper(); pressAt(t, 300, 300, "left", 1) }

// pressAt presses a button of the mouse at a point of the main window's
// page, through WebView2's own input.
func pressAt(t *testing.T, x, y int, button string, buttons int) {
	t.Helper()
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	steps := []string{
		fmt.Sprintf(`{"type":"mouseMoved","x":%d,"y":%d,"button":"none"}`, x, y),
		fmt.Sprintf(`{"type":"mousePressed","x":%d,"y":%d,"button":%q,"buttons":%d,"clickCount":1}`, x, y, button, buttons),
		fmt.Sprintf(`{"type":"mouseReleased","x":%d,"y":%d,"button":%q,"buttons":0,"clickCount":1}`, x, y, button),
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

// A web view's own menu, which it shows in a text field, holds editing and
// spelling alone: what WebView2 adds as a browser is taken out before it
// shows. The test presses the right button in a field of its own through
// WebView2's input, and reads from the shell's log what WebView2 filled
// the menu with and what the menu holds after the shell's handler, read
// back from WebView2's own list. No menu is drawn: the tests ask for
// none (native.quietMenus). FROSTMAIL_LIVE_SKIP=textmenu leaves the menu
// as WebView2 fills it, and the test fails on what it then holds.
func TestATextFieldsMenuIsAMailApps(t *testing.T) {
	ready(t)
	ask(t, `const f = document.createElement("input"); f.id = "live-field"; f.value = "speling";
		f.spellcheck = true;
		f.style.cssText = "position:fixed;left:200px;top:200px;width:240px;height:32px;z-index:2147483647";
		document.body.append(f); f.focus(); f.select(); return "ok"`)
	t.Cleanup(func() { ask(t, `document.getElementById("live-field")?.remove(); return "ok"`) })
	from := len(heard(0))
	pressAt(t, 260, 216, "right", 2)
	var menu hearing
	waitFor(t, "the web view's menu", func() bool {
		for _, h := range heard(from) {
			if h.what == "a web view's menu" {
				menu = h
				return true
			}
		}
		return false
	})
	names := func(list string) []string { return strings.Fields(strings.Trim(list, "[]")) }
	had, has := names(menu.had), names(menu.has)
	t.Logf("the field's menu: WebView2 filled it with %v, it holds %v", had, has)
	if len(had) == 0 {
		t.Fatal("WebView2 filled the field's menu with nothing: the press reached no text field")
	}
	for i, name := range has {
		if name == "-" {
			if i == 0 || i == len(has)-1 || has[i-1] == "-" {
				t.Errorf("the menu holds a separator that parts nothing, at %d of %v", i, has)
			}
			continue
		}
		if !menuKept(name) {
			t.Errorf("the menu holds %q, which is the browser's and no text field's", name)
		}
	}
	for _, name := range []string{"cut", "copy", "paste"} {
		if !slices.Contains(has, name) {
			t.Errorf("the menu holds %v, without %q", has, name)
		}
	}
}

var (
	liveUser32       = syscall.NewLazyDLL("user32.dll")
	liveGetMenuState = liveUser32.NewProc("GetMenuState")
	liveEnumWindows  = liveUser32.NewProc("EnumWindows")
)

// popupMenus are the visible menu windows of this process: Windows draws
// a popup menu in a window of the class "#32768".
func popupMenus() []w32.HWND {
	var found []w32.HWND
	callback := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		h := w32.HWND(hwnd)
		if _, pid := w32.GetWindowThreadProcessId(h); pid == os.Getpid() && w32.IsWindowVisible(h) && w32.GetClassName(h) == "#32768" {
			found = append(found, h)
		}
		return 1
	})
	_, _, _ = liveEnumWindows.Call(callback, 0)
	return found
}

// A right click on a title bar, which the page draws, shows Windows' own
// system menu of the window, with the commands the window can take. The
// test asks the shell for the menu as Shell.ShowWindowMenu does, finds
// the menu window Windows then draws, asks it for its menu (MN_GETHMENU)
// and reads each command's state, after having set 2 of them wrongly
// itself. It ends the menu as a click away does (WM_CANCELMODE). The
// page's part, from the right click to the shell's method, is not run
// here: a test program's page cannot call the shell, whose methods have
// another name in a test program. FROSTMAIL_LIVE_SKIP=sysmenu leaves the
// shell's part out, and the test fails on the menu that never shows.
func TestTheTitleBarsMenuIsTheSystemMenu(t *testing.T) {
	ready(t)
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	hwnd := w32.HWND(uintptr(w.NativeWindow()))
	system := w32.GetSystemMenu(hwnd, false)
	if system == 0 {
		t.Fatal("the window has no system menu")
	}
	if open := popupMenus(); len(open) != 0 {
		t.Fatalf("a menu is open before the test: %v", open)
	}
	// What Windows leaves stale when another opens the menu: Restore on
	// and Close off, on a window that is not maximized.
	zoomed := w32.IsZoomed(hwnd)
	_, _, _ = enableMenuItem.Call(uintptr(system), w32.SC_RESTORE, w32.MF_BYCOMMAND|w32.MF_ENABLED)
	_, _, _ = enableMenuItem.Call(uintptr(system), w32.SC_CLOSE, w32.MF_BYCOMMAND|w32.MF_GRAYED)

	live.host.windowMenu(w)
	var popup w32.HWND
	waitFor(t, "the system menu", func() bool {
		open := popupMenus()
		if len(open) == 0 {
			return false
		}
		popup = open[0]
		return true
	})
	t.Cleanup(func() {
		w32.PostMessage(hwnd, w32.WM_CANCELMODE, 0, 0)
		waitFor(t, "the menu's end", func() bool { return len(popupMenus()) == 0 })
	})
	const mnGetHMenu = 0x01E1
	if shown := w32.HMENU(w32.SendMessage(popup, mnGetHMenu, 0, 0)); shown != system {
		t.Errorf("the menu shown is %#x, want the window's system menu %#x", shown, system)
	}
	for command, on := range map[uint32]bool{
		w32.SC_RESTORE: zoomed, w32.SC_MOVE: !zoomed, w32.SC_SIZE: !zoomed, w32.SC_MAXIMIZE: !zoomed,
		w32.SC_MINIMIZE: true, w32.SC_CLOSE: true,
	} {
		state, _, _ := liveGetMenuState.Call(uintptr(system), uintptr(command), w32.MF_BYCOMMAND)
		if int32(state) == -1 {
			t.Errorf("the system menu has no command %#x", command)
			continue
		}
		if grayed := state&w32.MF_GRAYED != 0; grayed == on {
			t.Errorf("command %#x: grayed %v on a window that is maximized %v", command, grayed, zoomed)
		}
	}
	t.Logf("the system menu showed in window %#x, with its commands as a window maximized %v takes them", popup, zoomed)
}

// The web view gives the interface the shell prints by: Windows' own
// print dialog is asked of ICoreWebView2_16. The dialog itself is not
// opened here: it is another process's window, which a test cannot end.
func TestTheWebViewPrintsByTheSystemsDialog(t *testing.T) {
	ready(t)
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	var err error
	application.InvokeSync(func() {
		view, failed := webViewOf(w)
		if failed != nil {
			err = failed
			return
		}
		printer, failed := comAs(view, &iidWebView16)
		if failed != nil {
			err = failed
			return
		}
		_ = comCall(printer, comReleaseMethod)
	})
	if err != nil {
		t.Fatalf("the web view has no ICoreWebView2_16, so the page would print the browser's way: %v", err)
	}
}

// liveScheme is a scheme the test registers for the user, with a program
// that writes each address it is started with to a file: the observer of
// what Windows starts for a link.
const liveScheme = "x-frostmail-live-registered"

// registerScheme registers liveScheme under the user's classes, with a
// handler that appends the address to hits, and removes it at the test's
// end. It returns what reads hits.
func registerScheme(t *testing.T) (hits func() []string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "hits.txt")
	if strings.ContainsAny(file, ` "&^%`) {
		t.Fatalf("the hits file %q has a character the handler's command line cannot carry", file)
	}
	shell := os.Getenv("ComSpec")
	if shell == "" {
		t.Fatal("no ComSpec")
	}
	key := `HKCU\Software\Classes\` + liveScheme
	reg := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("reg.exe", args...).CombinedOutput(); err != nil {
			t.Fatalf("reg %v: %v: %s", args, err, out)
		}
	}
	t.Cleanup(func() { _ = exec.Command("reg.exe", "delete", key, "/f").Run() })
	reg("add", key, "/ve", "/d", "URL:Frostmail live test", "/f")
	reg("add", key, "/v", "URL Protocol", "/d", "", "/f")
	reg("add", key+`\shell\open\command`, "/ve", "/d", shell+` /d /c echo %1>>`+file, "/f")
	return func() []string {
		data, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return strings.Fields(string(data))
	}
}

// A link of a scheme that Windows has a program for starts nothing: the
// shell's handlers receive it and refuse it, as they do a scheme nobody
// has registered. A link that asks for a window reaches the new-window
// handler, which gives it to the opener, and the opener refuses a scheme
// that is not listed; a link that loads in the frame itself reaches the
// navigation handler, which refuses it. With a handler off, WebView2 asks
// the user in a dialog of its own whether to open the program
// (FROSTMAIL_LIVE_SKIP=newwindow and =navigation: no handler receives the
// link, and the test fails on that).
//
// What Windows starts is observed for the test's own scheme, whose
// program writes to a file; the control is Windows starting that program
// when it is asked to, before the presses and after them. For
// ms-settings: and tel:, the schemes of Windows' own, the test observes
// the handlers alone.
func TestALinkOfARegisteredSchemeStartsNothing(t *testing.T) {
	ready(t)
	hits := registerScheme(t)
	start := func(address string) {
		t.Helper()
		if out, err := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address).CombinedOutput(); err != nil {
			t.Fatalf("the control's launch of %q: %v: %s", address, err, out)
		}
		waitFor(t, "the control's launch of "+address, func() bool { return slices.Contains(hits(), address) })
	}
	first, last := liveScheme+":control", liveScheme+":control-after"
	start(first)
	t.Logf("the control: Windows was asked to open %q and started the scheme's program, which wrote %q", first, hits())

	link := func(href, target string) string {
		return `<a href="` + href + `" target="` + target + `" style="position:fixed;inset:0;display:block">link</a>`
	}
	before := opened(t)
	windows := len(live.app.Window.GetAll())
	presses := 0
	for _, c := range []struct{ href, target, want string }{
		{liveScheme + ":blank", "_blank", "a link was not opened"},
		{liveScheme + ":self", "_self", "a navigation was refused"},
		// The frame's sandbox allows no navigation of the window, so the
		// engine need ask no handler.
		{liveScheme + ":top", "_top", ""},
		{"ms-settings:display", "_blank", "a link was not opened"},
		{"ms-settings:display", "_self", "a navigation was refused"},
		{"tel:+15550100", "_blank", "a link was not opened"},
		{"tel:+15550100", "_self", "a navigation was refused"},
	} {
		from := len(heard(0))
		frame(t, link(c.href, c.target), `d.links.length`, true)
		press(t)
		presses++
		got, ok := hears(from)
		switch {
		case c.want == "":
			t.Logf("the link %q, target %s: the handlers received %+v", c.href, c.target, heard(from))
		case !ok:
			t.Errorf("no handler received the link %q, target %s: nothing of the shell's refused it", c.href, c.target)
		case got.what != c.want || got.target != c.href:
			t.Errorf("the link %q, target %s, reached the handlers as %+v, want %q with the address as written", c.href, c.target, got, c.want)
		default:
			t.Logf("the link %q, target %s: %s (%s)", c.href, c.target, got.what, got.why)
		}
	}
	// The presses came first: what one would have started has had the time
	// of this launch by its arrival, and a little more.
	start(last)
	time.Sleep(500 * time.Millisecond)
	if got := hits(); !slices.Equal(got, []string{first, last}) {
		t.Errorf("Windows started the scheme's program with %q, want the 2 controls alone: a link's press started it", got)
	}
	if now := opened(t); len(now) != len(before) {
		t.Errorf("the opener was given %q", now[len(before):])
	}
	if after := len(live.app.Window.GetAll()); after != windows {
		t.Errorf("%d windows after the presses, want %d: a link made a window", after, windows)
	}
	if at := ask(t, `return location.href`); !strings.Contains(at, liveOrigin) {
		t.Errorf("the window left the app for %s", at)
	}
	t.Logf("%d links pressed; the scheme's program wrote %q; the opener's log has %d new lines; %d windows (were %d)",
		presses, hits(), len(opened(t))-len(before), len(live.app.Window.GetAll()), windows)
	ask(t, `document.querySelectorAll("iframe[data-live]").forEach(x=>x.remove()); return 1`)
}
