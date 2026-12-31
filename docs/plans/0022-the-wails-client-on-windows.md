# Plan 0022: The Wails client on Windows

> **2026-12-24:** Historical record. The Windows client, installer and live checks have been retired; the Linux reader protections stay. See [ADR-0072](../adr/0072-build-the-desktop-app-only-for-linux.md).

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
  main (Phase 2, On main). Phase 3's first step, the table, is
  written from readings and a run on the VM (Phase 3, The first step);
  the owner chose the rows to build ("Yes, as proposed", 2026-12-03;
  Phase 3, The owner's choice). Phase 3 is done (2026-12-03): the 13
  chosen rows are built, each with a test, a run on the VM or both
  (Phase 3, The built rows, which names what no run shows), and CI's
  Windows job ran their live tests on main (Phase 3, On main, and
  done). Rows 3a, 11 and 19 stay as they are, on his choice of
  2026-12-04 (What remained, and the owner's answers). Phase 4, the
  installer, is closed (2026-12-03): Frostmail's own NSIS script
  installs this client, and a check build of it ran on the VM, where
  the first 4 lines of "Done when" are shown and the 3 installs-over
  ran on stand-ins, not on what an earlier installer wrote (Phase 4,
  The installer's record, which names what no run shows). Brian
  accepted closing the phase on his word, without installs over real
  earlier installs: "let the installs stand" (Phase 4, On main, and
  closed on the owner's word, which names each missing piece). Phase
  5, on the owner's Windows desktop: he
  chose the VM's install (Phase 5, The first step), ran the named build
  of the installer there himself, and said that it worked and that the
  8 things of "Done when" were confirmed. His words do not say that he
  read and sent mail, and a reading of the VM does not show the
  sign-out (Phase 5, The owner's install, and his words, which names
  what the words and the reading leave open). Phase 5 is closed
  (2026-12-04): Brian accepted closing it on his word, "Close on my
  word", without those pieces of "Done when" (Phase 5, On main, and
  closed on the owner's word, which names each missing piece). Phase 6,
  the NSGo client's removal, is built (2026-12-04; Phase 6, The
  removal's record, which names what no run shows), and done
  (2026-12-04): it is merged (#520), and CI's run on main passed, with
  this client's window title in the Windows job's log (Phase 6, On
  main, and done). The plan's 6 phases are done or closed.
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
the handler or to the system is not shown. (Pressed on 2026-12-04:
What remained, A link of a scheme the system has a program for.)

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

### The first step: the table (2026-12-03)

**How each cell was filled.** "Read" is a reading of code: this
repository's, Wails v3.0.0's (`pkg/application`) or NSGo v0.4.0's, in
the module cache. "Run" is the run below. A cell with neither word is a
reading. The NSGo client's column is all readings: that client was not
started for this table.

**The run.** The client as `make wails-build-windows` builds it (the
tree that is main's `1ee3784c`; the program's SHA-256 begins
`39f77549`), on the Windows VM (Windows 11 Pro, build 26300, WebView2
158.0.4370.45, 1 screen of 1280x800 at 96 DPI), in the desktop's
session, on a maild of the fixture's own with the showcase mail (its
own pipe, data and settings, 2 made-up accounts), on 2026-12-03 from
19:25 to 19:37 by the VM's clock. Presses and keys were sent by a
script (`mouse_event`, `SendKeys`), and each result is a screen picture
or the window's frame as Windows reports it (`GetWindowRect`,
`IsZoomed`). The pictures are not in the repository. No person used the
window.

| # | The desktop gives | The Linux client | The NSGo client on Windows | This client on Windows today | Proposed |
|---|---|---|---|---|---|
| 1 | **The frame:** resize border, shadow, snapping, corners | `Frameless`, with GTK's client-side frame for the desktop's shadow and resize border (`native_linux.go`, `fm_prepare`) | Windows' frame with the title bar hidden: resize borders, DWM's shadow, Windows 11's corners (NSGo's source) | `Frameless` alone; Wails keeps the overlapped style. **Run:** a drag of the right edge widened the window (1000 to 1050), a drag of the bottom left corner moved and sized it, a drag of the title row to the screen's left edge snapped it to the work area's height, and a shadow shows around a window that is not maximized. The corners are square in the pictures; nothing shows whether that is the client or this VM. **Run:** on the first start the window was 1200x780 at y -14 on the 752-high work area, so its title row began above the screen | **1a.** Fit the first size to the screen's work area. **1b.** Nothing else, unless a desktop with a graphics card shows square corners |
| 2 | **The title bar:** buttons and their side, double click, right click's system menu, drag | The page draws it. Buttons and double click follow GTK's settings; a right click opens the desktop's window menu; the row drags (`chrome.go`, `native_linux.go`) | NSGo's own buttons on the right; double click maximizes, right click opens the system menu, the row drags and snaps, and the maximize button shows snap layouts (NSGo's source) | The page draws it. **Run:** the main window has Windows-style buttons on the right (lodge-ui's, chosen by the user agent); a double click maximized to the work area and another restored; the row drags; **a right click on the row opened nothing** (`windowMenu` is a stand-in), while Alt+Space opened Windows' system menu; **at 800 wide the close button is past the window's right edge**, and minimize and maximize are the last 2 in view; a drag that began on the title's text did not move the window (1 try). The compose and Settings windows draw the Linux buttons (compose: minimize, maximize, close; Settings: close). No snap layouts on the maximize button (Wails has them only in its composition hosting, off by default) | **2a.** The system menu on a right click of the row (`native_windows.go`, Win32 calls). **2b.** The close button stays in view at every width. **2c.** Windows' buttons in every window. **2d.** Snap layouts on the maximize button: left out, since Wails' composition hosting changes how the web view is hosted, which ADR-0070's read rests on |
| 3 | **Menus at a point,** and a text field's own | GTK popover menus through `Shell.ContextMenu`; a text field gets WebKitGTK's | Menus that NSGo draws; a text field gets a Win32 menu with Undo, Cut, Copy, Paste, Delete, Select All, and no spelling suggestions (NSGo's source) | The page's own menu (`nativeMenus()` is false on Windows; `popupMenu` returns an error). **Run:** a right click on a message row showed it, with the keys beside each item. **Run:** a right click in the search field showed WebView2's menu: the spelling suggestion, then **"Import passwords", Cut, Copy, Paste, "Paste as plain text", "More tools", "Inspect"**. A right click on a message's text in the reader showed no menu | **3a.** Keep the page's menus (the owner's choice: Win32 popup menus are the other way, and they do not follow the app's dark setting by themselves). **3b.** A text field's menu holds editing and spelling alone: see row 16 for "Inspect", and take "Import passwords" and "More tools" out (WebView2's `ContextMenuRequested`, by ADR-0070's way, or the page's own menu for fields) |
| 4 | **Accent, dark mode, fonts** | Accent from the desktop portal (`chrome.go`, `portalAccent`); dark by the page's `prefers-color-scheme` and `Env.IsDarkMode()`; Inter, bundled | Frostyard's own accent, not Windows'; a saved choice of light, dark or the system's; Inter, embedded | No accent: the portal call is compiled in and fails with no bus, so the page keeps its default. **Run:** with Windows' apps setting dark at start, the page was dark. A change while the client runs was not run (Wails maps Windows' event to the one the shell listens for). The VM's accent is `rgb(0,120,212)`; by the code the page's is not taken from it. Fonts as on Linux. No choice of appearance (plan 0020's row 6, left out for good) | **4.** Windows' accent, from `app.Env.GetAccentColor()`, on the same `Chrome.Accent` |
| 5 | **Spelling** and its languages | WebKitGTK's, in the system's languages (`chrome.go`, `spellLanguages`) | Windows' proofing in plain fields; none in the compose body (NSGo's source) | Nothing is set. **Run:** the compose body and the search field underlined misspelled English words, and the field's menu offered a correction. Which languages WebView2 uses was not looked for; Wails has no option for them | **5.** Nothing |
| 6 | **The tray icon** and its menu | Wails' tray: Open Frostmail, New Message, Get Mail, Quit Frostmail; a click opens; the count in the tooltip; closing hides the window when the user chose it and a panel hosts the icon (`host.go`, `windows.go`) | The same shape by NSGo: Open FrostMail, Compose, Quit | The same code. **Run:** the icon is in the taskbar's hidden icons, and a right click showed the 4 items in a Win32 menu. A left click, the tooltip and closing to the tray were not run | **6.** Nothing, after a run of the 3 things not run |
| 7 | **The count on the taskbar** | The launcher's count (Unity's signal, `internal/desktop/launcher`) | A red overlay with the count, by NSGo's `SetBadge` (`tray_native.go`; NSGo's source). design/desktop.md says "Windows shows no count yet", which the code contradicts | None: `launcher_windows.go` does nothing | **7.** The overlay, by Wails' `dock` service (`SetBadge`, `ITaskbarList3`), and the design's line corrected |
| 8 | **A notification,** its click and Reply, and a second start | maild's notifier shows them; a click runs the app with `--open-message`, Reply with `--reply-message`. With Lodge the app shows them (Wails' service). A second start hands its arguments to the first | maild runs `frostmail-notify.exe` under the id `org.frostyard.Frostmail`, which the installer registers with the `frostmail-toast` protocol; a click starts the app with `--open-message`; no Reply on Windows; reminders have Snooze and Dismiss. With Lodge, NSGo's own toasts | **Run:** a second start with `--open-message 6` exited with code 0, 1 process stayed, and the first window showed message 6. No notification was shown in the run. **Read and seen:** Wails' service registers the id `Frostmail` (the app's name) and an activator for the running program in the user's registry at every start: after the run, the activator's key named the fixture's program, where the test program's runs had left it naming theirs (below) | **8a.** A test's instance, and the live tests, register under a name of their own, never the app's. **8b.** Which id the app's own notes use, beside the installer's `org.frostyard.Frostmail`: the owner's, with Phase 4. **8c.** A run of a note's click, with Lodge |
| 9 | **How the app starts maild,** and what it shows while none answers | It never starts maild; the page says "Connecting to maild…" or "Reconnecting to maild… (why)", with Server Settings | It dials the user's pipe and starts `maild.exe` from its own folder when there is none, once, waiting up to 10 s (`internal/desktop/conn/local_windows.go`) | The same `conn` code. **Seen** in Phase 2's picture: with no `maild.exe` beside the program, the page read "Reconnecting to maild… (start …\maild.exe: … The system cannot find the file specified.)", with Server Settings. The start of a `maild.exe` that is there was not run: the fixture's was started first | **9.** Nothing here; the installer puts `maild.exe` beside the app (Phase 4), and that start is run then |
| 10 | **An attachment's save and open, a drop of files, print** | GTK's dialog or the portal; the opener's check, then the system's handler; a drop gives paths outside the Flatpak; `window.print()` | NSGo's save and open after the same check; no drop of files on compose; a dialog that prints | The same code: Windows' file dialog by Wails, `Browser.OpenFile` after the opener's check with its 2 Windows rules, paths from WebView2 on a drop. **Run:** Ctrl+P from the list showed WebView2's print dialog with the message; its preview has the browser's header and footer (date, "Frostmail", `wails.localhost`, page numbers). Ctrl+P after a click on the message's text did nothing (1 try). Save, open and a drop were not run | **10a.** Print without the browser's header and footer. **10b.** A run of save, open and a drop. Whether a key reaches the app after a click in the message is a question for Linux too |
| 11 | **The kept window** (`window.json`) | `$XDG_CONFIG_HOME/frostmail/window.json`: `width`, `height`, `maximised`. No place: GTK 4 tells none | `%APPDATA%\org.frostyard.Frostmail\storage.json`: width, height and the place; no maximized flag | **Run:** after a quit of the snapped window, `%APPDATA%\Frostmail\window.json` held `{"width":800,"height":752}`. No place is kept | **11.** The owner's choice: as it is, or the place too on Windows (2 fields more, which the kit's brief asks to hear of first) |
| 12 | **The keys** | Ctrl alone; Meta is never bound; Ctrl+Q quits (`frontend/src/lib/keymap.ts`, `host.go`) | Ctrl; nothing avoids a key Windows keeps | The same map. **Run:** Ctrl+comma opened Settings, Ctrl+N a new message, Ctrl+Q quit with 2 empty drafts open, and Alt+F4 closed a compose window whose text was then in All Drafts. Wails turns WebView2's own accelerator keys off. The map binds Ctrl+Alt with 1, 2, 3 and letters, and lets them through in a text field; Windows sends Ctrl+Alt for AltGr. No AltGr press was run | **12.** A press with AltGr is not a Ctrl+Alt binding (the page's keymap, with a test) |
| 13 | **The text size** | The page's zoom from maild's setting (`useTextScale.ts`) | The same 4 scales | The same page code. Not run | **13.** Nothing, after a run |
| 14 | **The problem record** `bridge.socket_lost` | To the journal, by std's `problems` | Dropped: std's `problems` sends nothing on a system that is not Linux | Dropped, by the same library | **14.** Nothing in this plan: it is std's |
| 15 | **A local maild and Lodge** | Outside the Flatpak the change writes `app.json` and every window reconnects (`settings.ChangeServer`) | The same: maild is neither stopped nor started | The same code. Not run: the run had no Lodge | **15.** Nothing, after a run with a Lodge |
| 16 | **The build** (found in the run) | `scripts/build-wails-native.sh` sets no build tag | — | `make wails-build-windows` sets none either. Without the `production` tag Wails runs in its debug mode: on Windows the developer tools are on and the web view's own menus are always on, and **the run's field menu had "Inspect"**; on Linux, by Wails' source, the same mode turns WebKitGTK's developer tools on in every window. **Run on Linux** (below): the client as the script builds it showed "Inspect Element" in the search field's menu, and the same tree built with `-tags production` showed the menu without it. The script is the one the Flatpak's manifest calls; `v0.13.0`'s Flatpak itself was not run | **16.** Both builds take `-tags production`, with a test that holds it, and a run on Windows that shows no "Inspect" |
| 17 | **Where the web view keeps its data** (found) | — | `%LOCALAPPDATA%\org.frostyard.Frostmail\WebView2` | **Run:** `%APPDATA%\frostmail-wails.exe\EBWebView`: Wails' default, in the roaming folder, named for the program's file | **17.** A folder under `%LOCALAPPDATA%\Frostmail` (`WebviewUserDataPath`) |
| 18 | **The last window's closing** (found) | `DisableQuitOnLastWindowClosed`, so the app's own rule ends it (`host.closed`) | — | The option is in `LinuxOptions` alone, so on Windows Wails also quits when its last window closes. **Run:** Ctrl+Q ended the program and left the fixture's maild running | **18.** The same option on Windows, so 1 rule decides on both |
| 19 | **Scroll bars and form controls** (found) | WebKitGTK's | NSGo's own | **Run:** the lists have wide scroll bars with arrow buttons, and Settings' pickers are the browser's plain ones | **19.** The owner's choice: thin scroll bars by the page's styles, or as it is |

**Row 16's run on Linux** (2026-12-03): the nsl machine (Debian 13,
WebKitGTK 2.54.0), under Xvfb with openbox, on the showcase mail
(`scripts/wails-shot.sh`), with this branch's tree, whose code is
main's `7cc742a0`. 2 programs: 1 as `scripts/build-wails-native.sh`
builds it (its SHA-256 begins `b3bd4b96`), and 1 by the same command
with `-tags production` added (`f2bbf674`). In each, a script pressed
the left button and then the right button in the search field
(`xdotool`), and a picture of the screen was taken 2 s later. The
first program's menu: Cut, Copy, Paste, Delete, Select All, Insert
Emoji, Insert Unicode Control Character, **Inspect Element**. The
second program's: the same 7 without Inspect Element. 1 run of each.
"Inspect Element" was not pressed, so no run shows the inspector open.
Nothing else of the tagged program was looked at, and no test ran on
it. The pictures are not in the repository.

**What the test runs left on the VM.** Wails' notification service
writes to the user's registry at every start of the app, and no record
of Phase 1 or 2 says so. On 2026-12-03, before this step's run,
`HKCU\Software\Classes\AppUserModelId\Frostmail` held a display name, an
activator's id and an icon's path under the tests' folder, and 2 keys
under `HKCU\Software\Classes\CLSID` named the live test program as
their `LocalServer32`. After this step's run, 1 of the 2 named the
fixture's program. The installed NSGo client's key
(`…\AppUserModelId\org.frostyard.Frostmail`) is another key; it held a
display name and an icon's path in the install's folder, and nothing
compares it with an earlier state. The owner said the VM is his to
throw away ("it's a throw-away vm. have fun, break things",
2026-12-03), and that the mail account in it is his live mail: the run
kept to the fixture's own maild and did not stop or reach his. The keys
are still there. By the same code CI's runners get such keys too; nobody
looked.

**What the run changed and put back:** Windows' apps setting, to dark
for 1 start and back to light.

**What no run shows.** The corners on a desktop with a graphics card;
snapping by keys; a left click of the tray icon, its tooltip, closing
to the tray; a notification, its click and its Reply; the start of a
`maild.exe` beside the program; an attachment's save and open; a drop
of files; the text size; a change of the theme while the client runs;
a Lodge; a second screen or a screen that is not at 96 DPI; a person's
hand on any of it. Row 16 on Linux: the Flatpak's own program, and
the inspector itself.

**The owner's choice** (Brian, 2026-12-03). He was shown the proposal:
to build 1a, 2a, 2b, 2c, 3b, 4, 7, 8a, 10a, 12, 16, 17 and 18; his to
decide, 3a, 8b, 11 and 19; left out, 2d, 5 and 14. Asked "Build the
rows I proposed for Phase 3?", he said: "Yes, as proposed". So:

- **Built in this phase:** 1a, 2a, 2b, 2c, 3b, 4, 7, 8a, 10a, 12, 16,
  17 and 18.
- **Not built until he says:** 3a (the page's menus stay meanwhile), 8b
  (with Phase 4), 11 and 19 (each stays as it is meanwhile).
- **Left out:** 2d, 5 and 14.
- Rows 6, 9, 13 and 15 propose no change; their runs (6, 13, 15, and
  8c, 10b) are still to do, and row 9's is Phase 4's.

### The built rows (2026-12-03)

The 13 chosen rows are built. Each has a test, a record of a run on the
Windows VM, or both, and each says which. Row 16 merged first
(frostyard/frostmail#508); the other 12 are 1 change.

**The runs.** The Windows VM of the first step (Windows 11 Pro, build
26300, WebView2 158.0.4370.45, 1 screen of 1280x800 at 96 DPI, a work
area of 1280x752), in the desktop's session, on 2026-12-03. 2 kinds:
the live test program in a real WebView2 window
(`scripts\wails-live.ps1`'s way), and the client as `make
wails-build-windows` builds it on the fixture of the first step (a maild
of its own with made-up mail, its own pipe, data and settings). Presses
and keys were sent by a script, and each result is a screen picture, a
pixel of one, or what Windows reports of a window. The pictures are not
in the repository. No person used the window.

- **16, the production tag.** **Tests:** `TestNoDeveloperTools` (live,
  both platforms), which reads the engine's setting and Wails' mode,
  and `TestTheWailsClientIsBuiltForProduction`
  (`internal/workflowcheck`), which holds the tag on the build
  commands. Built without the tag, the live test failed on both
  platforms. **Run:** with the tag the search field's menu had no
  "Inspect".
- **17, the web view's data.** `WebviewUserDataPath` is
  `%LOCALAPPDATA%\Frostmail\WebView2`; a test's instance gets a folder
  of its own (`desktopOptions`, `desktop_windows.go`). **Test:**
  `TestDesktopOptions`. **Run:** the fixture, whose instance is named
  `wailsfixture`, had `EBWebView` under
  `localappdata\Frostmail.wailsfixture\WebView2`. The app's own folder
  was not looked at: no run was the app without an instance's name.
- **18, the last window's closing.** `DisableQuitOnLastWindowClosed` on
  Windows too. **Test:** `TestDesktopOptions`. **Run:** the main window
  closed with a compose window open, and the program stayed; the
  compose window closed, and the program ended; the fixture's maild
  stayed.
- **8a, a test's own name.** A test's instance is `Frostmail-test` to
  Wails (`testAppName`). **Test:** `TestDesktopOptions`. **Run:** after
  a run of the live tests and of the fixture, the registry had a key
  `…\AppUserModelId\Frostmail-test`, and the key `Frostmail` held what
  it held before. No notification was shown under that name.
- **1a, the first size.** The first size is fitted to the screen's work
  area (`fitWorkArea`, `chrome.go`). **Test:** `TestFitWorkArea`.
  **Run:** on a first start the window was 1200x752 at 40,0, where it
  was 1200x780 at y -14 in the first step's run, and `window.json` held
  `{"width":1200,"height":752}`.
- **4, the accent.** `Chrome.Accent` is Windows' accent
  (`w32.GetAccentColor`). **Test:** `TestRGBHex`. **Run:** the unread
  dot in the list was `#0078d4`, which is the VM's accent. A change of
  the accent while the client runs was not run.
- **7, the taskbar's count.** An overlay on the taskbar's button, drawn
  by the shell (`badge.go`) and set by Wails' dock service. **Tests:**
  `TestBadgeLabel`, `TestBadgeImage`, `TestBadgePNG`. **Run:** the
  taskbar's button had a red (`#d92d20`) overlay that read "2"; the
  count was not set beside the sidebar's. A window hidden to the tray and shown
  again was not looked at for its count.
- **2b, the close button stays in view.** The search field keeps back
  214 for Windows' 3 caption buttons, where it keeps 168 on Linux, and
  the main window's least width is 840 on Windows (`mainLeastWidth`).
  **Test:** the toolbar's class for each platform, and the sum that
  gives 214 and 168 (`Toolbar.platform.test.tsx`); no layout runs in
  it. **Run:** asked for 700 by 500, the window was 840 by 500, with
  the 3 caption buttons in view and the search field about 38 wide.
- **2c, Windows' buttons in every window.** **Tests:**
  `WindowButtons.test.tsx`, `ComposeToolbar.platform.test.tsx`. **Run:**
  the compose window drew minimize, maximize and close as caption
  buttons at its right edge; Settings drew the caption's Close, red
  (`#c42b1c`) under the pointer to the window's edge; a press closed
  each. The event, Activity and reminders windows were not opened.
- **12, AltGr.** A press with AltGr is the press of its key with neither
  Ctrl nor Alt (`keymap.ts`). **Tests:** `keymap.altgr.test.ts`, and a
  press in the main window (`Find.test.tsx`); with the keymap's check
  taken out, 3 of them fail. The tests' DOM answers `AltGraph` for any
  press with Alt, which no browser does, so the tests' setup corrects
  it (`testing/altgraph.ts`). **No run:** the VM's keyboard layout has
  no AltGr.
- **2a, the system menu.** A right click on a title bar shows the
  window's own system menu at the pointer (`windowMenu`,
  `desktop_windows.go`). **Test:** `TestTheTitleBarsMenuIsTheSystemMenu`
  (live, Windows): it calls the shell's method, waits for a menu window
  of the program, and reads the items' states; with
  `FROSTMAIL_LIVE_SKIP=sysmenu` it failed on "timed out waiting for the
  system menu". The page's part, from the right click to the shell's
  method, is not in it: in the test program a page's call of the shell
  is answered "unknown bound method name", and nobody looked into why.
  **Run:** a right click on an empty part
  of the main window's title bar showed Restore (gray), Move, Size,
  Minimize, Maximize and Close (bold, Alt+F4) at the pointer; Maximize
  maximized the window; the menu on the maximized window had Restore on
  and Move, Size and Maximize gray; Restore restored it. The other
  windows' title bars were not pressed.
- **3b, a text field's menu.** The shell hears of a web view's menu
  before it shows (`ContextMenuRequested`, by ADR-0070's read) and
  takes out what is not editing or spelling, by the items' names
  (`menuKeeps`, `chrome.go`). **Tests:** `TestMenuKeeps`, and
  `TestATextFieldsMenuIsAMailApps` (live, Windows): WebView2 filled the
  test's field's menu with `emoji - other - cut copy paste
  pasteAndMatchStyle selectAll - print other - moreTools`, and it held
  `cut copy paste pasteAndMatchStyle selectAll`; with
  `FROSTMAIL_LIVE_SKIP=textmenu` it failed on each of `emoji`, `other`,
  `print`, `other` and `moreTools`, which the menu then held. **Run:**
  in the search field, on a misspelt word, the menu had 3 spelling
  suggestions, Cut, Copy, Paste and "Paste as plain text", where
  WebView2 had filled it with `spellcheck spellcheck spellcheck - other
  - cut copy paste pasteAndMatchStyle - moreTools`. The compose
  window's fields were not pressed.
- **10a, print.** The page asks the shell first (`Shell.Print`), and on
  Windows the shell asks the web view for Windows' print dialog
  (`ShowPrintUI`). **Tests:** `print.test.ts` (the page asks the shell
  first, and prints by itself where the shell does not), and
  `TestTheWebViewPrintsByTheSystemsDialog` (live, Windows), which
  observes only that the web view gives `ICoreWebView2_16`: no test
  opens the dialog. **Run:** Ctrl+P on a message showed Windows' print
  dialog, titled "Microsoft Edge WebView2 - Print", with "This app
  doesn't support print preview" where a preview would be; printed to
  "Microsoft Print to PDF", the file had the message with margins and
  no header or footer. It had 2 sheets, the second empty; with the
  print style changed so that what is not printed takes no room
  (`app.css`), it had 1. That style is the page's on every platform.
  **Not run:** a message longer than 1 sheet; a paper printer; a print
  on Linux or in a browser with the changed style.

**The way not taken for print.** A page rule with a margin box (`@page
{ @bottom-right { … } }`) left the browser's header in WebView2's own
dialog, in 1 try. WebView2's dialog has a preview, and Windows' has
none. Which of the 2 the app shows is the owner's to change.

**The live tests on Windows,** on this change's code (the test
program's SHA-256 begins `bea22c53`), 1 run: exit 0, 50 passed, 4
skipped (they need a symbolic link), none failed. With
`FROSTMAIL_LIVE_SKIP=sysmenu` and with `textmenu`, on the same code
before it was put on main's `6cbc8069`: exit 1 each, on the lines
above.

**The rows that propose no change, run the same day** on the fixture:

- **13, the text size.** "Larger" in Settings made the text of the main
  window's list and of the Settings window larger at once; "Default"
  put both back. The other 2 sizes, the reader and the compose window
  were not looked at.
- **6, the tray icon.** With "Keep Frostmail in the tray" on, closing
  the main window left no window and the process running; the icon was
  still in the taskbar's hidden icons, and a left click on it showed
  the main window again at its place and size. The option was turned
  off again. With the pointer placed on the icon for 3 s no tooltip
  showed; the pointer was placed, not moved, so this shows nothing of
  the tooltip.
- **10b, save and open.** The attachment's save button showed Windows'
  save dialog, and the file written was the PDF's 782 bytes. A press on
  the attachment reached the shell, which after the opener's check had
  the file under the fixture's cache to open
  (`cache\parts\m\13\2\Q4-roadmap.pdf`, 3 lines in the fixture's log
  for 3 presses). The fixture writes an opening to a log in place of
  making it, so no program was started. No drop of files was made.

**What no run shows.** Rows 15 and 8c, which need a Lodge; a drop of
files; a program that the system starts for an attachment; an AltGr
press in a WebView2 window; the tray's tooltip; the system menu and
the field's menu in the other windows; the event, Activity and
reminders windows' Close; the taskbar's count after the window was
hidden; a change of the accent while the client runs; a screen that is
not at 96 DPI; a notification under the tests' name; a person's hand
on any of it.

**Beside the suite kit:** `Shell.Print` is a new method of the shell,
added and nothing renamed; the kit's planner has not been told. Brian
relays.

**Against this phase's "Done when":** the table and the owner's choice
are above. Of the 13 chosen rows, 12 have a test and a run, and row 12
has tests and no run. Tests that do not reach the whole of their row
say so above: 2a's page part, 2b's layout, 10a's dialog.

### On main, and done (2026-12-03)

The pull request (frostyard/frostmail#509) merged on 2026-12-03
(`b24039b9`), on the owner's word ("Yes, when green"), with every job
passed on its last commit and no review on it. CI's run on main for
that commit: every job passed. The job "Windows app (native window)" ran on a
hosted `windows-2025` runner (Windows Server 2025 Datacenter, build
26100, WebView2 157.0.4341.60, which is a version before the VM's): 54
tests passed, none skipped and none failed. Its log shows, of this
phase's tests:

- **16:** "WebView2's AreDevToolsEnabled is false; Wails tells the
  page that its debug mode is false".
- **17, 18, 8a:** `TestDesktopOptions` passed.
- **3b:** "the field's menu: WebView2 filled it with [emoji - other -
  cut copy paste pasteAndMatchStyle selectAll - print other -
  moreTools], it holds [cut copy paste pasteAndMatchStyle selectAll]".
- **2a:** "the system menu showed in window 0x3021c, with its commands
  as a window maximized false takes them".
- **10a:** `TestTheWebViewPrintsByTheSystemsDialog` passed.
- **1a, 4, 7:** `TestFitWorkArea`, `TestRGBHex` and the 3 badge tests
  passed, with `TestMenuKeeps`, `TestGUID` and `TestSystemMenuState`.

The tests of rows 2b, 2c and 12 are the page's (Vitest), and not this
job's: they run in "Wails client (UI checks, live window)", on Linux,
which passed. No failure case ran on a runner.

**The phase is done.** Against each line of "Done when":

- *the table and the owner's choice, in his words:* in this plan (The
  first step, The owner's choice; #507).
- *each chosen row has a test that names what it observes, or a record
  from the VM:* The built rows. 12 rows have both, and row 12 has tests
  and no run.
- *the rows no run showed are named:* The built rows, What no run
  shows.

What the phase leaves: rows 3a, 8b, 11 and 19 and the print dialog,
which are the owner's (Open questions); the runs of rows 15 and 8c, of
a drop of files and of an attachment that the system opens, which were
not made; and the registry keys on the VM.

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
- When WebView2's runtime is missing the installer stops with a message
  and installs nothing (the owner's answer, Open questions).
- The uninstaller removes the keys Wails' notification service wrote
  for the app, beside the installer's own (row 8b, the owner's answer,
  Open questions).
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

### The installer's record (2026-12-03)

**What is built.**

- `packaging/windows/frostmail.nsi`, the installer's frame: the 5
  files, the uninstaller, the entry in Settings > Apps, the Start Menu
  shortcut, a desktop shortcut on the last page's box, the stop of what
  runs from the folder, and the refusal with no WebView2 runtime (exit
  code 3). It reads the runtime's version where Microsoft's updater
  records it, for the computer and then for the user.
- `packaging/windows/installer.nsh` keeps Frostmail's steps, and gets 3
  additions: what an NSGo build left that this installer does not
  install (`THIRD_PARTY_NOTICES.txt`, and the NSGo client's toast
  activator, removed only while its program ends in
  `--nsgo-toast-activation`); the removal on uninstall of the keys
  Wails' notification service wrote, only while their activator starts
  the program this install put there; and `WebView2` beside `Data` and
  `Cache` behind the question about the mail.
- The installer is a 32-bit program, and Windows shows it another
  `HKCU\Software\Classes\CLSID` than the 64-bit client writes to. The
  first build's uninstall left Wails' keys for that reason; the script
  now reads and removes them in the 64-bit view, and the runs below
  are after that change.
- `scripts/windows-installer.sh` builds the client, maild and mailctl
  for Windows and compiles the script with makensis (`make
  windows-installer`, with `make windows-notifier`'s notifier), and
  `tools/nsgoinstaller` is gone. The pinned NSIS download stays for a
  build on Windows.
- `scripts/windows-installer-check.ps1` runs a check build's steps on a
  Windows desktop, 1 at a time, and prints the state after each
  ([design/testing.md](../design/testing.md#windows)).
- **The program's icon.** The first installed client showed Windows'
  generic icon on the taskbar: a Go program for Windows has no icon
  resource. `cmd/frostmail-wails/frostmail_windows_amd64.syso` now holds
  `packaging/icons/icon.ico`, compiled by MinGW's windres from
  `packaging/windows/frostmail.rc` (`make wails-syso`) and committed.
- **A silent uninstall keeps the mail.** `FROSTMAIL_INSTALLER_CHECK=delete`
  builds the check whose silent uninstall answers yes; `frostmail.nsi`
  refuses that switch without the check's names.
- **`internal/workflowcheck`** holds: the build script's refusals (no UI
  build, a package without one of the 5 files, no makensis, no
  installer written) and the production tag on the client's build; the
  5 files in the script and their removal by name; the refusal with no
  runtime; the mail kept on a silent uninstall; every image of
  `icon.ico` in the compiled resources, which are the client's only
  compiled object and hold 1 section of resources and no code. The
  test that held NSGo's refusal is gone with that refusal.

**The build.** In the nsl machine, from this change's first commit:
Go's cross build of the 3 programs, the notifier by cargo for
`x86_64-pc-windows-gnu` with MinGW's linker (Rust 1.100.1; 493056
bytes), and Debian's makensis v3.11-1. `make windows-installer` with
`FROSTMAIL_VERSION=0.14.0`, a number made up for the check, gave:

| Build | Bytes | SHA-256 |
|---|---|---|
| `FROSTMAIL_INSTALLER_CHECK=1` | 16118220 | `ce612baee6131e806e456e07f1f0c0add728b11d42b6592a4f159cfb5b7bac7d` |
| `FROSTMAIL_INSTALLER_CHECK=delete` | 16118145 | `86c4b2b1870dc5fa1993c7b00dca095e2d0552a9bb7597ee1e7eca13f921a72e` |

No installer without the check's names was built or run.

**The runs.** The Windows VM of Phase 3 (Windows 11 Pro, build 26300,
WebView2 158.0.4370.45 recorded for the computer, 1 screen of
1280x800), in the desktop's session, on 2026-12-03, each step by
`scripts/windows-installer-check.ps1`, which printed the installer's
SHA-256 before it ran one. The fixture is a maild data folder of
made-up mail, 25 files, with 2 accounts. The VM also has a real
install, "FrostMail 0.9.0", with a running maild: every state printed
that entry unchanged and that its mail folder was there, and after the
runs the only maild that ran was that install's. No person ran the
installer or used a window.

Against each line of "Done when":

- **A silent install:** exit 0. The script printed `DisplayVersion`
  0.14.0 and `DisplayName` "Frostmail Check"; 6 files, the 5 and the
  uninstaller (`Frostmail Check.exe` 15548416 bytes, `frostmail.png`
  6900, `frostmail-notify.exe` 493056, `mailctl.exe` 13285888,
  `maild.exe` 21331968, `Uninstall.exe` 156419); the notifier's id
  with `DisplayName` "Frostmail Check" and `IconUri` the installed
  `frostmail.png`; the scheme `frostmail-toast-check` with the command
  `"…\Frostmail Check\frostmail-notify.exe" --activate "%1"`; the Start
  Menu shortcut; and the first lines `maild dev (none)` and `mailctl
  version dev (Commit: none) (Date: unknown) (Built by: local)`. The
  programs carry the script's fallback stamp: the build machine's git
  gave no version for the checkout. The check's maild ran after the
  install.
- **The installed client:** `mailctl account list` on the check's pipe
  printed 2 accounts, `ann.lee@example.com` and
  `ann@northwind.example`, the fixture's 2 and no other. The client's
  process had a window titled "Frostmail". The screen picture
  (1280x800) shows the main window with "All Inboxes", "15 messages, 0
  unread", both accounts in the navigation and the list's messages,
  and on the taskbar a button with Frostmail's icon. The picture is
  not in the repository.
- **A silent uninstall,** with the client and the check's maild
  running: exit 0. After it: no install folder, no entry, neither
  registration, no shortcut; the check's `Data` held 25 files before
  and 25 after.
- **Failure case, the refused folder:** a silent install with `/D=`
  the check's mail folder exited 2. The folder held 48 names before
  and 48 after, and the 2 lists were the same.
- **The 3 installs-over.** No earlier installer of Frostmail's ran:
  the VM's real install is the one such an installer would install
  over. Each "before" is a stand-in that the check's script made under
  the check's names: text files with the earlier install's file names,
  and its registry entries. So these runs show what this installer does
  with those names, and not an install over what an earlier installer
  wrote. Each install exited 0, and after each the client started with
  a window and maild listed the same 2 accounts; each silent uninstall
  after it exited 0; `Data` held 25 files throughout.

  | Before (staged) | After the install |
  |---|---|
  | **Tauri:** in the mail folder, `frostmail.exe`, `uninstall.exe` and the 4 sidecars beside `Data` and `Cache`; the Tauri entry with that folder; the vendor key | The mail folder held `Cache` and `Data` alone; no Tauri entry, no vendor key; the 6 files in the install folder |
  | **MyGo:** the entry at 0.10.0 on the install folder, which held `Frostmail Check.exe`, `frostmail-nsgo.exe`, `.mygo-files`, `Uninstall.exe` and the 4 sidecars | The entry at 0.14.0; the install folder held the 6 files alone |
  | **NSGo:** the entry at 0.9.0 on the install folder, which held `Frostmail Check.exe`, `THIRD_PARTY_NOTICES.txt`, `.mygo-files`, `Uninstall.exe` and the 4 sidecars; NSGo's activator key with `"…\Frostmail Check.exe" --nsgo-toast-activation` | The entry at 0.14.0; the install folder held the 6 files alone; no activator key |

**Other runs,** the same day, on the same build unless said:

- **No runtime.** With `FROSTMAIL_CHECK_NO_WEBVIEW2` set, a silent
  install exited 3; there was no install folder before or after, and
  no entry.
- **Over a running install.** With the installed client and its maild
  running, a second silent install exited 0. After it the client did
  not run, a maild with another process id did, and the client then
  started with a window and the same 2 accounts.
- **Wails' keys.** With the client running, the name `Frostmail-test`
  had an activator whose program was the installed `Frostmail
  Check.exe`; after the uninstall the name had no key. When the
  activator's program was the live tests' (they ran last), an install
  and an uninstall with no start of the client left the name and that
  program as they were.
- **The delete check:** install exit 0, silent uninstall exit 0; the
  check's `Data` held 25 files before, and after it the check's mail
  folder was gone. The real install's mail folder was there.
- **The refusal of the delete switch:** makensis, given
  `-DFM_DELETE_SILENT=IDYES` without `-DFM_CHECK_NAMES`, stopped with
  the script's error and exit 1, and wrote no installer.
- **The icon.** `TestTheProgramCarriesItsIcon` (the shell's, on
  Windows) passed in the live test program, and failed in one built
  with the compiled resources moved away: "the program has no icon
  resource 1". With 1 byte of the compiled resources changed,
  `TestWindowsProgramCarriesTheIcon` failed: "do not hold image 5 of
  icon.ico (20755 bytes)".
- **The production tag.** With the tag taken off the script's build of
  the client, `TestWindowsInstallerRefusesAnIncompleteBuild` failed:
  "builds without -tags production".
- **The live tests** on the VM, in a WebView2 window, with the
  resources: exit 0, 51 passed, 4 skipped (they need a symbolic
  link), none failed.
- `make verify` on the host, and `make wails-ui-check`, `wails-test`,
  `wails-live` and `wails-build-windows` in the nsl machine: exit 0.

**What no run shows.**

- An installer under the real names: `Frostmail`, the entry
  `org.frostyard.Frostmail`, `maild -autostart on`, the Run value and
  its removal, and Wails' keys under the name `Frostmail`. A check
  leaves the first 4 out, and the VM's real install is where such an
  installer would go.
- An install over what a Tauri, a MyGo or an NSGo installer wrote
  (above).
- The installer's pages: the folder page and its refusal as a person
  types, the last page's 2 boxes, the question when the app runs, and
  the question about the mail with a person's answer. Every run was
  silent.
- A computer with no WebView2 runtime. The refusal ran on the check's
  switch, and the read of the registry found the VM's runtime.
- The notifier. No toast was posted from an installed check, and the
  notifier linked with MinGW never ran. Plan 0018's build links it
  with MSVC.
- The installer compiled on Windows, and the pinned NSIS 3.13: the
  compiler was Debian's 3.11.
- A version stamp from git, and a `FROSTMAIL_VERSION` of a release.
- `dev/nsl/provision.sh`'s 2 new packages and its new Rust target on a
  new machine: the machine of these builds got them by hand.
- Windows' notification settings, and Settings > Apps, with a check
  installed: nobody looked.

**What the runs left on the VM:** `C:\fm\instcheck`, with the 2
installers, the script, the fixture and the runs' lines and pictures.
The script's `clean` ran last: no check's folder, entry or key is
left, and the name `Frostmail-test` has no key.

**Against "Done when".** The first 4 lines are shown above. The fifth
asks for the 3 installs-over, or for one that cannot be staged to be
recorded as not run: an install over a real earlier install was not
run, and the stand-ins are what is recorded. The owner closed the
phase on that (below).

### On main, and closed on the owner's word (2026-12-03)

The pull request (frostyard/frostmail#513) merged on 2026-12-03
(`b879f28d`), on the owner's word ("Yes, when green"), with every job
passed on its last commit and no review on it. Its job "Windows app
(native window)" ran on a hosted runner (Windows Server 2025
Datacenter, build 26100, WebView2 157.0.4341.60): 55 tests passed, none
skipped and none failed, `TestTheProgramCarriesItsIcon` among them, so
the test program the runner built carries the committed resources.
CI's run on main for the merge commit: all 13 jobs passed. Its Windows
job ran on a hosted runner of the same Windows with WebView2
158.0.4370.45, the VM's version: 55 tests passed, none skipped and
none failed, the icon's test among them.

No CI job built or ran an installer, on the pull request or on main:
the installer's evidence is the VM's alone.

**Closed on the owner's word.** Told that the first 4 lines of "Done
when" are shown, that the 3 installs-over ran on stand-ins, and that
this was the 1 decision left before the phase's closing record, Brian
said on 2026-12-03: "let the installs stand". He accepted closing the
phase without the evidence its fifth line asks for:

- an install over what the Tauri installer wrote;
- an install over what the MyGo installer wrote (`v0.10.0` or before);
- an install over what an NSGo trial build's installer wrote;
- for each, whether maild then listed the accounts that install had.
  The runs on stand-ins listed the fixture's 2 accounts, which no
  earlier install held.

What the record holds in their place is the 3 runs on stand-ins (The
installer's record). His words close that line and nothing else: what
"What no run shows" names there is still not shown. Phase 5's install
on his desktop is over a real earlier install.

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

### The first step: the named build (2026-12-04)

Asked which install the phase uses, Brian chose "The VM's install"
(2026-12-03): the Windows VM's NSGo trial install, "FrostMail 0.9.0",
with his accounts.

**The build.** `make windows-installer`, with no check's names, in the
nsl machine, from this change's commit `d8a946a4`, which git names
`v0.13.0-101-gd8a946a4`:

| File | Bytes | SHA-256 |
|---|---|---|
| `frostmail-0.0.0-windows-x64-setup.exe` | 16115465 | `c9834cf1c66c5ea75be16668ea59d9571014011bcb861d8151d3bb9efddcd3c3` |

It is on the VM, in `C:\fm\phase5`, with the same SHA-256 there.
**Nobody has run it.** It is the first installer built under the real
names, and the owner's run is its first. An installer of no release is
0.0.0, so Settings > Apps will show that version. It is unsigned.

**The programs' stamp.** Phase 4's installers held a maild and a
mailctl that printed `dev (none)`: the build machine's git does not
read a worktree. `make windows-installer` now reads the version and the
commit where make runs and passes both to the script
(`TestWindowsInstallerProgramsAreStamped`).

**A check of the same commit** (`FROSTMAIL_INSTALLER_CHECK=1`, SHA-256
`9a3af17ececa4d0acfb159ca2f8476c14094476058eec9a4d8a461198c40ed61`), on
the VM on 2026-12-04, by the check's script:

- **A silent install:** exit 0. The first lines were `maild
  v0.13.0-101-gd8a946a4 (d8a946a4)` and `mailctl version
  v0.13.0-101-gd8a946a4 (Commit: d8a946a4) (Date: unknown) (Built by:
  local)`.
- **The notifier,** which Phase 4's record names as never run. The
  installed check's `frostmail-notify.exe` (linked with MinGW, 493056
  bytes, the file the real installer holds too) took a `show`
  operation on its input in the desktop's session and exited 0 with
  nothing on its error output. Windows' notification history for
  `org.frostyard.Frostmail` held 0 toasts with the check's tag before
  it and 1 after. A `remove` operation exited 0, and the history then
  held 0. Nobody looked at the toast on the screen, and nobody pressed
  it.
- **The client:** a window titled "Frostmail", and `mailctl account
  list` printed the fixture's 2 accounts. A silent uninstall exited 0,
  with 25 files in the check's `Data` before and after. The script's
  `clean` ran last, and the only maild that then ran was the real
  install's.

**What the owner was told before his install:**

- **The way back needs a copy of the mail's folder.** The VM's
  `maild.exe` is dated 2026-11-26, and main's maild has a migration
  added on 2026-12-02 (`0024_draft_copy_tags.sql`). A maild migrates
  the database when it opens it, and refuses one newer than itself
  ("database schema N is newer than this maild"). So after this
  install the trial's maild would not open the mail's database: going
  back takes a copy of `%LOCALAPPDATA%\Frostmail\Data` made before the
  install with maild stopped, or a new sync. Nobody read the schema of
  his database.
- **What the installer does there,** by its script: it asks before it
  stops the app and maild, installs into the folder the entry names,
  over the app and the 4 sidecars, deletes `.mygo-files`,
  `THIRD_PARTY_NOTICES.txt` and NSGo's toast activator, runs `maild
  -autostart on` and starts maild. It does not touch `Data` or `Cache`.

**What no run shows:** anything the installer under the real names
does. Phase 4's "What no run shows" holds for it, less the notifier's
toast and the stamp, which the check above shows.

The phase stays open until the owner's words of "Done when".

### The owner's install, and his words (2026-12-04)

Brian ran the installer on the VM himself. His words, of the named
build above (2026-12-04):

> installer worked really well. accounts kept, notification, attachment
> opened, link clicked, compose, print, tray, and app after signing out
> all confirmed.

**His words beside "Done when":**

| "Done when" asks for | His words | What they do not say |
|---|---|---|
| that he read and sent mail with it | none | that he read a message, or that he sent one |
| the install over the earlier app, with his accounts kept | "installer worked really well", "accounts kept" | |
| a notification and its click | "notification" | the click |
| an attachment opened and saved | "attachment opened" | the save |
| a link in a message | "link clicked" | |
| compose in a window of its own | "compose" | |
| print | "print" | |
| the tray | "tray" | |
| the app started again after signing out of Windows and in | "app after signing out" | |

**What the VM held after his install,** read over SSH at
2026-12-04T10:42:02 UTC (every time here is UTC). The reading started,
stopped and connected to nothing: no agent ran the installer, the app or
`mailctl`, so nothing in it shows his accounts or his mail.

- **The entry** `org.frostyard.Frostmail` reads "Frostmail", 0.0.0,
  publisher "Frostyard", in the earlier install's folder
  (`…\Programs\FrostMail`, in NSGo's spelling). Before the install it
  read "FrostMail" 0.9.0.
- **The files:** the folder holds the 5 files and `Uninstall.exe`, and
  no other file: no `.mygo-files`, no `THIRD_PARTY_NOTICES.txt`, no
  `frostmail-nsgo.exe`. The SHA-256 of each of the 4 programs is that
  of the file the build packed (the app, listed as `FrostMail.exe` in
  the earlier file's spelling, `63afc0e5…`, `maild.exe`
  `3185f189…`, `mailctl.exe` `9e697c38…`, `frostmail-notify.exe`
  `aafa8ab8…`). `Uninstall.exe` was written at 10:38:57.
- **The registrations:** the app id `org.frostyard.Frostmail` with the
  name and the icon; the `frostmail-toast` scheme, whose command is the
  installed notifier; the Run value `Frostmail`, which names the
  installed `maild.exe`; a Start Menu shortcut written at 10:38:58, and
  no desktop shortcut. Wails' key `…\AppUserModelId\Frostmail` is there
  with an activator whose program is the installed `Frostmail.exe`. No
  key under `…\Classes\CLSID` with a Frostmail program is NSGo's
  activator.
- **The programs:** a maild of the install's folder, started at
  10:38:58. No client ran at the reading.
- **The mail's folder:** `Data` is there, last written at 10:38:59, and
  `Cache`, last written on 2026-10-16. A folder `WebView2`, the web
  view's data folder (Phase 3, The built rows), was made at 10:39:00,
  and the client's `window.json` was written at 10:39:01.
- **The session:** the desktop's session began at 2026-12-03T18:49:36,
  and its Explorer started then; Windows started at
  2026-12-03T13:24:19. Both are before 10:38:57: the reading holds no
  sign-in after the uninstaller's write.

**What the words and the reading leave open.** The reading shows 1
write of the uninstaller, 3 minutes before it, and a session that
began the day before. It does not show an earlier run of the installer,
and it does not show when he did each thing he names. His words say
the app ran after he signed out; the session's start shows no sign-out
after 10:38:57. The record does not settle the two, and he was asked.

**Of Phase 4's "What no run shows":** the installer under the real
names has now run once, by a person, over what NSGo's installer wrote,
and the reading above is what it left. Still not shown: its silent
run, its uninstaller, and an install over what the Tauri and MyGo
installers wrote.

**The phase stays open.** "Done when" asks for his words that he read
and sent mail with the build, and these words do not say it; of the 8
things, they leave out the notification's click and the attachment's
save. He was asked whether the phase closes on these words or he says
more.

### On main, and closed on the owner's word (2026-12-04)

The pull request with the stamp's fix and the 2 records above
(frostyard/frostmail#517) merged on 2026-12-04 (`cdeda276`), on the
owner's word ("record, merge when green"), with 16 checks passed and 2
skipped on its last commit and no review on it. CI's run on main for
the merge commit passed. No CI job built or ran an installer.

**Closed on the owner's word.** Told that his words do not say that he
read and sent mail, that they leave out the notification's click and
the attachment's save, and that the VM shows no sign-out after the
install, and asked whether the phase closes on his words as they
stand, Brian said on 2026-12-04: "Close on my word". He accepted
closing the phase without these pieces of "Done when":

- his words that he read and sent mail with the build. No record
  holds a message that he read or one that he sent;
- what he saw of the notification's click;
- what he saw of the attachment's save;
- a sign-out of Windows and a sign-in after the install. His words say
  "app after signing out"; the reading of the VM shows a session that
  began the day before the uninstaller's write, and no record settles
  the two.

What the record holds: his words (The owner's install, and his words),
which confirm in a word each the install with his accounts kept, a
notification, an attachment opened, a link pressed, compose, print, the
tray and the app after signing out; and the reading of what the
installer left on the VM. Nobody but him saw the app on his mail: no
agent started it, and none read his accounts.

He named nothing wrong, so the phase fixed nothing. His words close
this phase and nothing else: what "What no run shows" names under
Phase 4 and under The first step is still not shown, less the 1 run of
the installer under the real names.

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

### The removal's record (2026-12-04)

**What went:** 117 files, 13947 lines.

- `cmd/frostmail-nsgo`, 99 files: the client, its module with its pins
  of `frostui/workspaceui` and of NSGo, its tests and its 43 kept
  pictures.
- `scripts/build-nsgo-native.sh`; the make targets `nsgo-build`,
  `nsgo-build-windows`, `nsgo-test`, `nsgo-live` and `nsgo-pictures`,
  with `webkit-check`; CI's job that ran them.
- 3 packages of `internal/desktop/` that only that client imported, 17
  files: `compose`, `live` and `organize`. The 8 others are the Wails
  client's. The root module's `clipperhouse/uax29` is no longer a
  direct requirement: `compose` was its only importer.
- Its entry in `.github/risk-paths.json`, its directory in Dependabot's
  `gomod` entry, and its 2 lines of `.gitignore`.

**What the Wails client took over:**

- **`build/windows/frostmail.exe`** is what `make wails-build-windows`
  writes (it wrote `frostmail-wails.exe`). CI's job "Windows app
  (native window)" builds the client's UI, then the client by the same
  recipe, with Wails' `production` tag, beside the maild it starts;
  the window step prints the main window's title and fails on one that
  is not "Frostmail".
- **The required check "Desktop app (Linux e2e, cross-builds)".** The
  2 rulesets on main require a check of that name, which was the NSGo
  client's job. The Wails client's Linux job has the name now, with
  `make wails-build-windows` as its last step; its old name, "Wails
  client (UI checks, live window)", was in no ruleset. So the client's
  UI checks, its shell's tests and its live tests are part of a
  required check, which they were not. No ruleset changed.
- **`make app-build`, `make app-dev` and `make app-run`** build and run
  this client. `scripts/dev-app.sh` starts `build/frostmail-wails`, and
  `make app-dev` runs it in the nsl machine, where GTK 4 and WebKitGTK
  6.0 are. Run there under Xvfb, the script showed a window titled
  "Frostmail" with `build/maild` and the client running on the dev
  socket, and left neither running after the client ended.
- **The development bundle** (`make install-app`,
  `packaging/flatpak/install.sh`; ADR-0013) wraps `build/frostmail-wails`
  where it wrapped the NSGo client. Its sandbox is as it was. Nobody
  ran it (below).

**The tests** (`internal/workflowcheck`):

- `TestNothingBuildsTheNSGoClient` reads the Makefile and the 5
  workflows for a call of an NSGo make target, the build script, the
  client's folder, its program or NSGo's tool; `TestNSGoClientCallers`
  holds that the lines that were there are found, and that a comment, a
  job's name and the lines of what is left are not.
- `TestNoModuleNeedsNSGo` reads the `go.mod` and `go.sum` of the 2
  modules for NSGo and for frostui.
- `TestWindowsJobOpensTheClientWindow` holds that the Windows job builds
  the client once, in `cmd/frostmail-wails`, with the `production` tag,
  waits for its window and compares the title; `TestWindowsJobProblems`
  holds that each of those is found when it goes, the NSGo build script
  in the client's place among them.

**"Done when", line by line:**

- **No module names NSGo.** `go list -m all` printed 106 modules in the
  root module and 191 in the Wails client's; 0 lines of either name
  `nsgo-dev/nsgo` or `frostyard/frostui`. The test read the Makefile
  and 5 workflows and found no call.
- **The failure case.** With a step `run: make nsgo-build-windows` put
  back into `ci.yml`, the test failed with
  `.github/workflows/ci.yml:216 names a make target of the NSGo client:
  run: make nsgo-build-windows`; with the file as it is, it passes.
- **On main:** still to see. On the pull request's first run
  (frostyard/frostmail#520), "Windows app (native window)" passed on a
  hosted runner (Windows Server 2025): its window step printed
  `frostmail.exe opened a window titled 'Frostmail'`, and its live
  tests' 55 tests passed, none skipped and none failed. "Desktop app
  (Linux e2e, cross-builds)" passed too, with the Windows cross-build.

**What the first run found.** 3 jobs of that run failed on 1 test,
`TestWeightsNameThisModulesPackages`: `tools/testshard/weights.txt`
still named `internal/desktop/live`. `make verify` had exited 0 on the
same tree here: Go kept that test's earlier pass, since the test reads
the packages from `go list` and no file it opens had changed. The row is
gone, and `go test -count=1 ./...` then passed here.

**The gates:** `make verify` exit 0, and `go test -count=1 ./...` exit
0 after the fix above. In the nsl machine, `make
wails-ui-check wails-test wails-live wails-build-windows` exit 0: Biome
on 531 files, Vitest's 1905 tests passed and 1 skipped in 331 files, the
shell's tests, the live tests in a GTK 4 window, and the Windows build
with its 2 vets. `make flatpak-sources` changed nothing.

**What the documents said that was the NSGo client's alone:**

- The compose spec's rule for Backspace and Delete over a character of
  several runes was that client's code. The React UI has no such rule,
  and the spec now says so.
- The UI spec's paragraph on the NSGo client's look is gone.
- The README's pictures, which the Flatpak's metainfo names too, show
  the NSGo client. The README and the testing design now say so
  (Later).

**What no run shows:**

- **The development bundle with this client.** This host has no GNOME
  51 runtime, and the bundle has the released app's id, which an
  installed Frostmail holds. The client built in the nsl machine needs
  `libwebkitgtk-6.0.so.4`, `libjavascriptcoregtk-6.0.so.1`,
  `libgtk-4.so.1`, `libsoup-3.0.so.0`, GLib's 3 libraries, `libX11.so.6`
  and glibc symbols up to 2.34 (read from the built file); nobody read
  whether the runtime has each. The bundle's sandbox may not talk to
  `org.kde.StatusNotifierWatcher`, which the release's may, so whether
  its tray shows is not known either.
- **`make app-dev` on a desktop:** the run above was under Xvfb.

ADR-0063's status line is as it was: it already says the ADR is
superseded for the Linux desktop, for Lodge and for Windows.

### On main, and done (2026-12-04)

The pull request (frostyard/frostmail#520) merged on 2026-12-04
(`7ac1261c`), on the owner's word ("Yes, merge 520"), with 15 checks
passed and 2 skipped on its last commit and no review on it.

CI's run on main for the merge commit: all 12 jobs passed, "Windows (go
test)" and "Windows app (native window)" among them. The log of
"Windows app (native window)", on a hosted runner (Windows Server 2025,
WebView2 157.0.4341.60), holds the line `frostmail.exe opened a window
titled 'Frostmail'`, which is this client's main window's title, and
its live tests' 55 tests passed, none skipped and none failed.

So the 3 lines of "Done when" are shown: the modules and the test, the
failure case (The removal's record), and main's Windows jobs with the
window's title. Phase 6 is done.

What "What no run shows" names in The removal's record is still not
shown: the development bundle with this client, and `make app-dev` on a
desktop. The README's pictures still show the NSGo client (Later).

With Phase 6 the plan's 6 phases are done or closed: Phases 1, 2, 3 and
6 done, and Phases 4 and 5 closed on the owner's word, each without
some of its "Done when" evidence (Phase 4, On main, and closed on the
owner's word; Phase 5, On main, and closed on the owner's word). An
installer on a release is plan 0018's.

## What remained, and the owner's answers (2026-12-04)

With the 6 phases done or closed, what the plan left open was put to
Brian one item at a time on 2026-12-04. The table has each item, the
option he chose in its words, and what follows. Nothing in it reopens a
phase.

| Item | His answer | What follows |
| --- | --- | --- |
| Row 3a, menus at a point on Windows | "Keep the page's menus" | nothing: as built |
| Row 11, the kept window | "As it is" | nothing: the size, and no place |
| Row 19, scroll bars and form controls | "As it is" | nothing: the web view's own |
| Which print dialog (row 10a) | "Windows' dialog" | nothing: as built |
| The installer's publisher | "Frostyard" | nothing: as built |
| The installer's copyright line | "Copyright (c) 2026 Brian Ketelsen" | changed with this record, with a test that it is LICENSE's line |
| A notices file | "Yes, generated at build" | #526 |
| The compiled icon resource | "Keep it committed" | nothing |
| The registry keys test runs left on the VM | "Leave them" | nothing |
| ADR-0061 and ADR-0062 | "Mark both superseded" | their status lines changed with this record |
| The required check's name | "Keep the name" | nothing |
| A link of a scheme the system has a program for | "I test it on the VM" (the agent) | a live test, and its runs on the VM under the check's names (below) |
| A name's lookup from a web view | "File an issue" | #527 |
| The page's stream requests at the proxy | "File an issue" | #528 |
| The installer over real Tauri and MyGo installs, its silent install, its uninstaller under the real names | "Defer to plan 0018's gate" | plan 0018's gate has the silent install and the uninstaller; he then left the 2 installs-over out of it ("Drop both lines", 2026-12-04; plan 0018, Phase 6) |
| The development bundle, and `make app-dev` on a desktop | "File an issue" | #529 |
| Wails' pull request 6300 | "Yes, read and record" | read: open, not merged, nothing after his comment (Open questions) |
| Telling the suite kit's planner of the sink and `Shell.Print` | "Write me the note" | a note, written on 2026-12-04 and given to him to send |
| An installer on each release | "Revise it now, as the next plan" | plan 0018 and ADR-0064, revised for this client and accepted by him on 2026-12-04 (#535) |
| Signing, and updates from inside the app | "File an issue, decide with plan 0018" | #530, #531 |
| Windows on arm64; the kit's WebView2 code | "Issues for both" | #532, #533 |

For him to check on the VM, when each is built: a named build of the
installer shows the new copyright line in its file's properties and
"Frostyard" in Settings > Apps; and an install has the notices file
beside the app, which the uninstaller removes (#526).

### A link of a scheme the system has a program for (2026-12-04)

`TestALinkOfARegisteredSchemeStartsNothing`
(`cmd/frostmail-wails/live_windows_test.go`) registers a scheme of its
own for the user (`x-frostmail-live-registered`, under
`HKCU\Software\Classes`, removed at the test's end), whose program
writes the address it is started with to a file in the test's folder.
The file is the observer of what Windows starts. The control is Windows
starting that program when it is asked to open such an address
(`rundll32 url.dll,FileProtocolHandler`), 1 time before the presses and
1 time after them. The test then presses 7 links in the reader's frame
through WebView2's own input: the test's scheme with the targets
`_blank`, `_self` and `_top`, and `ms-settings:display` and
`tel:+15550100` with `_blank` and `_self`. For `ms-settings:` and
`tel:` it observes the handlers alone: it has no observer of the
programs Windows has for them.

It ran on the VM's desktop (Windows 11 Pro, build 26300, WebView2
158.0.4370.45) in a test program under the check's own names, with its
data in the test's folder: not the VM's install, and no mail.

| Run | What it showed |
| --- | --- |
| The test alone, the policy on | passed. The control: the file held `x-frostmail-live-registered:control`. Each `_blank` link: "a link was not opened", with the address as written and the opener's reason ("the scheme … is not allowed"). Each `_self` link: "a navigation was refused", with the address as written. The `_top` link: the handlers received nothing. After the second control the file held the 2 controls alone; the opener's log had 0 new lines; 1 window before and after; the page stayed at the app's address |
| The whole suite, the policy on | 0 failed, with this test after `TestTheNextWebViewRefusesToo`, on the web view Wails made next: the same lines |
| `FROSTMAIL_LIVE_SKIP=newwindow` | failed, on "no handler received the link" for the 3 `_blank` links. The file held the 2 controls alone |
| `FROSTMAIL_LIVE_SKIP=navigation` | failed, on "no handler received the link" for the 3 `_self` links. The file held the 2 controls alone |

After the runs the scheme's key was not in the VM's registry.

Pictures of the VM's screen, taken during 2 earlier runs of the test's
first form with the new-window handler off (not kept: they show the
desktop): a window of WebView2's own, titled "Untitled", with the
link's address and a dialog, "This site is trying to open Windows
Command Processor." for the test's scheme and "This site is trying to
open Settings." for `ms-settings:display`, each with "Open" and
"Cancel". 2 pictures during the run with the navigation handler off, 6 s
and 13 s after its start: the frame with its link, and the frame with
the engine's blocked-page picture; no dialog in either.

**What these runs do not show.** 1 machine beside CI's runners (On
main, below), where no failure case ran. With a handler off,
Windows started nothing in these runs, where nobody pressed a dialog's
"Open": the runs do not show what a press of it starts. They do not
show what refuses the frame's own link when the navigation handler is
off, or why no handler hears of the `_top` link. No program of
Windows' own was watched: for `ms-settings:` and `tel:` the handlers'
refusals are what is shown. In the run with the new-window handler off,
the sink was asked for the page's stream requests
(`http://wails.localhost/wails/stream/poll` and `/send`, 2 times
each), which #528 is about; nothing here shows why.

**On main (2026-12-04).** The pull request with the answers, the
copyright line and this test (frostyard/frostmail#534) merged on
2026-12-04 (`1b75b2ef`), on the owner's word ("Yes, merge 534"), with
15 checks passed and 2 skipped on its last commit and no review on it.
CI's run on main for the merge commit: all 12 jobs passed. Its job
"Windows app (native window)" ran on a hosted runner (Windows Server
2025 Datacenter, build 26100, WebView2 158.0.4370.45): 56 tests passed,
none skipped and none failed. This test's lines there are the VM's: the
control's launch written to the file; each `_blank` link "a link was not
opened", and each `_self` link "a navigation was refused", with the
address as written; nothing received for the `_top` link; and after the
second control the file held the 2 controls alone, with 0 new lines in
the opener's log and 1 window before and after.

## Later / ideas

- An installer on each release: plan 0018, revised to this client, with
  ADR-0064. Brian accepted both on 2026-12-04; no phase has started.
- Signing (#530), and updates from inside the app (#531): ADR-0038
  leaves both for later. Brian's answers with plan 0018 (2026-12-04):
  unsigned while `v0`, and updates after signing.
- Windows on arm64 (#532).
- The kit's own WebView2 code in place of this plan's, when the kit has
  it (#533).
- Pictures of this client for the README and the Flatpak's metainfo,
  in place of the NSGo client's (Phase 6, The removal's record): taken
  on 2026-12-04 with `make readme-pictures`
  ([testing](../design/testing.md#readme-screenshots)).

## Open questions

- **Whether to tell Wails' maintainers what Phase 1 found:** answered.
  Brian said "Yes, post it" on 2026-12-03, and a comment on their open
  pull request 6300 says both things: the request that is sent after a
  navigation is cancelled, and what the opener's rule needs of a request
  for a new window. A Wails that merges such an option could replace
  the read (ADR-0070). Read on 2026-12-04, on Brian's word: the pull
  request is open and not merged, its last commit is of 2026-10-18, and
  no comment or review follows his of 2026-12-03.
- **Phase 2's 2 differences from its "Done when":** answered. Brian
  accepted both on 2026-12-03 (Phase 2, Done).
- **A link of a scheme the system has a program for** (`ms-settings:`,
  `tel:`): the tests press none, so nothing shows whether WebView2
  hands it to the new-window handler or to the system. Pressing one
  opens a program on the desktop that runs the test. Answered (Brian,
  2026-12-04): a live test presses one on the VM's desktop, under the
  check's own names. It is built and run (What remained, A link of a
  scheme the system has a program for): the handlers received each
  link and refused it, and Windows started nothing.
- **The page's stream requests at the proxy,** seen in 1 run after the
  browser process was ended (above): whether Wails answers them in the
  program on the web view it makes next, and what they carry. Answered
  (Brian, 2026-12-04): an issue, #528.
- **The picture of the VM's screen:** answered. Brian said to use the
  whole screen (2026-12-03), and it is in the record (Phase 2, The
  reader's proof).
- **Phase 3's rows:** answered for 13 rows (Phase 3, The owner's
  choice), and for row 8b (below). Rows 3a, 11 and 19: answered
  (Brian, 2026-12-04). Each stays as it is: the page's menus, the
  window's size with no place, and the web view's scroll bars and form
  controls.
- **Row 8b, the 2 notification ids:** answered (Brian, 2026-12-03).
  With Lodge the app shows its own notes under the id `Frostmail`,
  which Wails' service writes to the user's registry at each start
  (`…\AppUserModelId\Frostmail`, with an activator's id, and that
  activator under `…\Classes\CLSID`); the installer registers
  `org.frostyard.Frostmail` for maild's notifier. Asked what should
  happen with the 2 ids, he chose "Keep both, clean both": each mode
  keeps its id, and the uninstaller removes Wails' keys as well as the
  installer's. Windows' notification settings may then list Frostmail 2
  times; nobody looked.
- **The registry keys the test runs left on the VM** (Phase 3, What the
  test runs left): whether they are removed. Row 8a is built: a test
  registers under a name of its own (Phase 3, The built rows). Answered
  (Brian, 2026-12-04): "Leave them".
- **Which print dialog the app shows on Windows** (row 10a): Windows',
  with no preview and no browser's header, is built; WebView2's has a
  preview and the header. Answered (Brian, 2026-12-04): Windows'
  dialog, as built.
- **The build without Wails' `production` tag** (row 16): answered.
  It is among the rows the owner chose, and it is built first.
- **A name's lookup.** Brian asked for an observer on 2026-12-04 (#527).
  Linux has [a recorded run](#linux-dns-observation) with raw reader-frame
  and app-document hint lookups. Windows stays on the issue: the Linux
  test does not show whether WebView2 looks up a page's names, and does
  not test `--host-resolver-rules` (ADR-0071).
- **Telling the suite kit's planner of the sink:** the page policy the
  kit is to take grows on both platforms (ADR-0071), and `Shell.Print`
  is a method the kit has not heard of. Brian relays: he asked
  (2026-12-04) for a note of both to send.
- **WebView2's runtime on Windows 10:** answered (Brian, 2026-12-03).
  Windows 11 has it. The installer could carry Microsoft's
  bootstrapper, which downloads a runtime whose version nobody pins,
  carry the whole runtime, or stop with a message. Asked what the
  installer should do on a machine with no runtime, he chose "Stop with
  a message": the installer checks for the runtime and refuses with a
  message that says what is missing, and downloads nothing. So Windows
  10 is installed on only where the runtime is there already.
- **Whether Phase 4 closes on stand-ins:** answered. Brian said "let
  the installs stand" on 2026-12-03 (Phase 4, On main, and closed on
  the owner's word). What was asked: the phase's fifth line (The
  installer's record) asks for installs over the Tauri app, the
  MyGo client and an NSGo trial build. The VM's real install, an NSGo
  trial build with the owner's accounts, is where an earlier installer
  would install, so none ran, and each "before" is files and keys the
  check's script made under the check's names. An install over a real
  earlier install needs a place that is not his mail's: another Windows
  user on the VM, another VM, or Phase 5's own install on his word.
- **ADR-0061 and ADR-0062** (share the mail client with NSGo; give the
  NSGo client Frostyard's look) still read Accepted, and the client
  they are about is gone. ADR-0063, which made that client the only
  one, reads superseded. Answered (Brian, 2026-12-04): both read
  superseded by ADR-0066, ADR-0068 and ADR-0069. Only their status
  lines changed.
- **The required check's name.** "Desktop app (Linux e2e,
  cross-builds)" is the Wails client's job now (Phase 6, The removal's
  record). A name that says so would need the 2 rulesets changed, which
  is the owner's to do. Answered (Brian, 2026-12-04): "Keep the name".
- **What the installer says of itself.** The publisher in Settings >
  Apps and the installer's company are "Frostyard", and its copyright
  line is "MIT License": NSIS wants one, and nobody chose these. The
  app is "Frostmail" where NSGo's installer wrote "FrostMail"; an
  install over that one keeps its folder, since Windows' names ignore
  case. Answered (Brian, 2026-12-04): the publisher stays "Frostyard",
  and the copyright line is the LICENSE file's, "Copyright (c) 2026
  Brian Ketelsen" (`internal/workflowcheck` holds that the 2 agree).
- **No notices file.** NSGo's installer put `THIRD_PARTY_NOTICES.txt`
  beside the app. This installer installs none and deletes that one.
  Answered (Brian, 2026-12-04): an install carries one, made at the
  installer's build. It is not built: #526, which names the Flatpak and
  the `.deb` too.
- **The compiled resources in the repository.** The program's icon is
  a compiled file that is committed, so that a build needs no resource
  compiler; `internal/workflowcheck` holds what it may contain. The
  other way is to compile it at each build, which CI's Windows job and
  the Flatpak's build would then need a compiler for. It holds no
  manifest: Wails sets the DPI awareness when the program starts, and
  nothing else of a manifest was asked for. Answered (Brian,
  2026-12-04): "Keep it committed".
- **Which of the VM's installs Phase 5 uses:** answered. Asked whether
  it is the VM's NSGo trial install with his accounts or another
  machine of his, Brian chose "The VM's install" (2026-12-03; Phase 5,
  The first step).
- **Whether Phase 5 closes on the owner's words of 2026-12-04:** they
  confirm the 8 things in a word each and do not say that he read and
  sent mail; they leave out the notification's click and the
  attachment's save; and the VM's session began before the install he
  ran (Phase 5, The owner's install, and his words). Answered: Brian
  said "Close on my word" on 2026-12-04 (Phase 5, On main, and closed
  on the owner's word).

## Linux DNS observation

On 2026-12-31, the corrected `TestWebKitDNS` ran on Debian 13, GTK
4.18.6 and WebKitGTK 2.54.5, with the app's sink and CSP in place. The
test first showed a throwaway hint in the reader frame and waited one
second. In the earlier runs below, the raw reader hint was the first
hint presented and got 0 questions. That count is not evidence that the
frame blocks the lookup: after warm-up the same kind of hint got 2.

| Probe | HTTPS `dns-prefetch` name | Unactivated anchor's name |
| --- | ---: | ---: |
| Reader frame, mail through maild's MIME renderer | 0 | 0 |
| Raw reader frame, bypassing the sanitizer | 2 | 0 |
| App document | 2 | 0 |

The counts cover insertion through each three-second observation window.
The private resolver also saw 4 questions for the control name. Only a
separate, unproxied, test-only WebKit view was given that URL to load,
checking that the resolver sees the engine's lookups. The raw reader and
app hint counts are observations, not assertions. The sanitized mail's
hint and all unactivated links must get 0 questions.

Maild's sanitizer removes `<link>` elements; it is this removal, not the
reader frame or the sink, that keeps this hint out of the rendered mail.
The test verifies that the rendered mail's anchor is still present.
**Failure proof:** in a test-only run with the same warm-up, presenting
that mail's HTML unchanged instead of the renderer's output put the hint
in the frame and failed the mail-hint DNS assertion with 2 questions.
The links still got 0, and the positive control still got 4.

See the [DNS observer design](../design/testing.md#the-dns-observer) for
the namespace setup. These Linux counts do not cover the Flatpak, other
engines, other inputs, other resolver configurations or lookups after the
observation windows. No app setting changed.

### App asset response header trial

On 2026-12-31, on the same Linux stack, the live test asserted zero
questions for the app document's hint. The test inserted the hint into
the app's own page; it did not come from a message. The assertion failed
both without the header and with `X-DNS-Prefetch-Control: off` set by the
app asset middleware. A same-page fetch confirmed the header value
in the latter trial. In each trial the resolver counted 2 questions for
the app hint, 0 each for the reader hint, reader link and unactivated app
link, and 4 for the unproxied WebKit control. Each count covers the
probe through the three-second observation window.

The header was removed. This trial preceded the warm-up and the
sanitized-mail probe; it establishes the result for the app-document
hint only, not whether the raw reader frame can cause a lookup. No
engine setting or [sink policy](../adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md)
changed. This trial did not run on Windows or in the Flatpak. #527 is
not closed by these observations.

## References

- Implements: [ADR-0069](../adr/0069-make-the-wails-client-the-windows-desktop-app.md),
  [ADR-0038](../adr/0038-windows-as-a-second-platform.md),
  [design/desktop.md](../design/desktop.md#the-wails-client),
  [design/testing.md](../design/testing.md#windows)
- Beside: [plan 0018](0018-the-windows-installer-on-each-release.md),
  [plan 0020](0020-the-wails-client.md),
  [plan 0021](0021-the-react-ui-in-lodge.md)
