//go:build integration

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/internal/render"
)

// The live tests run the real app in a real window: a GTK 4 window under
// Xvfb (make wails-live), or a WebView2 window on a Windows desktop
// (scripts/wails-live.ps1). They show the page under the app's policy, the
// reader's frame as MessageFrame makes it, and the web view's navigation
// policy (native_linux.go, native_windows.go). No maild runs: the window
// shows that it is connecting, which is the app's own page all the same.
// What differs by platform is in live_linux_test.go and
// live_windows_test.go: the app's origin, the socket no maild is at, and
// the press.

var live struct {
	app  *application.App
	host *host
	open string // FROSTMAIL_OPEN_LOG

	mu      sync.Mutex
	answers map[string]chan string
	next    int
	// asked is what the web views asked of their proxy, in order: the
	// sink, which the tests open with observe as what takes a connection.
	asked []string
	// heard is what the web view's handlers received and decided, in
	// order, as the shell logs it (listen).
	heard []hearing
}

// hearing is a link or a navigation that a handler of the web view's
// received: its address as the handler got it, and what became of it.
type hearing struct {
	what   string // "a link opens", "a link was not opened", "a navigation was refused"
	target string
	why    string
	// For "a web view's menu": the items WebView2 filled it with, and the
	// ones it shows, as the log writes them.
	had, has string
}

// listen is the app's log with the handlers' lines kept for the tests.
// Every other line goes on to the log it wraps.
type listen struct{ next slog.Handler }

func (l listen) Enabled(context.Context, slog.Level) bool { return true }

func (l listen) Handle(ctx context.Context, r slog.Record) error {
	switch r.Message {
	case "a link opens", "a link was not opened", "a navigation was refused", "a web view's menu":
		h := hearing{what: r.Message}
		r.Attrs(func(a slog.Attr) bool {
			switch a.Key {
			case "target":
				h.target = a.Value.String()
			case "why":
				h.why = a.Value.String()
			case "had":
				h.had = a.Value.String()
			case "has":
				h.has = a.Value.String()
			}
			return true
		})
		live.mu.Lock()
		live.heard = append(live.heard, h)
		live.mu.Unlock()
	}
	if !l.next.Enabled(ctx, r.Level) {
		return nil
	}
	return l.next.Handle(ctx, r)
}

func (l listen) WithAttrs(attrs []slog.Attr) slog.Handler { return listen{l.next.WithAttrs(attrs)} }
func (l listen) WithGroup(name string) slog.Handler       { return listen{l.next.WithGroup(name)} }

func heard(from int) []hearing {
	live.mu.Lock()
	defer live.mu.Unlock()
	return slices.Clone(live.heard[min(from, len(live.heard)):])
}

// liveEngineRefuses are the links of the link test that the engine refuses
// by itself, before it asks a handler: WebKitGTK and WebView2 both, found
// by running the test. The opener's refusal of a file address is held by
// its own tests (internal/desktop/opener).
var liveEngineRefuses = []string{"file:///etc/passwd"}

// hears waits for the first thing the handlers receive after from, and
// returns it: what a press did reach them as. ok is false when they had
// received nothing 3 s later.
func hears(from int) (h hearing, ok bool) {
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got := heard(from); len(got) > 0 {
			return got[0], true
		}
	}
	return hearing{}, false
}

// noPolicy answers as next does, without the content security policy:
// FROSTMAIL_LIVE_SKIP=csp, the run that proves the policy is what keeps a
// message's request in.
type noPolicy struct{ http.ResponseWriter }

func (w noPolicy) WriteHeader(code int) {
	w.Header().Del("Content-Security-Policy")
	w.ResponseWriter.WriteHeader(code)
}

func (w noPolicy) Write(b []byte) (int, error) {
	w.Header().Del("Content-Security-Policy")
	return w.ResponseWriter.Write(b)
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "frostmail-live-")
	if err != nil {
		panic(err)
	}
	live.open = filepath.Join(dir, "opened.log")
	env := map[string]string{
		"FROSTMAIL_SOCKET":    liveSocket(dir),
		"FROSTMAIL_DATA_DIR":  filepath.Join(dir, "data"),
		"FROSTMAIL_CACHE_DIR": filepath.Join(dir, "cache"),
		"XDG_CONFIG_HOME":     filepath.Join(dir, "config"),
		"HOME":                dir,
		// Windows' places for the app's files, which a real install has.
		"APPDATA":            filepath.Join(dir, "appdata"),
		"LOCALAPPDATA":       filepath.Join(dir, "localappdata"),
		"FROSTMAIL_OPEN_LOG": live.open,
		"FROSTMAIL_INSTANCE": "live" + strconv.Itoa(os.Getpid()),
	}
	getenv := func(k string) string {
		if v, ok := env[k]; ok {
			return v
		}
		return os.Getenv(k)
	}
	dist, err := fs.Sub(embedded, "frontend/dist")
	if err != nil {
		panic(err)
	}
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		fmt.Fprintln(os.Stderr, "the live tests need the built UI: run make wails-ui first")
		os.Exit(1)
	}
	live.answers = map[string]chan string{}
	liveSetup()
	live.host = newHost(getenv, nil)
	// FROSTMAIL_LIVE_SKIP=proxy leaves the web views without the sink: the
	// run that proves the sink is what keeps a connection in.
	noSink := strings.Contains(os.Getenv("FROSTMAIL_LIVE_SKIP"), "proxy")
	if live.host.sink, err = openSink(observe); err != nil {
		panic(err)
	}
	live.app, err = newApp(live.host, dist, func(o *application.Options) {
		if noSink {
			o.Windows.AdditionalBrowserArgs = nil
		}
		o.Logger = slog.New(listen{slog.Default().Handler()})
		if strings.Contains(os.Getenv("FROSTMAIL_LIVE_SKIP"), "csp") {
			policy := o.Assets.Middleware
			o.Assets.Middleware = func(next http.Handler) http.Handler {
				with := policy(next)
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { with.ServeHTTP(noPolicy{w}, r) })
			}
		}
		// go test gives the main package its import path, while the production
		// binary binds the shell under "main". Route these calls to the same
		// real methods in the live test binary.
		policy := o.Assets.Middleware
		bindingName := reflect.TypeFor[Shell]().PkgPath() + ".Shell."
		o.Assets.Middleware = func(next http.Handler) http.Handler {
			with := policy(next)
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == "/wails/runtime" {
					body, err := io.ReadAll(r.Body)
					if err != nil {
						http.Error(w, err.Error(), http.StatusBadRequest)
						return
					}
					_ = r.Body.Close()
					body = bytes.Replace(body, []byte(`"methodName":"main.Shell.ComposeDraft"`),
						[]byte(`"methodName":"`+bindingName+`ComposeDraft"`), 1)
					r.Body = io.NopCloser(bytes.NewReader(body))
					r.ContentLength = int64(len(body))
				}
				with.ServeHTTP(w, r)
			})
		}
		// What a page posts that is not Wails' own: the tests' answers.
		o.RawMessageHandler = func(_ application.Window, message string, _ *application.OriginInfo) {
			rest, ok := strings.CutPrefix(message, "live:")
			if !ok {
				return
			}
			id, value, _ := strings.Cut(rest, ":")
			live.mu.Lock()
			answer := live.answers[id]
			delete(live.answers, id)
			live.mu.Unlock()
			if answer != nil {
				answer <- value
			}
		}
	})
	if err != nil {
		panic(err)
	}
	if noSink {
		live.host.sink = nil
	}
	code := make(chan int, 1)
	go func() {
		c := m.Run()
		live.app.Quit()
		code <- c
	}()
	if err := live.app.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "frostmail:", err)
		os.Exit(1)
	}
	c := <-code
	// What the web views asked of the sink that was for no loopback
	// address: no test asks for one, so these are the engine's own.
	var own []string
	for _, line := range asked(0) {
		if line != "a connection with no request" && !strings.Contains(line, "127.0.0.1:") {
			own = append(own, line)
		}
	}
	fmt.Printf("live: the sink was asked for %d connections in all; those for no loopback address: %q\n", len(asked(0)), own)
	_ = os.RemoveAll(dir)
	os.Exit(c)
}

// ask runs a script in the main window's page and returns the JSON of the
// value its promise resolves to. The script is the body of an async
// function.
func ask(t *testing.T, script string) string {
	t.Helper()
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	return askWindow(t, w, script)
}

func askWindow(t *testing.T, w application.Window, script string) string {
	t.Helper()
	live.mu.Lock()
	live.next++
	id := strconv.Itoa(live.next)
	answer := make(chan string, 1)
	live.answers[id] = answer
	live.mu.Unlock()
	w.ExecJS(fmt.Sprintf(`(async()=>{%s})().then(v=>JSON.stringify(v===undefined?null:v),e=>JSON.stringify({error:String(e)})).then(v=>window._wails.invoke("live:%s:"+v));`, script, id))
	select {
	case v := <-answer:
		return v
	case <-time.After(20 * time.Second):
		t.Fatalf("the page did not answer: %s", script)
		return ""
	}
}

// ready waits for the app's page: its root has rendered.
func ready(t *testing.T) {
	t.Helper()
	readyPage(t, mainWindow, "true")
}

func readyPage(t *testing.T, name, condition string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		w, ok := live.host.window(name)
		if ok && w.NativeWindow() != nil {
			live.mu.Lock()
			live.next++
			id := strconv.Itoa(live.next)
			answer := make(chan string, 1)
			live.answers[id] = answer
			live.mu.Unlock()
			w.ExecJS(fmt.Sprintf(`if(window._wails&&document.querySelector("#root")&&document.querySelector("#root").children.length>0&&(%s))window._wails.invoke("live:%s:true");`, condition, id))
			select {
			case <-answer:
				return
			case <-time.After(250 * time.Millisecond):
				live.mu.Lock()
				delete(live.answers, id)
				live.mu.Unlock()
			}
		} else {
			time.Sleep(50 * time.Millisecond)
		}
	}
	t.Fatal("the app's page did not render")
}

// firstLine tells what a connection sent first: an HTTP request's method
// and target, a TLS hello, or nothing in the time it had.
func firstLine(c net.Conn) string {
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	r := bufio.NewReader(io.LimitReader(c, 8192))
	if b, err := r.Peek(1); err != nil {
		return ""
	} else if b[0] == 0x16 {
		return "a TLS hello"
	}
	line, err := r.ReadString('\n')
	if parts := strings.Fields(line); err == nil && len(parts) == 3 {
		return parts[0] + " " + parts[1]
	}
	return "bytes that are no request"
}

// record adds a connection to a list under live.mu, with what it sent
// once that is known.
func record(list *[]string, c net.Conn) {
	const silent = "a connection with no request"
	live.mu.Lock()
	i := len(*list)
	*list = append(*list, silent)
	live.mu.Unlock()
	if line := firstLine(c); line != "" {
		live.mu.Lock()
		(*list)[i] = line
		live.mu.Unlock()
	}
	_ = c.Close()
}

// observe is the sink's side in the live tests: it records what each
// connection of a web view asked of its proxy, and sends nothing on, as
// the app's own sink does not. A request to any name comes here, whether
// or not the name exists, and so does a connection that a hint of the
// page's opens with no request.
func observe(c net.Conn) { record(&live.asked, c) }

func asked(from int) []string {
	live.mu.Lock()
	defer live.mu.Unlock()
	return slices.Clone(live.asked[min(from, len(live.asked)):])
}

// canary is a loopback port that records every connection made to it:
// what a message must never reach. The sink stands between it and the web
// views, so a web view that reaches it has a route past its proxy.
type canary struct {
	origin string // http://127.0.0.1:port
	addr   string
	mark   int // how much the web views had asked of the sink at its start
	direct []string
}

func newCanary(t *testing.T) *canary {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &canary{origin: "http://" + ln.Addr().String(), addr: ln.Addr().String(), mark: len(asked(0))}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go record(&c.direct, conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return c
}

// reached is every connection made to the canary itself.
func (c *canary) reached() []string {
	live.mu.Lock()
	defer live.mu.Unlock()
	return slices.Clone(c.direct)
}

// asked is what the web views asked of the sink since the canary's start.
func (c *canary) asked() []string { return asked(c.mark) }

// seen is every HTTP request a web view made for the canary, as "GET
// /path": one that reached it, and one that was asked of the sink.
func (c *canary) seen() []string {
	var hits []string
	for _, line := range c.reached() {
		if method, path, ok := strings.Cut(line, " /"); ok && !strings.Contains(method, " ") {
			hits = append(hits, method+" /"+path)
		}
	}
	for _, line := range c.asked() {
		if method, path, ok := strings.Cut(line, " "+c.origin); ok {
			hits = append(hits, method+" "+path)
		}
	}
	return hits
}

// enginesOwn is what an engine asks its proxy for with no page asking:
// WebView2's runtime, once for each browser process. Anything else that
// no test names fails the test that sees it.
var enginesOwn = []string{"CONNECT config.edge.skype.com:443"}

// strangers is what the web views asked of the sink since the canary's
// start that is a request, is not for the canary, and is not the
// engine's own.
func strangers(c *canary) []string {
	var out []string
	for _, line := range c.asked() {
		if line == "a connection with no request" || strings.Contains(line, c.addr) || slices.Contains(enginesOwn, line) {
			continue
		}
		out = append(out, line)
	}
	return out
}

// waitFor polls until ok, or fails with what at the deadline.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func opened(t *testing.T) []string {
	t.Helper()
	f, err := os.Open(live.open)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var lines []string
	for s := bufio.NewScanner(f); s.Scan(); {
		lines = append(lines, s.Text())
	}
	return lines
}

// frame shows html in the frame MessageFrame makes (sandboxed without
// scripts, with popups for its links), waits for its load and 2 frames of
// drawing, and returns what probe, an expression over the frame's document
// d, evaluates to. keep leaves the frame over the whole window.
func frame(t *testing.T, html, probe string, keep bool) string {
	t.Helper()
	doc, err := json.Marshal(html)
	if err != nil {
		t.Fatal(err)
	}
	remove := "f.remove();"
	if keep {
		remove = ""
	}
	return ask(t, fmt.Sprintf(`
		document.querySelectorAll("iframe[data-live]").forEach(x=>x.remove());
		const f=document.createElement("iframe");
		f.setAttribute("sandbox","allow-same-origin allow-popups");
		f.setAttribute("data-live","");
		f.referrerPolicy="no-referrer";
		f.style.cssText="position:fixed;inset:0;width:100vw;height:100vh;border:0;background:#fff;z-index:2147483647";
		const loaded=new Promise(r=>f.addEventListener("load",r,{once:true}));
		f.srcdoc=%s;
		document.body.appendChild(f);
		await loaded;
		await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
		const d=f.contentDocument;
		const v=%s;
		%s
		return v;`, doc, probe, remove))
}

func TestComposeAddressSurvivesNativeReload(t *testing.T) {
	ready(t)
	const name = "compose-810"
	if err := live.host.openCompose(810, true, nil, nil); err != nil {
		t.Fatal(err)
	}
	w, ok := live.host.window(name)
	if !ok {
		t.Fatal("Compose window did not open")
	}
	t.Cleanup(w.Close)
	readyPage(t, name, "window.__frostmailCompose === 810")

	got := askWindow(t, w, `
		const url = new URL(window.location.href);
		const original = JSON.parse(url.searchParams.get("role"));
		const replace = (id) => {
			url.searchParams.set("role", JSON.stringify({ ...original, compose: id, fresh: false }));
			window.history.replaceState(window.history.state, "", url.href);
		};
		replace(811);
		replace(812);
		return JSON.parse(new URL(window.location.href).searchParams.get("role"));
	`)
	if got != `{"compose":812,"fresh":false}` {
		t.Fatalf("a moved Compose's native address is %s", got)
	}
	ctx := context.WithValue(t.Context(), application.WindowKey, w)
	shell := &Shell{h: live.host}
	for _, pair := range [][2]int64{{810, 811}, {811, 812}} {
		if err := shell.MoveCompose(ctx, pair[0], pair[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := live.host.openCompose(812, false, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, duplicate := live.host.window("compose-812"); duplicate {
		t.Fatal("opening the destination draft created a second native editor")
	}
	// Simulate Wails restoring its original address on a webview restart.
	askWindow(t, w, `
		window.beforeComposeReload = true;
		const url = new URL(window.location.href);
		url.searchParams.set("role", JSON.stringify({ compose: 810, fresh: true }));
		window.history.replaceState(window.history.state, "", url.href);
		return true;
	`)
	w.ExecJS(`window.location.reload()`)
	readyPage(t, name, "!window.beforeComposeReload")
	if got := askWindow(t, w, "return [window.__frostmailCompose, window.__frostmailComposeFresh, location.href]"); !strings.HasPrefix(got, "[812,false,") {
		t.Fatalf("the restarted editor role and URL: %s", got)
	}
}

// The app's page carries the app's policy, and a message's frame inherits
// it: this is what the hostile mail meets.
func TestThePageHasTheAppsPolicy(t *testing.T) {
	ready(t)
	got := ask(t, `const r=await fetch(location.href); return r.headers.get("Content-Security-Policy");`)
	want, _ := json.Marshal(appCSP)
	if got != string(want) {
		t.Errorf("the page's policy is %s", got)
	}
	t.Logf("the page loaded from %s, with the app's policy", ask(t, `return location.origin`))
	// A script the page did not ship does not run: the policy holds in
	// this engine, not only in the header.
	ran := ask(t, `
		window.__liveInline=false;
		const s=document.createElement("script");
		s.textContent="window.__liveInline=true";
		document.body.appendChild(s);
		s.remove();
		return window.__liveInline;`)
	if ran != "false" {
		t.Errorf("an inline script ran in the app's page: %s", ran)
	}
	t.Logf("check 4 (the content security policy): the page's header is %s; an inline script the page did not ship ran: %s", got, ran)
}

// The program a person runs has no developer tools: it is built with
// Wails' production tag, and so are these tests (scripts/wails-live.sh,
// scripts\wails-live.ps1). Without the tag Wails runs in its debug mode:
// it turns the engine's developer tools on in every web view, and tells
// the page so, whose runtime then lets the engine's own menu show on every
// element (plan 0022, Phase 3, row 16). The engine's setting is read from
// the main window's web view, and Wails' mode from the page.
func TestNoDeveloperTools(t *testing.T) {
	ready(t)
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	on, what, err := developerTools(w)
	if err != nil {
		t.Fatalf("the web view's developer tools: %v", err)
	}
	if on {
		t.Errorf("%s is on: the web view has the engine's developer tools", what)
	}
	debug := ask(t, `return window._wails.environment.Debug`)
	if debug != "false" {
		t.Errorf("Wails tells the page that its debug mode is %s, want false", debug)
	}
	t.Logf("%s is %v; Wails tells the page that its debug mode is %s", what, on, debug)
}

// Every message of the hostile corpus, raw in the reader's frame (the
// sandbox, the app's policy and the navigation policy alone, without
// maild's sanitizer), reaches no server, runs no script and opens nothing.
// The controls prove the frame draws what it may, that a script would have
// been seen, and that this engine reaches the canary when no policy stops
// it.
func TestHostileMailInTheFrame(t *testing.T) {
	ready(t)
	trap := newCanary(t)
	before := opened(t)

	// Control: the frame draws an image it may load.
	const pixel = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	if got := frame(t, `<img id="i" src="`+pixel+`">`, `d.getElementById("i").naturalWidth`, false); got != "1" {
		t.Fatalf("the frame did not draw a data: image: naturalWidth %s", got)
	}

	const corpus = "../../internal/render/testdata/hostile"
	folder, err := os.ReadDir(corpus)
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(corpus + "/*.html")
	if err != nil || len(files) < 40 {
		t.Fatalf("the hostile corpus: %d files, %v", len(files), err)
	}
	// Each file is shown 2 times: raw, which the frame and the web view
	// must hold alone, and as maild's renderer writes it, which is what
	// the app shows.
	renderer := &render.Renderer{Parts: &render.PartsCache{Root: t.TempDir()}}
	shown := map[string]int{}
	rawRequests := 0
	for _, form := range []string{"raw", "rendered"} {
		if form == "rendered" {
			// The raw files' requests have this long to arrive, so the
			// count tells the 2 forms apart.
			time.Sleep(time.Second)
			rawRequests = len(trap.seen())
		}
		for i, file := range files {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			// The corpus names canary.test; the canary is where a request
			// for it would arrive.
			html := strings.ReplaceAll(string(raw), "http://canary.test", trap.origin)
			html = strings.ReplaceAll(html, "//canary.test", "//"+strings.TrimPrefix(trap.origin, "http://"))
			if form == "rendered" {
				message := "From: hostile@example.test\r\nTo: reader@example.test\r\nSubject: hostile\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + html
				out, err := renderer.Render(t.Context(), int64(i+1), []byte(message), false)
				if err != nil {
					t.Errorf("%s: maild's renderer: %v", filepath.Base(file), err)
					continue
				}
				html = out.HTML
			}
			// A script of the message that ran would say so: on the frame's
			// window, on the page's, or by reaching the canary.
			marked := html + `<script>try{parent.__liveScript=1}catch(e){};window.__liveScript=1;new Image().src="` + trap.origin + `/script-ran"</script>`
			if got := frame(t, marked, `(f.contentWindow.__liveScript===1)||(window.__liveScript===1)`, false); got != "false" {
				t.Errorf("%s, %s, ran a script: %s", filepath.Base(file), form, got)
			}
			shown[form]++
		}
	}
	if shown["raw"] != len(folder) || shown["rendered"] != len(folder) {
		t.Errorf("the folder holds %d files; %d were shown raw and %d rendered", len(folder), shown["raw"], shown["rendered"])
	}

	// Control: the same engine, in a window with no policy, reaches the
	// canary. Its hit also bounds the wait: requests made before it have
	// had the time to arrive.
	control := live.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "live-control", Hidden: true, Width: 200, Height: 200,
		HTML: `<!doctype html><img src="` + trap.origin + `/control.png">`,
	})
	t.Cleanup(control.Close)
	waitFor(t, "the control window's request", func() bool { return slices.Contains(trap.seen(), "GET /control.png") })
	// A late request has until now; none may be the corpus's.
	time.Sleep(1500 * time.Millisecond)
	requests := 0
	for _, hit := range trap.seen() {
		if hit != "GET /control.png" && hit != "GET /favicon.ico" {
			requests++
			t.Errorf("a hostile message made a request: %s", hit)
		}
	}
	if got := trap.reached(); len(got) != 0 {
		t.Errorf("a web view connected to the canary, past its proxy: %q", got)
	}
	// A request for any other address would be at the sink too.
	if got := strangers(trap); len(got) != 0 {
		t.Errorf("the web views asked for what no test names: %q", got)
	}
	t.Logf("the hostile folder holds %d files: %d were shown raw in the frame, and %d as maild's renderer writes them; the web views made %d requests of theirs (%d before the rendered ones were shown), and the control's; %d connections reached the canary; the sink was asked %q",
		len(folder), shown["raw"], shown["rendered"], requests, rawRequests, len(trap.reached()), trap.asked())
	if after := opened(t); len(after) != len(before) {
		t.Errorf("a hostile message opened %v", after[len(before):])
	}
	if n := len(live.app.Window.GetAll()); n != 2 {
		t.Errorf("%d windows, want the main window and the control", n)
	}
}

// A link of a message opens in the system's handler on the user's press,
// after the opener's check, and never in the window or a new one
// (ADR-0036). A link that is no http, https or mailto link opens nothing,
// and a link that would load in the frame itself loads nothing.
func TestALinkOpensOutsideOnThePress(t *testing.T) {
	ready(t)
	trap := newCanary(t)
	link := func(href, target string) string {
		return `<a href="` + href + `" target="` + target + `" style="position:fixed;inset:0;display:block">link</a>`
	}
	windows := len(live.app.Window.GetAll())
	before := opened(t)

	// The frame's own navigation loads nothing, so the canary sees
	// nothing. The app's content security policy refuses it (frame-src)
	// before a handler of the web view's is asked, so none need hear of
	// it; what they did hear is printed.
	inFrame := trap.origin + "/in-frame"
	from := len(heard(0))
	frame(t, link(inFrame, "_self"), `d.links.length`, true)
	press(t)
	time.Sleep(500 * time.Millisecond)
	t.Logf("the frame's own link to %q: the handlers received %+v", inFrame, heard(from))
	// Links the opener refuses: a file, and a scheme that is not listed.
	// Each asks for a window, as every link of a message does. The
	// handler must have received the address as the message wrote it:
	// only then does the opener's silence mean that this link was refused.
	for _, href := range []string{"file:///etc/passwd", "ftp://example.test/pub/file", "x-frostmail-live:thing"} {
		from := len(heard(0))
		frame(t, link(href, "_blank"), `d.links.length`, true)
		press(t)
		got, ok := hears(from)
		if now := opened(t); len(now) != len(before) {
			t.Errorf("the opener was given %q after the link %q", now[len(before):], href)
		}
		switch {
		case !ok && slices.Contains(liveEngineRefuses, href):
			// Nothing asked the opener, so its silence shows nothing of
			// it.
			t.Logf("the link %q: the engine asked no handler for it, and nothing was opened", href)
		case !ok:
			t.Errorf("no handler received the link %q", href)
		case got.what != "a link was not opened" || got.target != href:
			t.Errorf("the link %q reached the handlers as %+v, want its refusal, with the address as written", href, got)
		default:
			t.Logf("check 3 (the opener's refusal): the handler received %q and did not open it (%s); the opener's log has nothing new", got.target, got.why)
		}
	}
	// A link the opener allows.
	const allowed = "https://example.test/opened?x=1"
	from = len(heard(0))
	frame(t, link(allowed, "_blank"), `d.links.length`, true)
	press(t)
	if got, _ := hears(from); got.what != "a link opens" || got.target != allowed {
		t.Errorf("the link %q reached the handlers as %+v, want its opening, with the address as written", allowed, got)
	}
	waitFor(t, "the link's opening", func() bool { return len(opened(t)) > len(before) })
	// The refused presses came first; what they would have done has had
	// its time by this one's arrival, and a little more.
	time.Sleep(500 * time.Millisecond)
	if got := opened(t)[len(before):]; !slices.Equal(got, []string{allowed}) {
		t.Errorf("opened %q, want the https link alone", got)
	}
	if hits := trap.seen(); len(hits) != 0 {
		t.Errorf("the frame loaded %v", hits)
	}
	if got := trap.reached(); len(got) != 0 {
		t.Errorf("a web view connected to the canary, past its proxy: %q", got)
	}
	after := len(live.app.Window.GetAll())
	if after != windows {
		t.Errorf("%d windows after the presses, want %d: a link made a window", after, windows)
	}
	t.Logf("check 2 (no new window): %d windows before the 5 links were pressed, 4 of which ask for a window, and %d after", windows, after)
	t.Logf("the opener was given %q; the canary got %d requests and %d connections; the sink was asked %q", opened(t)[len(before):], len(trap.seen()), len(trap.reached()), trap.asked())
	if at := ask(t, `return location.href`); !strings.Contains(at, liveOrigin) {
		t.Errorf("the window left the app for %s", at)
	}
	ask(t, `document.querySelectorAll("iframe[data-live]").forEach(x=>x.remove()); return 1`)
}

// A web view has no route to the network (ADR-0071). A link's press and a
// hint of a page's open a connection that no policy of the page's and no
// handler of the shell's is asked about first, so each web view has the
// sink as its proxy for every address. The canary is a loopback port: a
// connection that reaches it went past the proxy. The control is a window
// with no policy of the app's, whose request must be seen at the sink:
// that is what shows the observer sees what a web view starts.
func TestAWebViewHasNoRouteOut(t *testing.T) {
	ready(t)
	trap := newCanary(t)
	control := live.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "live-sink-control", Hidden: true, Width: 200, Height: 200,
		HTML: `<!doctype html><img src="` + trap.origin + `/control.png">`,
	})
	t.Cleanup(control.Close)
	waitFor(t, "the control window's request", func() bool { return slices.Contains(trap.seen(), "GET /control.png") })
	if !slices.Contains(trap.asked(), "GET "+trap.origin+"/control.png") {
		t.Errorf("the control's request was not seen at the sink, which was asked %q", trap.asked())
	}

	link := func(scheme string) string {
		return `<a href="` + scheme + `://` + trap.addr + `/pressed" target="_blank" style="position:fixed;inset:0;display:block">link</a>`
	}
	for _, c := range []struct {
		what, html string
		press      bool
	}{
		{"a preconnect hint, https", `<link rel="preconnect" href="https://` + trap.addr + `/">`, false},
		{"a preconnect hint, http", `<link rel="preconnect" href="http://` + trap.addr + `/">`, false},
		{"a prerender hint", `<link rel="prerender" href="https://` + trap.addr + `/prerender">`, false},
		{"an https link's press", link("https"), true},
		{"an http link's press", link("http"), true},
	} {
		from := len(trap.asked())
		frame(t, c.html, `1`, true)
		if c.press {
			press(t)
		}
		// What the hint or the press opens has this long to arrive.
		time.Sleep(1500 * time.Millisecond)
		t.Logf("%s: the sink was asked %q", c.what, trap.asked()[min(from, len(trap.asked())):])
	}
	ask(t, `document.querySelectorAll("iframe[data-live]").forEach(x=>x.remove()); return 1`)
	if got := trap.reached(); len(got) != 0 {
		t.Errorf("a web view connected to the canary, past its proxy: %q", got)
	}
	t.Logf("%d connections reached the canary; the sink was asked for %d", len(trap.reached()), len(trap.asked()))
}

// Only the app loads in a window: a page that asks its own window to go
// elsewhere stays where it is, and nothing is requested. No policy of the
// page's covers this; the web view's navigation policy alone does
// (native_linux.go, allowNavigation). It runs last: were it to fail, the
// window would have left the app.
func TestZTheWindowLoadsOnlyTheApp(t *testing.T) {
	ready(t)
	trap := newCanary(t)
	top := trap.origin + "/top"
	target, _ := json.Marshal(top)
	from := len(heard(0))
	ask(t, fmt.Sprintf(`setTimeout(()=>location.assign(%s),0); return 1`, target))
	// The navigation is asked for in the page's next task; what it would
	// load has this long to arrive.
	time.Sleep(time.Second)
	if !slices.Contains(heard(from), hearing{what: "a navigation was refused", target: top}) {
		t.Errorf("the handlers received %+v, want the refusal of %q", heard(from), top)
	}
	if hits := trap.seen(); len(hits) != 0 {
		t.Errorf("the window loaded %v", hits)
	}
	at := ask(t, `return location.href`)
	if !strings.Contains(at, liveOrigin) {
		t.Errorf("the window left the app for %s", at)
	}
	t.Logf("check 1 (a navigation refused): the page asked its window for %q; the handlers received %+v; the window is at %s; %d requests were made for the address", top, heard(from), at, len(trap.seen()))
}
