package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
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
	"testing/synctest"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/internal/config"
)

// The page calls the shell by name (frontend/src/shell/core.ts): every name
// it calls is a method of Shell and has the same wire argument count. Every
// method of Shell is used by the page.
func TestShellMethods(t *testing.T) {
	src, err := os.ReadFile("frontend/src/shell/core.ts")
	if err != nil {
		t.Fatal(err)
	}
	// core.ts declares these as flat tuples, one per command. The first
	// element is the method name; the other elements are wire arguments.
	var called []string
	typ := reflect.TypeFor[*Shell]()
	ctx := reflect.TypeFor[context.Context]()
	for _, m := range regexp.MustCompile(`(?m)^\s+\w+: \([^\n]*\) => \["([A-Za-z]+)"([^\]\n]*)\],$`).FindAllSubmatch(src, -1) {
		name := string(m[1])
		called = append(called, name)
		method, ok := typ.MethodByName(name)
		if !ok {
			continue
		}
		want := method.Type.NumIn() - 1 // Go receiver is not a wire argument.
		for i := 1; i < method.Type.NumIn(); i++ {
			if method.Type.In(i) == ctx {
				want--
			} // Wails injects the call context.
		}
		if got := bytes.Count(m[2], []byte(",")); got != want {
			t.Errorf("core.ts sends %d arguments to Shell.%s; Wails expects %d", got, name, want)
		}
	}
	var bound []string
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

func TestHostImportAvailable(t *testing.T) {
	for _, tc := range []struct {
		name, appID, socket string
		want                bool
	}{
		{name: "release with no host files to probe", appID: config.AppID, want: true},
		{name: "release with a custom socket", appID: config.AppID, socket: "/host/maild.sock"},
		{name: "development bundle", appID: devAppID, socket: "/host/maild.sock"},
		{name: "development bundle without a socket override", appID: devAppID},
		{name: "host install"},
		{name: "different Flatpak", appID: "org.other.App"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"FLATPAK_ID": tc.appID, "FROSTMAIL_SOCKET": tc.socket, "HOME": t.TempDir()}
			s := Shell{h: &host{getenv: func(name string) string { return env[name] }}}
			if got := s.HostImportAvailable(); got != tc.want {
				t.Errorf("HostImportAvailable() = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestRoleURL(t *testing.T) {
	if got, err := (role{}).url(); err != nil || got != "/" {
		t.Errorf("no role: %q, %v", got, err)
	}
	draft := int64(7)
	// An event can hold a quote or a script tag; it is a query value, so
	// neither reaches the page as markup or script.
	start := `</script>"onload=x`
	event, err := json.Marshal(map[string]string{"start": start})
	if err != nil {
		t.Fatal(err)
	}
	got, err := role{Compose: &draft, Fresh: true, Event: event}.url()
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
		Compose int64 `json:"compose"`
		Fresh   bool  `json:"fresh"`
		Event   struct {
			Start string `json:"start"`
		} `json:"event"`
	}
	if err := json.Unmarshal([]byte(u.Query().Get("role")), &back); err != nil {
		t.Fatal(err)
	}
	if back.Compose != 7 || !back.Fresh || back.Event.Start != start {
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

func TestEditorOpen(t *testing.T) {
	h := newHost(nil, nil)
	s := Shell{h: h}
	for _, name := range []string{mainWindow, settingsWindow, remindersWindow, activityWindow} {
		h.open[name] = nil // only the registry's names are needed
	}
	if s.EditorOpen() {
		t.Fatal("regular windows are not editors")
	}
	for _, name := range []string{"event-2", "event-new-3", "compose-1"} {
		h.open[name] = nil
		if !s.EditorOpen() {
			t.Errorf("did not find the editor %s", name)
		}
		delete(h.open, name)
	}
	if s.EditorOpen() {
		t.Fatal("no editor remains open")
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
		want launch
	}{
		{nil, launch{}},
		{[]string{"--open-message", "42"}, launch{Message: 42}},
		{[]string{"-x", "--open-message", "42", "y"}, launch{Message: 42}},
		{[]string{"--open-message"}, launch{}},
		{[]string{"--open-message", "-3"}, launch{}},
		{[]string{"--open-message", "x"}, launch{}},
		// The Reply of maild's own notification.
		{[]string{"--reply-message", "42"}, launch{Message: 42, Reply: true}},
		{[]string{"--reply-message"}, launch{}},
		{[]string{"--reply-message", "0"}, launch{}},
		// The first request is the launch's.
		{[]string{"--reply-message", "7", "--open-message", "9"}, launch{Message: 7, Reply: true}},
		{[]string{"--open-message", "x", "--reply-message", "9"}, launch{}},
	}
	for _, c := range cases {
		if got := openRequest(c.args); got != c.want {
			t.Errorf("%v: %+v, want %+v", c.args, got, c.want)
		}
	}
}

// The first launch's request waits for the main window, which takes it once.
func TestStartupMessageOnce(t *testing.T) {
	h := newHost(func(string) string { return "" }, nil)
	h.firstLaunch([]string{"--reply-message", "5"})
	s := &Shell{h: h}
	if got := s.StartupMessage(); got == nil || *got != (launch{Message: 5, Reply: true}) {
		t.Errorf("the first ask: %+v", got)
	}
	if got := s.StartupMessage(); got != nil {
		t.Errorf("the second ask: %+v", got)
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
	// Keep the legacy HTTP entry and the lookalike rejection as policy
	// checks. The Linux desktop app itself serves wails://localhost/.
	for _, u := range []string{"wails://localhost/", "wails://localhost/?role=%7B%7D", "wails://localhost", "about:blank", "about:srcdoc", "http://wails.localhost/"} {
		if !allowNavigation(navigation{URL: u}, "") {
			t.Errorf("%s should be allowed by the policy", u)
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

// A legacy selection must not fall back even when the local socket is live.
func TestLegacyServerSelectionBlocksBridge(t *testing.T) {
	dir := t.TempDir()
	_, socket := listenLocal(t, dir)
	env := map[string]string{"XDG_CONFIG_HOME": dir, "FROSTMAIL_SOCKET": socket, "HOME": dir}
	getenv := func(key string) string { return env[key] }
	path, err := config.AppConfigFile(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const original = `{"unrelated":"preserve me","lodge":"https://mail.example.test"}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHost(getenv, nil)
	nc, id, err := h.connect(t.Context())
	if nc != nil {
		h.forget(id)
		t.Fatal("opened the local mailbox despite the legacy selection")
	}
	if err == nil || !strings.Contains(err.Error(), "server mode was removed") || !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "mail.example.test") {
		t.Fatalf("expected actionable error without the old address, got %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatalf("changed config: %q, %v", data, err)
	}
	for _, cfg := range []string{`{}`, `{"lodge":"","unrelated":true}`} {
		if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
		_, id, err := h.connect(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		h.forget(id)
	}
}

// The user's choice leaves the server: the selection is set aside, only the
// release Flatpak starts a maild, and the bridge then connects.
func TestUseThisComputer(t *testing.T) {
	const original = `{"lodge":"https://mail.example.test"}`
	failed := errors.New("no portal")
	for _, tc := range []struct {
		name, appID, socket, file string
		start                     error
		wantStarts                int
	}{
		{name: "release Flatpak", appID: config.AppID, file: original, wantStarts: 1},
		{name: "maild does not start", appID: config.AppID, file: original, start: failed, wantStarts: 1},
		{name: "development bundle", appID: devAppID, socket: "/host/maild.sock", file: original},
		{name: "host install", file: original},
		{name: "no server selected", appID: config.AppID, file: `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			env := map[string]string{"XDG_CONFIG_HOME": dir, "HOME": dir, "FLATPAK_ID": tc.appID, "FROSTMAIL_SOCKET": tc.socket}
			h := newHost(func(key string) string { return env[key] }, nil)
			path, err := config.AppConfigFile(h.getenv)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
				t.Fatal(err)
			}
			starts := 0
			h.startMaild = func(context.Context) error {
				starts++
				// maild checks the selection itself, so it must be gone.
				if err := config.CheckLocalDesktop(h.getenv); err != nil {
					t.Errorf("maild starts with the selection in place: %v", err)
				}
				return tc.start
			}
			if err := (&Shell{h: h}).UseThisComputer(t.Context()); !errors.Is(err, tc.start) {
				t.Fatalf("UseThisComputer = %v; want %v", err, tc.start)
			}
			if starts != tc.wantStarts {
				t.Errorf("maild was started %d times; want %d", starts, tc.wantStarts)
			}
			kept := path
			if tc.file == original {
				kept = path + ".server"
			}
			if got, err := os.ReadFile(kept); err != nil || string(got) != tc.file {
				t.Errorf("%s = %q, %v; want %q", kept, got, err, tc.file)
			}
		})
	}
}

// startFlatpakMaild runs the launcher's --start-maild, and its error holds
// what the launcher said.
func TestStartFlatpakMaild(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	launcher := func(script string) {
		if err := os.WriteFile(filepath.Join(bin, "frostmail"), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	launcher(`[ "$*" = --start-maild ]`)
	if err := startFlatpakMaild(t.Context()); err != nil {
		t.Fatal(err)
	}
	launcher("echo 'maild did not start' >&2; exit 1")
	if err := startFlatpakMaild(t.Context()); err == nil || !strings.Contains(err.Error(), "maild did not start") {
		t.Fatalf("startFlatpakMaild = %v; want the launcher's words", err)
	}
}

// A window's connection reaches the local socket, carries lines both ways,
// and ends when the app closes its connections.
func TestConnect(t *testing.T) {
	dir := t.TempDir()
	// A Unix socket.
	ln, socket := listenLocal(t, dir)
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
	nc, id, err := h.connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.forget(id) })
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
		t.Error("the connection outlived the shutdown")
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

func TestQuitConsultsBothEventEditors(t *testing.T) {
	h := newHost(nil, nil)
	h.mainCloseWatching.Store(true)
	for _, name := range []string{mainWindow, "compose-2", "event-new-1", "event-42", settingsWindow} {
		h.open[name] = nil
	}
	want := []string{"compose-2", "event-42", "event-new-1", mainWindow}
	if got := h.quitWindows(); !slices.Equal(got, want) {
		t.Fatalf("Quit windows = %v, want %v", got, want)
	}
}

// Quit consults both the contact editor and the compose windows.
func TestQuitWindowsIncludeMainAndCompose(t *testing.T) {
	h := newHost(nil, nil)
	for _, name := range []string{mainWindow, "compose-2", settingsWindow} {
		h.open[name] = nil // only the registry's names are needed
	}
	if got := h.quitWindows(); !slices.Equal(got, []string{"compose-2"}) {
		t.Fatalf("a connecting main page held Quit: %v", got)
	}
	h.mainCloseWatching.Store(true)
	names := h.quitWindows()
	if !slices.Equal(names, []string{"compose-2", mainWindow}) {
		t.Fatalf("Quit windows = %v, want compose and main", names)
	}

	// Both rules hold one Quit: a saved compose draft does not override a
	// contact edit the person kept, and a later Quit can succeed.
	q := newQuitWait(names)
	q.answer("compose-2", true)
	q.answer(mainWindow, false)
	if ok, held := q.result(nil); ok || !slices.Equal(held, []string{mainWindow}) {
		t.Errorf("Keep editing with a saved compose draft: quit %v, held %v", ok, held)
	}
	q = newQuitWait(names)
	q.answer("compose-2", true)
	q.answer(mainWindow, true)
	if ok, held := q.result(nil); !ok || len(held) != 0 {
		t.Errorf("the later Quit: quit %v, held %v", ok, held)
	}
}

func TestQuitWaitsForEverySave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if ok, held := newQuitWait(nil).result(nil); !ok || len(held) != 0 {
			t.Errorf("with no compose window: quit %v, held %v", ok, held)
		}

		q := newQuitWait([]string{"compose-1", "compose-2"})
		q.answer("compose-1", true)
		deadline := time.NewTimer(quitTimeout)
		defer deadline.Stop()
		decided := make(chan bool, 1)
		go func() {
			ok, _ := q.result(deadline.C)
			decided <- ok
		}()
		time.Sleep(quitAckTimeout)
		synctest.Wait()
		select {
		case ok := <-decided:
			t.Fatalf("the Quit was decided (%v) while compose-2 was still saving", ok)
		default:
		}
		q.answer("compose-2", true)
		if ok := <-decided; !ok {
			t.Error("every draft was saved, and the app did not quit")
		}
	})
}

func TestQuitDoesNotWaitForSilentPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newQuitWait([]string{mainWindow})
		q.requestPage(mainWindow, silentQuitWindow{})
		if ok, held := q.result(nil); !ok || len(held) != 0 {
			t.Errorf("a main page that never acknowledged held Quit: quit %v, held %v", ok, held)
		}
	})
}

func TestQuitEventAcknowledgementsArePerWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newQuitWait([]string{"event-1", "event-2"})
		q.requestPage("event-1", silentQuitWindow{})
		q.requestPage("event-2", silentQuitWindow{})
		q.acknowledge("event-1")
		time.Sleep(quitAckTimeout + time.Second)
		synctest.Wait()
		q.mu.Lock()
		first, second := q.waiting["event-1"], q.waiting["event-2"]
		q.mu.Unlock()
		if !first || second {
			t.Errorf("waiting after deadline: acknowledged=%v, silent=%v; want true, false", first, second)
		}
		q.answer("event-1", false)
		if ok, held := q.result(nil); ok || !slices.Equal(held, []string{"event-1"}) {
			t.Errorf("Keep editing: quit %v, held %v", ok, held)
		}
	})
}

func TestQuitWaitsForAcknowledgedAnswer(t *testing.T) {
	for _, saved := range []bool{true, false} {
		t.Run(fmt.Sprintf("saved=%t", saved), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				q := newQuitWait([]string{mainWindow, "compose-1"})
				q.requestPage(mainWindow, silentQuitWindow{})
				q.acknowledge(mainWindow)
				q.answer("compose-1", true)
				deadline := time.NewTimer(quitTimeout)
				defer deadline.Stop()
				type result struct {
					ok   bool
					held []string
				}
				decided := make(chan result, 1)
				go func() {
					ok, held := q.result(deadline.C)
					decided <- result{ok: ok, held: held}
				}()
				// Simulate a response after both deadlines have elapsed.
				time.Sleep(quitTimeout + time.Second)
				synctest.Wait()
				select {
				case got := <-decided:
					t.Fatalf("Quit was decided %+v while the main page's question was open", got)
				default:
				}
				q.answer(mainWindow, saved)
				got := <-decided
				var wantHeld []string
				if !saved {
					wantHeld = []string{mainWindow}
				}
				if got.ok != saved || !slices.Equal(got.held, wantHeld) {
					t.Errorf("the late final answer: got %+v, want quit %t, held %v", got, saved, wantHeld)
				}
			})
		})
	}
}

func TestQuitRaisesSilentComposeInsteadOfQuitting(t *testing.T) {
	for _, saved := range []bool{true, false} {
		q := newQuitWait([]string{mainWindow, "compose-1", "event-1"})
		q.answer(mainWindow, saved)
		q.answer("event-1", false)
		timeout := make(chan time.Time, 1)
		timeout <- time.Time{}
		wantHeld := []string{"compose-1"}
		if !saved {
			wantHeld = append(wantHeld, mainWindow)
		}
		wantHeld = append(wantHeld, "event-1")
		if ok, held := q.result(timeout); ok || !slices.Equal(held, wantHeld) {
			t.Errorf("compose gave no save answer: quit %v, held %v; want Quit held by %v", ok, held, wantHeld)
		}
	}
}

type silentQuitWindow struct{ application.Window }

func (silentQuitWindow) EmitEvent(string, ...any) bool               { return false }
func (silentQuitWindow) DispatchWailsEvent(*application.CustomEvent) {}

func TestLaterQuitRestartsMainAcknowledgementDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHost(nil, nil)
		w := silentQuitWindow{}
		h.open[mainWindow] = w
		h.mainCloseWatching.Store(true)
		q := newQuitWait([]string{mainWindow})
		h.quitting = q
		q.requestPage(mainWindow, w)
		q.acknowledge(mainWindow)
		time.Sleep(quitAckTimeout + time.Second)
		synctest.Wait()
		select {
		case <-q.done:
			t.Fatal("an acknowledgement ended Quit before the contact question was answered")
		default:
		}

		// The main window acknowledged the first Quit, then stopped responding.
		// Even if it unregistered, another Quit must renew its deadline.
		h.mainCloseWatching.Store(false)
		h.quit()
		select {
		case <-q.done:
		case <-time.After(quitAckTimeout + time.Second):
			t.Fatal("a later Quit did not release the silent main window")
		}
	})
}

// A window whose save failed or whose contact edit was kept holds the app open.
func TestQuitIsHeldByAnUnsavedDraft(t *testing.T) {
	never := make(chan time.Time)

	q := newQuitWait([]string{"compose-1", "compose-2"})
	q.answer("compose-2", false)
	q.answer("compose-1", true)
	if ok, held := q.result(never); ok || !slices.Equal(held, []string{"compose-2"}) {
		t.Errorf("a failed save: quit %v, held %v", ok, held)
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

// The main window opens at the size the device kept, and at its first size
// where the kept one is missing or cannot be a window's.
func TestWindowStateSize(t *testing.T) {
	cases := []struct {
		kept          windowState
		width, height int
	}{
		{windowState{}, mainWidth, mainHeight},
		{windowState{Width: 1500, Height: 900}, 1500, 900},
		{windowState{Width: mainMinWidth, Height: mainMinHeight}, mainMinWidth, mainMinHeight},
		{windowState{Width: 300, Height: 900}, mainWidth, mainHeight},
		{windowState{Width: 1500, Height: 100}, mainWidth, mainHeight},
		{windowState{Width: -5, Height: -5}, mainWidth, mainHeight},
		{windowState{Width: 1 << 30, Height: 900}, mainWidth, mainHeight},
	}
	for _, c := range cases {
		if w, h := c.kept.size(); w != c.width || h != c.height {
			t.Errorf("%+v opens at %dx%d, want %dx%d", c.kept, w, h, c.width, c.height)
		}
	}
}

// What the keeper observes is on the device after flush, and the next
// start reads it. A maximized window keeps the size it returns to, and a
// size no window has (hidden, not laid out) is not kept.
func TestWindowKeeper(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frostmail", "window.json")
	if got := readWindowState(path); got != (windowState{}) {
		t.Fatalf("with no file: %+v", got)
	}
	k := newWindowKeeper(path, func(err error) { t.Errorf("keeping: %v", err) })
	k.flush()
	if _, err := os.Stat(path); err == nil {
		t.Error("a window that was never observed was written")
	}

	k.observe(1400, 880, false)
	k.observe(1, 1, false) // hidden: no size
	k.observe(1920, 1048, true)
	k.flush()
	want := windowState{Width: 1400, Height: 880, Maximised: true}
	if got := readWindowState(path); got != want {
		t.Errorf("kept %+v, want %+v", got, want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file: %v, %v", info, err)
	}
	// The next start.
	next := newWindowKeeper(path, nil)
	if got := next.kept(); got != want {
		t.Errorf("the next start reads %+v, want %+v", got, want)
	}
	next.observe(1400, 880, false)
	next.flush()
	if got := readWindowState(path); got != (windowState{Width: 1400, Height: 880}) {
		t.Errorf("after it left the maximized state: %+v", got)
	}

	// A file that is not the app's is no kept state.
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readWindowState(path); got != (windowState{}) {
		t.Errorf("an unreadable file: %+v", got)
	}
}

func TestWindowStateFileIsBesideAppJSON(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"XDG_CONFIG_HOME": dir, "HOME": dir}
	getenv := func(k string) string { return env[k] }
	got, err := windowStateFile(getenv)
	if err != nil {
		t.Fatal(err)
	}
	app, err := config.AppConfigFile(getenv)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Dir(app)
	if filepath.Dir(folder) != dir || !strings.EqualFold(filepath.Base(folder), "frostmail") {
		t.Fatalf("app.json is at %s, want a frostmail folder in %s", app, dir)
	}
	if want := filepath.Join(folder, "window.json"); got != want {
		t.Errorf("the state is kept at %s, want %s", got, want)
	}
}

// The page hands maild's activity entries to the shell as maild sent them,
// and gets each one's line from the one formatter (entry.Line): its source
// by the names the page gave, and its text.
func TestActivityLines(t *testing.T) {
	raw := []byte(`[
		{"seq": 4, "at": "2026-12-02T10:00:00Z", "level": "info", "kind": "connect", "accountId": 1, "service": "imap", "ms": 120},
		{"seq": 5, "at": "2026-12-02T10:00:01Z", "level": "info", "kind": "list", "accountId": 7, "n": 3},
		{"seq": 6, "at": "2026-12-02T10:00:02Z", "level": "warn", "kind": "offline"}
	]`)
	names := activityNames{accounts: map[int64]string{1: "ann@example.com"}, mailboxes: map[int64]string{}, mailboxPaths: map[string]string{}}
	lines, err := activityLines(raw, names)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 {
		t.Fatalf("%d lines for 3 entries", len(lines))
	}
	if lines[0].Seq != 4 || lines[0].Source != "ann@example.com" || !strings.HasPrefix(lines[0].Text, "connected to ") {
		t.Errorf("the first line: %+v", lines[0])
	}
	// An account the page gave no name for is named by its id.
	if lines[1].Seq != 5 || lines[1].Source != "Account 7" || !strings.Contains(lines[1].Text, "3 mailboxes") {
		t.Errorf("the second line: %+v", lines[1])
	}
	// An entry of no account is maild's own.
	if lines[2].Seq != 6 || lines[2].Source != "maild" || lines[2].Text == "" {
		t.Errorf("the third line: %+v", lines[2])
	}

	if _, err := activityLines([]byte(`{"seq":1}`), names); err == nil {
		t.Error("an object passed as the entries")
	}
	if _, err := activityLines([]byte(`[{"seq":"x"}]`), names); err == nil {
		t.Error("an entry that is not one passed")
	}
	many := "[" + strings.Repeat(`{"seq":1,"at":"2026-12-02T10:00:00Z","level":"info","kind":"idle"},`, 500) + `{"seq":1,"at":"2026-12-02T10:00:00Z","level":"info","kind":"idle"}]`
	if _, err := activityLines([]byte(many), names); err == nil || !strings.Contains(err.Error(), "at most 500") {
		t.Errorf("501 entries: %v", err)
	}
	if lines, err := activityLines([]byte(`[]`), names); err != nil || len(lines) != 0 {
		t.Errorf("no entries: %v, %v", lines, err)
	}
}

func TestActivityLinesDraftCopyNames(t *testing.T) {
	raw := []byte(`[
		{"seq": 7, "at": "2026-12-02T10:00:03Z", "level": "warn", "kind": "draftcopykept", "accountId": 1, "path": "INBOX/Drafts", "reason": "notproven"},
		{"seq": 8, "at": "2026-12-02T10:00:04Z", "level": "warn", "kind": "draftcopykept", "accountId": 1, "path": "Unknown/\u0000Drafts\n\u0085", "reason": "notproven"},
		{"seq": 9, "at": "2026-12-02T10:00:05Z", "level": "warn", "kind": "draftcopykept", "accountId": 1, "reason": "notproven"},
		{"seq": 10, "at": "2026-12-02T10:00:06Z", "level": "warn", "kind": "draftcopykept", "accountId": 1, "path": "", "reason": "notproven"}
	]`)
	names := activityNames{
		accounts:     map[int64]string{1: "ann@example.com"},
		mailboxes:    map[int64]string{},
		mailboxPaths: map[string]string{"INBOX/Drafts": "Drafts"},
	}
	lines, err := activityLines(raw, names)
	if err != nil {
		t.Fatal(err)
	}
	reason := "kept a draft's server copy (notProven: not proven to be that copy)"
	want := []string{
		"Drafts: " + reason,
		"Unknown/Drafts: " + reason,
		"a mailbox: " + reason,
		"a mailbox that no longer exists: " + reason,
	}
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d", len(lines), len(want))
	}
	for i := range want {
		if lines[i].Text != want[i] {
			t.Errorf("line %d = %q; want %q", i, lines[i].Text, want[i])
		}
	}
	if strings.ContainsAny(lines[1].Text, "\x00\n\r\u0085") {
		t.Errorf("the unknown path retains a control character: %q", lines[1].Text)
	}
}

// The close-to-tray choice is this computer's: the shell keeps it beside
// app.json, and says whether a panel hosts the tray icon.
func TestTrayChoice(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"XDG_CONFIG_HOME": dir, "HOME": dir}
	s := &Shell{h: newHost(func(k string) string { return env[k] }, nil)}
	got, err := s.TrayChoice()
	if err != nil || got != (TrayChoice{}) {
		t.Fatalf("at first: %+v, %v", got, err)
	}
	if err := s.SetTrayChoice(true); err != nil {
		t.Fatal(err)
	}
	// With no tray icon made, nothing hosts it, whatever the choice.
	if got, err := s.TrayChoice(); err != nil || got != (TrayChoice{On: true}) {
		t.Errorf("after choosing it: %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "frostmail", "close-to-tray")); err != nil {
		t.Errorf("the choice is not beside app.json: %v", err)
	}
	// The same choice is what closing the main window reads; with no tray
	// it still closes.
	if s.h.keepInTray() {
		t.Error("the window would hide with no tray to bring it back")
	}
	if err := s.SetTrayChoice(false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.TrayChoice(); got.On {
		t.Error("the choice stayed on")
	}
}

func TestOpenAttachedPartAndSaveOriginal(t *testing.T) {
	cache, _ := partsCache(t)
	env := map[string]string{
		"FROSTMAIL_CACHE_DIR": filepath.Dir(cache), "FROSTMAIL_DATA_DIR": t.TempDir(),
		"FROSTMAIL_SOCKET": filepath.Join(t.TempDir(), "s"), "XDG_CONFIG_HOME": t.TempDir(),
		"FROSTMAIL_OPEN_LOG": filepath.Join(t.TempDir(), "opens"),
	}
	h := newHost(func(k string) string { return env[k] }, nil)
	s := Shell{h: h}
	const path = "m/1/Forward.EML"
	const raw = "Subject: Forwarded note\r\n\r\nA note.\r\n"
	if err := os.WriteFile(filepath.Join(cache, path), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := s.OpenPart(t.Context(), path, false) // the extension alone is enough
	if err != nil || m == nil || m.Text != "A note." {
		t.Fatalf("open attached mail: %+v, %v", m, err)
	}
	for _, refused := range []string{"m/1/x.svg", "m/1/link.txt", "/etc/passwd"} {
		if _, err := s.OpenPart(t.Context(), refused, false); err == nil {
			t.Errorf("opened %s", refused)
		}
	}
	if _, err := s.OpenPart(t.Context(), "m/1/link.txt", true); err == nil {
		t.Error("an attached-message request read past the cache")
	}
	if _, err := os.Stat(env["FROSTMAIL_OPEN_LOG"]); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the system handler was called, or the log was not testable: %v", err)
	}
	if m, err := s.OpenPart(t.Context(), "m/1/doc.pdf", false); err != nil || m != nil {
		t.Fatalf("open PDF: %+v, %v", m, err)
	}
	if got, err := os.ReadFile(env["FROSTMAIL_OPEN_LOG"]); err != nil || !strings.HasSuffix(string(got), "/m/1/doc.pdf\n") {
		t.Errorf("the PDF did not reach the handler: %q, %v", got, err)
	}
	dest := filepath.Join(t.TempDir(), "saved.eml")
	if err := h.savePart(path, dest); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != raw {
		t.Errorf("save changed the original bytes: %q, %v", got, err)
	}
}

// A part is copied out of the parts cache to the file the user chose, and
// nothing outside the cache is: the path is resolved inside it first.
func TestSavePart(t *testing.T) {
	cache, outside := partsCache(t)
	own := t.TempDir()
	env := map[string]string{"FROSTMAIL_CACHE_DIR": filepath.Dir(cache), "FROSTMAIL_DATA_DIR": t.TempDir(), "FROSTMAIL_SOCKET": filepath.Join(t.TempDir(), "s"), "XDG_CONFIG_HOME": own}
	h := newHost(func(k string) string { return env[k] }, nil)
	dest := filepath.Join(t.TempDir(), "saved.pdf")
	if err := os.WriteFile(dest, []byte("an older file, longer than the part"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.savePart("m/1/doc.pdf", dest); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != "%PDF" {
		t.Errorf("saved %q, %v; want the part's bytes alone", got, err)
	}
	// The save leaves no file of its own beside the one chosen.
	if entries, _ := os.ReadDir(filepath.Dir(dest)); len(entries) != 1 {
		t.Errorf("%d files beside the saved one", len(entries)-1)
	}
	// A save that fails leaves the file that was there: a part that is no
	// file is refused before the chosen file is touched.
	kept := filepath.Join(t.TempDir(), "kept.pdf")
	if err := os.WriteFile(kept, []byte("the user's own file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.savePart("m/1", kept); err == nil {
		t.Error("a directory was saved as a part")
	}
	if got, _ := os.ReadFile(kept); string(got) != "the user's own file" {
		t.Errorf("a failed save left %q in the chosen file", got)
	}
	secret, _ := os.ReadFile(outside)
	for _, path := range []string{"../secret.txt", "m/1/link.txt", "/etc/passwd", "m/1/none.pdf", ""} {
		out := filepath.Join(t.TempDir(), "out")
		if err := h.savePart(path, out); err == nil {
			t.Errorf("%q was saved", path)
		}
		if got, err := os.ReadFile(out); err == nil && bytes.Contains(got, secret) {
			t.Errorf("%q wrote a file from outside the cache", path)
		}
	}
}

// A thumbnail is a PNG the shell drew, within its bounds, of an image part
// of the cache; a part that is no picture, or is outside the cache, has none.
func TestPartThumbnail(t *testing.T) {
	cache, _ := partsCache(t)
	own := t.TempDir()
	env := map[string]string{"FROSTMAIL_CACHE_DIR": filepath.Dir(cache), "FROSTMAIL_DATA_DIR": t.TempDir(), "FROSTMAIL_SOCKET": filepath.Join(t.TempDir(), "s"), "XDG_CONFIG_HOME": own}
	h := newHost(func(k string) string { return env[k] }, nil)
	big := image.NewRGBA(image.Rect(0, 0, 1280, 370))
	var src bytes.Buffer
	if err := png.Encode(&src, big); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "m", "1", "photo.png"), src.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	url, err := h.partThumbnail("m/1/photo.png")
	if err != nil {
		t.Fatal(err)
	}
	data, ok := strings.CutPrefix(url, "data:image/png;base64,")
	if !ok {
		t.Fatalf("the thumbnail is %.40q", url)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width > thumbWidth || cfg.Height > thumbHeight || cfg.Width < 1 {
		t.Errorf("the thumbnail is %d by %d, %v; want at most %d by %d", cfg.Width, cfg.Height, err, thumbWidth, thumbHeight)
	}
	for _, path := range []string{"m/1/doc.pdf", "m/1/x.svg", "../secret.txt", "m/1/link.txt", "m/1/none.png"} {
		if url, err := h.partThumbnail(path); err == nil {
			t.Errorf("%q has a thumbnail: %.40q", path, url)
		}
	}
}

func TestDesktopIdentity(t *testing.T) {
	for _, tc := range []struct {
		flatpak, id, name string
		inFlatpak         bool
	}{
		{"", "org.frostyard.Frostmail", "Frostmail", false},
		{"org.other.App", "org.frostyard.Frostmail", "Frostmail", false},
		{"org.frostyard.Frostmail", "org.frostyard.Frostmail", "Frostmail", true},
		{"org.frostyard.FrostmailDev", "org.frostyard.FrostmailDev", "Frostmail Dev", true},
	} {
		t.Run(tc.flatpak, func(t *testing.T) {
			env := map[string]string{"FLATPAK_ID": tc.flatpak}
			getenv := func(key string) string { return env[key] }
			if id, name := desktopIdentity(getenv); id != tc.id || name != tc.name {
				t.Errorf("desktop identity = %q, %q, want %q, %q", id, name, tc.id, tc.name)
			}
			s := Shell{h: newHost(getenv, nil)}
			if got := s.InFlatpak(); got != tc.inFlatpak {
				t.Errorf("InFlatpak = %v, want %v", got, tc.inFlatpak)
			}
		})
	}
}
