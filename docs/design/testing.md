# Design: testing

| Layer | Where | Runs with |
| --- | --- | --- |
| Unit | every `internal/` package; `tools/` | `make test` (in `make verify`) |
| RPC wire | `internal/rpcserver/server_test.go` over real sockets via `internal/rpctest` | `make test` |
| IMAP, fast | `internal/imapx/imapxtest` (go-imap's in-memory server: no CONDSTORE, QRESYNC or Gmail extensions) | `make test` |
| IMAP fork | `third_party/go-imap/imapclient/gmail_test.go` (scripted server) | `make test-fork` |
| IMAP, recorded | `internal/mailsync/replay_test.go`: Gmail and iCloud sessions replayed (below) | `make test` |
| IMAP, real | `*_integration_test.go` (build tag `integration`) against `frostmail-mailtest` | `make engine-it` |
| DAV and Tasks, recorded | `internal/pimsync/replay_test.go`: Google's and iCloud's CardDAV, CalDAV and Tasks sessions replayed (below) | `make test` |
| Desktop app's shared logic | `internal/desktop/**`, with no UI: the opener's allow-lists, thumbnails, notification IDs and settings | `make test` |
| Wails client, UI | `cmd/frostmail-wails/frontend/src/**/*.test.{ts,tsx}`: Vitest on happy-dom, against `rpc/mock`, with the shell's modules (`src/shell`) mocked where a test needs an answer of the shell | `make wails-ui-check` |
| Wails client, shell | `cmd/frostmail-wails/shell_test.go`: the navigation policy, the parts cache and its policies, the windows' roles, the line bridge on a socket, refusal of a legacy server selection (`TestLegacyServerSelectionBlocksBridge`) and the choice that leaves it (`TestUseThisComputer`), the desktop's settings as the page reads them, and the page's and the shell's lists of calls | `make wails-test` |
| Wails client, real window | `cmd/frostmail-wails/live_test.go` (build tag `integration`): the real app in a GTK 4 window, with no maild. It reads the page through `ExecJS` and the raw messages the page posts back. The app's policy in the engine; the 53 hostile files in the reader's frame, raw and as maild's renderer writes them (`internal/render`, which the test imports), against a canary; a page that asks its window to go elsewhere; 5 links pressed with the X server's pointer (`xdotool`), with what the web view's handlers received for each; hints and presses that would connect, against the web view's proxy ([the observer at the sink](#the-observer-at-the-sink)). 4 lines of the output begin "check 1" to "check 4", each with what it observed (plan 0022, Phase 2) | `make wails-live`, under Xvfb |

`TestReaderPrintKeepsTheWholeMessage` uses WebKitGTK's Print to File path
and `pdftotext` (from `poppler-utils`). It reads the real HTML reader's
PDF at every Text size, in narrow and wide windows and after Full width
where available. It checks all numbered paragraphs and their body words,
compares the printed line layout, and checks that the reader's screen
geometry and scroll positions are unchanged after printing and after
cancelling GTK's print dialog. A plain-text control prints on one sheet.
`TestReaderPrintIgnoresReadingFont` uses the same PDF path and compares
printed word bounds across Default, System and Serif for plain text and HTML,
after checking the chosen screen font.

## Automated accessibility faults

The Wails UI tests run axe-core on the rendered app DOM with made-up RPC
fixtures. They scan the main window with plain-text and HTML messages open,
a populated compose draft, Accounts and General in Settings, and Calendar,
People and Tasks with a record open. A serious or critical violation fails
with its rule and selector. There are no per-element exceptions. Axe's
moderate `region` findings (content outside landmarks) are below this gate's
threshold.

The test comments explain the rules left out of the happy-dom scan. It checks
an HTML message's iframe element, not the sandboxed message document. It
does not check the real WebKit layout, keyboard navigation or screen-reader
behavior.

## The observer at the sink

The Wails client's live tests observe a web view's connections in 2 places
(`cmd/frostmail-wails/live_test.go`;
[ADR-0071](../adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md);
[design/desktop.md](desktop.md#the-no-forward-proxy)). This is also
the observer that [plan 0022](../plans/0022-the-wails-client-on-windows.md)'s
Phase 2 asked for; the Linux checks stay in place under [ADR-0072](../adr/0072-build-the-desktop-app-only-for-linux.md).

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
test names.

**The canary** (`newCanary`). A loopback port of the test's that records
every TCP connection made to it: an HTTP request's method and path, `a
TLS hello`, or `a connection with no request`. With the sink in place no
connection can reach it, since loopback addresses go to the proxy too,
so one that does went past the proxy. `seen` is the requests a web view
made for the canary, by either way: those that reached it, and those
asked of the sink for its address. The tests of the policy read `seen`,
so a request the policy lets out fails them whether or not the sink
stopped it.

**The control.** `TestWebViewConnectionsStopAtTheSink` opens a window with no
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
address) is printed as that, and the opener's refusal
of it is the opener's own tests' (`internal/desktop/opener`).

**The content security policy left off** (`FROSTMAIL_LIVE_SKIP=csp`).
The test program wraps the asset server's middleware and takes the
policy's header off every answer, so the frame inherits none. No code of
the app's has a switch for it.

**The production tag left off** (`WAILS_LIVE_TAGS=integration`). The live tests are built with Wails'
production tag, as the program a person runs is
([design/desktop.md](desktop.md#building-and-testing)).
`TestNoDeveloperTools` reads the engine's developer tools setting from
the main window's web view (WebKit's `enable-developer-extras`, by cgo in
`live_native_linux.go`, a file of the tests' own) and Wails' debug mode from the page. Built
without the tag, it fails on both observations.

**What the observer does not see:**

- a connection past the proxy to an address that is not the canary's.
  The tests name the canary in what they show, and nothing watches
  another address;
- a name's lookup (see below), and anything that is not TCP;
- for an `https` address, more than its host and port;
- which hint or press a connection with no request came from. A test
  that needs to know shows one thing at a time and reads the list
  between.

## The DNS observer

`make wails-live` compiles the Go tests before running them under
bubblewrap in a private Linux namespace with only loopback. Within the
namespace, the runner hides the host's resolver sockets and replaces
`nsswitch.conf` and `resolv.conf` so lookups use DNS at `127.0.0.1`. It
adds documentation addresses to loopback so glibc's address-family check
(`AI_ADDRCONFIG`) does not suppress lookups, and allows port 53 before
dropping the setup capability. These changes do not affect the host, and
WebKit keeps its own sandbox.

`TestWebKitDNS` counts UDP and TCP questions, answers NXDOMAIN and does
not forward. An unproxied, test-only WebKit view loads a fresh `.test`
name as a positive control; the load goes through WebKit's network
process and the test fails unless the observer sees a question for that
name. The test then shows a throwaway hint in the reader frame and
waits one second: in the earlier run, measuring the first hint missed a
lookup that WebKitGTK made after warm-up.

Each probe uses fresh names, with the sink and CSP still in place:

- A synthetic HTML mail passes through maild's MIME renderer (remote
  images off). The renderer's sanitizer removes `<link>` elements, so
  the `dns-prefetch` hint is absent from the reader frame. The test
  checks that the anchor survives and fails if the resolver sees any
  questions for the mail's hint name or its unactivated anchor's name.
- The raw reader frame and app document each show a `dns-prefetch` hint
  and an unactivated anchor. Both hints have reached the resolver despite
  the sink, so their counts are reported, not gated. Questions for either
  unactivated anchor fail the test.

Only the sanitizer (it removes link elements) keeps a dns-prefetch hint in a
mail from being looked up; the proxy and CSP do not stop it.

The counts cover insertion through the three-second observation windows
on Linux, not arbitrary resolver mechanisms. See [the recorded run and
failure proof](../plans/0022-the-wails-client-on-windows.md#linux-dns-observation).

## CI

`.github/workflows/ci.yml` runs the jobs of `make ci` on every push to
`main`, every pull request and merge-queue entry, and nightly (so upstream
drift shows within a day): **Verify** (`make verify`, with golangci-lint
from `mise.lock`), **Race detector** (`make race`, in shards; see below),
**Desktop app** (the Wails client: `make wails-ui-check wails-build
wails-test wails-live`, the last under Xvfb;
[ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md); the
job's name, "Desktop app (Linux e2e, cross-builds)", is the required
check that the NSGo client's job had, and that client's suites went with
it, [plan 0022](../plans/0022-the-wails-client-on-windows.md), Phase 6),
**App UI** (`make wails-ui-check`) and the native build, Go shell tests,
and GTK live test under Xvfb (`make wails-live`).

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

<a id="windows"></a>

The former Windows test jobs are retired ([ADR-0072](../adr/0072-build-the-desktop-app-only-for-linux.md)).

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
names) show the Wails client, the desktop app, in a real GTK 4 window
under Xvfb on the showcase's made-up mail, contacts, calendars and tasks
(`tools/uifixture/showcase`). `make readme-pictures` (nsl) takes them into
`build/readme-pictures`: it builds the client and the showcase's data,
and runs `scripts/wails-shot.sh` 2 times with the steps of
`scripts/readme-pictures.steps`, once with `DARK=1` (GTK's dark theme,
which the page follows) for `main.png`, and once without it for the
others. Each run has its own data, socket, configuration and web view
storage in a directory under `/var/tmp/frostmail`, which the script
removes at its end, and maild runs with `FROSTMAIL_SYNC=off`.

The window is 1280 by 820 and fills the screen, with a compositor
running, so a picture is the window alone. The steps are presses and
clicks at positions (xdotool): a change of the layout can move a row or
a button from under one, and the picture then shows another view. The
target copies nothing into `docs/images`. A person looks at each picture
first, for the view, a clipped window and text that is not the
showcase's, and then copies it.

The showcase's dates are relative to the day of the run, and the week
starts on Sunday in the machine's locale: the Calendar's week shows what
falls in that week, which a run on another weekday changes.

| `docs/images` | What the steps do |
| --- | --- |
| `main.png` | the dark theme; All Inboxes, the HTML itinerary in the reader |
| `main-light.png` | a message with an attachment in the reader |
| `invitation.png` | the invitation in the reader |
| `selected.png` | 4 messages chosen |
| `todo-bar.png` | the To-Do Bar on, a flagged message in the reader |
| `calendar.png` | the Calendar's week, today's Design review chosen |
| `calendar-month.png` | the month, the same event chosen |
| `people.png` | All Contacts, a contact's card |
| `tasks.png` | All Tasks, a task with a subtask chosen |
| `settings.png` | the Settings window on General, over the main window |
| `compose.png` | a new message with a recipient, a subject and a body, over the main window |

The pictures in `docs/images` were taken on 2026-12-04. Until then they
showed the NSGo client, the desktop app before this one, which is gone
([plan 0022](../plans/0022-the-wails-client-on-windows.md), Phase 6); the
picture of several chosen messages was `search.png`. Until 2026-11-24
they were the MyGo client's, taken by hand from a headless GNOME Shell's
compositor (plan 0015).

## Planned layers

- **Fault injection (M1):** a `faultconn` that drops, delays and truncates;
  a fake clock; kill-during-sync resume tests.
- **MIME corpus (M1):** anonymized real messages (`mailctl scrub`) with golden
  JSON for structure, chosen body, attachments and decoded headers.
- **Sanitizer (M2):** golden tests, `go test -fuzz`, and a Playwright WebKit
  suite asserting zero network requests on hostile HTML.
- **Performance budgets (M2):** 200k seeded messages; list range < 10 ms,
  search < 150 ms, open < 50 ms, maild RSS < 300 MB.

### Dovecot proof for server search

Run `go test -tags integration ./internal/serversearch -run TestDovecotServerSearch -count=1 -v`
with `FROSTMAIL_SEARCH_IT_ADDR` set to a disposable dev Dovecot's loopback
host and plaintext IMAP port. Give that instance a static `passdb` with
`password=frostmail-test` and a distinct Maildir per username. The test uses
a new user name each run; dispose of the instance and its test maildirs
when finished. Do not point it at mail you use. It appends a known old hit
and a boundary-day control, checks counts, flags, local mail, files and
announcements before and after, gates sync and search independently at
the IMAP connection, and resets the test folder to reuse the old UID in a
new generation.
