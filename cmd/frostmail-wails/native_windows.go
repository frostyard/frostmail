//go:build windows

package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The native side of a window on Windows is WebView2's. Wails v3.0.0 gives
// an app no place to refuse a navigation or a new window: its WebView2
// bindings are internal, and a window gives its window handle alone. So
// the web view is read out of Wails' window by reflection (webViewOf), and
// the handlers of the page's policy are added to it by WebView2's own COM
// calls, with no cgo (docs/design/desktop.md, The Wails client, Windows;
// ADR-0069).
//
// A navigation that is refused when it starts stays out of the window, but
// WebView2 still sends its request (seen with runtime 158.0.4370.45: the
// server was asked 9 ms after the handler had refused). So every request of
// a web view is answered here too, before it leaves: one that is not the
// app's own gets a refusal made in the app, and nothing goes out.
//
// Wails makes a window a new web view when the browser process of the old
// one has exited. The old one's handlers are not on it, so each web view
// also tells of its failure, and the policy is put on the one that follows.
//
// The same read gives 2 things that are no part of the policy: a text
// field's menu, from which what WebView2 adds as a browser is taken out
// (onContextMenu), and Windows' own print dialog for a window's page
// (printPage).
//
// Nothing here is exported: the suite kit takes this file as it takes
// native_linux.go.

type menus struct{}

// The methods of ICoreWebView2 and of its event arguments, by their place
// in the interface (WebView2.h; IUnknown's 3 come first).
const (
	wvAddNavigationStarting      = 7
	wvRemoveNavigationStarting   = 8
	wvAddFrameNavigationStarting = 17
	wvRemoveFrameNavigation      = 18
	wvAddProcessFailed           = 25
	wvRemoveProcessFailed        = 26
	wvCallDevToolsProtocolMethod = 36
	wvAddNewWindowRequested      = 44
	wvRemoveNewWindowRequested   = 45
	wvAddResourceRequested       = 55
	wvRemoveResourceRequested    = 56
	wvAddResourceRequestedFilter = 57

	comQueryMethod   = 0 // IUnknown's
	comReleaseMethod = 2

	// ICoreWebView2_2 goes on where ICoreWebView2 ends.
	wv2GetEnvironment = 67

	argsGetURI = 3 // both arguments' first method

	navigationPutCancel = 8

	newWindowPutHandled         = 6
	newWindowGetIsUserInitiated = 8

	requestedGetRequest  = 3
	requestedPutResponse = 5

	environmentCreateResponse = 4

	failedGetKind       = 3
	failedBrowserExited = 0 // COREWEBVIEW2_PROCESS_FAILED_KIND_BROWSER_PROCESS_EXITED

	// ICoreWebView2_11 goes on where ICoreWebView2_10 ends, and
	// ICoreWebView2_16 where ICoreWebView2_15 ends: each interface holds
	// the methods of the ones before it.
	wv11AddContextMenuRequested    = 100
	wv11RemoveContextMenuRequested = 101
	wv16ShowPrintUI                = 114

	menuArgsGetItems   = 3
	menuArgsPutHandled = 8

	itemsGetCount           = 3
	itemsGetValueAtIndex    = 4
	itemsRemoveValueAtIndex = 5

	itemGetName = 3
	itemGetKind = 8

	menuItemSeparator = 3 // COREWEBVIEW2_CONTEXT_MENU_ITEM_KIND_SEPARATOR
	printDialogSystem = 1 // COREWEBVIEW2_PRINT_DIALOG_KIND_SYSTEM
)

// iidWebView2 is ICoreWebView2_2's id: 9E8F0CF8-E670-4B5E-B2BC-73E061E3184C.
var iidWebView2 = [16]byte{0xF8, 0x0C, 0x8F, 0x9E, 0x70, 0xE6, 0x5E, 0x4B, 0xB2, 0xBC, 0x73, 0xE0, 0x61, 0xE3, 0x18, 0x4C}

// The ids of the later interfaces of a web view that the shell asks for.
var (
	iidWebView11 = guid("0BE78E56-C193-4051-B943-23B460C08BDB") // ICoreWebView2_11: the menu
	iidWebView16 = guid("0EB34DC9-9F91-41E1-8639-95CD5943906B") // ICoreWebView2_16: printing
)

// guid is an interface's id as COM lays it out: its first 3 fields with
// the low byte first. A text that is no id is a mistake of this file.
func guid(text string) [16]byte {
	b, err := hex.DecodeString(strings.ReplaceAll(text, "-", ""))
	if err != nil || len(b) != 16 {
		panic("no interface id: " + text)
	}
	return [16]byte{b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6], b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15]}
}

// comAs asks a COM object for another of its interfaces. The caller
// releases it.
func comAs(object unsafe.Pointer, iid *[16]byte) (unsafe.Pointer, error) {
	out := new(unsafe.Pointer)
	err := comCall(object, comQueryMethod, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(out)))
	runtime.KeepAlive(out)
	if err != nil || *out == nil {
		return nil, errors.Join(err, errors.New("the object has no such interface"))
	}
	return *out, nil
}

// errNoWebView says a window has no web view yet: Wails makes it when the
// window runs.
var errNoWebView = errors.New("the window has no web view yet")

// webViewOf is a window's ICoreWebView2. Wails keeps it in fields it does
// not export: the window's impl, its chromium, its webview. A Wails that
// names them otherwise gets an error that names the field, never a nil
// that would leave a window without its policy (TestTheWebViewIsFound).
func webViewOf(w application.Window) (unsafe.Pointer, error) {
	if native.skip.field {
		return webViewAt(w, "impl", "chromium", "webview of another Wails")
	}
	return webViewAt(w, "impl", "chromium", "webview")
}

// environmentOf is the ICoreWebView2Environment a web view was made in,
// which makes the answer to a refused request. The web view gives it
// itself (ICoreWebView2_2), so nothing of Wails' is read for it. The
// caller releases it.
func environmentOf(view unsafe.Pointer) (unsafe.Pointer, error) {
	second := new(unsafe.Pointer)
	err := comCall(view, comQueryMethod, uintptr(unsafe.Pointer(&iidWebView2)), uintptr(unsafe.Pointer(second)))
	runtime.KeepAlive(second)
	if err != nil || *second == nil {
		return nil, errors.Join(err, errors.New("the web view is no ICoreWebView2_2"))
	}
	environment := new(unsafe.Pointer)
	err = comCall(*second, wv2GetEnvironment, uintptr(unsafe.Pointer(environment)))
	runtime.KeepAlive(environment)
	_ = comCall(*second, comReleaseMethod)
	if err != nil || *environment == nil {
		return nil, errors.Join(err, errors.New("the web view gave no environment"))
	}
	return *environment, nil
}

func webViewAt(w application.Window, path ...string) (unsafe.Pointer, error) {
	window, ok := w.(*application.WebviewWindow)
	if !ok || window == nil {
		return nil, fmt.Errorf("a %T is no web view window", w)
	}
	v := reflect.ValueOf(window).Elem()
	for i, name := range path {
		if v.Kind() != reflect.Struct {
			return nil, fmt.Errorf("wails: %q is in a %s, not a struct", name, v.Kind())
		}
		v = v.FieldByName(name)
		if !v.IsValid() {
			return nil, fmt.Errorf("wails: no field %q on the way to a window's web view", name)
		}
		if v.Kind() == reflect.Interface {
			if v.IsNil() {
				return nil, errNoWebView
			}
			v = v.Elem()
		}
		if v.Kind() != reflect.Pointer {
			return nil, fmt.Errorf("wails: the field %q is a %s, not a pointer", name, v.Kind())
		}
		if v.IsNil() {
			return nil, errNoWebView
		}
		if i == len(path)-1 {
			return v.UnsafePointer(), nil
		}
		v = v.Elem()
	}
	return nil, errors.New("wails: no path to a window's web view")
}

// comCall calls a COM object's method by its place in the interface.
func comCall(object unsafe.Pointer, method int, args ...uintptr) error {
	table := *(*unsafe.Pointer)(object)
	fn := *(*uintptr)(unsafe.Add(table, uintptr(method)*unsafe.Sizeof(uintptr(0))))
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, uintptr(object))
	all = append(all, args...)
	hr, _, _ := syscall.SyscallN(fn, all...)
	if int32(hr) < 0 {
		return fmt.Errorf("method %d: HRESULT 0x%08x", method, uint32(hr))
	}
	return nil
}

// comHandler is a COM object with IUnknown's methods and 1 Invoke: every
// event handler of WebView2 has that shape. The table comes first, as COM
// reads it. A handler lives as long as the app, in native.handlers: the
// web view holds a pointer the collector does not see.
type comHandler struct {
	table  *[4]uintptr
	refs   int32
	event  func(sender, args unsafe.Pointer)
	result func(code uintptr, text *uint16)
}

var (
	comTables     sync.Once
	eventTable    [4]uintptr
	resultTable   [4]uintptr
	coTaskMemFree = syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree")
)

func comQuery(this *comHandler, _ unsafe.Pointer, out *unsafe.Pointer) uintptr {
	if out == nil {
		return 0x80004003 // E_POINTER
	}
	*out = unsafe.Pointer(this)
	this.refs++
	return 0
}

func comAddRef(this *comHandler) uintptr {
	this.refs++
	return uintptr(this.refs)
}

func comRelease(this *comHandler) uintptr {
	if this.refs > 0 {
		this.refs--
	}
	return uintptr(this.refs)
}

func comTablesOnce() {
	comTables.Do(func() {
		query, addRef, release := syscall.NewCallback(comQuery), syscall.NewCallback(comAddRef), syscall.NewCallback(comRelease)
		eventTable = [4]uintptr{query, addRef, release, syscall.NewCallback(func(this *comHandler, sender, args unsafe.Pointer) uintptr {
			this.event(sender, args)
			return 0
		})}
		resultTable = [4]uintptr{query, addRef, release, syscall.NewCallback(func(this *comHandler, code uintptr, text *uint16) uintptr {
			this.result(code, text)
			return 0
		})}
	})
}

// eventHandler makes the handler of an event of the web view.
func eventHandler(fn func(sender, args unsafe.Pointer)) *comHandler {
	comTablesOnce()
	h := &comHandler{table: &eventTable, event: fn}
	native.mu.Lock()
	native.handlers = append(native.handlers, h)
	native.mu.Unlock()
	return h
}

// resultHandler makes the handler of a call's completion: its HRESULT and
// its text.
func resultHandler(fn func(code uintptr, text *uint16)) *comHandler {
	comTablesOnce()
	h := &comHandler{table: &resultTable, result: fn}
	native.mu.Lock()
	native.handlers = append(native.handlers, h)
	native.mu.Unlock()
	return h
}

// comString reads a string a method gives through its first argument, and
// frees it as COM asks.
func comString(object unsafe.Pointer, method int) (string, error) {
	out := new(*uint16)
	err := comCall(object, method, uintptr(unsafe.Pointer(out)))
	runtime.KeepAlive(out)
	if err != nil || *out == nil {
		return "", err
	}
	s := utf16String(*out)
	_, _, _ = coTaskMemFree.Call(uintptr(unsafe.Pointer(*out)))
	return s, nil
}

func utf16String(p *uint16) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}

// comObject reads an object a method gives through its last argument,
// after the arguments before it. The caller releases it.
func comObject(object unsafe.Pointer, method int, args ...uintptr) (unsafe.Pointer, error) {
	out := new(unsafe.Pointer)
	err := comCall(object, method, append(args, uintptr(unsafe.Pointer(out)))...)
	runtime.KeepAlive(out)
	if err != nil || *out == nil {
		return nil, errors.Join(err, errors.New("the method gave no object"))
	}
	return *out, nil
}

// comUint32 reads a number a method gives through its first argument.
func comUint32(object unsafe.Pointer, method int) (uint32, error) {
	out := new(uint32)
	err := comCall(object, method, uintptr(unsafe.Pointer(out)))
	runtime.KeepAlive(out)
	return *out, err
}

func comBool(object unsafe.Pointer, method int) bool {
	out := new(int32)
	err := comCall(object, method, uintptr(unsafe.Pointer(out)))
	runtime.KeepAlive(out)
	return err == nil && *out != 0
}

// The policy's 4 handlers and the menu's, made 1 time: every web view
// takes the same 5.
var (
	policyHandlers    sync.Once
	navigationHandler *comHandler
	newWindowHandler  *comHandler
	requestHandler    *comHandler
	failedHandler     *comHandler
	menuHandler       *comHandler
)

// attached is what a window's web view carries of the policy: the web
// view and the 5 registrations, to take them off the same web view before
// they are added again. The web view is kept to compare, never to call: a
// call goes to the one the window has now.
type attached struct {
	view                                         unsafe.Pointer
	top, frame, newWindow, request, failed, menu int64
}

// native is the host the web views' events reach, and what is attached to
// each window: one app, one host.
var native struct {
	mu       sync.Mutex
	host     *host
	views    map[uint]attached
	started  chan struct{} // closed when the app runs
	handlers []*comHandler
	// skip leaves a handler off, or a window's later web views without
	// the policy, or reads a field Wails does not have, for the tests
	// that prove each is needed; menu leaves a web view's menu as
	// WebView2 fills it, and systemMenu shows no system menu. It is set
	// before the app is made.
	skip struct{ navigation, newWindow, request, later, field, menu, systemMenu bool }
	// quietMenus shows no menu of a web view after it was read: the live
	// tests set it, so a test's press leaves no menu open on the desktop.
	quietMenus bool
}

// webViewOptions gives every web view the sink as its proxy (sink.go):
// WebView2 takes a proxy from its browser arguments alone, which Wails'
// options pass to the environment every window's web view is made in.
func (h *host) webViewOptions(o *application.Options) {
	if h.sink == nil {
		return
	}
	o.Windows.AdditionalBrowserArgs = append(o.Windows.AdditionalBrowserArgs, sinkArguments(h.sink.proxy())...)
}

// watchWindow keeps the page's policy on a window's web view. Wails makes
// the web view when the window runs, which for a window opened before the
// app runs is at the app's start, and makes a new one after the old one's
// browser process has exited. So the policy is put on as soon as the window
// has a web view, again when a web view tells of that failure (onFailed),
// and again after each navigation of the window.
func (h *host) watchWindow(w application.Window, title string) {
	w.RegisterHook(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		h.prepareWindow(w, title)
	})
	native.mu.Lock()
	if native.started == nil {
		started := make(chan struct{})
		native.started = started
		var once sync.Once
		h.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
			once.Do(func() { close(started) })
		})
	}
	started := native.started
	native.mu.Unlock()
	go func() {
		<-started
		// The window runs on the app's thread; its web view is there when
		// that has happened.
		h.awaitPolicy(w.ID(), false)
	}()
}

// awaitPolicy asks until the window's web view has the policy: every 20
// ms, for 10 s. after is true after a web view's failure, when the window
// still has the failed one for a moment: adding to that one fails, which
// is tried again and not told.
func (h *host) awaitPolicy(id uint, after bool) {
	for n := range 500 {
		w, ok := h.app.Window.GetByID(id)
		if !ok {
			return // the window closed
		}
		if h.policyOn(w, after) {
			if after {
				h.app.Logger.Info("the navigation policy is on the window's new web view", "window", w.Name(), "askings", n+1)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.app.Logger.Error("the window got no web view to put the navigation policy on", "window", id)
}

// prepareWindow puts the page's policy on the web view a window has now.
func (h *host) prepareWindow(w application.Window, _ string) { h.policyOn(w, false) }

// policyOn leaves the window's web view with the policy's handlers, 1
// time, and reports whether it is settled. A window with no web view yet
// is left for the next asking, and with again so is a web view that
// refuses them.
func (h *host) policyOn(w application.Window, again bool) (settled bool) {
	native.mu.Lock()
	native.host = h
	known := slices.Collect(maps.Keys(native.views))
	native.mu.Unlock()
	// What a closed window had is forgotten.
	for _, id := range known {
		if _, open := h.app.Window.GetByID(id); !open && id != w.ID() {
			native.mu.Lock()
			delete(native.views, id)
			native.mu.Unlock()
		}
	}
	application.InvokeSync(func() {
		view, err := webViewOf(w)
		if errors.Is(err, errNoWebView) {
			return
		}
		if err != nil {
			// The same error at each asking: Wails keeps the web view
			// elsewhere, and no window has the policy.
			h.app.Logger.Error("the window has no navigation policy", "window", w.Name(), "err", err)
			settled = true
			return
		}
		err = attachPolicy(w.ID(), view)
		if err != nil && again {
			return
		}
		if err != nil {
			h.app.Logger.Error("the window has no navigation policy", "window", w.Name(), "err", err)
		}
		settled = true
	})
	return settled
}

// attachPolicy adds the handlers to a web view, after taking off the ones
// this window's same web view had. A web view that refuses one is not
// kept as the window's: the next asking starts again.
func attachPolicy(id uint, view unsafe.Pointer) error {
	native.mu.Lock()
	if native.views == nil {
		native.views = map[uint]attached{}
	}
	was, skip := native.views[id], native.skip
	native.mu.Unlock()
	if skip.later && was.view != nil && was.view != view {
		return nil
	}
	if was.view == view {
		detachPolicy(was)
	}
	policyHandlers.Do(func() {
		navigationHandler = eventHandler(onNavigation)
		newWindowHandler = eventHandler(onNewWindow)
		requestHandler = eventHandler(onRequest)
		failedHandler = eventHandler(onFailed)
		menuHandler = eventHandler(onContextMenu)
	})
	now := attached{view: view}
	add := func(method int, handler *comHandler, token *int64) error {
		out := new(int64)
		err := comCall(view, method, uintptr(unsafe.Pointer(handler)), uintptr(unsafe.Pointer(out)))
		runtime.KeepAlive(out)
		*token = *out
		return err
	}
	var errs []error
	if !skip.navigation {
		errs = append(errs, add(wvAddNavigationStarting, navigationHandler, &now.top))
		errs = append(errs, add(wvAddFrameNavigationStarting, navigationHandler, &now.frame))
	}
	if !skip.newWindow {
		errs = append(errs, add(wvAddNewWindowRequested, newWindowHandler, &now.newWindow))
	}
	if !skip.request {
		if was.view != view {
			// Every request of the web view is asked about. Wails asks for
			// the same, to serve the app's own files; a filter of this
			// file's own does not lean on that. It is never taken off: that
			// could take Wails' off with it.
			all, _ := syscall.UTF16PtrFromString("*")
			errs = append(errs, comCall(view, wvAddResourceRequestedFilter, uintptr(unsafe.Pointer(all)), 0))
			runtime.KeepAlive(all)
		}
		errs = append(errs, add(wvAddResourceRequested, requestHandler, &now.request))
	}
	errs = append(errs, add(wvAddProcessFailed, failedHandler, &now.failed))
	err := errors.Join(errs...)
	if err == nil {
		// The menu is no part of the policy: a runtime too old to tell of
		// its menus keeps them as they are, and the window its policy.
		if menus, asErr := comAs(view, &iidWebView11); asErr == nil {
			out := new(int64)
			asErr = comCall(menus, wv11AddContextMenuRequested, uintptr(unsafe.Pointer(menuHandler)), uintptr(unsafe.Pointer(out)))
			runtime.KeepAlive(out)
			now.menu = *out
			_ = comCall(menus, comReleaseMethod)
			if asErr != nil {
				now.menu = 0
			}
		}
	}
	if err != nil {
		// Nothing of a refused attempt stays, so the next asking adds
		// each handler 1 time.
		detachPolicy(now)
	}
	native.mu.Lock()
	if err == nil {
		native.views[id] = now
	} else {
		delete(native.views, id)
	}
	native.mu.Unlock()
	return err
}

// detachPolicy takes a web view's registrations off it. One that was never
// made is left out, and one the web view does not know is refused by it.
func detachPolicy(on attached) {
	for method, token := range map[int]int64{
		wvRemoveNavigationStarting: on.top,
		wvRemoveFrameNavigation:    on.frame,
		wvRemoveNewWindowRequested: on.newWindow,
		wvRemoveResourceRequested:  on.request,
		wvRemoveProcessFailed:      on.failed,
	} {
		if token != 0 {
			_ = comCall(on.view, method, uintptr(token))
		}
	}
	if on.menu != 0 {
		if menus, err := comAs(on.view, &iidWebView11); err == nil {
			_ = comCall(menus, wv11RemoveContextMenuRequested, uintptr(on.menu))
			_ = comCall(menus, comReleaseMethod)
		}
	}
}

// onFailed hears that a process of a web view failed. When it is the
// browser process, Wails makes the window a new web view, which has none
// of this one's handlers: the policy is put on that one as soon as the
// window has it. Any other failure leaves the web view, and its handlers,
// in place. Between a new web view's making and the policy, Wails loads
// the app's own address in it.
func onFailed(sender, args unsafe.Pointer) {
	kind := new(uint32)
	*kind = ^uint32(0)
	err := comCall(args, failedGetKind, uintptr(unsafe.Pointer(kind)))
	runtime.KeepAlive(kind)
	if err == nil && *kind != failedBrowserExited {
		return
	}
	native.mu.Lock()
	h := native.host
	if native.skip.later {
		native.mu.Unlock()
		return
	}
	var windows []uint
	for id, on := range native.views {
		if on.view == sender {
			windows = append(windows, id)
			// What follows is a new web view, also at this one's address.
			delete(native.views, id)
		}
	}
	native.mu.Unlock()
	if h == nil {
		return
	}
	for _, id := range windows {
		go h.awaitPolicy(id, true)
	}
}

// onNavigation answers a navigation of a window or of a frame in it: only
// the app loads (allowNavigation). A refusal keeps the window where it is;
// the navigation's request is onRequest's to stop.
func onNavigation(_, args unsafe.Pointer) {
	native.mu.Lock()
	h := native.host
	native.mu.Unlock()
	uri, err := comString(args, argsGetURI)
	dev := ""
	if h != nil {
		dev = h.getenv("FROSTMAIL_DEV_URL")
	}
	if err == nil && allowNavigation(navigation{URL: uri}, dev) {
		return
	}
	// An address that cannot be read is refused with the rest.
	if err := comCall(args, navigationPutCancel, 1); err != nil && h != nil {
		h.app.Logger.Error("a navigation was not refused", "err", err)
	} else if h != nil {
		h.app.Logger.Debug("a navigation was refused", "target", uri)
	}
}

// onRequest answers a request a web view is about to send. The app's own
// are left to Wails, which serves them from the program. Any other gets a
// 403 made here, so it never reaches the network: a refused navigation's
// request, and anything a page asks for that its content security policy
// would have refused too.
func onRequest(sender, args unsafe.Pointer) {
	native.mu.Lock()
	h := native.host
	native.mu.Unlock()
	request := new(unsafe.Pointer)
	err := comCall(args, requestedGetRequest, uintptr(unsafe.Pointer(request)))
	runtime.KeepAlive(request)
	uri := ""
	if err == nil && *request != nil {
		uri, err = comString(*request, argsGetURI)
		_ = comCall(*request, comReleaseMethod)
	}
	dev := ""
	if h != nil {
		dev = h.getenv("FROSTMAIL_DEV_URL")
	}
	if err == nil && allowRequest(uri, dev) {
		return
	}
	if err = refuseRequest(sender, args); err != nil && h != nil {
		h.app.Logger.Error("a request was not refused", "err", err)
	}
}

// refuseRequest gives a request its answer, a 403 with no body, made in
// the environment of the web view that asks.
func refuseRequest(view, args unsafe.Pointer) error {
	environment, err := environmentOf(view)
	if err != nil {
		return err
	}
	defer func() { _ = comCall(environment, comReleaseMethod) }()
	reason, _ := syscall.UTF16PtrFromString("Refused")
	headers, _ := syscall.UTF16PtrFromString("Cache-Control: no-store")
	response := new(unsafe.Pointer)
	err = comCall(environment, environmentCreateResponse, 0, 403,
		uintptr(unsafe.Pointer(reason)), uintptr(unsafe.Pointer(headers)), uintptr(unsafe.Pointer(response)))
	runtime.KeepAlive(reason)
	runtime.KeepAlive(headers)
	runtime.KeepAlive(response)
	if err != nil || *response == nil {
		return errors.Join(err, errors.New("no response was made"))
	}
	err = comCall(args, requestedPutResponse, uintptr(*response))
	_ = comCall(*response, comReleaseMethod)
	return err
}

// onNewWindow answers a request for a new window, as every link of the
// reader's message frame makes: it gets no window, and on the user's own
// press opens in the system's handler after the opener's check (ADR-0036).
// It runs on the window's thread, so the opening does not.
func onNewWindow(_, args unsafe.Pointer) {
	native.mu.Lock()
	h := native.host
	native.mu.Unlock()
	if err := comCall(args, newWindowPutHandled, 1); err != nil && h != nil {
		h.app.Logger.Error("a new window was not refused", "err", err)
	}
	uri, err := comString(args, argsGetURI)
	if err != nil || h == nil {
		return
	}
	h.linkAsked(uri, comBool(args, newWindowGetIsUserInitiated))
}

// onContextMenu hears that a web view is about to show its own menu, which
// it does in a text field. WebView2 fills it as a browser's: beside the
// editing commands and the spelling it has "Import passwords", "More
// tools" and the like. The items a mail app's text field has stay
// (menuKeeps, chrome.go), and the rest are taken out before it shows.
func onContextMenu(_, args unsafe.Pointer) {
	native.mu.Lock()
	h, skip, quiet := native.host, native.skip.menu, native.quietMenus
	native.mu.Unlock()
	items, err := comObject(args, menuArgsGetItems)
	if err != nil {
		return
	}
	defer func() { _ = comCall(items, comReleaseMethod) }()
	read := func() []menuItem {
		count, err := comUint32(items, itemsGetCount)
		if err != nil {
			return nil
		}
		list := make([]menuItem, 0, count)
		for i := range count {
			item, err := comObject(items, itemsGetValueAtIndex, uintptr(i))
			if err != nil {
				// An item that cannot be read is not kept.
				list = append(list, menuItem{})
				continue
			}
			name, _ := comString(item, itemGetName)
			kind, _ := comUint32(item, itemGetKind)
			_ = comCall(item, comReleaseMethod)
			list = append(list, menuItem{name: name, separator: kind == menuItemSeparator})
		}
		return list
	}
	before := read()
	if !skip {
		keep := menuKeeps(before)
		for i := len(keep) - 1; i >= 0; i-- {
			if !keep[i] {
				_ = comCall(items, itemsRemoveValueAtIndex, uintptr(i))
			}
		}
	}
	after := read()
	if len(after) == 0 || quiet {
		// A menu with nothing left is not shown.
		_ = comCall(args, menuArgsPutHandled, 1)
	}
	if h != nil {
		h.app.Logger.Debug("a web view's menu", "had", menuNames(before), "has", menuNames(after))
	}
}

// printPage shows Windows' print dialog for a window's page. The page's
// own way, window.print, shows the browser's dialog, which prints the
// browser's header and footer on every sheet: the date, the page's title,
// the app's address and a page number. It reports whether the dialog was
// asked for; when it was not, the page prints its own way.
func (h *host) printPage(w application.Window) (bool, error) {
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
		err = comCall(printer, wv16ShowPrintUI, printDialogSystem)
		_ = comCall(printer, comReleaseMethod)
	})
	return err == nil, err
}

func (h *host) setTitle(w application.Window, title string) { w.SetTitle(title) }

func (h *host) windowSize(w application.Window) (width, height int) { return w.Size() }

func (h *host) popupMenu(context.Context, application.Window, []MenuEntry, int, int) (string, error) {
	return "", errors.New("the desktop's menus are not built on Windows yet")
}

func decorationSettings() (layout, doubleClick string) { return "", "" }
