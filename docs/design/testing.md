# Design: testing

| Layer | Where | Runs with |
| --- | --- | --- |
| Unit | every `internal/` package; `tools/` | `make test` (in `make verify`) |
| RPC wire | `internal/rpcserver/server_test.go` over real sockets via `internal/rpctest` | `make test` |
| lodge's app socket | `internal/lodge/*_test.go`: lodge/kit's `kittest` plays lodge against `maild --lodge`'s handler on a real socket, checking each rule of [lodge-app.md](../specs/lodge-app.md): the peer check, each path's caller kinds and headers, `/health` with its badge (the inboxes' unread count, `TestHealthBadge`), an `/api` session, the content route's pages, parts and messages with their headers, and `/mcp` through the MCP SDK's client, its tools, limits and scopes. Linux only: they skip elsewhere, as lodge does | `make test` |
| Web build | The React UI of the Wails client, built in its Lodge mode ([design/app.md](app.md); [ADR-0068](../adr/0068-serve-the-react-ui-as-lodges-mail-app.md); [plan 0021](../plans/0021-the-react-ui-in-lodge.md)). `make web-build` builds it for `/app/mail/`; `make deb-check` holds its files in the `.deb` and that none of the NSGo web build's are there; a test of `internal/workflowcheck` holds that no workflow and no make target calls that build (`webbuild_test.go`). `make lodge-ui-app` stages it as Lodge's app directory; `dev/lodge/ui-smoke.py TOOLS` drives it in a disposable Lodge in headless Firefox on fixture mail: the list's subjects, the reader frame's `sandbox` and `referrerpolicy` with its page's origin and scripts, routes in a wide and a narrow window, Compose as a route, no call of the desktop shell and no warning in the page, no window buttons. With `--attendance` it follows maild's count of attended apps (the debug line `attended apps`, which `TestAttended` holds) through a hidden tab, a return, a second app in front and the page's close; that takes minutes. With `--deb DEB` it runs on what the `.deb` installs, maild and the web build. The UI's own tests of its Lodge paths (`src/lodge`, `app/announce.reminders.test.ts`) are Vitest's, with no browser. In lodge's development build, `dev/lodge/run.sh ROOT fixture` serves generated mail to check it in a browser (plan 0011) | `make web-build` (nsl), `make deb`; `make lodge-ui-app` (nsl), `make lodge-ui-smoke LODGE_TOOLS=DIR` by hand (host), with `DEB=FILE` for a `.deb`; `make wails-ui-check` (nsl) |
| IMAP, fast | `internal/imapx/imapxtest` (go-imap's in-memory server: no CONDSTORE, QRESYNC or Gmail extensions) | `make test` |
| IMAP fork | `third_party/go-imap/imapclient/gmail_test.go` (scripted server) | `make test-fork` |
| IMAP, recorded | `internal/mailsync/replay_test.go`: Gmail and iCloud sessions replayed (below) | `make test` |
| IMAP, real | `*_integration_test.go` (build tag `integration`) against `frostmail-mailtest` | `make engine-it` |
| DAV and Tasks, recorded | `internal/pimsync/replay_test.go`: Google's and iCloud's CardDAV, CalDAV and Tasks sessions replayed (below) | `make test` |
| Desktop app's shared logic | `internal/desktop/**`, with no UI: the maild connection, the live state, the mail models, the opener's allow-lists, the reader's page and thumbnails, the change of mode | `make test` |
| NSGo client | `cmd/frostmail-nsgo/*_test.go` (build tags `linux` and `integration`): NSGo's `nsgotest` drives the shared client against a real maild on `tools/uifixture`'s showcase, by label, text and test id. 25 workflows (`workspace_test.go`), 10 picture tours (`pictures_test.go`) and the style test (`style_test.go`, which reads the package's files) | `make nsgo-test`, headless (no pixels) |
| NSGo client, real window | The same suite in a GTK 4 window with the platform's own input (`TestMain` is `nsgotest.Main`). The tours' `app.Screenshot` calls are PNGs there. No workflow skips on a target | `make nsgo-live`, under Xvfb |
| Wails client, UI | `cmd/frostmail-wails/frontend/src/**/*.test.{ts,tsx}`: Vitest on happy-dom, against `rpc/mock`, with the shell's modules (`src/shell`) mocked where a test needs an answer of the shell | `make wails-ui-check` |
| Wails client, shell | `cmd/frostmail-wails/shell_test.go`: the navigation policy, the parts cache and its policies, the windows' roles, the line bridge on a socket, the desktop's settings as the page reads them, and the page's and the shell's lists of calls | `make wails-test` |
| Wails client, real window | `cmd/frostmail-wails/live_test.go` (build tag `integration`): the real app in a GTK 4 window, with no maild. It reads the page through `ExecJS` and the raw messages the page posts back. The app's policy in the engine; the 53 hostile files in the reader's frame, raw and as maild's renderer writes them (`internal/render`, which the test imports), against a canary; a page that asks its window to go elsewhere; 5 links pressed with the X server's pointer (`xdotool`), with what the web view's handlers received for each; hints and presses that would connect, against the web view's proxy ([the observer at the sink](#the-observer-at-the-sink)). 4 lines of the output begin "check 1" to "check 4", each with what it observed (plan 0022, Phase 2) | `make wails-live`, under Xvfb |
| Wails client, real WebView2 window | The same tests on a Windows desktop, with `cmd/frostmail-wails/live_windows_test.go`: links pressed through WebView2's own input; the web view is found by the read of [ADR-0070](../adr/0070-read-the-web-view-out-of-wails-window-on-windows.md) and has the policy; the web view Wails makes after the browser process is ended refuses as the first did. `FROSTMAIL_LIVE_SKIP` leaves a part of the policy off for a failure case ([design/desktop.md](desktop.md#the-page-policy-on-webview2)), on both platforms the sink (`proxy`) and the content security policy (`csp`) | `scripts\wails-live.ps1`: CI's job "Windows app (native window)", on its runner, and by hand on a Windows desktop |

## The NSGo client's live suite

The shared client has one suite, run two ways
([plan 0016](../plans/0016-a-shared-look-for-the-nsgo-apps.md), rule 10).

- **Headless,** `make nsgo-test`: `go test -tags integration` in
  `cmd/frostmail-nsgo`. NSGo models the views, with approximate text and no
  pixels: `app.Screenshot` only logs.
- **In a real window,** `make nsgo-live`: `go tool nsgo test -target linux`
  under `xvfb-run`, each test in a process of its own, in a GTK 4 window
  with WebKitGTK for the message's page. It needs the `xvfb` package, GTK 4
  and WebKitGTK 6. The target has no `-tags` flag, so the Makefile passes
  the tag in `GOFLAGS`. It sets `GDK_BACKEND=x11`, which is what keeps the
  windows on Xvfb: GTK tries Wayland first, and with `WAYLAND_DISPLAY`
  unset it still finds a desktop's compositor at the default socket,
  `wayland-0`. Until 2026-11-24 the Makefile only unset the variable, so on
  a Wayland desktop the windows opened on that desktop, with its GTK
  settings and its title bar; a runner has no compositor, so CI's runs were
  on Xvfb throughout. GTK also reads `testdata/xdg`'s settings, which stop
  the caret's blinking. On a target the tests' working directory is under
  `cmd/frostmail-nsgo/.nsgo/`, so they find the repository with
  `repoRoot`. Pictures go to `cmd/frostmail-nsgo/.nsgo/test/screenshots/linux`,
  which git ignores; CI uploads them as `nsgo-live-pictures`.
- **The kept pictures,** `cmd/frostmail-nsgo/comparison/linux`: 41 PNGs, 2 of them of the
  first run on a store with no account (the account's dialog over the
  welcome, and the welcome with the move note) and 2 of the calendar's
  week and day laid out by time.
  31 are the main views in Frostyard light (3 of Settings' categories, an account's panel and a mailbox's, the list, the To-Do Bar
  beside it, a row under the pointer, a message, its More menu, a
  confirmation, several rows chosen, a search with no match, the reader
  with an invitation, with a file and with a conversation's banner, a conversation, compose, its time to send at and its alert before discarding,
  the five modules, the narrow list and message, and in the same narrow window the navigation, compose, the Calendar and Settings), and 6, named
  `dark-`, are a message, its actions menu, a confirmation, the Calendar,
  compose and the narrow message in Frostyard. A tour names its appearance
  (`fixtureLook`), so a run does not follow its host's. They are 1280 by
  820 and 620 by 820, taken on Xvfb's X11.
  (The first set, of 2026-11-24, was 781 high and in the desktop's font:
  it was taken on a Wayland desktop, as above.) `make nsgo-pictures` takes
  them again. A message's page is HTML in WebKitGTK 6.0, so a picture run
  needs it (`libwebkitgtk-6.0-4`, as CI installs): without it the page shows
  "WebView is not available on Linux", and such a run's pictures are not
  the app's rendering. `make nsgo-pictures` therefore refuses to run
  without WebKitGTK 6.0 (`webkit-check`), so a picture set taken without it
  cannot be the evidence a look change is committed from. A change of
  the look commits its changed pictures. No test compares pixels: the
  fixture's dates follow the day it is generated, so the list's dates and
  the Calendar differ from day to day, and fonts differ between hosts. A
  message of today shows its time of day, so every picture with the list
  in it changes with each take: a count of changed pictures says little
  of what a change touched. A dependency bump is compared at its merge
  base and at the head on one host, with a second run at the head for the
  host's own noise, which is a few pixels: only a picture that differs
  beyond that noise is one the bump changed, and is committed.
- **What the real window found** (2 workflows skipped on a target from
  2026-11-24 until plan 0016's Phase 3b, the same day):
  - `TestMessageRowQuickActions` (frostyard/frostmail#391): no quick
    action showed under the pointer. The view that listened for the
    pointer was 0 points high: it had a flex basis of 0 in a column, and
    its content stood outside it (346 by 0 in the headless tree). Why
    the headless run passed was not looked into. The quick actions now follow the list row's own hover state, which a
    target does not report, so the test checks it headless and the tour
    keeps a picture of it (`mail-row-hover`).
  - `TestDragMessageToMailbox` (frostyard/frostmail#392): the drop was
    made, and the same release also pressed the mailbox's row, so the
    list showed that mailbox, with the message in it. The client now
    passes over a press of the navigation in the drop's own turn of the
    loop, and the test looks for the message in the list, not in the
    window.
  Neither was tried with a person's mouse on a desktop.
- **A blank picture.** With a message open, the picture of the window is
  blank from about a second after the To-Do Bar opens beside it (seen
  2026-11-24 on Xvfb's X11, on main at 65637f05 and with plan 0016's
  Phase 3a). A picture taken sooner shows the window, and so does one of
  the bar beside the list with no message open, which is what the tour
  keeps. The view tree is whole while the picture is blank. Not tried on
  a desktop, and the cause is not found.
- **The client has no web target** since plan 0021's Phase 3: Lodge's
  mail app is the React UI, whose browser test is
  `dev/lodge/ui-smoke.py`.

## The observer at the sink

The Wails client's live tests see what a web view starts in 2 places
(`cmd/frostmail-wails/live_test.go`;
[ADR-0071](../adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md);
[design/desktop.md](desktop.md#no-route-to-the-network)). This is also
the observer that [plan 0022](../plans/0022-the-wails-client-on-windows.md)'s
Phase 2 asks for.

**The sink's observer** (`observe`). Every web view has the shell's sink
as its proxy for every address. The tests open the sink themselves, with
an observer in the place of what closes a connection: it reads the
connection's first line, records it, and closes it, so it sends nothing
on, as the app's sink does not. What it records, and why that covers a
request to any destination:

| What a web view starts | What the observer records | Why |
|---|---|---|
| a request for an `http` address | `GET http://host/path` (the method and the whole address) | an engine sends a proxy the request itself |
| a request or a connection for an `https` address | `CONNECT host:port` | an engine asks a proxy for a tunnel first; the path is inside the tunnel, which is never made |
| a connection for an `http` address with no request (a hint, a press) | `a connection with no request` | an engine connects to its proxy and names no host until it has a request |

The name need not exist, and no server need be at it: the engine hands
the name to its proxy. The observer's list is the app's whole run's
(`asked`), and a test reads it from its own start on. At the run's end
the test program prints what was asked for no loopback address, which no
test names: the engine's own asking (`config.edge.skype.com` on
WebView2).

**The canary** (`newCanary`). A loopback port of the test's that records
every TCP connection made to it: an HTTP request's method and path, `a
TLS hello`, or `a connection with no request`. With the sink in place no
connection can reach it, since loopback addresses go to the proxy too,
so one that does went past the proxy. `seen` is the requests a web view
made for the canary, by either way: those that reached it, and those
asked of the sink for its address. The tests of the policy read `seen`,
so a request the policy lets out fails them whether or not the sink
stopped it.

**The control.** `TestAWebViewHasNoRouteOut` opens a window with no
policy of the app's, whose page asks for an image at the canary's
address. The request must be in the observer's list. That shows that the
observer sees what a web view starts; with the sink left off
(`FROSTMAIL_LIVE_SKIP=proxy`) the test fails on it, and on the
connections that reach the canary.

**What the handlers received** (`listen`, `heard`). The shell logs, for
debugging, each link a page asked a window for with what became of it
(`linkAsked`: it opens, or it was not opened and why), and each
navigation it refused, with the address as the handler got it. The tests
wrap the app's log and keep those lines. So the link test can tell 2
things apart that both leave the opener's log empty: a link the opener
refused, and a link no handler was asked about. For a refused link it
asserts first that the handler received the address as the message wrote
it. A link the engine refuses by itself (`liveEngineRefuses`: a `file:`
address, on both engines) is printed as that, and the opener's refusal
of it is the opener's own tests' (`internal/desktop/opener`).

**The content security policy left off** (`FROSTMAIL_LIVE_SKIP=csp`).
The test program wraps the asset server's middleware and takes the
policy's header off every answer, so the frame inherits none. No code of
the app's has a switch for it.

**The production tag left off** (`WAILS_LIVE_TAGS=integration` on Linux,
`-Tags integration` on Windows). The live tests are built with Wails'
production tag, as the program a person runs is
([design/desktop.md](desktop.md#building-and-testing)).
`TestNoDeveloperTools` reads the engine's developer tools setting from
the main window's web view (WebKit's `enable-developer-extras`, by cgo in
`live_native_linux.go`, a file of the tests' own; WebView2's
`AreDevToolsEnabled`, by COM) and Wails' debug mode from the page. Built
without the tag, it fails on both.

**Windows' own menus left off** (`FROSTMAIL_LIVE_SKIP=textmenu`,
`sysmenu`; Windows only). `TestATextFieldsMenuIsAMailApps` presses the
right button in a text field through WebView2's input and reads, from
the shell's log, what WebView2 filled the field's menu with and what the
menu holds after the shell's handler, read back from WebView2's own
list; the tests ask that no menu be drawn. With `textmenu` the handler
leaves the menu as it was filled, and the test fails on an item that is
the browser's. `TestTheTitleBarsMenuIsTheSystemMenu` asks the shell for
the window's menu as `Shell.ShowWindowMenu` does, finds the menu window
Windows draws, asks it for its menu and reads each command's state,
after setting 2 of them wrongly itself; with `sysmenu` the shell shows
no menu, and the test fails on the menu that never shows. The page's
part, from the right click to the shell's method, is not run by a test:
a test program's page cannot call the shell, whose methods have another
name there. The print
dialog is not opened by a test: it is a window of another process.
`TestTheWebViewPrintsByTheSystemsDialog` observes only that the web view
gives the interface the shell asks the dialog of.

**What the observer does not see:**

- a connection past the proxy to an address that is not the canary's.
  The tests name the canary in what they show, and nothing watches
  another address;
- a name's lookup, and anything that is not TCP;
- for an `https` address, more than its host and port;
- which hint or press a connection with no request came from. A test
  that needs to know shows one thing at a time and reads the list
  between.

## CI

`.github/workflows/ci.yml` runs the jobs of `make ci` on every push to
`main`, every pull request and merge-queue entry, and nightly (so upstream
drift shows within a day): **Verify** (`make verify`, with golangci-lint
from `mise.lock`), **Race detector** (`make race`, in shards; see below),
**Desktop app** (the NSGo client: `make nsgo-test nsgo-build`, then `make
nsgo-live` under Xvfb, whose pictures it uploads, and the Windows build),
**Wails client** (`make wails-ui-check wails-build wails-test wails-live`,
the last under Xvfb;
[ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md)),
**App UI** (`make wails-ui-check`, then `make lodge-ui-app`, the UI built
for Lodge; the job's name, "App UI (make ui-check)", is the required
check that the loader's job had, and `make ui-check` is gone),
**Snapshot .deb** (`make web-build`, then `make deb`, whose `deb-check`
runs inside),
**Windows** (`go test ./...` on
Windows) and **Windows app** (the notifier, the client built on Windows,
and its window, then the Wails client's tests with its live tests in a
WebView2 window; see below). The MyGo client's real-window suite
(`internal/desktop/e2e`) went with it (plan 0017, Phase 3).
The app targets normally run in the nsl machine; CI installs the same
Node, pnpm (corepack, from the UI's `package.json`), Rust and system libraries
as `dev/nsl/provision.sh` and runs them with `IN_NSL='sh -c'`. CI sets
`FROSTMAIL_REQUIRE_DBUS`, so the notification tests fail rather than skip
without `dbus-daemon`. Workflows follow frostyard/core ADR-0021 (actions
pinned to full commit SHAs, `permissions: {}`, checkouts without
persisted credentials), which `internal/workflowcheck` tests. Integration
tests against the mail server and `make e2e` need incus or a display and
stay local.

### The race gate

`make race` runs `go test -race` on every package of `go list ./...`, and
`make ci` runs it as one command. CI splits it over 4 runners, since one
runner took 9 minutes for it (below):

- Each shard job runs `make race` with `RACE_SHARD=I/4` and
  `RACE_FLAGS=-count=1`. `tools/testshard` deals the packages into the
  shards: the heaviest first, each to the shard that is lightest so far.
  The 4 shards together hold every package of `go list ./...` exactly
  once. A package that `tools/testshard/weights.txt` does not name still
  lands in a shard, with a weight of 1.
- `weights.txt` holds the seconds each slow package took under the race
  detector on CI's runner. The weights only balance the shards. When one
  shard takes much longer than the others, refresh them from the `ok`
  lines of the shard jobs' logs.
- `-count=1` makes every test run: no result comes from a cache.
- The job named **Race detector**, which main's rulesets require, needs
  the shards, runs whatever their results (`if: always()`) and passes only
  when every shard passed. Without `always()` a failed shard would leave
  it skipped, and a skipped required check counts as passed.
  `internal/workflowcheck` holds this shape
  (`TestRaceDetectorCheckNeedsEveryShard`).
- Each shard keeps the race build of the standard library and the
  dependencies in a build cache of its own (`GOCACHE` in the runner's
  temporary directory, saved with `actions/cache`). The cache that
  setup-go restores has no race build: every Linux job shares its key, and
  the first job to finish saves it, which is govulncheck's. Only a run on
  `main` saves a shard's cache, when `go.mod` or `go.sum` changed; pull
  requests restore main's. The step writes today's time to the cache's
  `trim.txt` first: go trims entries unused for 5 days at the end of a
  build, at most once a day, and the first build of the step is
  `tools/testshard`'s, which would empty an older restored cache before
  the tests use it.

Where the time went, in the one job that ran every package (CI run
45427387961, 2026-11-24): the job took 557 seconds, of which
`go test -race ./...` took 526, and checkout, setup-go and the Pango
install 26. The packages' test times add up to 1535 seconds; the same
packages took 270 seconds without the race detector in that run's Verify
job. The slowest were `internal/desktop/pim` (240 s),
`internal/desktop/mainwin` (194 s), `internal/store` (166 s),
`internal/mailsync` (144 s) and `internal/desktop/settings` (121 s). The
first two, and `settings`' view tests, went with the MyGo client (plan
0017, Phase 3).

CPU profiles of 7 of them under the race detector on a developer's
machine, the same day (`pim`, `mainwin`, `store`, `mailsync`, `engine`,
`pimsync` and `cmd/mailctl`): the CPU samples were 95% to 122% of the wall
time, so these tests compute and do not wait. `store.Open`, which applies
the 23 migrations to each test's new database, took 25% to 63% of the
samples. `-race` also turns on the compiler's `checkptr` checks, which are
costly in SQLite's translated C (`modernc.org/sqlite`):
`runtime.checkptrBase` alone took 21% to 38%.

## Windows

maild and mailctl run on Windows (ADR-0038), so the Go suite runs there
too:

- `make verify` vets the module for Windows (`GOOS=windows go vet ./...`),
  which compiles every Windows file and test.
- CI's Windows job runs `go test ./...` on `windows-2025`, after turning
  off `core.autocrlf`, since fixtures and golden files are byte-exact.
- On the developer's machine, an incus Windows VM reached over SSH stands
  in: `dev/windows/vm.sh setup` installs the pinned Go into it, `sync`
  copies the worktree, and `go test ./...` runs the suite there. Its work
  directory (`C:\fm`) is outside the Windows user's profile.
- The notifier (`app/notify`) is type-checked for Windows by `make
  app-check-windows` in the nsl machine; its tests run with `make
  app-test` in the nsl machine, its toast XML, activation URIs and RPC
  calls being the same on Linux.
- CI's **Windows app** job tests and builds the notifier, builds the NSGo
  client, `maild.exe` and `mailctl.exe` on the Windows runner (the
  recipes of `make build-windows nsgo-build-windows`, which needs no
  `make` there; the client sits beside the maild it starts), and starts
  the client, which must open a window within 60 s in the runner's
  interactive session; `internal/workflowcheck` holds that the job keeps
  the window check. It then builds the Wails client's UI and runs
  `scripts/wails-live.ps1`: the shell's tests, and the live tests in a
  WebView2 window on the runner (plan 0022, Phase 1). It builds no installer and uploads no artifact
  (Brian's decision of 2026-12-01, until plan 0018 is built;
  `internal/workflowcheck` holds it).
- The installer ([desktop.md](desktop.md#windows)) is built by hand
  (`make windows-installer`), and its check runs by hand on a Windows
  desktop. `FROSTMAIL_INSTALLER_CHECK=1` builds a check of it, which
  installs beside a real install under names of its own, and
  `scripts\windows-installer-check.ps1` runs 1 step of the check at a
  time and prints the state after it: the uninstall entry, the installed
  files, the registrations, the first line of `maild.exe -version` and
  `mailctl.exe --version`, the count of files in the check's `Data`
  folder, and what runs from the install. Its steps:
  - `install` and `uninstall`, both silent, which print the exit code;
  - `start`, which runs the installed client on the check's pipe and
    data, prints `mailctl account list` on that pipe, and takes a
    picture of the screen; `stop` ends it;
  - `refuse`, the failure case: a silent install into the check's mail
    folder, with the folder's names before and after;
  - `no-webview2`, a silent install told that the computer has no
    runtime;
  - `stage-tauri`, `stage-mygo` and `stage-nsgo`, which put made-up
    files and keys where an earlier installer of that kind left its
    own, under the check's names, for an install over them;
  - `clean`, which removes what the check left.

  The script refuses an installer whose name is not a check's, gives
  every program it starts folders of its own (`APPDATA`,
  `LOCALAPPDATA`, `TEMP`), and reads the real install's entry without
  changing it. The staged files are text files, not the old installers'
  programs: an install over a real earlier install is a person's check.
  `internal/workflowcheck` holds the build script's refusals, the 5
  installed files and the program's icon. `windows-install-check.ps1`
  and `windows-candidate.yml` are plan 0018's, not built.
- Tests that need a socket take one from `rpctest.SocketPath`: a short
  private path on Linux, a fresh named pipe on Windows. Contract tests
  that check Unix file modes (the blob store, the plain secrets file) or
  Maildir names (`tools/mailgen`) are skipped on Windows by a `TestMain`
  in a `_windows_test.go` file, which leaves the contract tests as they
  are; the DPAPI store has Windows tests of its own.

## The mail server

`dev/incus/mailtest.sh up` builds `frostmail-mailtest` (Debian 13, Dovecot
2.4.1, Postfix 3.10): users `test1`–`test5@mailtest.test`, password
`frostmail-test`, IMAP 143/993, submission 587, self-signed TLS (tests set
`InsecureSkipVerify`). test1's INBOX holds the five messages in
`dev/incus/seed/`. The `clean` snapshot is restored before every
`make engine-it`. Postfix delivers only to `mailtest.test`; other recipients
are rejected with 550. After login Dovecot advertises CONDSTORE, QRESYNC,
IDLE, MOVE, UIDPLUS, ESEARCH, SPECIAL-USE, LIST-STATUS and NOTIFY.

## Recorded sessions

Gmail and iCloud speak extensions and quirks that neither go-imap's memory
server nor Dovecot imitates, so their paths are also tested against
sessions recorded from the real servers.

1. **Record.** `MAILD_IMAP_TRACE=dir` writes each traced connection (C1,
   which syncs, and C2, which idles) to its own file in `dir` (0700, files
   0600): `C: <line>` for what maild sent and `S: <line>` for what it
   received, after TLS, with LOGIN, AUTHENTICATE and SASL lines replaced by
   `[redacted]` (`internal/imapx/trace.go`). STARTTLS connections are not
   traced. A trace holds the account's mail and never leaves the machine.
2. **Scrub.** `tools/imaprec` turns a trace into a script that can be
   checked in. `-through TAG` keeps the session up to that command;
   `-keep N` keeps the N newest messages each mailbox fetched and rewrites
   the session as a first sync of only those (EXISTS, SEARCH results,
   FETCH sets and message numbers), which makes a big account's first sync
   small, and turns a sync that resumed into a first sync. Every word of
   the mail (names, addresses, subjects, bodies, Message-IDs, boundaries,
   file names, mailbox names and labels) becomes a fake of the same shape,
   derived from a key made for the run, so a word is the same fake
   everywhere: a References header still cites its message, and the
   client's SELECT still names a mailbox from LIST. Dates, MIME types,
   charsets, flags, UIDs and the protocol stay. imaprec refuses to write a
   script in which a replaced word of six or more characters remains.
   Scripts that continue one another (two sessions of one account) share
   their fakes through `-keyfile`, a private key file that is never checked
   in.
3. **Replay.** `internal/imapx/replay` serves a script on a loopback port.
   It answers each command with the first unused recorded exchange for the
   same command, recorded with the same mailbox selected (SELECT, LIST,
   STATUS and the like may come in any order), maps the recorded tags,
   including ESEARCH's `(TAG …)`, to the client's, and keeps a literal's
   lines with their response whatever they look like. It compares FETCH
   and STATUS items as sets, since go-imap orders them differently from
   run to run, and fails the test on a command the script lacks or a
   recorded command never sent.
4. **Test.** `internal/mailsync/replay_test.go` plays the scripts in
   `internal/mailsync/testdata/replay/` to a new account and checks the
   store: messages, roles, labels, threads, flags and the stored mailbox
   state. The first syncs of Gmail and iCloud run one pass; the Gmail
   operations test replays two sessions on one store, calling what the
   actor called in the recorded order (passes, each queued operation's
   replay, a body fetch), so star, archive, junk, not junk, delete and
   restore must send exactly the commands Gmail got.

```sh
go run ./tools/imaprec -through T14 -note "Gmail, first sync" \
  -o internal/mailsync/testdata/replay/gmail-first-sync.txt TRACE
```

## DAV and Tasks recordings

Google's and iCloud's CardDAV and CalDAV, and the Google Tasks API, have
quirks `davtest` and Radicale don't imitate, so pimsync is also tested
against their recorded sessions (plan 0007, Phase 5).

1. **Record.** `MAILD_DAV_TRACE=dir` makes maild record every request
   pimsync sends and the answer it gets to `dir/dav-<time>.trace` (0700,
   the file 0600), one JSON exchange per line (`internal/httprec`): the
   method, URL, headers and body of each. `Authorization`,
   `Proxy-Authorization`, `Cookie` and `Set-Cookie` values become
   `[redacted]`, and a binary body is base64. OAuth's token requests use
   their own client and are never recorded. A trace holds the account's
   contacts, calendars and tasks and never leaves the machine.
2. **Scrub.** `tools/davrec` turns a trace into one that can be checked
   in. Every personal value (names, addresses, phone numbers, postal
   addresses, notes, event and task text, places, people, UIDs,
   collection names, Google task list IDs, and the account's address
   wherever it appears, URLs included) becomes a fake of the same shape,
   keyed per run as imaprec's are, and photos become a one-pixel image.
   Dates, IANA time zone names and a format's own words (XML element and
   attribute names, vCard and iCalendar property and parameter names, JSON
   keys) are kept, so request bodies replay byte for byte. It refuses to write a trace
   in which a replaced value remains, and writes the account's fake
   address as a `# account` comment for the replay test's account.
3. **Replay.** `httprec.Serve` answers a client on a loopback port with
   the first unused exchange for the same method and path (PROPFIND and
   REPORT bodies must match too; writes' bodies hold timestamps and are
   not compared), standing in for every host of the session, with the
   recorded origins in answers rewritten to its own URL. A request the
   trace lacks fails the test, and so does an exchange never asked for.
4. **Test.** `internal/pimsync/replay_test.go` replays the traces in
   `internal/pimsync/testdata/replay/` to a new account and checks the
   store: collections, contacts, events and their instances, tasks.

**Write sessions** are scripted, so the replay can send exactly what the
recording did. `internal/davsession` holds the scripts: each step is one
write through the engine and the pass that sends it. `tools/davsession`
runs one against the provider as one of maild's accounts: it reads the
account's credentials from a snapshot of maild's database and the
keyring, syncs into a new store of its own (so the trace starts with a
first sync), stops pimsync's clock at the start, and writes the raw
trace for `davrec`, with the start as a `# recorded` line. The replay test
runs the same script on that clock. The engine's `Deps.NewUID` gives new
objects the names the recording's creating PUTs used (`If-None-Match: *`),
in order; Graph's creations are POSTs to the collection, whose paths name
none. The script finds what it made again by what scrubbing keeps,
times and IDs, never by summaries or names. `TestGoogleSessionOnDavtest`
and `TestMicrosoftSessionOnTheFake` run each script against `davtest` or
`graphtest` first, so a broken script fails before it reaches a
provider. Only the throwaway Gmail account and the user's Outlook.com
test account are recorded: the repository is public, and a scrubbed
trace keeps dates and counts. A dev maild that keeps its secrets in a
file (`FROSTMAIL_SECRETS=file`) lends `tools/davsession` its sign-in. A
server's sealed store (`FROSTMAIL_SECRETS=sealed`) is tested with a key in
a temporary `$CREDENTIALS_DIRECTORY` (`internal/secrets/sealed_test.go`),
and the scripts that seal and move it with a staged root and stub
commands (`scripts/seal_test.go`, `scripts/move_test.go`).

## README screenshots

The README's pictures (`docs/images`, which the Flatpak's metainfo also
names) are the NSGo client's kept pictures
(`cmd/frostmail-nsgo/comparison/linux`), copied under the names the README
and the metainfo link: the app in a real GTK 4 window under Xvfb, on the
showcase's made-up mail, contacts, calendars and tasks
(`tools/uifixture/showcase`). `make nsgo-pictures` takes the kept pictures
again; a change of one that the README shows copies it to `docs/images`
in the same change. No make target does the copy.

| `docs/images` | The kept picture |
| --- | --- |
| `main.png` | `dark-mail-message.png` |
| `main-light.png` | `mail-message.png` |
| `search.png` | `mail-several-selected.png` |
| `compose.png` | `compose.png` |
| `settings.png` | `module-Settings.png` |
| `people.png` | `module-People.png` |
| `calendar.png` | `calendar-week.png` |
| `calendar-month.png` | `module-Calendar.png` |
| `tasks.png` | `module-Tasks.png` |
| `todo-bar.png` | `mail-todo-bar.png` |
| `invitation.png` | `reader-invitation.png` |

Until 2026-11-24 they were the MyGo client's, taken by hand from a
headless GNOME Shell's compositor (plan 0015).

## Planned layers

- **Fault injection (M1):** a `faultconn` that drops, delays and truncates;
  a fake clock; kill-during-sync resume tests.
- **MIME corpus (M1):** anonymized real messages (`mailctl scrub`) with golden
  JSON for structure, chosen body, attachments and decoded headers.
- **Sanitizer (M2):** golden tests, `go test -fuzz`, and a Playwright WebKit
  suite asserting zero network requests on hostile HTML.
- **Performance budgets (M2):** 200k seeded messages; list range < 10 ms,
  search < 150 ms, open < 50 ms, maild RSS < 300 MB.
