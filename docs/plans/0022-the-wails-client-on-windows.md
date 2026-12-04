# Plan 0022: The Wails client on Windows

- **Status:** Accepted (Brian, 2026-12-03), with
  [ADR-0069](../adr/0069-make-the-wails-client-the-windows-desktop-app.md)
  (Accepted, Brian, 2026-12-03). Phase 1 is done (2026-12-03): the
  policy is built on WebView2 and proved in a real window on the Windows
  VM, with each property's failure case (Phase 1, The record, which
  names what the runs do not show);
  [ADR-0070](../adr/0070-read-the-web-view-out-of-wails-window-on-windows.md),
  the read of Wails' window it rests on, is Accepted (Brian,
  2026-12-03); and CI's Windows job runs the tests in a WebView2 window
  on main (Phase 1, On CI, and Done). Phase 2 is done
  (2026-12-03), with 2 differences from its "Done when" that Brian
  accepted (Phase 2, Done): its first step, the observer, found that
  a web view connects to a link's host on the press, and on a hint of
  the page's with no press, on WebView2 and on WebKitGTK;
  [ADR-0071](../adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md)
  (Accepted, Brian, 2026-12-03) gives every web view a proxy that sends nothing on, and is
  built with it (Phase 2, The first step). The reader's proof, the link
  test's additions and the 4 checks are built and run on Linux and on
  the Windows VM, with their failure cases (Phase 2, The reader's
  proof); they are merged (#503), and CI's Windows job ran them on
  main (Phase 2, On main). Phase 3 is not started.
  Brian set the
  order Lodge, then Windows, and on 2026-12-03, told that the first step
  would be this plan and its ADR, said: "Start Windows". The suite kit's
  planner answered the plan the same day (Beside the suite kit, The
  planner's answers), and Brian then accepted both documents: "Accept,
  start Phase 1".

This plan makes the Wails client (`cmd/frostmail-wails`) the Windows
desktop app, in place of the NSGo client, so that Linux, Lodge and
Windows show 1 UI. It follows
[plan 0020](0020-the-wails-client.md), which brought the client to the
Linux desktop, and [plan 0021](0021-the-react-ui-in-lodge.md), which
brought its UI to Lodge. It ends with the NSGo client's removal from the
repository. It builds an installer and puts none on a release:
[plan 0018](0018-the-windows-installer-on-each-release.md) keeps that,
and takes this plan's client and installer once both are accepted.

Who may tag and release is [AGENTS.md's release rule](../../AGENTS.md).
No phase here needs a tag.

## What is true today (2026-12-03)

Read or run at main's `4a87946f`.

- **Windows' app is the NSGo client** (`cmd/frostmail-nsgo`,
  [ADR-0063](../adr/0063-make-the-nsgo-client-the-only-client.md)). CI's
  job "Windows app (native window)" builds it, maild and mailctl on a
  Windows runner and opens the client's window. No release holds a
  Windows app, and the reference installer build cannot run with NSGo
  v0.4.0 (plan 0018's status).
- **The Wails client compiles for Windows.** On the Linux host, in
  `cmd/frostmail-wails`, with the UI's build in `frontend/dist`:
  `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build` exited 0 and wrote
  21.8 MB, and `go vet` and `go test -c` for Windows exited 0.
- **Nothing has run it on Windows.** No window, no test.
- **Outside Linux the shell has stubs** (`native_other.go`): no
  navigation policy, no menu of the platform's, nothing done to the
  frame, no decoration settings. `allowNavigation` (`chrome.go`) already
  names Wails' origin on Windows, `http://wails.localhost`, beside
  Linux's `wails://localhost`.
- **Wails v3.0.0 has no public place for the page's policy on
  WebView2,** by a reading of its source: its "navigation starting"
  handler gives the app nothing and refuses nothing, it has no "new
  window requested" handler, its WebView2 bindings are `internal`, and a
  window gives its window handle alone. After a web view's process
  fails, Wails makes a new web view for the window.
- **Every link of a message asks for a new window** (ADR-0036;
  `MessageFrame.tsx`'s sandbox has `allow-popups`). By WebView2's
  documentation a request that nothing handles opens a WebView2 window
  on the target. No run has shown what this client does.
- **The shell's live tests** (`live_test.go`, `make wails-live`) hold
  the policy in a GTK 4 window: the page's policy and an inline script
  that does not run; the 53 files of
  `internal/render/testdata/hostile` raw in the reader's frame, with a
  canary server that must see nothing; a link that opens outside on the
  press, with a refused `file:` link and a refused navigation of the
  frame; and a window that stays on the app when its page asks to
  leave. Their canary sees requests to its own address alone. They
  assert Linux's origin, and `scripts/wails-live.sh` is Xvfb's.
- **The Windows VM** has an NSGo trial install with real accounts, and
  folders for fixture runs with a pipe and data of their own. A window
  there needs the owner signed in at its desktop, which locks after
  about 5 minutes without input.

## Beside the suite kit

frostui's suite kit plans the WebView2 frame, menus, accent and page
policy in its Phase 6 (plan 0021, Beside the suite kit). Its planner's
brief left the order of that phase and this plan open, and said what
this plan keeps to if Frostmail goes first. The planner has since agreed
that it does (The planner's answers, below):

- **Windows' code is in `*_windows.go` files that export nothing,** as
  `native_linux.go` is, so the kit can take them.
- **The policy is proved in a real WebView2 window, not on a hosted
  runner alone,** with 4 checks: a navigation stays on the app's origin,
  a new window is refused, the opener refuses a scheme that is not
  listed, and the content security policy is enforced.
- **ADR-0038's reader checks still apply.**
- **Nothing the brief asks to keep changes here:** `Shell`'s generic
  method names, the quit protocol, the file-drop modes, `window.json`'s
  fields, the page policy, and the names and places of the files the
  kit's plan moves. A phase that finds it must change one says so to the
  owner first.

### The planner's answers (2026-12-03)

Brian passed on the planner's answer to this plan's pull request
(frostmail#498) on 2026-12-03. What it says, and what this plan does
with it:

- **Frostmail goes first on Windows.** "The kit's Phase 6 will lift
  this code, as Phase 5 lifts native_linux.go." The 2 rules above
  stand: `*_windows.go` files that export nothing, and the kit's 4
  tests in a real WebView2 window.
- **A `replace` of Wails does not carry over to the kit:** Go applies a
  `replace` in the main module alone, so every app on the kit would
  need the same one. The planner prefers an API in Wails or the
  reflection read, and asks that ADR-0069 say so if a fork is chosen
  anyway. Phase 1's candidates are in that order now.
- **The frame, the menus and the accent are built here,** in Phase 3,
  from its table. The kit takes them in its Phase 6. This was an open
  question of this plan and is one no longer.
- **Phase 1's design section and its run in a WebView2 window are put
  where the kit can cite them:** the kit's Windows spike uses them in
  place of a run of its own. Phase 1 has the record for that.

## Phase 1 — The web view is reached, and a window opens (M)

This phase sets what the way to the web view must do, not which way it
is. The choice is the phase's first step: a section of
[design/desktop.md](../design/desktop.md#the-wails-client) (Windows), in
the phase's first pull request, with a run in a WebView2 window as its
evidence. A choice that keeps a patched copy of Wails, or reads what
Wails does not export, is recorded as an ADR first (ADR-0069).

- **The candidates, in the order they are preferred:**
  - **first,** a supported way in Wails, if one exists or its
    maintainers add one;
  - **then** the web view's pointer read out of Wails' window by
    reflection, with WebView2's calls made from the shell's own file;
  - **last,** a patched copy of Wails behind a `replace`, as go-imap's
    is. Go applies a `replace` in the main module alone, so every app
    on the kit would need the same one (The planner's answers). If it
    is chosen all the same, ADR-0069 or an ADR that amends it says so
    and why.
- **What the way must do,** in `native_windows.go`:
  1. It sees each navigation of a window's web view, with its address,
     and can refuse it before a request leaves.
  2. It sees each request for a new window, with its target and whether
     the user's press started it, and refuses the window.
  3. It is on every web view of every window, and on the web view Wails
     makes after a process failure.
  4. When a Wails version breaks it, a test fails. It never goes
     quietly unset.
- `prepareWindow` on Windows calls `allowNavigation` for 1 and hands 2's
  target to the opener on the user's press, as
  `frostmailDecidePolicy` does on Linux. `native_other.go` keeps the
  stubs for what is neither Linux nor Windows.
- `make wails-build-windows` builds the UI and then
  `build/windows/frostmail-wails.exe`, with `CGO_ENABLED=0` and
  `-H windowsgui`.
- The live tests run on Windows: they take the app's origin from the
  platform, and a script beside `scripts/wails-live.sh` runs them on a
  Windows desktop. `go test .` of the shell passes on Windows too.
- CI's Windows job runs the shell's tests and the live tests, in a
  WebView2 window on the runner. Its display name is not changed.
- **The record the kit cites.** The design section, and a record in
  this plan (Phase 1, The record), are written to be read without this
  repository's history: the way chosen and the ones refused, each with
  its reason; Wails' version, the WebView2 runtime's version and
  Windows' build; the commands that were run; and what each run
  showed, with what it did not show. Both are on main, at addresses
  that do not move.
- **Done when:**
  - the design section is merged, and names for each of 1 to 4 what its
    test observes;
  - this plan holds Phase 1's record as the paragraph above asks, with
    a run in a WebView2 window on a Windows desktop among its runs, and
    not on a hosted runner alone;
  - on main, CI's Windows job runs the 4 live tests in a WebView2
    window, and its log shows the origin the page loaded from, the
    number of hostile files shown (the folder's count), the canary's 0
    requests, the address the opener was given for the allowed link, and
    the window count before and after the presses;
  - **failure case of 1:** on the pull request's branch, with the
    navigation handler not attached, `TestZTheWindowLoadsOnlyTheApp`
    fails on the canary's request for `/top`, or on the window's
    address (recorded in the pull request);
  - **failure case of 2:** with the new-window handler not attached,
    `TestALinkOpensOutsideOnThePress` fails on the window count, or on
    an opener that was given nothing (recorded in the pull request);
  - **3:** a test ends a window's web view process, waits for Wails'
    new web view, and then runs the navigation of 1 again, which must
    still be refused. How a test ends that process and knows the new
    web view is there is not known yet: it is designed in the first
    step. Its failure case attaches the handler to the first web view
    alone, and fails on the canary's request;
  - **4:** a test fails when the way finds no web view on a window
    that has one. Its failure case gives the way a wrong name or index
    for what it reads, and fails on that assertion.

### The record (2026-12-03)

Written to be read without this repository's history. The design is
[design/desktop.md, The page policy on WebView2](../design/desktop.md#the-page-policy-on-webview2),
and the choice is
[ADR-0070](../adr/0070-read-the-web-view-out-of-wails-window-on-windows.md),
which Brian accepted on 2026-12-03, after the runs below: "Accept
ADR-0070".

**The way chosen** is the second candidate. The shell reads a window's
`ICoreWebView2` out of Wails' `WebviewWindow` by reflection, through the
fields `impl`, `chromium` and `webview`, and calls WebView2's COM methods
by their place in the interface, from Go, with no cgo
(`cmd/frostmail-wails/native_windows.go`).

**The ways refused:**

- *An API of Wails' own:* none exists. Wails v3.0.0's "navigation
  starting" callback gets the sender alone, it registers no "new window
  requested" handler, its bindings are in an `internal` package, and a
  window gives its window handle alone. v3.1.0 was read and has none.
  Others have asked for one, read on 2026-12-03 after the runs below:
  Wails' issue [6528](https://github.com/wailsapp/wails/issues/6528)
  (open) asks for cancellable navigation and new-window policies, and
  its pull request [6300](https://github.com/wailsapp/wails/pull/6300)
  (open since 2026-10-18, not merged) adds an `OnBeforeNavigate` option
  on the 3 platforms. By its description a request for a new window
  arrives there as a main-frame navigation, with no mark that it is one
  and none of the user's press, both of which the opener's rule needs.
  Nothing here has run that pull request.
- *A patched copy of Wails behind a `replace`:* the kit could not carry
  it (The planner's answers), and the read does the job.
- *A navigation handler alone:* a refused navigation's request is still
  sent (run 1 below).

**What ran, and where.** A Windows 11 Pro desktop in a virtual machine
(build 26300), with the owner signed in at its desktop, WebView2 runtime
158.0.4370.45, Wails v3.0.0. The test program was built on the Linux
host with go1.27.4 and copied to the machine:

```
cd cmd/frostmail-wails
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -tags integration -o frostmail-live.test.exe .
```

It ran in the desktop session, with folders of its own for the app's
files, WebView2's data and temporary files, on a pipe of its own name,
and with no maild: the window shows the app's page, which says it is
connecting. A failure case sets `FROSTMAIL_LIVE_SKIP`, which leaves 1
part of the policy off. Runs 3 and 4 are of the program whose SHA-256
begins `062d25e2`; run 3 was started by `scripts/wails-live.ps1 -Exe`.
The code on the branch differs from that program by 1 later change,
which takes the registrations of a refused attempt off the web view
again (run 5).

1. **The first spike, with the navigation and new-window handlers
   alone.** `TestZTheWindowLoadsOnlyTheApp` failed: the window stayed on
   the app, and the canary was asked `GET /top`. In the 1 run that timed
   it, the handler was entered at 13:59:01.047, refused at 13:59:01.785
   (the trace held it for 700 ms first), and the canary's request came
   at 13:59:01.794, with `Sec-Fetch-Dest: document`. The same trace
   showed the handler asked about the window's first page,
   `http://wails.localhost/`. With the navigation handler off, the
   canary was asked `GET /top` and `GET /favicon.ico`, and the window
   left the app.
2. **With the request handler added:** the 4 live tests and
   `TestTheWebViewIsFound` passed.
3. **The final program, all tests:** exit 0. 32 tests passed and 4 were
   skipped. The 6 live tests passed:
   `TestThePageHasTheAppsPolicy`, `TestHostileMailInTheFrame` (the
   folder's 53 files), `TestALinkOpensOutsideOnThePress`,
   `TestZTheWindowLoadsOnlyTheApp`, `TestTheWebViewIsFound` and
   `TestTheNextWebViewRefusesToo`. The last ended the browser process;
   348 ms later the window had a web view at another address, in
   another browser process, and the link test and the navigation test
   passed on it. In the 5 runs that ended the process and passed (run 5
   among them), that time was 334 to 364 ms. In the 1 such run whose log was read for it,
   Wails logged the failure and its rebuild, and the shell logged that
   the policy was on the new web view at its first asking. The 4
   skipped tests need a symbolic link, which the desktop's user may not
   make. As an administrator over SSH, with no window, the shell's unit
   tests passed with none skipped (29, before the test of `allowRequest`
   was added).
4. **The failure cases, each exit 1:**

   | Property | Left off | Test | What it failed on |
   |---|---|---|---|
   | 1 | the request handler | `TestZTheWindowLoadsOnlyTheApp` | `the window loaded [GET /top]` |
   | 1 | the navigation handlers | the same | `the window left the app for "chrome-error://chromewebdata/"` |
   | 2 | the new-window handler | `TestALinkOpensOutsideOnThePress` | `timed out waiting for the link's opening`: the opener was given nothing |
   | 3 | the policy on a window's later web views | `TestTheNextWebViewRefusesToo` | the policy was on the first web view and not the window's; `the window loaded [GET /top GET /favicon.ico]`, and it left the app for the canary's address |
   | 4 | the field's right name | `TestTheWebViewIsFound` | `wails: no field "webview of another Wails" on the way to a window's web view`; in the run of this case before the final program, the app logged the same error for the window |

5. **The branch's code, all tests** (the program whose SHA-256 begins
   `4ace3486`, by `scripts/wails-live.ps1 -Exe`): exit 0, 32 passed, 4
   skipped as in run 3, and the new web view was there 352 ms after the
   process was ended. The failure cases were not run again on it.

**What the runs do not show:**

- No run of this record was on CI or on a hosted runner: On CI, below,
  holds that.
- 1 machine, 1 WebView2 runtime version, 1 Windows build. No run on
  Windows 10.
- The failure case of property 2 failed on the opener, not on a count
  of windows: the count is of Wails' windows, and a window WebView2
  made by itself would not be in it. Nobody looked at the screen for
  one during that run.
- The link that would load in the frame itself never reached the
  navigation handler in the traced run: the trace showed `about:srcdoc`
  alone. Something before the handler stopped it; no run shows what.
- The request that followed a refused navigation was timed 1 time.
  Nothing here says why WebView2 sends it.
- No run shows whether a WebSocket, or a connection made before a
  request, reaches the request handler. The canary records requests it
  is sent, not connections.
- A failure of a process other than the browser's (a renderer's) was
  not tried: Wails loads the page again in the same web view then, by a
  reading of its source.
- The time between a new web view's making and the policy on it was not
  measured; the shell's log gives the number of askings alone.
- The program was started by a test, not by a person: no one used the
  app in a window on Windows, and no picture of it was reviewed. Its
  window has no frame of Windows' yet (Phase 3).

**Still open in this phase** when this record was written: CI's Windows
job running the shell's tests and the live tests, with what its log must
show (Done when), which On CI, below, takes up. The design section and
this record are on main since 2026-12-03 (#499).

### On CI (2026-12-03)

CI's job "Windows app (native window)" builds the client's UI on its
runner and runs `scripts/wails-live.ps1`, which builds the test program
there and runs it (#500).

**The run on that pull request,** at its first commit: a hosted
`windows-2025` runner, Windows Server 2025 Datacenter (build 26100),
WebView2 runtime 157.0.4341.60. The script exited 0; 36 tests passed and
none was skipped, the 4 that need a symbolic link among them. The job's
log shows what "Done when" asks:

- `the page loaded from "http://wails.localhost", with the app's policy`;
- `53 hostile files were shown in the frame; the canary got 0 requests
  of theirs, and the control's`;
- `the opener was given ["https://example.test/opened?x=1"]; 1 windows
  before the presses and 1 after; the canary got 0 requests`;
- `TestZTheWindowLoadsOnlyTheApp`, `TestTheWebViewIsFound` and
  `TestTheNextWebViewRefusesToo` passed: the browser process was ended,
  the window had a web view in another browser process 349 ms later,
  and the shell logged the policy on it at its first asking.

So the policy is shown on a second machine, a second Windows build and a
second WebView2 version.

**The run on main,** of the merge of #500 (`8192bd8e`), on the same kind
of runner with the same WebView2 runtime: the CI run succeeded, and in
the job the script exited 0, with 36 tests passed, none skipped and
none failed. Its log shows the same 3 lines, word for word: the origin
`http://wails.localhost`, 53 hostile files with 0 requests of theirs at
the canary, and the opener given `https://example.test/opened?x=1`
alone, with 1 window before the presses and 1 after. In
`TestTheNextWebViewRefusesToo` the window had a web view in another
browser process 319 ms after the first was ended, and the shell logged
the policy on it at its first asking.

**The failure cases on main's code.** The record above ran them on the
branch's code before its last change. They ran again on the Windows VM,
in its desktop session, on a program built from `8192bd8e` (SHA-256
begins `d7d478fd`), each with exit 1 and the same failure as in the
table: the canary's `GET /top` without the request handler; the window
at `chrome-error://chromewebdata/` without the navigation handlers; the
link's opening timed out without the new-window handler; the canary's
`GET /top` and `GET /favicon.ico`, and a window that left the app,
without the policy on later web views; and the missing field's name
without the field's right name.

**What CI's runs do not show:** they are 2 runs, on 1 kind of runner
with 1 WebView2 version; no failure case ran on a runner; and no person
saw the window there.

### Done (2026-12-03)

Each line of "Done when" has its evidence:

- the design section is on main (#499) and names what each property's
  test observes;
- the record above holds the way chosen and refused, the versions, the
  commands and the runs, with a Windows desktop among them;
- on main, CI's Windows job runs the live tests in a WebView2 window,
  and its log shows the origin, the count of hostile files, the
  canary's 0 requests, the opener's address and the window counts (On
  CI);
- the failure cases of properties 1 to 4 each failed on an assertion of
  the guarded behavior, on the branch's code (#499's description) and
  again on main's.

What the phase leaves, for later phases and not for this one: the
reader's proof on the owner's Windows desktop with an observer of every
request (Phase 2), a window with Windows' frame and menus (Phase 3), and
what "What the runs do not show" lists.

## Phase 2 — The reader and the policy, on a Windows desktop (M)

ADR-0038's checks, of this client, and the kit's 4. This phase replaces
plan 0018's Phase 2, which set the same properties for the NSGo client's
reader. How a test sees every request of WebView2 was not known when
the plan was written: the design was this phase's first step, a section
of design/testing.md that says for each property what the test observes
and why that covers it. It is
[The observer at the sink](../design/testing.md#the-observer-at-the-sink)
(The first step, below): WebView2 takes a proxy from the browser
arguments that Wails' options pass on, and a proxy sees a request to any
name.

- **The observer sees every request the page starts, to any
  destination** (a loopback address, a name such as `canary.test`, any
  scheme it can carry), not only requests to a server of the test.
- **The observer's control:** a test-only page that does start a
  request to a destination outside the test's own servers. The observer
  must report it, else the test fails.
- **The reader test** shows each file of
  `internal/render/testdata/hostile` raw in the reader's frame, and
  again as maild's renderer writes it. It fails on any request, and
  when the number of files shown is not the folder's. It prints both
  numbers.
- **The link test** is `TestALinkOpensOutsideOnThePress`, with these
  added: for each refused target, the test first asserts that the
  handler received the target as the test wrote it, and only then that
  the opener's log has nothing. A target that WebView2 changes before
  the handler sees it is tested at the opener's own boundary
  (`internal/desktop/opener`'s tests), with the exact string.
- **The 4 checks** are named in the test's output, each with what it
  observed: the navigation refused and its address; the window count
  after a new-window request; the opener's refusal of `file:` and of 1
  more scheme that is not listed; the content security policy's header
  and the inline script that did not run.
- CI's Windows job runs them. Then they run in the Windows VM, in the
  desktop's session, with a pipe, data and settings of the test's own,
  in 1 sitting after the owner signs in.
- **Done when:**
  - on main, CI's Windows job's log shows the number of hostile files
    shown 2 times (raw, rendered), 0 requests, the control's request,
    each link case, and the 4 checks' lines;
  - the same run's output from the VM is in this plan's record, with
    the WebView2 runtime's version, Windows' build and the date, and a
    screen picture taken during the run that shows the app's window and
    not the lock screen;
  - **failure cases:** the reader test with the app's content security
    policy left off the frame's page fails on the observer's request
    from a hostile file that loads an image; the observer's control
    with the observer's proxy left off fails on "the control's request
    was not seen". Both are recorded in the pull request;
  - the design section is merged.

### The first step: the observer, and what it found (2026-12-03)

**The design** is
[design/testing.md, The observer at the sink](../design/testing.md#the-observer-at-the-sink).
The observer is the web view's proxy, which records what each
connection asks and sends nothing on, and beside it a canary that
records every TCP connection to a loopback port. It is built for both
platforms (`cmd/frostmail-wails/live_test.go`).

**What it found.** The canary of Phase 1's tests recorded HTTP requests.
One that records connections showed that a web view connects to a
link's host on the press, and on a `preconnect` or `prerender` hint
with no press, while every handler of the policy does what it should;
on WebView2 the 53 hostile files, raw in the frame, gave the canary 2
connections with no request. WebKitGTK does the same for the press and
the `preconnect` hint.
[ADR-0071](../adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md)
(Accepted, Brian, 2026-12-03) holds each run's numbers, and the decision built here: every
web view has the shell's sink as its proxy
([design/desktop.md](../design/desktop.md#no-route-to-the-network)). So
Phase 1's line "0 requests of theirs at the canary" stands as written,
for requests, and did not show that nothing connected.

**What is built:** the sink (`sink.go`), given to WebView2 by browser
arguments and to WebKitGTK on its network session; the observer and the
canary; `TestAWebViewHasNoRouteOut` with its control; and the canary's
connections as a failure of `TestHostileMailInTheFrame` and
`TestALinkOpensOutsideOnThePress`.

**Of this phase's lines, the first step settles 2:** the observer sees a
request to any destination, and its control fails when the proxy is left
off (the second failure case of "Done when": the run below). The reader
test's 2 forms, the link test's additions, the 4 checks' lines and the
VM's run were not built in this step: The reader's proof, below, has
them.

**The runs,** on the code as it is in the pull request. Linux: the nsl
machine (Debian 13, WebKitGTK 2.54.0, GTK 4.18.6), under Xvfb,
`scripts/wails-live.sh -v`. Windows: the Windows 11 Pro VM (build
26300), the owner signed in, WebView2 158.0.4370.45, a test program
cross-built with `CGO_ENABLED=0` (its SHA-256 begins `bc8db3d4`),
`scripts/wails-live.ps1 -Exe` in the desktop's session.

| Run | Linux | Windows |
|---|---|---|
| all tests, with the sink | exit 0: 37 passed, none skipped | exit 0: 35 passed, 4 skipped (they need a symbolic link) |
| the hostile test's line | 53 files, 0 requests of theirs, 0 connections at the canary; the sink was asked for the control's image alone | 53 files, 0 requests of theirs, 0 connections at the canary; the sink was asked for 2 connections with no request, and the control's image |
| `TestAWebViewHasNoRouteOut` | 0 connections at the canary; the sink was asked: `CONNECT` (the `https` hint), a connection with no request (the `http` hint), nothing (`prerender`), `CONNECT` (the `https` press), a connection with no request (the `http` press) | 0 connections at the canary; the sink was asked the same, and 2 `CONNECT`s for `prerender` |
| the run's last line: asked for no loopback address | `CONNECT example.test:443`, 1 time (the link test's `https` link) | `CONNECT example.test:443` 2 times (the link test runs 2 times), `CONNECT config.edge.skype.com:443` 2 times (2 browser processes) |
| **the sink left off** (`FROSTMAIL_LIVE_SKIP=proxy`) | exit 1, 2 tests failed | exit 1, 4 tests failed |
| `TestAWebViewHasNoRouteOut` | `the control's request was not seen at the sink, which was asked []`; `a web view connected to the canary, past its proxy`: the control's `GET /control.png`, then a TLS hello, a connection with no request, a TLS hello, a connection with no request | the same 2 failures; the canary got 11 connections: the control's, 8 with a TLS hello and 2 with no request |
| `TestHostileMailInTheFrame` | failed on the control's request, which reached the canary; no other connection | failed: 2 connections with no request, and the control's |
| `TestALinkOpensOutsideOnThePress` | passed | failed: 2 connections with no request (1 when it ran again on the next web view) |

`make verify` (host) and `make wails-test wails-live
wails-build-windows` (nsl) exited 0.

**On CI,** the pull request's first run (frostyard/frostmail#502,
commit `4682d302`): every job passed. The job "Windows app (native
window)" ran on a hosted `windows-2025` runner (Windows Server 2025
Datacenter, build 26100, WebView2 157.0.4341.60): the script exited 0
with 39 tests passed, none skipped and none failed.
`TestAWebViewHasNoRouteOut` printed 0 connections at the canary, and
the sink was asked as on the VM. The hostile test printed 53 files, 0
requests of theirs and 0 connections at the canary. The run's last line
has `CONNECT config.edge.skype.com:443` 4 times and `CONNECT
example.test:443` 2 times. The job "Wails client (UI checks, live
window)" passed on its Linux runner; its log has the 2 `ok` lines and no lines of the tests
(it does not run them with `-v`).

The pull request merged on 2026-12-03 (`8edc2529`). Its last commit
(`3ba73675`) differs from `4682d302` in docs alone. On it every job
passed, after 1 re-run of the job "Verify (make verify)": its first run
failed in `TestPollContinuesWhileDraftCopyIsDeferred`
(`internal/mailsync`), a package the pull request does not change. The
test's line showed the queued delete op at 0 attempts; its cause was not
looked for. The test passed 200 times in a row on the development
machine.

**What these runs do not show.** 1 machine for each platform beside
CI's runners, and 2 versions of WebView2. No failure case ran on a
runner. With the sink left off, the Linux
link test passes: its links name `example.test` and a refused address
of the canary's that WebKitGTK did not connect to in that run, so on
Linux `TestAWebViewHasNoRouteOut` alone holds the press. No picture of
the screen is kept. What ADR-0071 lists as not shown is not shown here
either.

### The reader's proof, the link test and the 4 checks (2026-12-03)

Built on the first step, for both platforms
(`cmd/frostmail-wails/live_test.go`;
[design/testing.md](../design/testing.md#the-observer-at-the-sink)):

- **The reader test** (`TestHostileMailInTheFrame`) shows each file of
  the hostile folder 2 times, raw and as maild's renderer writes it
  (`internal/render`, which the test imports; the client's module gains
  4 indirect modules that maild's has). It fails on any request of
  theirs, on a request for an address no test names, on a connection to
  the canary, and when a count is not the folder's. It prints the 3
  numbers, and the requests made before the rendered files were shown.
  The renderer's HTML goes into the frame as it is: `MessageFrame`'s
  rewriting of part addresses is not applied.
- **The link test** (`TestALinkOpensOutsideOnThePress`) presses 5
  links. The shell logs, for debugging, each link a page asked a window
  for and each navigation it refused (`linkAsked`), and the test reads
  those lines: for a refused link it asserts first that the handler
  received the address as written, then that the opener's log has
  nothing new.
- **The 4 checks** are lines of the output that begin "check 1" to
  "check 4".
- **`FROSTMAIL_LIVE_SKIP=csp`** takes the content security policy's
  header off every answer of the asset server, in the test program.

**2 things the tests found that change this phase's lines:**

- **A `file:` link reaches no handler,** on WebView2 and on WebKitGTK:
  the engine refuses it by itself. Until now the link test took the
  opener's empty log as the opener's refusal of it. So check 3 shows the
  opener's refusal of 2 other schemes, `ftp:` and one nobody has
  (`x-frostmail-live:`), which reach the handler as written; the
  opener's refusal of a `file:` address is its own tests'
  (`internal/desktop/opener`, `file:///etc/passwd`). "Done when" asks
  for `file:` and 1 more scheme: this differs. Brian accepted it
  (Done, below).
- **The first failure case needs the request handler off too on
  WebView2.** With the content security policy off alone, the reader
  test passes there: the request handler answers each request in the
  app. It fails with both off. On WebKitGTK, which has no request
  handler, it fails with the policy off alone. This differs from "Done
  when" as written. Brian accepted it (Done, below).

**The runs,** on the code of this record's commit. Linux: the nsl
machine (Debian 13, WebKitGTK 2.54.0), under Xvfb. Windows: the Windows
11 Pro VM (build 26300), the owner signed in, WebView2 158.0.4370.45, in
the desktop's session, a test program cross-built with `CGO_ENABLED=0`
(its SHA-256 begins `4b4646fa`), all runs in 1 sitting on 2026-12-03.

| Run | Linux | Windows |
|---|---|---|
| all tests | exit 0: 37 passed, none skipped | exit 0: 35 passed, 4 skipped (they need a symbolic link) |
| the reader test's line | the folder holds 53 files, 53 shown raw, 53 rendered; 0 requests of theirs; 0 connections at the canary; the sink was asked for 1 connection with no request, and the control's image | the same numbers; the sink was asked for 2 connections with no request, and the control's image |
| the frame's own link | no handler heard of it; nothing loaded | the frame's navigation handler received it as written and refused it; nothing loaded |
| the `file:` link | no handler was asked; nothing opened | the same |
| check 3 | the handler received `ftp://example.test/pub/file` and `x-frostmail-live:thing` as written; the opener refused each ("the scheme … is not allowed"); its log had nothing new | the same |
| check 2 | 1 window before the 5 presses and 1 after | the same |
| the allowed link | the handler received `https://example.test/opened?x=1` as written; the opener was given it alone | the same |
| check 1 | the handlers received the refusal of the canary's `/top` as written; the window stayed at `wails://localhost/`; 0 requests | the same, at `http://wails.localhost/` |
| check 4 | the header is the app's policy; the inline script ran: false | the same |
| **the policy off** (`csp`) | exit 1, 2 tests failed. The reader test: 28 requests of the raw files, all asked of the sink, none after the rendered files were shown (`a hostile message made a request: GET /remote-img.png`, and 27 more). Check 4: the header is `null`, the inline script ran | exit 1, 1 test failed (check 4, as on Linux). The reader test passed: 0 requests |
| **the policy and the request handler off** (`csp,request`) | not run: Linux has no request handler | exit 1, 5 tests failed. The reader test: 33 requests of the raw files, none after the rendered files were shown |
| **the sink off** (`proxy`) | exit 1, 2 tests failed: `the control's request was not seen at the sink, which was asked []`, and connections at the canary (1 with no request from the raw files) | exit 1, 4 tests failed: the same line, and connections at the canary (2 with no request from the raw files) |
| Phase 1's 5 cases again | not Linux's | each exit 1: `navigation` (3 tests failed), `newwindow` (2), `request` (2), `later` (1), `field` (5) |

`make verify` (host), `make flatpak-sources` (no change to the file) and
`make wails-test wails-live wails-build-windows` (nsl) exited 0.

**On CI,** the pull request's first run (frostyard/frostmail#503,
commit `07600aa8`): every job passed. The job "Windows app (native
window)" ran on a hosted `windows-2025` runner (Windows Server 2025
Datacenter, build 26100, WebView2 158.0.4370.45): 39 tests passed, none
skipped and none failed. Its log has the reader test's line with the
numbers of the VM's run (53 files, 53 raw, 53 rendered, 0 requests of
theirs, 0 connections at the canary, and the control's image asked of
the sink), each of the 5 links' lines as in the table above, and the 4
checks' lines, checks 1 to 3 a second time on the next web view. The
job "Wails client (UI checks, live window)" passed on its Linux runner;
its log was not read for the tests' lines (it does not run them with
`-v`). No failure case ran on a runner.

A [picture of the VM's screen](../images/plan-0022-phase-2-vm.png),
taken about 9 s after the run of all tests was started, shows the app's
window on the desktop with the taskbar, and no lock screen. The
window's page says it is reconnecting to maild: the test's settings
name no maild that runs. The picture is the whole screen, on the
owner's word ("use the whole screen picture", 2026-12-03).

**The taskbar's clock does not date the picture.** It reads 4:13 PM on
12/3/2026. The picture was copied from the VM at 16:22 that day, after
the run ended, so it was taken some minutes after 4:13 PM. A picture of
the idle desktop taken at 19:17 the same day reads 4:13 PM too: the
taskbar was not being redrawn. Why was not looked for; the VM's display
has a timeout. At 19:17 no lock screen's process ran in the session
(`LogonUI`, `LockApp`); at the time of the run that was not checked,
and the picture is what shows the desktop then.

**Seen in 1 run and not looked into:** in the run with the policy off
on Windows, after the test ended the browser process, the sink was
asked `GET http://wails.localhost/wails/stream/poll` and `POST
http://wails.localhost/wails/stream/send`: 2 requests of the page's for
the app's own origin, at the proxy and not answered in the program. No
other run's last line has them. With the sink they ended there.

**Against this phase's "Done when":**

- *CI's Windows job's log on main:* On main, below.
- *The VM's run in this record, with the versions, the date and a
  picture:* the output, the versions and the picture are above.
- *The failure cases:* run, above, with the 2 differences named.
- *The design section merged:* it is on main (#502, #503).

**What these runs do not show.** 1 machine for each platform beside
CI's runners. No person used the app in a window. The rendered form is
the renderer's HTML in the test's frame, not `MessageFrame`'s own
document. Each link was pressed 1 time in a run (2 on Windows, where
the test runs again on the next web view). A scheme that the system has
a program for was not pressed: whether WebView2 hands such a link to
the handler or to the system is not shown.

### On main (2026-12-03)

The pull request (frostyard/frostmail#503) merged on 2026-12-03
(`1ee3784c`), on the owner's word, with every job passed on its last
commit and no review on it. CI's run on main for that commit: every job
passed. The job "Windows app (native window)" ran on a hosted
`windows-2025` runner (Windows Server 2025 Datacenter, build 26100,
WebView2 158.0.4370.45): 39 tests passed, none skipped and none failed.
Its log shows, for each line of "Done when":

- **The hostile files, 2 times:** "the hostile folder holds 53 files:
  53 were shown raw in the frame, and 53 as maild's renderer writes
  them".
- **0 requests:** "the web views made 0 requests of theirs (0 before
  the rendered ones were shown)", and 0 connections reached the canary.
- **The control's request:** the sink was asked for the control's image
  (`GET http://127.0.0.1:PORT/control.png`), beside 2 connections with
  no request.
- **Each link case,** 2 times (the second on the next web view): the
  frame's own link, received by the handlers as written and refused;
  the `file:` link, for which the engine asked no handler, and nothing
  opened; `ftp://example.test/pub/file` and `x-frostmail-live:thing`,
  received as written and refused by the opener; and
  `https://example.test/opened?x=1`, the only address the opener was
  given.
- **The 4 checks' lines:** check 1, the handlers received the refusal
  of the canary's `/top` as written, the window stayed at
  `http://wails.localhost/`, 0 requests; check 2, 1 window before the 5
  presses and 1 after; check 3, the 2 refusals above, with nothing new
  in the opener's log; check 4, the header is the app's policy, and the
  inline script ran: false.

The run's last line: the sink was asked for 28 connections in all, and
those for no loopback address were `CONNECT config.edge.skype.com:443`
4 times and `CONNECT example.test:443` 2 times. No failure case ran on
a runner.

### Done (2026-12-03)

The phase is done, with 2 differences from its "Done when" that Brian
accepted on 2026-12-03 ("accept both"). Against each line:

- *main's log:* shown (On main). **It differs in check 3,** which has
  the opener's refusal of `ftp:` and of `x-frostmail-live:` where "Done
  when" asks for `file:` and 1 more scheme: no handler is asked about a
  `file:` link on either engine, and the opener's refusal of
  `file:///etc/passwd` is its own tests'. Brian accepted this.
- *the VM's run in the record:* the output, WebView2's version,
  Windows' build and the date are in The reader's proof, with the
  picture of the screen during the run, which shows the app's window
  and no lock screen.
- *the failure cases:* both failed, on the nsl machine and the VM, and
  are recorded here and in #503's description. **The first differs on
  WebView2,** where the reader test fails with the content security
  policy off only when the request handler is off too; with the policy
  off alone it fails on WebKitGTK. Brian accepted this. The second, the
  control with the proxy left off, failed on both as written.
- *the design section:* merged (#502, #503).

What the phase leaves is in "What these runs do not show", above, and
in the open questions: no failure case on a runner, a link of a scheme
the system has a program for, the page's stream requests seen at the
proxy in 1 run, and a name's lookup.

## Phase 3 — What is Windows' own (M)

The first step is a table in this plan: each row a thing the desktop
gives, with what the Linux client does, what the NSGo client does on
Windows, what this client does on Windows after Phase 1, and what is
proposed. The owner chooses the rows that are built, as he did in plan
0020's Phase 3 and plan 0021's Phase 2. Each row is filled from a run
or a reading, and says which.

- **The rows, at least:**
  - the frame: resize border, shadow, snapping, the corners;
  - the title bar: its buttons and their side, a double click, a right
    click's system menu, a drag;
  - menus at a point, and a text field's own menu;
  - the accent color, the dark mode, the fonts;
  - spelling and its languages;
  - the tray icon and its menu;
  - the count on the taskbar, where Linux has the launcher's;
  - a notification, its click and its Reply, by maild's notifier
    (`--open-message`, `--reply-message`), and a second start of the
    app;
  - how the app starts maild, and what it shows while none answers;
  - an attachment's save and open, a drop of files on compose, print;
  - the kept window (`window.json`): where it is kept, and the
    window's place, which Windows can tell an app;
  - the keys: what is Ctrl on Windows, and the keys Windows keeps;
  - the text size;
  - the problem record `bridge.socket_lost`;
  - the change between a local maild and Lodge.
- The chosen rows are built in `*_windows.go` files, or in the UI where
  the row is the page's.
- **Done when:** the table and the owner's choice, in his words, are in
  this plan; and each chosen row has a test that names what it
  observes, or a record from the VM of what a run showed, with the
  rows no run showed named as such.

## Phase 4 — The installer (M)

- `packaging/windows/` gets Frostmail's own NSIS script, which installs
  this client, `maild.exe`, `mailctl.exe`, the notifier and the icon
  for 1 user, with the steps of `installer.nsh`: the refused folder,
  the AppUserModelID and `frostmail-toast:` registrations, `maild
  -autostart on`, the start of maild, and on uninstall the question
  about `Data` and `Cache`, which a silent uninstall keeps.
  `scripts/windows-installer.sh` builds it, and `tools/nsgoinstaller`
  goes. NSIS is pinned and checked by its SHA-256 where the script
  downloads it.
- The check build stays (`FROSTMAIL_INSTALLER_CHECK`): it installs
  beside a real install, with names, a pipe and a data folder of its
  own.
- The installer installs over the Tauri app, over the MyGo client
  (`v0.10.0` or before) and over an NSGo trial build, and leaves the
  mail where maild looks for it.
- What it does when WebView2's runtime is missing is the open question
  below, answered before the script is written.
- No CI job builds or uploads an installer, by Brian's decision of
  2026-12-01: plan 0018's candidate workflow is where one returns.
  `make windows-installer` works again by hand, and
  `internal/workflowcheck` holds what it held of the script's refusal
  in a form that fits.
- **Done when,** on the Windows VM, with the check build:
  - a silent install exits 0, and a script prints the `DisplayVersion`
    of the check's uninstall entry, the 5 installed files, the 2
    registrations, and the first line of `maild.exe -version` and
    `mailctl.exe --version`;
  - the installed client, started with the check's pipe and fixture
    data, shows its window (a screen picture) and `mailctl account
    list` on that pipe prints the fixture's account alone;
  - a silent uninstall exits 0, removes the files and the 2
    registrations, and leaves the check's `Data` folder with the same
    file count as before;
  - **failure case:** a silent install whose folder is the check's
    mail folder is refused: the installer's exit code is not 0, and the
    folder's file list is the same before and after;
  - each of the 3 installs-over is recorded with what was installed
    before, what the folder held after, and whether maild listed the
    same accounts; one that cannot be staged in the VM is recorded as
    not run.

## Phase 5 — On the owner's Windows desktop (S)

- The owner installs a named build over what his Windows desktop has,
  and uses it on his mail.
- What he finds wrong is fixed here, before plan 0018 puts an installer
  on a release.
- **Done when:** the owner says, of a named build, that he read and
  sent mail with it on Windows, and the record holds his words. The
  record also says what he saw of each of these, or that he did not try
  it: the install over the earlier app with his accounts kept, a
  notification and its click, an attachment opened and saved, a link in
  a message, compose in a window of its own, print, the tray, and the
  app started again after signing out of Windows and in.

## Phase 6 — The NSGo client goes (M)

After Phase 5 closes.

- `cmd/frostmail-nsgo` goes, with its module, its pin of
  `frostui/workspaceui` and of NSGo, its comparison pictures,
  `scripts/build-nsgo-native.sh`, the `nsgo-*` make targets and CI's
  NSGo jobs. The packages of `internal/desktop/` that nothing else
  imports go with it.
- `build/windows/frostmail.exe` is this client's build. CI's job
  "Windows app (native window)" builds and opens it.
- `packaging/flatpak/install.sh`, the development bundle that still
  wraps the NSGo client (plan 0020, Later), wraps this client or goes.
- Dependabot's `gomod` directories, `.github/risk-paths.json`,
  `AGENTS.md`, the designs and `README.md` name what is left. ADR-0063's
  status says it is superseded.
- **Done when:**
  - `go list -m all` in each module names neither NSGo nor
    `frostui/workspaceui`, and a test of `internal/workflowcheck` reads
    the Makefile and every workflow and finds no call of an NSGo build;
  - **failure case:** with `make nsgo-build-windows` put back into
    `ci.yml`, that test fails and names the line (recorded in the pull
    request);
  - on main, CI's Windows jobs pass, and the log of "Windows app
    (native window)" shows this client's window title.

## Later / ideas

- An installer on each release: plan 0018, revised to this client, with
  ADR-0064.
- Signing, and updates from inside the app (ADR-0038 leaves both for
  later).
- Windows on arm64.
- The kit's own WebView2 code in place of this plan's, when the kit has
  it.

## Open questions

- **Whether to tell Wails' maintainers what Phase 1 found:** answered.
  Brian said "Yes, post it" on 2026-12-03, and a comment on their open
  pull request 6300 says both things: the request that is sent after a
  navigation is cancelled, and what the opener's rule needs of a request
  for a new window. A Wails that merges such an option could replace
  the read (ADR-0070). Nobody has read an answer there yet.
- **Phase 2's 2 differences from its "Done when":** answered. Brian
  accepted both on 2026-12-03 (Phase 2, Done).
- **A link of a scheme the system has a program for** (`ms-settings:`,
  `tel:`): the tests press none, so nothing shows whether WebView2
  hands it to the new-window handler or to the system. Pressing one
  opens a program on the desktop that runs the test.
- **The page's stream requests at the proxy,** seen in 1 run after the
  browser process was ended (above): whether Wails answers them in the
  program on the web view it makes next, and what they carry.
- **The picture of the VM's screen:** answered. Brian said to use the
  whole screen (2026-12-03), and it is in the record (Phase 2, The
  reader's proof).
- **A name's lookup.** No test observes DNS, so nothing shows whether a
  web view with the sink looks a name up (a `dns-prefetch` hint).
  Chromium takes `--host-resolver-rules` to fail every lookup; with no
  observer for it, it is not set (ADR-0071).
- **Telling the suite kit's planner of the sink:** the page policy the
  kit is to take grows on both platforms (ADR-0071). Brian relays.
- **WebView2's runtime on Windows 10:** Windows 11 has it. The
  installer can carry Microsoft's bootstrapper, which downloads a
  runtime whose version nobody pins, carry the whole runtime, or stop
  with a message. The owner decides, with whether Windows 10 stays
  supported, by Phase 4.
- **Which of the VM's installs Phase 5 uses:** the VM's NSGo trial
  install with the owner's accounts, or another machine of his. His
  choice, by Phase 5.

## References

- Implements: [ADR-0069](../adr/0069-make-the-wails-client-the-windows-desktop-app.md),
  [ADR-0038](../adr/0038-windows-as-a-second-platform.md),
  [design/desktop.md](../design/desktop.md#the-wails-client),
  [design/testing.md](../design/testing.md#windows)
- Beside: [plan 0018](0018-the-windows-installer-on-each-release.md),
  [plan 0020](0020-the-wails-client.md),
  [plan 0021](0021-the-react-ui-in-lodge.md)
