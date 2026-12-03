//go:build integration

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The live tests run the real app in a real GTK 4 window (make wails-live,
// under Xvfb): the page under the app's policy, the reader's frame as
// MessageFrame makes it, and the web view's navigation policy
// (native_linux.go). No maild runs: the window shows that it is
// connecting, which is the app's own page all the same.

var live struct {
	app  *application.App
	host *host
	open string // FROSTMAIL_OPEN_LOG

	mu      sync.Mutex
	answers map[string]chan string
	next    int
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "frostmail-live-")
	if err != nil {
		panic(err)
	}
	live.open = filepath.Join(dir, "opened.log")
	env := map[string]string{
		"FROSTMAIL_SOCKET":    filepath.Join(dir, "no-maild.sock"),
		"FROSTMAIL_DATA_DIR":  filepath.Join(dir, "data"),
		"FROSTMAIL_CACHE_DIR": filepath.Join(dir, "cache"),
		"XDG_CONFIG_HOME":     filepath.Join(dir, "config"),
		"HOME":                dir,
		"FROSTMAIL_OPEN_LOG":  live.open,
		"FROSTMAIL_INSTANCE":  "live" + strconv.Itoa(os.Getpid()),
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
	live.host = newHost(getenv, nil)
	live.app = newApp(live.host, dist, func(o *application.Options) {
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

// canary is a server that records every request it gets: what a message
// must never reach.
type canary struct {
	origin string
	mu     sync.Mutex
	hits   []string
}

func newCanary(t *testing.T) *canary {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &canary{origin: "http://" + ln.Addr().String()}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.hits = append(c.hits, r.Method+" "+r.URL.Path)
		c.mu.Unlock()
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return c
}

func (c *canary) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.hits)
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
	for _, hit := range trap.seen() {
		if hit != "GET /control.png" && hit != "GET /favicon.ico" {
			t.Errorf("a hostile message reached the network: %s", hit)
		}
	}
	if after := opened(t); len(after) != len(before) {
		t.Errorf("a hostile message opened %v", after[len(before):])
	}
	if n := len(live.app.Window.GetAll()); n != 2 {
		t.Errorf("%d windows, want the main window and the control", n)
	}
}

// press clicks the middle of the main window with the X server's own
// pointer: a press the web view takes as the user's.
func press(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("xdotool"); err != nil {
		t.Fatal("the live tests press with xdotool, which is not installed")
	}
	out, err := exec.Command("xdotool", "search", "--onlyvisible", "--class", appID).Output()
	if err != nil {
		t.Fatalf("no window to press: %v", err)
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		t.Fatal("no window to press")
	}
	id := ids[len(ids)-1]
	for _, args := range [][]string{
		{"windowactivate", "--sync", id},
		{"mousemove", "--window", id, "300", "300"},
		{"click", "1"},
	} {
		if out, err := exec.Command("xdotool", args...).CombinedOutput(); err != nil {
			t.Fatalf("xdotool %v: %v: %s", args, err, out)
		}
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
	if n := len(live.app.Window.GetAll()); n != windows {
		t.Errorf("%d windows after the presses, want %d: a link made a window", n, windows)
	}
	if at := ask(t, `return location.href`); !strings.Contains(at, "wails://localhost/") {
		t.Errorf("the window left the app for %s", at)
	}
	ask(t, `document.querySelectorAll("iframe[data-live]").forEach(x=>x.remove()); return 1`)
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
	if at := ask(t, `return location.href`); !strings.Contains(at, "wails://localhost/") {
		t.Errorf("the window left the app for %s", at)
	}
}
