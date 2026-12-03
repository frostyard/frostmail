//go:build integration

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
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
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		w, ok := live.host.window(mainWindow)
		if ok && w.NativeWindow() != nil {
			live.mu.Lock()
			live.next++
			id := strconv.Itoa(live.next)
			answer := make(chan string, 1)
			live.answers[id] = answer
			live.mu.Unlock()
			w.ExecJS(fmt.Sprintf(`if(window._wails&&document.querySelector("#root")&&document.querySelector("#root").children.length>0)window._wails.invoke("live:%s:true");`, id))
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

	files, err := filepath.Glob("../../internal/render/testdata/hostile/*.html")
	if err != nil || len(files) < 40 {
		t.Fatalf("the hostile corpus: %d files, %v", len(files), err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		html := strings.ReplaceAll(string(raw), "http://canary.test", trap.origin)
		html = strings.ReplaceAll(html, "//canary.test", "//"+strings.TrimPrefix(trap.origin, "http://"))
		// A script of the message that ran would say so: on the frame's
		// window, on the page's, or by reaching the canary.
		marked := html + `<script>try{parent.__liveScript=1}catch(e){};window.__liveScript=1;new Image().src="` + trap.origin + `/script-ran"</script>`
		if got := frame(t, marked, `(f.contentWindow.__liveScript===1)||(window.__liveScript===1)`, false); got != "false" {
			t.Errorf("%s ran a script: %s", filepath.Base(file), got)
		}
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
	t.Logf("%d hostile files were shown in the frame; the web views made %d requests of theirs, and the control's; %d connections reached the canary; the sink was asked %q",
		len(files), requests, len(trap.reached()), trap.asked())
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

	// The frame's own navigation: refused, so the canary sees nothing.
	frame(t, link(trap.origin+"/in-frame", "_self"), `d.links.length`, true)
	press(t)
	// A file link asks for a window as every link does; the opener
	// refuses it.
	frame(t, link("file:///etc/passwd", "_blank"), `d.links.length`, true)
	press(t)
	// A link the opener allows.
	frame(t, link("https://example.test/opened?x=1", "_blank"), `d.links.length`, true)
	press(t)
	waitFor(t, "the link's opening", func() bool { return len(opened(t)) > len(before) })
	// The 2 refused presses came first; what they would have done has had
	// its time by the third's arrival, and a little more.
	time.Sleep(500 * time.Millisecond)
	if got := opened(t)[len(before):]; !slices.Equal(got, []string{"https://example.test/opened?x=1"}) {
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
	t.Logf("the opener was given %q; %d windows before the presses and %d after; the canary got %d requests", opened(t)[len(before):], windows, after, len(trap.seen()))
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
	target, _ := json.Marshal(trap.origin + "/top")
	ask(t, fmt.Sprintf(`setTimeout(()=>location.assign(%s),0); return 1`, target))
	// The navigation is asked for in the page's next task; what it would
	// load has this long to arrive.
	time.Sleep(time.Second)
	if hits := trap.seen(); len(hits) != 0 {
		t.Errorf("the window loaded %v", hits)
	}
	if at := ask(t, `return location.href`); !strings.Contains(at, liveOrigin) {
		t.Errorf("the window left the app for %s", at)
	}
}
