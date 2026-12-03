"""Exercise the Wails client's React UI as Lodge's mail app, in a disposable Lodge.

Plan 0021 (ADR-0068). Supply a tools directory containing
lodge/{lodge-e2e,lodgectl,shell}, geckodriver and firefox/firefox. Run from
the FrostMail repository root, after make lodge-ui-app: it runs on that
target's staged app directory (build/lodge-ui/apps/mail) and a maild built
from this tree, on the fixture mail of tools/uifixture. Firefox runs headless.

With --deb FILE it runs on what that .deb installs (make deb): dpkg-deb
extracts the package into the Lodge root, and its maild serves its web build.

What it observes, by the plan's items:

  1. Mail shows: the frame lists the fixture's messages, by their subjects.
  2. The reader frame is the narrow one: its sandbox and referrerpolicy
     attributes, its page on Lodge's content origin, and 0 scripts in it.
  3. Routes keep step: a message's route in the shell's address; in a
     narrow window, the shell's Back shows the list again.
  4. Windows are routes: Compose in the frame at /mail/compose/<id>?fresh,
     with no second window.
  5. Attendance follows the page: maild's count of attended apps, read from
     its debug log, through a hidden tab, a return, a second Lodge app in
     front, and the page's close. --attendance runs it; it waits for lodge
     to end a hidden page's session, so it takes minutes.
  6. No desktop call leaves the page: no call of Wails' runtime, and no
     error or warning in the page, during the steps and the attendance's.
  7. The frame has no window of its own: no window buttons, and nothing
     from a double click or a right click on the title bar.
  8. The other modules have routes: /mail/calendar, /mail/people and
     /mail/tasks each show their module when entered directly and after a
     reload, as the NSGo web build's URLs did; the module bar's choice is
     the shell's address, and Back returns to the module.

--staged DIR runs on another staged app directory: the plan's failure cases
are builds with 1 change, staged beside the real one.
"""
import argparse
from contextlib import ExitStack
import json
import os
from pathlib import Path
import re
import shutil
import socket
import subprocess
import tempfile
import time
from urllib.error import URLError
from urllib.request import Request, urlopen

ELEMENT = "element-6066-11e4-a52e-4f735466cecf"
STAGED = Path("build/lodge-ui/apps/mail")
SUBJECT = "Your trip to Lisbon: itinerary"

# What the page does wrong while the test runs, heard from the moment the
# frame is found: its errors, warnings and rejected promises, and its calls
# of the desktop shell. A call of the shell is a fetch of /wails/runtime on
# the page's origin (@wailsio/runtime), which only the desktop's window
# serves. In Lodge the app's content policy blocks it before a request
# exists, so the browser's list of requests never shows one: the test hears
# the fetch itself and the policy's block.
WATCH_ERRORS = """
if (!window.__smokeErrors) {
  window.__smokeErrors = [];
  window.__smokeShell = [];
  window.addEventListener("error", (e) => window.__smokeErrors.push("error: " + e.message));
  window.addEventListener("unhandledrejection", (e) =>
    window.__smokeErrors.push("rejection: " + String(e.reason && e.reason.message || e.reason)));
  for (const level of ["warn", "error"]) {
    const was = console[level].bind(console);
    console[level] = (...args) => { window.__smokeErrors.push(level + ": " + args.map(String).join(" ")); was(...args); };
  }
  const wails = (url) => /\\/wails\\//.test(String(url));
  const fetched = window.fetch.bind(window);
  window.fetch = (...args) => {
    const url = args[0] && args[0].url || args[0];
    if (wails(url)) window.__smokeShell.push("fetch " + String(url));
    return fetched(...args);
  };
  document.addEventListener("securitypolicyviolation", (e) => {
    if (wails(e.blockedURI)) window.__smokeShell.push("blocked by " + e.violatedDirective + ": " + e.blockedURI);
  });
  return true;
}
return false;
"""

# The page's calls of the desktop shell that the test heard, and any
# request under /wails/ that the browser lists for the document.
WAILS_REQUESTS = """
return (window.__smokeShell || []).concat(
  performance.getEntriesByType("resource").map((e) => e.name).filter((n) => /\\/wails\\//.test(n)));
"""

ROWS = """[...document.querySelectorAll('[role="option"][data-message-id]')]"""
WIDE = {"width": 1280, "height": 900}
NARROW = {"width": 480, "height": 800}  # under the narrow layout's 600 CSS pixels


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def wait(description, predicate, seconds=30):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            result = predicate()
            if result:
                return result
        except (URLError, ConnectionError):
            pass
        time.sleep(0.15)
    raise RuntimeError(f"Timed out waiting for {description}")


def request(url, method="GET", data=None):
    body = json.dumps(data).encode() if data is not None else None
    req = Request(url, method=method, data=body, headers={"Content-Type": "application/json"})
    with urlopen(req, timeout=25) as response:
        return json.load(response)["value"]


class Attended:
    """maild's count of attended apps, from the lines its debug log writes."""

    def __init__(self, log):
        self.log = log

    def counts(self):
        """Every count maild logged, in order: a line for each change."""
        return [int(n) for n in re.findall(r'msg="attended apps" count=(\d+)', self.log.read_text(errors="replace"))]

    def count(self):
        return (self.counts() or [0])[-1]

    def until(self, description, want, seconds):
        started = time.monotonic()
        wait(description, lambda: self.count() == want, seconds)
        return time.monotonic() - started


def smoke(tools, staged, root, cleanup, attendance, deb=None):
    env = dict(os.environ, LODGE_ROOT=str(root), FROSTMAIL_DATA_DIR=str(root/"data"),
               FROSTMAIL_CACHE_DIR=str(root/"cache"), XDG_CONFIG_HOME=str(root/"config"),
               XDG_STATE_HOME=str(root/"state"), FROSTMAIL_SECRETS="file",
               FROSTMAIL_SOCKET=str(root/"maild.sock"), FROSTMAIL_SYNC="off")

    def start(args, log=None):
        out = open(log, "wb") if log else None
        child = subprocess.Popen(args, env=env, stdout=out, stderr=subprocess.STDOUT if out else None)
        def stop():
            child.terminate()
            try:
                child.wait(timeout=5)
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait()
            if out:
                out.close()
        cleanup.callback(stop)

    def run(args):
        subprocess.run(args, env=env, check=True)

    (root/"run/lodge/apps").mkdir(parents=True)
    app = root/"usr/share/lodge/apps/mail"
    if deb is not None:
        subprocess.run(["dpkg-deb", "-x", str(deb), str(root)], check=True)
        maild = root/"usr/bin/maild"
        source = deb
        print(f"maild and the web build from {deb}")
    else:
        shutil.copytree(staged, app)
        subprocess.run(["go", "build", "-o", str(root)+"/", "./cmd/maild"], check=True)
        maild = root/"maild"
        source = staged
    if not (app/"web/index.html").is_file():
        raise RuntimeError(f"{source} holds no web build: {app.relative_to(root)}/web/index.html is missing")
    if (app/"web/nsgo.json").exists():
        raise RuntimeError(f"{source} holds nsgo.json: it is the NSGo client's web build, not the React UI's")
    if attendance:
        # A second app to put in front of mail: a page and a manifest, no daemon.
        aside = root/"usr/share/lodge/apps/aside"
        (aside/"web").mkdir(parents=True)
        shutil.copy(app/"web/icon.svg", aside/"web/icon.svg")
        (aside/"web/index.html").write_text("<!doctype html><title>Aside</title><p>Aside</p>\n")
        (aside/"app.json").write_text(json.dumps({"contract": 1, "id": "aside", "name": "Aside", "icon": "icon.svg",
                                                  "version": "0.0.0-dev", "user": "aside", "key": "a"}))
    shutil.copytree(tools/"lodge/shell", root/"usr/share/lodge/shell")
    subprocess.run(["go", "build", "-o", str(root)+"/", "./tools/uifixture"], check=True)
    run([root/"uifixture", "-out", root/"data", "-showcase", "tools/uifixture/showcase"])
    origin = f"http://127.0.0.1:{port()}"
    content = f"http://127.0.0.1:{port()}"
    start([tools/"lodge/lodge-e2e", "--root", root, "--listen", origin.removeprefix("http://"),
           "--content-listen", content.removeprefix("http://")])
    wait("Lodge control socket", (root/"run/lodge/control.sock").exists)
    for kind, subject in [("login", "e2e@example.com"), ("node", "e2e-node")]:
        run([tools/"lodge/lodgectl", "allow", kind, subject])
    maild_log = root/"maild.log"
    start([maild, "--lodge", "-debug"], log=maild_log)
    wait("maild app socket", (root/"run/lodge/apps/mail.sock").exists)
    run([tools/"lodge/lodgectl", "reload"])
    attended = Attended(maild_log)

    driver_port = port()
    driver = f"http://127.0.0.1:{driver_port}"
    start([tools/"geckodriver", "--port", str(driver_port)], log=root/"geckodriver.log")
    wait("WebDriver", lambda: request(driver+"/status")["ready"])
    config = {"browserName": "firefox", "moz:firefoxOptions": {
        "binary": str(tools/"firefox/firefox"), "args": ["-headless"]}}
    session = request(driver+"/session", "POST", {"capabilities": {"alwaysMatch": config}})
    browser = driver+"/session/"+session["sessionId"]
    cleanup.callback(request, browser, "DELETE")

    def post(path, data):
        return request(browser+path, "POST", data)

    def script(code):
        return post("/execute/sync", {"script": code, "args": []})

    def top():
        post("/frame", {"id": None})

    # Each document the frame loaded: the page's errors and requests are
    # read from the last one, so they cover every step only if it is the first.
    documents = []

    def enter_mail():
        top()
        frame = wait("Mail frame", lambda: post("/element", {
            "using": "css selector", "value": 'iframe.frame[title="Mail"]'}))
        post("/frame", {"id": frame})
        if script(WATCH_ERRORS):
            documents.append(script("return location.pathname + location.search"))

    def url():
        return request(browser+"/url")

    def press(element):
        # A mouse's press, as a person's, not element.click().
        post("/actions", {"actions": [{"type": "pointer", "id": "mouse", "parameters": {"pointerType": "mouse"},
            "actions": [{"type": "pointerMove", "origin": element, "x": 0, "y": 0, "duration": 0},
                        {"type": "pointerDown", "button": 0}, {"type": "pause", "duration": 80},
                        {"type": "pointerUp", "button": 0}]}]})
        request(browser+"/actions", "DELETE")

    def find(selector):
        return post("/element", {"using": "css selector", "value": selector})

    seen = {}
    post("/window/rect", WIDE)

    # 1. Mail shows.
    post("/url", {"url": origin+"/mail"})
    enter_mail()
    wait("fixture inbox", lambda: script(f"return document.body.innerText.includes({json.dumps(SUBJECT)})"))
    rows = script(f"""return {ROWS}
        .map((r) => r.innerText.split("\\n").map((line) => line.trim()).filter(Boolean))""")
    if not any(SUBJECT in row for row in rows):
        raise RuntimeError(f"no row of the list has the subject {SUBJECT!r}: {rows[:8]}")
    seen["1 rows"] = len(rows)
    seen["1 subjects"] = [row[2] for row in rows[:4] if len(row) > 2]
    list_url = url()

    def open_message():
        enter_mail()
        row = wait("the message's row", lambda: script(
            f"""return {ROWS}.find((r) => r.innerText.includes({json.dumps(SUBJECT)})) || null"""))
        press(row)
        return wait("the reader's frame", lambda: script(
            """const f = document.querySelector('iframe[title="Message"]');
            return f && f.src ? {sandbox: f.getAttribute("sandbox"), referrerpolicy: f.getAttribute("referrerpolicy"),
                                 src: f.src} : null"""))

    def message_route():
        top()
        found = wait("the message's route", lambda: (u if "/message/" in (u := url()) else None))
        if not re.search(r"/mail/(.*/)?message/\d+$", found.removeprefix(origin)):
            raise RuntimeError(f"the shell's address is {found}")
        return found

    # 7. The frame has no window of its own.
    enter_mail()
    buttons = script("""return [...document.querySelectorAll(
        '[aria-label="Window controls"],[aria-label="Minimize"],[aria-label="Maximize"],[aria-label="Restore"]')].length""")
    if buttons:
        raise RuntimeError(f"the frame's title bar shows {buttons} window buttons")
    top()
    rect = request(browser+"/window/rect")
    enter_mail()
    # A double click on a title bar is the desktop's maximize, and a right
    # click its window menu, which the page asks the shell for. In Lodge the
    # page asks for neither; it only keeps the browser's own menu away, as
    # it does everywhere outside a text field.
    taken = script("""const bar = document.querySelector("[data-drag-region]");
        if (!bar) return "no title bar";
        bar.dispatchEvent(new MouseEvent("dblclick", {bubbles: true, cancelable: true}));
        bar.dispatchEvent(new MouseEvent("contextmenu", {bubbles: true, cancelable: true}));
        return "";""")
    if taken:
        raise RuntimeError(f"a window command on the title bar: {taken}")
    time.sleep(0.5)
    asked = script(WAILS_REQUESTS) + script("return window.__smokeErrors || []")
    menus = script("""return document.querySelectorAll('[role="menu"]').length""")
    top()
    if asked or menus or request(browser+"/window/rect") != rect or url() != list_url:
        raise RuntimeError(f"a window command on the title bar did something: {asked}, {menus} menus, "
                           f"{request(browser+'/window/rect')}, {url()}")
    seen["7 window buttons"] = 0
    seen["7 title bar's double click and right click"] = "no call of the shell, no warning, no menu, the same window and address"

    # 2. The reader frame is the narrow one.
    top()
    entries = script("return history.length")
    frame_attrs = open_message()
    if frame_attrs["sandbox"] != "allow-popups allow-popups-to-escape-sandbox":
        raise RuntimeError(f"the reader frame's sandbox is {frame_attrs['sandbox']!r}")
    if frame_attrs["referrerpolicy"] != "no-referrer":
        raise RuntimeError(f"the reader frame's referrerpolicy is {frame_attrs['referrerpolicy']!r}")
    if not frame_attrs["src"].startswith(content+"/"):
        raise RuntimeError(f"the reader's page is at {frame_attrs['src']}, not on the content origin {content}")
    post("/frame", {"id": find('iframe[title="Message"]')})
    inside = wait("the reader's page", lambda: script(
        """return document.readyState === "complete" && document.body && document.body.innerText.length > 0
            ? {scripts: document.scripts.length, origin: window.origin} : null"""))
    if inside["scripts"] != 0 or inside["origin"] != "null":
        raise RuntimeError(f"the reader's page has {inside['scripts']} scripts and origin {inside['origin']!r}")
    seen["2 frame"] = {**frame_attrs, **inside, "src": frame_attrs["src"].replace(content, "<content>")[:60]}

    # 3. Routes keep step. In a wide window the list stays beside the
    # message, and the message's route takes the list's place in history.
    message_url = message_route()
    wide_before, wide_entries = entries, script("return history.length")
    if wide_entries != entries:
        raise RuntimeError(f"opening a message in a wide window took the shell's history from {entries} "
                           f"entries to {wide_entries}: its route must replace the list's")
    enter_mail()
    if not script(f"return {ROWS}.length > 0"):
        raise RuntimeError("a wide window shows no list beside the open message")
    # In a narrow window the message is shown in the list's place: its route
    # is pushed, and the shell's Back shows the list again.
    top()
    post("/window/rect", NARROW)
    enter_mail()
    back = wait("the narrow window's Back button", lambda: script(
        """return document.querySelector('button[aria-label^="Back to "]')"""))
    press(back)
    top()
    wait("the list's route after the page's Back", lambda: url() == list_url, 10)
    entries = script("return history.length")
    open_message()
    narrow_url = message_route()
    narrow_entries = script("return history.length")
    if narrow_entries != entries + 1:
        raise RuntimeError(f"opening a message in a narrow window took the shell's history from {entries} "
                           f"entries to {narrow_entries}: its route must be pushed")
    post("/back", {})
    try:
        wait("the list's route after Back", lambda: url() == list_url, 10)
    except RuntimeError:
        raise RuntimeError(f"after Back from {narrow_url} the shell's address is {url()}, not {list_url}")
    enter_mail()
    wait("the list after Back", lambda: script(
        f"""return !document.querySelector('iframe[title="Message"]') && {ROWS}.length > 0"""))
    seen["3 routes"] = {"list": list_url.removeprefix(origin), "wide": message_url.removeprefix(origin),
                        "narrow": narrow_url.removeprefix(origin), "after Back": url().removeprefix(origin)}
    seen["3 the shell's history entries"] = {"wide, before and after the message": [wide_before, wide_entries],
                                             "narrow, before and after": [entries, narrow_entries]}
    top()
    post("/window/rect", WIDE)

    # 4. Windows are routes.
    enter_mail()
    handles = len(request(browser+"/window/handles"))
    compose = wait("the New Message button", lambda: script(
        """return document.querySelector('button[aria-label="New Message"]')"""))
    press(compose)
    top()
    draft_url = wait("the draft's route", lambda: (u if "/compose/" in (u := url()) else None))
    if not re.search(r"/mail/compose/\d+\?fresh$", draft_url.removeprefix(origin)):
        raise RuntimeError(f"Compose's route is {draft_url}")
    if len(request(browser+"/window/handles")) != handles:
        raise RuntimeError("Compose opened a second window or tab")
    enter_mail()
    wait("Compose's subject field", lambda: script(
        """const root = document.querySelector('[aria-label="Subject"]');
        return !!(root && (root.matches("input,textarea") || root.querySelector("input,textarea")))"""))
    seen["4 compose"] = {"route": draft_url.removeprefix(origin), "windows": handles}
    top()
    post("/back", {})
    wait("the list's route after Compose", lambda: url() == list_url)

    # 6. No desktop call leaves the page.
    def quiet(after):
        """Item 6's reading of the mail frame, which must still be its first document."""
        enter_mail()
        errors = script("return window.__smokeErrors || []")
        if errors:
            raise RuntimeError(f"the page's errors and warnings {after}: {errors}")
        wails = script(WAILS_REQUESTS)
        if wails:
            raise RuntimeError(f"the page called the desktop shell {after}: {wails}")
        if len(documents) != 1:
            raise RuntimeError(f"the frame loaded {len(documents)} documents {after}: {documents}")

    quiet("during the steps")
    seen["6 documents the frame loaded"] = list(documents)  # item 8 loads more
    seen["6 errors and warnings"] = 0
    seen["6 calls of the desktop shell"] = 0

    # 5. Attendance follows the page.
    if attendance:
        for key, value in follow_attendance(attended, browser, post, script, top, enter_mail, url, origin,
                                            quiet).items():
            seen["5."+key] = value
        seen["6 read again"] = "after the tab's return, and with the second app in front: the same"

    # 8. The other modules have routes. Each entry loads the shell anew, so
    # this comes after item 6's readings of the first document.
    pressed = """const b = document.querySelector('[role="toolbar"][aria-label="Modules"] button[aria-pressed="true"]');
        return b ? b.getAttribute("aria-label") : null"""

    def module_shown(want):
        enter_mail()
        try:
            wait(f"the {want} module", lambda: script(pressed) == want, 10)
        except RuntimeError:
            pass  # what is shown instead is the observation
        return script(pressed)

    modules = {}
    for label in ("Calendar", "People", "Tasks"):
        route = "/mail/"+label.lower()
        top()
        post("/url", {"url": origin+route})
        entered = module_shown(label)
        top()
        post("/refresh", {})
        reloaded = module_shown(label)
        top()
        address = url().removeprefix(origin)
        if (entered, reloaded, address) != (label, label, route):
            raise RuntimeError(f"at {route} the module shown is {entered!r}, after a reload {reloaded!r}, "
                               f"and the shell's address is {address}")
        modules[route] = [entered, reloaded]
    seen["8 module routes, entered and reloaded"] = modules
    # The module bar's choice is the shell's address, and Back's too.
    enter_mail()
    press(wait("the module bar's Mail button", lambda: script(
        """return document.querySelector('[role="toolbar"][aria-label="Modules"] button[aria-label="Mail"]')""")))
    top()
    wait("the mail's route after the module bar's Mail", lambda: url() == list_url, 10)
    post("/back", {})
    try:
        wait("the Tasks route after Back", lambda: url() == origin+"/mail/tasks", 10)
    except RuntimeError:
        raise RuntimeError(f"after Back from {list_url} the shell's address is {url()}, not /mail/tasks")
    back_shows = module_shown("Tasks")
    if back_shows != "Tasks":
        raise RuntimeError(f"after Back to /mail/tasks the module shown is {back_shows!r}")
    seen["8 the module bar's Mail, then Back"] = [list_url.removeprefix(origin), "/mail/tasks", back_shows]
    late = script("return window.__smokeErrors || []") + script(WAILS_REQUESTS)
    if late:
        raise RuntimeError(f"the page's errors, warnings and shell calls at the modules' routes: {late}")

    for key in sorted(seen):
        print(f"  {key}: {seen[key]}")
    print("PASS: mail, the narrow reader frame, routes, Compose as a route, no page error, no window buttons, "
          "the modules' routes"
          + (", attendance through a hide and a return" if attendance else ""))


def follow_attendance(attended, browser, post, script, top, enter_mail, url, origin, quiet):
    """Follow maild's attended count on 1 page that stays open (item 5)."""
    record = {}
    attended.until("the visible page counted attended", 1, 30)
    record["1 visible"] = attended.counts()

    # 2. The tab hidden: a second tab in front of it. The page itself notes
    # each change of its visibility, since asking it would show it again.
    enter_mail()
    script("""window.__smokeSeen = [document.visibilityState];
        document.addEventListener("visibilitychange", () => window.__smokeSeen.push(document.visibilityState));""")
    mail_tab = request(browser+"/window")
    other = post("/window/new", {"type": "tab"})["handle"]
    post("/window", {"handle": other})
    post("/url", {"url": "about:blank"})
    took = attended.until("the hidden page no longer attended", 0, 240)
    record["2 hidden: seconds until not attended"] = round(took)

    # 3. The tab visible again: attended again, on 1 connection.
    request(browser+"/window", "DELETE")
    post("/window", {"handle": mail_tab})
    took = attended.until("the returned page attended again", 1, 60)
    record["3 visible again: seconds until attended"] = round(took, 1)
    time.sleep(5)
    if attended.counts() != [1, 0, 1]:
        raise RuntimeError(f"after the return maild's counts were {attended.counts()}, want [1, 0, 1]")
    enter_mail()
    seen = script("return window.__smokeSeen")
    if seen != ["visible", "hidden", "visible"]:
        raise RuntimeError(f"the mail page saw its visibility as {seen}: the tab was not hidden 1 time")
    record["3 the page's visibility"] = seen
    record["3 maild's counts"] = attended.counts()
    quiet("after the tab's return")

    # 4. Another Lodge app in front, with the tab still visible.
    top()
    link = script("""return [...document.querySelectorAll("a,button")].find((e) =>
        /(^|\\/)aside$/.test(e.getAttribute("href") || "") || e.getAttribute("aria-label") === "Aside"
        || e.textContent.trim() === "Aside") || null""")
    if not link:
        controls = script("""return [...document.querySelectorAll("a,button")].map((e) =>
            e.tagName + " " + (e.getAttribute("href") || "") + " " + (e.getAttribute("aria-label") || e.textContent.trim()))""")
        raise RuntimeError(f"the shell shows no control for the second app: {controls}")
    post("/element/"+link[ELEMENT]+"/click", {})
    wait("the second app in front", lambda: url().removeprefix(origin).startswith("/aside"), 10)
    # The shell keeps mail's frame and hides what holds it.
    frame = wait("mail's frame behind the second app", lambda: script(
        """const f = document.querySelector('iframe.frame[title="Mail"]');
        const front = document.querySelector('iframe.frame[title="Aside"]');
        return f && front ? {kept: true, shown: f.getClientRects().length > 0,
                             "hidden by": (f.closest("[hidden]") || {tagName: "nothing"}).tagName.toLowerCase(),
                             "second app shown": front.getClientRects().length > 0} : null"""), 10)
    if frame["shown"] or not frame["second app shown"]:
        raise RuntimeError(f"with the second app in front, mail's frame is {frame}")
    behind = 100  # longer than a hidden page's 90 s without a frame
    time.sleep(behind)
    record[f"4 a second app in front for {behind} s: maild's counts"] = attended.counts()
    record["4 mail's frame"] = frame
    # Mail's frame is kept, so its document can still be read.
    quiet("with a second app in front")
    top()

    # 5. The page closed.
    post("/url", {"url": "about:blank"})
    took = attended.until("no app attended after the page closed", 0, 30)
    record["5 closed: seconds until not attended"] = round(took, 1)
    return record


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("tools", type=Path)
    parser.add_argument("--attendance", action="store_true",
                        help="also follow maild's attended count through a hide and a return (minutes)")
    parser.add_argument("--staged", type=Path, default=STAGED,
                        help="the staged app directory to run on, in place of make lodge-ui-app's")
    parser.add_argument("--deb", type=Path,
                        help="run on what this .deb installs (make deb's dist/frostyard-maild_*.deb), not on a staged build")
    parser.add_argument("--keep", type=Path,
                        help="keep the Lodge root in this new (or empty) directory, for its logs")
    args = parser.parse_args()
    # Nothing is made or removed before these hold: --keep takes a
    # directory that does not exist yet, or an empty one, and never clears one.
    if args.deb is not None:
        if not args.deb.is_file():
            parser.exit(2, f"ui-smoke: --deb {args.deb} is not a file: run make deb first\n")
    elif not (args.staged/"web/index.html").is_file():
        parser.exit(2, f"ui-smoke: {args.staged} has no web build: run make lodge-ui-app first\n")
    if args.keep and args.keep.exists() and (not args.keep.is_dir() or any(args.keep.iterdir())):
        parser.exit(2, f"ui-smoke: --keep {args.keep} exists and is not an empty directory: "
                       "name a new one; this test removes nothing there\n")
    if not (args.tools/"lodge/lodge-e2e").is_file():
        parser.exit(2, f"ui-smoke: {args.tools} has no lodge/lodge-e2e: it is not a directory of Lodge's test tools\n")
    with ExitStack() as cleanup:
        if args.keep:
            args.keep.mkdir(parents=True, exist_ok=True)
            args.keep.chmod(0o700)  # maild wants its socket's directory private
            root = args.keep.resolve()
        else:
            root = Path(cleanup.enter_context(tempfile.TemporaryDirectory(prefix="fm-lodge-")))
        smoke(args.tools.resolve(), args.staged, root, cleanup, args.attendance,
              args.deb.resolve() if args.deb else None)
