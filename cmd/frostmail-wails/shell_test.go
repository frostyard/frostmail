package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// The page calls the shell by name (frontend/src/shell/core.ts): every name
// it calls is a method of Shell, and every method of Shell is one the page
// calls, so neither side keeps a call the other lost.
func TestShellMethods(t *testing.T) {
	src, err := os.ReadFile("frontend/src/shell/core.ts")
	if err != nil {
		t.Fatal(err)
	}
	var called []string
	for _, m := range regexp.MustCompile(`=> \["([A-Za-z]+)"`).FindAllSubmatch(src, -1) {
		called = append(called, string(m[1]))
	}
	var bound []string
	typ := reflect.TypeFor[*Shell]()
	for i := range typ.NumMethod() {
		bound = append(bound, typ.Method(i).Name)
	}
	slices.Sort(called)
	slices.Sort(bound)
	if len(called) == 0 {
		t.Fatal("core.ts names no method: the test reads it wrongly")
	}
	if !slices.Equal(called, bound) {
		t.Errorf("the page calls %v\nShell has    %v", called, bound)
	}
}

func TestRoleURL(t *testing.T) {
	if got, err := (role{}).url(); err != nil || got != "/" {
		t.Errorf("no role: %q, %v", got, err)
	}
	draft := int64(7)
	// A lodge address can hold a quote or a script tag; the key is a query
	// value, so neither reaches the page as markup or script.
	key := `lodge:https://lodge.ts.net</script>"onload=x`
	got, err := role{Compose: &draft, Fresh: true, Maild: &key}.url()
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(got, `<>"`) {
		t.Errorf("the URL holds markup: %s", got)
	}
	u, err := url.Parse(got)
	if err != nil || u.Path != "/" {
		t.Fatalf("%q: %v", got, err)
	}
	var back struct {
		Compose int64  `json:"compose"`
		Fresh   bool   `json:"fresh"`
		Maild   string `json:"maild"`
	}
	if err := json.Unmarshal([]byte(u.Query().Get("role")), &back); err != nil {
		t.Fatal(err)
	}
	if back.Compose != 7 || !back.Fresh || back.Maild != key {
		t.Errorf("the role came back as %+v", back)
	}
}

func TestEventLabel(t *testing.T) {
	for _, ok := range []string{"event-12", "event-12-20261006T100000Z", "event-new-3"} {
		if !eventLabel(ok) {
			t.Errorf("%s is an event window", ok)
		}
	}
	for _, bad := range []string{"", "event-", "main", "settings", "compose-1", "event-1/../main", "event-1 2", "event-é"} {
		if eventLabel(bad) {
			t.Errorf("%q is no event window", bad)
		}
	}
}

func TestSettingsPane(t *testing.T) {
	for _, pane := range settingsPanes {
		if got, err := settingsPane(pane); err != nil || got != pane {
			t.Errorf("%s: %q, %v", pane, got, err)
		}
	}
	if got, err := settingsPane(""); err != nil || got != "" {
		t.Errorf("no pane: %q, %v", got, err)
	}
	for _, bad := range []string{"Accounts", `accounts";alert(1)//`, "nope"} {
		if _, err := settingsPane(bad); err == nil {
			t.Errorf("%q passed as a pane", bad)
		}
	}
}

func TestOnlyTheSettingsWindowClosesWithTheMainWindow(t *testing.T) {
	if got := closesWith(mainWindow); !slices.Equal(got, []string{settingsWindow}) {
		t.Errorf("with main: %v", got)
	}
	for _, name := range []string{settingsWindow, remindersWindow, "compose-1", "event-2"} {
		if got := closesWith(name); len(got) != 0 {
			t.Errorf("with %s: %v", name, got)
		}
	}
}

func TestOpenRequest(t *testing.T) {
	cases := []struct {
		args []string
		want int64
	}{
		{nil, 0},
		{[]string{"--open-message", "42"}, 42},
		{[]string{"-x", "--open-message", "42", "y"}, 42},
		{[]string{"--open-message"}, 0},
		{[]string{"--open-message", "-3"}, 0},
		{[]string{"--open-message", "x"}, 0},
	}
	for _, c := range cases {
		if got := openRequest(c.args); got != c.want {
			t.Errorf("%v: %d, want %d", c.args, got, c.want)
		}
	}
}

func TestNoteMessage(t *testing.T) {
	for _, v := range []any{float64(9), int64(9), "9"} {
		if got := noteMessage(map[string]any{"message": v}); got != 9 {
			t.Errorf("%T: %d", v, got)
		}
	}
	if got := noteMessage(map[string]any{"message": true}); got != 0 {
		t.Errorf("a value that is no id: %d", got)
	}
	if got := noteMessage(nil); got != 0 {
		t.Errorf("no data: %d", got)
	}
}

func partsCache(t *testing.T) (cache, outside string) {
	t.Helper()
	dir := t.TempDir()
	cache = filepath.Join(dir, "cache", "parts")
	if err := os.MkdirAll(filepath.Join(cache, "m", "1"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"m/1/2.png":   "\x89PNG",
		"m/1/x.svg":   `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"m/1/é.txt":   "text",
		"m/1/doc.pdf": "%PDF",
	} {
		if err := os.WriteFile(filepath.Join(cache, filepath.FromSlash(name)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outside = filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(cache, "m", "1", "link.txt")); err != nil {
		t.Fatal(err)
	}
	return cache, outside
}

func TestResolvePart(t *testing.T) {
	cache, _ := partsCache(t)
	if full, status := resolvePart(cache, "m/1/2.png", true); status != http.StatusOK || !strings.HasSuffix(full, filepath.FromSlash("m/1/2.png")) {
		t.Errorf("a part of the cache: %q, %d", full, status)
	}
	cases := []struct {
		rel    string
		strict bool
		want   int
	}{
		{"", true, http.StatusBadRequest},
		{"../secret.txt", true, http.StatusBadRequest},
		{"m/../../secret.txt", true, http.StatusBadRequest},
		{"/etc/passwd", true, http.StatusBadRequest},
		{"m//1/2.png", true, http.StatusBadRequest},
		{"m/./1/2.png", true, http.StatusBadRequest},
		{"m/1/%2e%2e/2.png", true, http.StatusBadRequest},
		{`m\1\2.png`, false, http.StatusBadRequest},
		{"m/1/\x00.png", false, http.StatusBadRequest},
		{"m/1/é.txt", true, http.StatusBadRequest},
		{"m/1/é.txt", false, http.StatusOK},
		{"m/1/none.png", true, http.StatusNotFound},
		// A link inside the cache that leads out of it.
		{"m/1/link.txt", true, http.StatusForbidden},
	}
	for _, c := range cases {
		if _, status := resolvePart(cache, c.rel, c.strict); status != c.want {
			t.Errorf("%q (strict %v): %d, want %d", c.rel, c.strict, status, c.want)
		}
	}
}

func TestMiddleware(t *testing.T) {
	cache, _ := partsCache(t)
	env := map[string]string{"FROSTMAIL_CACHE_DIR": filepath.Dir(cache), "FROSTMAIL_DATA_DIR": t.TempDir(), "FROSTMAIL_SOCKET": filepath.Join(t.TempDir(), "s")}
	h := newHost(func(k string) string { return env[k] }, nil)
	app := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "app") })
	srv := h.middleware(app)
	get := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}

	page := get(http.MethodGet, "/")
	if page.Body.String() != "app" || page.Header().Get("Content-Security-Policy") != appCSP {
		t.Errorf("the app's page: %q under %q", page.Body.String(), page.Header().Get("Content-Security-Policy"))
	}
	// The policy lets no script but the app's run and nothing load from
	// the network.
	for _, want := range []string{"default-src 'self'", "script-src 'self'", "connect-src 'self'", "frame-src 'self'", "object-src 'none'", "form-action 'none'"} {
		if !strings.Contains(appCSP, want) {
			t.Errorf("the app's policy lacks %q", want)
		}
	}
	for _, never := range []string{"unsafe-eval", "http:", "https:", "*"} {
		if strings.Contains(strings.ReplaceAll(appCSP, "style-src 'self' 'unsafe-inline'", ""), never) {
			t.Errorf("the app's policy holds %q", never)
		}
	}

	svg := get(http.MethodGet, "/mailpart/m/1/x.svg")
	if svg.Code != http.StatusOK || svg.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("an SVG part: %d %q", svg.Code, svg.Header().Get("Content-Type"))
	}
	// A part opened directly is passive: its own policy is a sandbox.
	if got := svg.Header().Get("Content-Security-Policy"); got != partCSP || !strings.Contains(got, "sandbox") || !strings.Contains(got, "default-src 'none'") {
		t.Errorf("an SVG part's policy: %q", got)
	}
	if svg.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("a part may be sniffed")
	}
	if png := get(http.MethodGet, "/mailpart/m/1/2.png"); png.Code != http.StatusOK || png.Header().Get("Content-Type") != "image/png" {
		t.Errorf("a PNG part: %d %q", png.Code, png.Header().Get("Content-Type"))
	}
	for path, want := range map[string]int{
		"/mailpart/m/1/none.png":    http.StatusNotFound,
		"/mailpart/m/1/link.txt":    http.StatusForbidden,
		"/mailpart/m/1/%C3%A9.txt":  http.StatusBadRequest,
		"/mailpart/m/1/..%2Fsecret": http.StatusBadRequest,
		"/mailpart/":                http.StatusBadRequest,
		"/mailpart/m/1":             http.StatusNotFound,
	} {
		if got := get(http.MethodGet, path); got.Code != want || strings.Contains(got.Body.String(), "secret") {
			t.Errorf("%s: %d %q, want %d", path, got.Code, got.Body.String(), want)
		}
	}
	if post := get(http.MethodPost, "/mailpart/m/1/2.png"); post.Code != http.StatusMethodNotAllowed {
		t.Errorf("a POST to a part: %d", post.Code)
	}
}

func TestButtons(t *testing.T) {
	cases := []struct {
		layout      string
		left, right []string
	}{
		{"", []string{}, []string{"minimize", "maximize", "close"}},
		{"appmenu:close", []string{}, []string{"close"}},
		{"icon:minimize,maximize,close", []string{}, []string{"minimize", "maximize", "close"}},
		{"close,minimize,maximize:", []string{"close", "minimize", "maximize"}, []string{}},
		{"close:menu", []string{"close"}, []string{}},
		{":", []string{}, []string{}},
		{"menu", []string{}, []string{}},
		{" close , close : close,maximize ", []string{"close"}, []string{"maximize"}},
	}
	for _, c := range cases {
		left, right := buttons(c.layout)
		if !slices.Equal(left, c.left) || !slices.Equal(right, c.right) {
			t.Errorf("%q: %v | %v, want %v | %v", c.layout, left, right, c.left, c.right)
		}
	}
}

func TestDoubleClick(t *testing.T) {
	for action, want := range map[string]string{"": "toggle-maximize", "toggle-maximize": "toggle-maximize", "minimize": "minimize", "lower": "minimize", "none": "none", "menu": "none"} {
		if got := doubleClick(action); got != want {
			t.Errorf("%q: %s, want %s", action, got, want)
		}
	}
}

func TestAccentHex(t *testing.T) {
	cases := []struct {
		value any
		want  string
	}{
		{[]float64{0.2, 0.4, 0.6}, "#336699"},
		{[]any{1.0, 0.0, 0.0}, "#ff0000"},
		{dbus.MakeVariant([]float64{0, 0, 0}), "#000000"},
		{dbus.MakeVariant(dbus.MakeVariant([]float64{1, 1, 1})), "#ffffff"},
		// The portal's "none set" is a color out of range.
		{[]float64{-1, -1, -1}, ""},
		{[]float64{0.5, 0.5}, ""},
		{[]float64{2, 0, 0}, ""},
		{"blue", ""},
		{nil, ""},
	}
	for _, c := range cases {
		if got := accentHex(c.value); got != c.want {
			t.Errorf("%v: %q, want %q", c.value, got, c.want)
		}
	}
}

func TestSpellLanguages(t *testing.T) {
	cases := []struct {
		names, want []string
	}{
		{[]string{"en_US.UTF-8", "en_US", "en.UTF-8", "en", "C"}, []string{"en_US", "en"}},
		{[]string{"C"}, []string{"en_US"}},
		{[]string{"C.UTF-8", "C", "POSIX"}, []string{"en_US"}},
		{nil, []string{"en_US"}},
		{[]string{"de_DE@euro", "de_DE", "de@euro", "de", "C"}, []string{"de_DE", "de"}},
		{[]string{"de_DE.UTF-8@euro"}, []string{"de_DE"}},
		{[]string{"fr_CA.UTF-8", "fr_CA", "fr", "en_GB.UTF-8", "en_GB", "en", "C"}, []string{"fr_CA", "fr", "en_GB", "en"}},
		{[]string{"../x", "en US"}, []string{"en_US"}},
	}
	for _, c := range cases {
		if got := spellLanguages(c.names); !slices.Equal(got, c.want) {
			t.Errorf("%v: %v, want %v", c.names, got, c.want)
		}
	}
}

func TestOnlyTheAppLoads(t *testing.T) {
	for _, u := range []string{"wails://localhost/", "wails://localhost/?role=%7B%7D", "wails://localhost", "about:blank", "about:srcdoc", "http://wails.localhost/"} {
		if !allowNavigation(navigation{URL: u}, "") {
			t.Errorf("%s is the app", u)
		}
	}
	for _, u := range []string{
		"https://example.test/", "http://example.test/", "mailpart://localhost/m/1/2.png",
		"file:///etc/passwd", "wails://evil/", "wails://localhost.evil/", "wails://localhost:8080/",
		"http://wails.localhost.evil/", "http://127.0.0.1:5173/", "javascript:alert(1)", "data:text/html,x", "",
	} {
		if allowNavigation(navigation{URL: u}, "") {
			t.Errorf("%s loaded in a window", u)
		}
	}
	// Nothing makes a window, not even the app's own page.
	if allowNavigation(navigation{URL: "wails://localhost/", NewWindow: true, Gesture: true}, "") {
		t.Error("a page made a window")
	}
	// The development server's origin loads only when it is named.
	if !allowNavigation(navigation{URL: "http://127.0.0.1:5173/src/main.tsx"}, "http://127.0.0.1:5173") {
		t.Error("the development server did not load")
	}
	if allowNavigation(navigation{URL: "http://127.0.0.1:51730/"}, "http://127.0.0.1:5173") {
		t.Error("another port passed as the development server")
	}
}

func TestPump(t *testing.T) {
	var got []string
	err := pump(strings.NewReader("one\ntwo\r\n\nlast"), func(b []byte) error {
		got = append(got, string(b))
		return nil
	})
	if !errors.Is(err, io.EOF) {
		t.Errorf("maild's close: %v", err)
	}
	if !slices.Equal(got, []string{"one", "two", "last"}) {
		t.Errorf("lines: %q", got)
	}
	// A page that stopped listening ends the pump without an error: the
	// app's own end is no lost socket.
	calls := 0
	err = pump(strings.NewReader("one\ntwo\n"), func([]byte) error {
		calls++
		return errors.New("gone")
	})
	if err != nil || calls != 1 {
		t.Errorf("a page that is gone: %v after %d lines", err, calls)
	}
}

// A window's connection reaches the maild app.json and the environment
// name, carries lines both ways, and ends when the app changes its maild.
func TestConnect(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "maild.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	served := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			served <- c
		}
	}()
	env := map[string]string{"FROSTMAIL_SOCKET": socket, "XDG_CONFIG_HOME": filepath.Join(dir, "config"), "FROSTMAIL_DATA_DIR": dir, "FROSTMAIL_CACHE_DIR": dir, "HOME": dir}
	h := newHost(func(k string) string { return env[k] }, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	nc, target, id, err := h.connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.forget(id) })
	if target.Remote() || target.Socket != socket {
		t.Errorf("the target: %+v", target)
	}
	maild := <-served
	t.Cleanup(func() { _ = maild.Close() })
	if _, err := nc.Write([]byte("{\"id\":1}\n")); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(maild).ReadString('\n')
	if err != nil || line != "{\"id\":1}\n" {
		t.Fatalf("maild read %q, %v", line, err)
	}
	if h.ended(id) {
		t.Error("a live connection counts as ended")
	}
	h.closeConnections()
	if !h.ended(id) {
		t.Error("the connection outlived the change of maild")
	}
	if _, err := bufio.NewReader(nc).ReadString('\n'); err == nil {
		t.Error("the connection still reads after the app ended it")
	}
}

func TestInstanceSuffix(t *testing.T) {
	for name, want := range map[string]string{"": "", "dev": ".dev", "shot123": ".shot123", "9lives": ".lives", "a.b-c": ".abc", "…": ".x"} {
		if got := instanceSuffix(func(string) string { return name }); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestWebKitWorkarounds(t *testing.T) {
	set := map[string]string{}
	env := map[string]string{"FROSTMAIL_WEBKIT_SAFE": "1", "WEBKIT_DISABLE_DMABUF_RENDERER": "0"}
	applyWebKitWorkarounds(func(k string) string { return env[k] }, func(k, v string) error { set[k] = v; return nil })
	if len(set) != 1 || set["WEBKIT_SKIA_ENABLE_CPU_RENDERING"] != "1" {
		t.Errorf("set %v: a variable already set stays, the other is set", set)
	}
	set = map[string]string{}
	applyWebKitWorkarounds(func(string) string { return "" }, func(k, v string) error { set[k] = v; return nil })
	if len(set) != 0 {
		t.Errorf("without FROSTMAIL_WEBKIT_SAFE: %v", set)
	}
}

// Quit waits for every compose window's answer, however late, and quits
// only when each said its draft is saved.
func TestQuitWaitsForEverySave(t *testing.T) {
	never := make(chan time.Time)

	if ok, held := newQuitWait(nil).result(never); !ok || len(held) != 0 {
		t.Errorf("with no compose window: quit %v, held %v", ok, held)
	}

	// A window whose save is slow: the Quit is not decided until it
	// answers, and no clock decides it.
	q := newQuitWait([]string{"compose-1", "compose-2"})
	q.answer("compose-1", true)
	decided := make(chan bool, 1)
	go func() {
		ok, _ := q.result(never)
		decided <- ok
	}()
	select {
	case ok := <-decided:
		t.Fatalf("the Quit was decided (%v) while compose-2 was still saving", ok)
	case <-time.After(50 * time.Millisecond):
	}
	q.answer("compose-2", true)
	if ok := <-decided; !ok {
		t.Error("every draft was saved, and the app did not quit")
	}
}

// A window whose save failed, or that never answers, keeps the app open.
func TestQuitIsHeldByAnUnsavedDraft(t *testing.T) {
	never := make(chan time.Time)

	q := newQuitWait([]string{"compose-1", "compose-2"})
	q.answer("compose-2", false)
	q.answer("compose-1", true)
	if ok, held := q.result(never); ok || !slices.Equal(held, []string{"compose-2"}) {
		t.Errorf("a failed save: quit %v, held %v", ok, held)
	}

	// No answer by the timeout: the windows that said nothing hold it.
	q = newQuitWait([]string{"compose-3", "compose-1", "compose-2"})
	q.answer("compose-1", true)
	timeout := make(chan time.Time, 1)
	timeout <- time.Time{}
	if ok, held := q.result(timeout); ok || !slices.Equal(held, []string{"compose-2", "compose-3"}) {
		t.Errorf("silent windows: quit %v, held %v", ok, held)
	}

	// An answer from a window that is not waited for, and a second answer,
	// change nothing: a page cannot answer for another window, or twice.
	q = newQuitWait([]string{"compose-1"})
	q.answer("main", true)
	q.answer("compose-9", true)
	select {
	case <-q.done:
		t.Fatal("another window's answer ended the wait")
	default:
	}
	q.answer("compose-1", false)
	q.answer("compose-1", true)
	if ok, held := q.result(never); ok || !slices.Equal(held, []string{"compose-1"}) {
		t.Errorf("a second answer: quit %v, held %v", ok, held)
	}
}
