# frostyard/frostmail

Frostmail is a Linux mail client that works like Apple Mail.app without
looking like a GNOME or KDE app. A headless Go daemon, `maild`, owns sync,
storage and the RPC socket. The desktop apps (the Wails client,
`cmd/frostmail-wails`, on Linux; the NSGo client, `cmd/frostmail-nsgo`, on
Windows) and `mailctl`, a CLI, are clients of that socket.
maild also runs as the `mail` app of
[lodge](https://github.com/frostyard/lodge), frostyard's tailnet web shell,
where the Wails client's React UI runs in a browser. Start at [docs/README.md](docs/README.md);
the architecture entry point is
[docs/design/overview.md](docs/design/overview.md).

This is the canonical agent instruction file. `CLAUDE.md`, `GEMINI.md`,
`.cursorrules` and `.github/copilot-instructions.md` are relative symlinks
to it, and `.claude/skills` is a symlink to `.agents/skills/`; edit this
file only.

## Status

Pre-release. The order of work is the [roadmap](docs/plans/0002-roadmap.md),
and each milestone's plan carries its own status. M8, mail in lodge
([plan 0011](docs/plans/0011-m8-mail-in-lodge.md)), is in progress:
- **Built and merged on 2026-10-19:**
  - maild's lodge socket;
  - the web build, with its narrow layout;
  - compose and the other windows as routes;
  - attachments, Save As by download and links by Message-ID;
  - notifications, in the browser and in the desktop app;
  - `/mcp/mail`, whose scope grants reading, writing and sending;
  - the desktop app as a lodge client.
- **Still to see:** a few checks in a real browser and on real desktops
  (plan 0011's status).
- **Phase 7,** moving the user's mail to lodge's host: its tools are
  built (`mailctl export`, `scripts/move-mail-to-lodge.sh`), and so is the
  sealed secrets store of [ADR-0044](docs/adr/0044-seal-the-servers-secrets-with-a-systemd-credential.md)
  (`FROSTMAIL_SECRETS=sealed`, a key from a systemd credential, made by
  `frostmail-secrets-key.service` at first start, [ADR-0047](docs/adr/0047-make-the-secrets-key-at-first-start.md);
  `scripts/seal-mail-secrets.sh` can make it earlier). Phase 7 is done,
  accepted by the user on 2026-11-15 without its "Done when" evidence
  (plan 0011's status names what is missing).

M8.5 ([plan 0012](docs/plans/0012-calendar-tasks-and-contacts-for-agents.md)),
calendar, task and contact tools on `/mcp/mail` for Porter, is built and
checked live over lodge's agent socket (2026-10-21).

M6, the standalone desktop Flatpak
([plan 0013](docs/plans/0013-m6-the-standalone-desktop-flatpak.md)), is
in progress: [ADR-0046](docs/adr/0046-the-desktop-flatpak-carries-its-own-maild.md)
(accepted 2026-10-28) bundles maild and mailctl, runs them by default, and
keeps lodge as a connection the user chooses. Phases 2 and 3 (maild and
mailctl in the build, the launcher, the data lock, one local maild) are
merged (#126); Phase 4's secrets part (the Flatpak's keyring namespace, the
store id, no plain-file fallback, the probe in `account.create`), Phase 5's
files, Phase 6's first run and modes and Phase 7's move (`mailctl import`,
the move note, #135) are merged, with the notification click (#136). Their
desktop VM checks all pass (plan 0013, VM check 2026-10-28, and the OAuth
check of 2026-10-29). Phase 10's promotion workflow (#145) and release tag (#147) are built.
Phase 8 is done: Brian tagged `v0.4.0-rc.1` and `v0.4.0-rc.2`, and the clean
VM installed rc.1 from flatpak-index's staged catalogue. Phase 9 is done on
rc.2 (Brian's decisions T491a to T491c, 2026-10-29; plan 0013, Clean-install
gate 2026-10-29): with the Background portal refused, maild runs only while a
window is open (ADR-0046). Phase 10: Brian released `v0.4.0` from rc.2 (the
`make bump` tag, then Promote), flatpak-index lists it, and a fresh VM
installed it with the README's commands (plan 0013, Phase 10 check
2026-10-29). Core's plan 0010 Mail row is left (Lucilla).

Plan 0014 ([small features from the nexmail review](docs/plans/0014-small-features-from-the-nexmail-review.md),
Brian's T929a, 2026-11-05) is specified, with ADRs 0050 and 0051
(accepted). Phase 1, the sender check banner (#159), Phase 2, the
attachment reminder (#160), Phase 3, snippets (#161), and Phase 4, erasing
old Trash and Junk (#162), are built; #163 to #166 are its backlog. nexmail is AGPL-3.0:
take its ideas only, never its code.

Plan 0015 ([the desktop app in MyGo](docs/plans/0015-mygo-desktop.md)) and
[ADR-0054](docs/adr/0054-draw-the-desktop-app-natively-with-mygo-and-frostui.md)
(Accepted, 2026-11-22; superseded by ADR-0063) replaced the old shell with a
native Go app on MyGo and frostui (`cmd/frostmail`), which shipped up to
`v0.10.0`; the React app was lodge's web app until plan 0017's Phase 3.5.
Tauri's shell is gone.
[ADR-0055](docs/adr/0055-maild-streams-its-activity-as-typed-entries.md)
(Accepted) adds maild's activity stream for the app's console; its maild
side is built (`mailctl activity`). Plan 0017's Phase 3 removes the MyGo
client, and with it plan 0015's parity gate, which ADR-0063 says will not
pass.

Plan 0016 ([a shared look for the NSGo apps](docs/plans/0016-a-shared-look-for-the-nsgo-apps.md))
and [ADR-0062](docs/adr/0062-give-the-nsgo-client-the-frostyard-look-from-the-shared-kit.md)
(Accepted, 2026-11-24) give the NSGo client (`cmd/frostmail-nsgo`,
[ADR-0061](docs/adr/0061-share-the-mail-client-with-nsgo.md)) Frostyard's
look from a kit that FrostMail, Frostnotes and PocketGo share. Phase 0 is
done (2026-11-24): the kit moved from `frostyard/pocketgo` to
`github.com/frostyard/frostui/workspaceui` (`workspaceui/v0.1.0`), and the
three apps build on it. Phase 0.5 is done (2026-11-24): FrostMail's and
Frostnotes' suites run in a real GTK window (`make nsgo-live`) and keep
their pictures. Phase 1 is done (2026-11-24; Brian accepted closing it on
a desktop picture of PocketGo's title row alone, plan 0016, Phase 1): the
kit has the Frostyard themes (`workspaceui/v0.2.0`), and the three clients
draw them, in Inter, with a saved choice of appearance. Phase 2 is done
(2026-11-24): the kit holds the accepted parts, the control map and the
rules for an app (frostui's `docs/specs/workspaceui.md`), with a gallery
that draws them (`workspaceui/v0.3.0`). Phase 3, the client's main window,
placed the kit's parts and NSGo's controls by the control map, and each
change carried its changed pictures. 3a, the shell
(the module tabs, the navigation's rows and foot, the icon toolbar:
`cmd/frostmail-nsgo/shell.go`), 3b, the list (summary rows, the search
field, the filter, selection by Ctrl and Shift:
`cmd/frostmail-nsgo/list.go`), and 3c, the reader (the header block, the
banners, the page's frame: `cmd/frostmail-nsgo/reader_pane.go`), are
built, and Phase 3 is done (2026-11-24): Brian accepted the main window
from the live suite's pictures, without setting them beside `main.png`
(plan 0016, Phase 3), and `dev/lodge/nsgo-smoke.py` passes. Phase 4, the
client's other surfaces, is in progress, in 5 changes: 4a, one filled
button for a region and confirmations on NSGo's alert dialog, 4b,
Settings on NSGo's settings view (`cmd/frostmail-nsgo/settings_view.go`),
4c, the compose window, and 4d, the other modules, each with its own
rows in the navigation (`cmd/frostmail-nsgo/modules.go`), are built. Of
4e, the narrow layout and Lodge's web build are checked in a browser, and
the style test of rule 2 is on with no exception (`TestNoLiteralLooks`;
the paddings take the kit's spacing, `workspaceui/v0.4.0`), and the
README's pictures are the NSGo suite's. Recipients on NSGo's tag input
are left, which waits on NSGo.

Plan 0017 ([NSGo as the only client](docs/plans/0017-nsgo-as-the-only-client.md))
and [ADR-0063](docs/adr/0063-make-the-nsgo-client-the-only-client.md)
(Accepted, 2026-11-24; superseded for the Linux desktop by ADR-0066 on
2026-12-02, for Lodge by ADR-0068 on 2026-12-03, and for Windows by ADR-0069 on 2026-12-03) make the NSGo client the only client, in 3 steps:
the default on the desktop, MyGo removed on Linux and Windows, then the
React app's place in Lodge. The owner answered the plan's questions the
same day. Of Phase 2, the NSGo client keeps its window, its panes' widths
and how the list is shown (`cmd/frostmail-nsgo/window.go`), and records
`bridge.socket_lost` as the MyGo client did, under the release's version,
and shows the first run's welcome
(`cmd/frostmail-nsgo/welcome.go`), and lays the day and the week out by
time, where a drag moves, resizes and draws an event
(`cmd/frostmail-nsgo/calendar_time.go`). Its package has the released
app's id, and **the Flatpak's launcher starts it**: `FROSTMAIL_UI=mygo`
starts the MyGo client, which the Flatpak holds for 1 release: `v0.10.0`
(2026-11-26). Phase 2 is done on Brian's report that the clean-install
gate on `v0.10.0-rc.1` passed (plan 0017, Phase 2, The gate, which names
what the report does not). Phase 3, MyGo's removal, is built and not
released: `cmd/frostmail` and the MyGo-only packages are gone, the
packages the NSGo client shares are split so that neither `go.mod` names
MyGo or frostui's root module, the Flatpak holds no MyGo client
(`FROSTMAIL_UI=mygo` is ignored, with a line on the launcher's error
output; since plan 0020's Phase 4 its app is the Wails client), and Windows' installer was the NSGo client's
until plan 0022's Phase 4 (below), which CI's Windows job built and installed until
2026-12-01. Brian decided that day to stop the trial installer builds
until plan 0018 is built, so CI now builds the client and maild on
Windows and opens the client's window instead, and no CI job builds or
uploads an installer. Its installer was checked on the Windows VM over a
Tauri and a MyGo install (2026-11-26); the release is still to do (plan
0017, Phase 3). Phase 3.5,
**the NSGo web build in Lodge,** was built on 2026-11-26 and is gone
since plan 0021's Phase 3 (2026-12-03, below): Lodge's mail app is the
React UI again, and the client has no `js/wasm` build and no loader.

Plan 0020 ([the Wails client](docs/plans/0020-the-wails-client.md)) and
[ADR-0066](docs/adr/0066-draw-the-desktop-app-in-a-wails-window.md)
(Accepted, Brian, 2026-12-02; it supersedes ADR-0063 for the Linux desktop,
ADR-0068 supersedes it for Lodge, and ADR-0069 supersedes ADR-0063 for Windows) bring the desktop app to Wails
v3: the React UI of the first desktop app, restored from the history,
with a Go shell in place of Tauri's Rust (`cmd/frostmail-wails`). Phase
1, the client on Linux, is built and merged (#473, 2026-12-02): it shows
fixture mail in a GTK 4 window under Xvfb, and its live tests pass (plan
0020, Phase 1, which names what was not observed). Phase 2, on the
owner's desktop, is closed (2026-12-02): Brian accepted closing it on his
word, without its "Done when" evidence, after he ran the client on a
maild behind lodge and said his desktop testing succeeded and that Quit
saved an open draft (plan 0020, Phase 2, Closed on the owner's word,
which names each missing piece). Phase 3, what the NSGo client has that
this one lacks, is done (2026-12-02): its comparison is in the plan, 12
of its 15 rows are built, and Brian left rows 6, 7 and 13 out for good
(the appearance choice, verify an account, mailboxes in the palette;
plan 0020, Phase 3, Left out on the owner's word). Phase 4, the Flatpak,
is closed (2026-12-03): the Flatpak's build holds the Wails client as the app,
with the NSGo client behind `FROSTMAIL_UI=nsgo` for 1 release
([ADR-0067](docs/adr/0067-the-flatpak-takes-the-ui-as-built-files.md),
Accepted, Brian, 2026-12-03; #482). `v0.13.0` (2026-12-03) is the first
release whose Flatpak holds it, promoted from `v0.13.0-rc.1`. The NSGo
client's removal from the Flatpak, which ADR-0067 sets for the release
after it, is built and not released: the manifest builds the Wails client
alone, and the launcher ignores `FROSTMAIL_UI=nsgo` with a line on its
error output. Brian
reported that the clean-install gate passed in a fresh VM, and accepted
closing the phase on his word, without its "Done when" evidence: no
record holds what the gate observed (plan 0020, Phase 4, Closed on the
owner's word, which names each missing piece).
Windows' installer held the NSGo client until plan 0022's Phase 4, and
Lodge's build until plan 0021's Phase 3.

Plan 0021 ([the React UI in Lodge](docs/plans/0021-the-react-ui-in-lodge.md))
and [ADR-0068](docs/adr/0068-serve-the-react-ui-as-lodges-mail-app.md)
(Accepted, Brian, 2026-12-03; it supersedes ADR-0063's step 3) make the
Wails client's React UI Lodge's mail app again, in place of the NSGo web
build. Phase
1 is done (2026-12-03): `make lodge-ui-app` stages the UI built in its
Lodge mode, and `dev/lodge/ui-smoke.py` (`make lodge-ui-smoke
LODGE_TOOLS=DIR`, by hand, on the host) passed 2 times on it in a
disposable Lodge in headless Firefox, with its 4 failure cases (plan
0021, Phase 1, The record, which names what the runs do not show). It
found that maild still counts mail attended while another Lodge app is
in front. Phase 2, the comparison, is done (2026-12-03): Brian chose the
rows built before the switch, "Row A only", a due reminder's
notification while another Lodge app is in front (plan 0021, Phase 2,
The owner's choice). Row M, found in review after his choice, he left as
it is ("1 is fine", 2026-12-03): a tab hidden for more than about 90 s
loses its socket, so a reminder due after that is not notified until the
tab returns, where the NSGo build's is.
Phase 3 is built and not released (2026-12-03):
row A (`frontend/src/app/announce.ts`, `pageHidden`; plan 0021, Phase 3,
Row A's record, which names what no browser showed), and the switch:
`make web-build` builds the React UI in its Lodge mode, the `.deb` holds
it, `make deb-check` refuses the NSGo build's files, and the loader, the
NSGo client's `js/wasm` files, `dev/lodge/nsgo-smoke.py` and `make
ui-check` are gone. `dev/lodge/ui-smoke.py --deb` passed 2 times on a
snapshot `.deb` (plan 0021, Phase 3, The switch's record, which names
what no person and no release have shown). CI's job "App UI (make ui-check)"
keeps its name, a required check, and runs the React UI's checks and
`make lodge-ui-app`. The switch is merged (#493, 2026-12-03). Phase 4,
on the owner's Lodge, is closed (2026-12-03): main's snapshot `.deb`
(`39ef19dc`) is installed there (plan 0021, Phase 4, The install's
record), and Brian read and sent a message with it on a desktop and a
phone and accepted closing the phase on his word, without some of its
"Done when" evidence (plan 0021, Phase 4, Closed on the owner's word,
which names each missing piece). The bug he found, a new message always
from the first account, is #495, not fixed in the phase: its fix (#496)
is merged and on his Lodge (`e99c3f53`, 2026-12-03; plan 0021, Phase 4,
The fix on the owner's Lodge), and he has not said that he tried it.
The plan's "Beside the suite kit"
holds what it keeps to for frostui's kit of the Wails apps.

Plan 0022 ([the Wails client on Windows](docs/plans/0022-the-wails-client-on-windows.md))
and [ADR-0069](docs/adr/0069-make-the-wails-client-the-windows-desktop-app.md)
(Accepted, Brian, 2026-12-03; it supersedes ADR-0063 for Windows) make
the Wails client the Windows desktop app, in place of the NSGo client,
which stays Windows' app in the repository until the plan's Phase 6
removes it. Phase 1 is done (2026-12-03; plan 0022, Phase 1, Done), and
Phase 2 is done (below): its first step, an observer of what a web view
starts, found that a web view connects to a link's host on the press and
on a hint of the page's, on both engines, and
[ADR-0071](docs/adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md)
(Accepted, Brian, 2026-12-03) gives every web view of the Wails client a proxy
that sends nothing on, the shell's sink (`cmd/frostmail-wails/sink.go`;
plan 0022, Phase 2, The first step). The reader's proof in 2 forms, the
link test's additions and the 4 checks are built and run on Linux and on
the Windows VM (plan 0022, Phase 2, The reader's proof, which names
what no run shows); they are merged (#503), and CI's Windows job ran
them on main (plan 0022, Phase 2, On main). Phase 2 is done
(2026-12-03): Brian accepted its 2 differences from "Done when" (plan
0022, Phase 2, Done, which names each). Wails v3.0.0 has no public place
for the page's policy on WebView2, so the shell reads a window's web
view out of Wails' window by reflection and sets the policy with
WebView2's own COM calls, from Go with no cgo
(`cmd/frostmail-wails/native_windows.go`;
[ADR-0070](docs/adr/0070-read-the-web-view-out-of-wails-window-on-windows.md),
Accepted, Brian, 2026-12-03). The policy has a part Linux does
not have: every request of a web view that is not the app's own is
answered in the app, since WebView2 sends a refused navigation's
request. The live tests pass in a real WebView2 window on the Windows
VM, and each property's failure case fails (2026-12-03; plan 0022,
Phase 1, The record, which names what the runs do not show). CI's job
"Windows app (native window)" runs them in a WebView2 window on its
runner, on main too (plan 0022, Phase 1, On CI). Phase 3's first step, its table, is written from readings and a run on
the Windows VM (plan 0022, Phase 3, The first step), and Brian chose
the rows to build ("Yes, as proposed", 2026-12-03; plan 0022, Phase 3,
The owner's choice). Phase 3 is done (2026-12-03; plan 0022, Phase 3,
On main, and done): the 13 chosen rows are built, each with a test, a
run on the VM or both (plan 0022, Phase 3, The built rows, which names
what no run shows): the production tag, the web
view's data folder, the app's own rule for its last window, a test's
own name to Windows, a first size that fits the screen, Windows'
accent, the count on the taskbar, Windows' caption buttons in every
window, AltGr, the system menu on a title bar, a text field's menu, and
print by Windows' dialog. Rows 3a, 11 and 19 are still Brian's to
choose. Phase 4, the installer, is closed (2026-12-03; #513):
Frostmail's own NSIS script (`packaging/windows/frostmail.nsi`) installs
the Wails client, `tools/nsgoinstaller` is gone, and a check build ran on
the Windows VM, where the first 4 lines of "Done when" are shown and the
3 installs-over ran on stand-ins (plan 0022, Phase 4, The installer's
record, which names what no run shows). Brian accepted closing the phase
on his word, without installs over real earlier installs (plan 0022,
Phase 4, On main, and closed on the owner's word, which names each
missing piece). Phase 5, on the owner's Windows desktop, is closed
(2026-12-04): Brian chose the VM's install, ran a named build of the
installer under the real names there himself, and said that it worked
and that the 8 things of "Done when" were confirmed (plan 0022, Phase 5,
The owner's install, and his words). He accepted closing the phase on
his word, without some of its "Done when" evidence: his words do not say
that he read and sent mail, and a reading of the VM does not show the
sign-out (plan 0022, Phase 5, On main, and closed on the owner's word,
which names each missing piece). Phase 6, the NSGo client's removal, is
next.
Windows' code goes in `*_windows.go` files that export
nothing: the suite kit's planner agreed (2026-12-03) that Frostmail
goes first on Windows and that the kit's Phase 6 takes this code (plan
0022, The planner's answers).

## Two kinds of agent work

- **Planning and core work** (architecture, contracts, the sync engine,
  security-sensitive code, reviews): follow this file and the docs.
- **Task cards** (`docs/tasks/`, run by `make task T=NNNN` with a local
  executor model): follow [docs/tasks/EXECUTOR.md](docs/tasks/EXECUTOR.md)
  and the card. The card's `touch` list is the only set of files you may
  change. [docs/design/agent-workflow.md](docs/design/agent-workflow.md)
  explains the loop.

## Map

- `cmd/maild`: the daemon. `cmd/mailctl`: the CLI (clix/cobra; one
  `newXxxCmd(opts)` per file).
- `api/`: the RPC contract. `zz_generated.go` comes from `schema/rpc/*.yaml`
  via `tools/rpcgen` (`make gen`), and so does the Wails client's
  TypeScript client (`cmd/frostmail-wails/frontend/src/rpc/gen/api.ts`);
  `api.go`, `client.go` and `conn.go` name
  the runtime, which lodge's kit provides (`github.com/frostyard/lodge/kit/jsonrpc`).
  Never edit generated files.
- `internal/store`: SQLite (modernc, pure Go): migrations, the single-writer
  `Tx`, the durable `changes` log, queries.
- `internal/events`: fans committed events out to subscribers and replays
  the log. `internal/activity`: what maild does in the background, as
  typed entries with no text ([ADR-0055](docs/adr/0055-maild-streams-its-activity-as-typed-entries.md)):
  the only package that makes an `api.ActivityEntry`; `Classify` reads an
  error's type, never its text; clients write lines with `Line`. `internal/rpcserver`: the socket server, on the kit's
  JSON-RPC server, with its private socket (the kit's on Linux, a named pipe
  on Windows). `internal/engine`: the API
  domains over the store. `internal/rpctest`: a real server for tests.
- `internal/lodge`: maild as lodge's `mail` app (`maild --lodge`, on
  lodge/kit): the app socket and its content route
  ([specs/lodge-app.md](docs/specs/lodge-app.md)). `internal/mcpserver`:
  the MCP tools behind it, which the token's scope selects; it is the only
  package that imports the MCP SDK. `packaging/lodge`: the manifest, units and `stage.sh`
  (`make lodge-package`, which stages under `usr/` only:
  core [ADR-0058](https://github.com/frostyard/core/blob/main/docs/adr/0058-ship-suite-desktop-apps-as-flatpaks-and-services-as-sysexts.md)); `dev/lodge/run.sh` runs maild behind lodge's
  development build; `tools/lodgeprobe` checks a lodge socket.
- `internal/imapx`: the only production package that imports go-imap
  (`third_party/` and the probe `tools/msprobe` aside;
  `internal/workflowcheck` holds the rule).
  `third_party/go-imap` is a patched fork (Gmail X-GM-EXT-1); see its
  `FROSTMAIL-PATCHES.md` and [ADR-0004](docs/adr/0004-go-imap-fork.md).
- `internal/mimex`: message parsing and normalization helpers.
- Problem records ([ADR-0049](docs/adr/0049-record-problems-in-the-local-journal.md)):
  `internal/problemrec` makes the recorders of maild and mailctl (std's
  `problems`; the version rule); `cmd/maild` records `store.migrate_failed`,
  `secrets.unseal_failed` and crashes (`CrashOutput`), `internal/mailsync`
  `sync.apply_failed` (`apply.go`), `internal/render` `mime.parse_failed`;
  `cmd/frostmail-nsgo` is the app's (`bridge.socket_lost`). Tests read
  records from a test socket (`internal/problemstest`).
- `internal/compose`: outgoing mail (reply rules, the message builder).
  `internal/smtpx`: the only package that imports go-smtp.
- `cmd/frostmail-nsgo`: the desktop app, the NSGo client, a module of its
  own (`cmd/frostmail-nsgo/go.mod`) on NSGo and the shared kit
  (`workspaceui`), for Windows and a Linux build from the checkout. It
  has no web build since plan 0021's Phase 3.
  `internal/desktop/` holds its logic with no UI, which imports neither
  NSGo nor frostui: `conn` (the maild connection, local or through lodge),
  `live` (the state kept current from maild), `mail` (the models, the
  reader's page and its CSP, thumbnails), `compose`, `organize` and
  `settings` (their logic), `announce` (the notifications' IDs, what a
  click opens, and which due reminders a hidden page announces),
  `opener` (what a link or an attachment may open), `trayhost` (whether a panel hosts the tray), `icons` (the tray
  icon) and `launcher`, which shows the All Inboxes count on the launcher
  icon on Linux (Unity's LauncherEntry signal; no Flatpak permission).
- `cmd/frostmail-wails`: the Wails client (ADR-0066), a module of
  its own (`cmd/frostmail-wails/go.mod`) on Wails v3, with cgo, GTK 4 and
  WebKitGTK 6.0. The Go shell: `bridge.go` (the `maild` stream, a line
  bridge per window that parses nothing), `shell.go` (`Shell`, the only
  methods a page may call), `windows.go` (the windows and their roles),
  `assets.go` (the app's CSP and the parts cache under `/mailpart/`),
  `parts.go` (an attachment's save, by GTK's dialog, and its thumbnail),
  `host.go` (the tray, the launcher's count, notifications, the change of
  maild), `chrome.go` and `native_linux.go` (the navigation policy,
  spelling, the client-side frame, GTK menus: the app's only cgo; the
  live tests have `live_native_linux.go`),
  `native_windows.go` (the page's policy on WebView2, with no cgo:
  the web view read out of Wails' window, ADR-0070; and by the same
  read a text field's menu and Windows' print dialog), `desktop_windows.go`
  (Windows' own: the app's options there, the accent, the count on the
  taskbar, a window's first and least size, the system menu on a title
  bar; `badge.go` draws the count), and `sink.go` (the
  proxy every web view is given, which sends nothing on, ADR-0071).
  `frontend/` is its React UI (Vite, Tailwind, `@frostyard/lodge-ui`):
  `src/shell/` is the only place that touches Wails' runtime,
  `src/rpc/gen/api.ts` comes from `make gen`, and `dist/` is the build the
  Go program embeds (only `dist/.gitkeep` is committed). It uses
  `internal/desktop/`'s packages, and adds `conn.DialLines`
  ([design/desktop.md](docs/design/desktop.md#the-wails-client)).
- Lodge's mail app, the web build: the Wails client's React UI built in
  its Lodge mode (ADR-0068). `make web-build` builds it with `vite build
  --mode lodge --base /app/mail/` into `build/web`, which `make deb`
  installs and `make deb-check` checks, refusing the NSGo build's files
  ([docs/design/app.md](docs/design/app.md)). Its Lodge code is
  `frontend/src/lodge` (the shell connection, routes, windows as routes),
  `rpc/transport/lodge.ts` and the reader's `ContentFrame.tsx`. It runs
  in lodge's development build, and `dev/lodge/ui-smoke.py` drives it in
  headless Firefox, with `--deb` on what a `.deb` installs. maild has no
  other gateway for it. `internal/workflowcheck`'s `webbuild_test.go`
  holds that no workflow and no make target calls the NSGo web build.
- `app/`: only `app/notify`, the Windows toast notifier (Rust). The
  loader of the NSGo web build was here until plan 0021's Phase 3.
- `packaging/flatpak`: the app's Flatpak manifest, its metainfo and desktop
  entry, and the offline `go-sources.json` (`make flatpak-sources`;
  [ADR-0045](docs/adr/0045-the-desktop-app-builds-as-a-flatpak-in-ci.md)).
  The Flatpak holds the app, maild and mailctl (`/app/bin`, built from
  `go-sources.json`), the launcher `frostmail.sh`, the Background helper and
  a smoke test ([ADR-0046](docs/adr/0046-the-desktop-flatpak-carries-its-own-maild.md)).
  The app is the Wails client (`/app/libexec/frostmail-wails`,
  `scripts/build-wails-native.sh`), the only client it builds: `v0.13.0`
  held the NSGo client too, behind `FROSTMAIL_UI=nsgo`, which the launcher
  now ignores as it ignores `mygo`. The Flatpak's build has no network, so the
  workflow's `ui` job builds the client's UI first (`make wails-ui`) and
  the `flatpak` job puts it at `cmd/frostmail-wails/frontend/dist`
  ([ADR-0067](docs/adr/0067-the-flatpak-takes-the-ui-as-built-files.md));
  a local build of the manifest runs `make wails-ui` first.
  CI builds it in `.github/workflows/flatpak.yml`; on a `v*` tag,
  `stamp-version.sh` first stamps the version (without `-rc.N`) into the
  manifest, for maild's, mailctl's and the clients' builds, and the
  metainfo, which keep `flatpak` and 0.0.0 in git. `install.sh`
  is the wrapper for the development bundle, with a host maild.
- `packaging/windows`: the Windows installer, Frostmail's own NSIS
  script, whose app is the Wails client (plan 0022, Phase 4;
  [design/desktop.md](docs/design/desktop.md#windows)). `frostmail.nsi`
  is its frame (the 5 files, the entry, the shortcuts, the refusal with
  no WebView2 runtime), `installer.nsh` Frostmail's steps (the refused
  folder, the registrations, what earlier installers left, the question
  about the mail on uninstall), and `installer-check.nsh` a check's
  names. `scripts/windows-installer.sh` builds it (`make
  windows-installer`, by hand, in the nsl machine, with `make
  windows-notifier`'s notifier), and `scripts/windows-installer-check.ps1`
  runs a check's steps on a Windows desktop. `frostmail.rc` is the
  source of the program's icon, compiled into
  `cmd/frostmail-wails/frostmail_windows_amd64.syso` (`make wails-syso`,
  committed). Since Brian's decision of 2026-12-01 no CI job builds or
  uploads an installer.
  `packaging/icons`: the app's icons.
- `dev/`: the nsl machine (`dev/nsl/provision.sh`) and the incus test mail
  server (`dev/incus/mailtest.sh`).
- `tools/rpcgen`, `tools/taskrun`: the contract generator and the task-card
  runner. `tools/testshard`: deals the packages into the shards of CI's race
  gate; `weights.txt` holds the measured seconds that balance them.
- `internal/workflowcheck`: tests of the repository's own files, not of
  product code: the workflows follow frostyard/core ADR-0021, and the
  baseline files (below) are complete, and only `internal/imapx` imports go-imap.

## Gates

- `make check` formats, then runs `make verify`: tidy, `gen-check`, vet,
  gofmt, the pinned golangci-lint (`mise install`), unit tests, and the fork's
  tests. Run it before claiming any Go change is complete.
- `make engine-it` runs integration tests against the Dovecot container
  (resetting it first). `make ci` is
  verify plus the race gate (`make race`) and the app checks, the Wails
  client's among them.
- `make race` is the race gate: `go test -race ./...`. CI runs it as 4 shards on
  runners of their own (`RACE_SHARD=I/4`, split by `tools/testshard`, which puts
  every package of `go list ./...` in exactly 1 shard), with `-count=1`. The
  required check "Race detector" passes only when every shard passed
  (`internal/workflowcheck` holds this).
- `make flatpak-sources` regenerates the Flatpak's `go-sources.json`. Run it
  after any change to the root's `go.mod` or `go.sum` or the Wails
  client's (`cmd/frostmail-wails`); the NSGo client's module is not in the
  file since the Flatpak dropped that client. CI's job
  "Flatpak sources (make flatpak-sources)" fails on a stale file.
- The Wails client's gates run where GTK 4 and WebKitGTK 6.0 are (the nsl
  machine, CI's job "Wails client (UI checks, live window)"), not on the
  host: `make wails-ui-check` (Biome, types, Vitest), `make wails-test`
  (the shell's vet and tests) and `make wails-live` (the same with the
  live tests, in a real GTK 4 window under Xvfb; it builds the UI first).
  `make ci` runs them too, with `make wails-build-windows`, which vets
  and builds the client for Windows. Its live tests on Windows run in a
  real WebView2 window (`scripts\wails-live.ps1`): CI's job "Windows app
  (native window)" runs them on its runner, and a Windows desktop runs
  them by hand. A change of `native_windows.go`, and a bump of Wails,
  merges only with that job green (ADR-0070).
  Every build of the client that a person runs, and the live tests,
  take Wails' `production` tag: without it Wails runs in its debug mode,
  with the engine's developer tools in every web view
  (`TestNoDeveloperTools`; `internal/workflowcheck` holds the tag on the
  build commands).
  A change under `cmd/frostmail-wails` runs all 3; a change of the page's
  calls of the shell changes `frontend/src/shell/core.ts` and `Shell`
  together (`TestShellMethods`).
- `make web-build` (nsl) builds Lodge's mail app, the Wails client's UI in
  its Lodge mode, into `build/web`; `make lodge-ui-app` stages it as
  Lodge's app directory (`build/lodge-ui/apps/mail`), which CI's job
  "App UI (make ui-check)" builds; `make lodge-ui-smoke LODGE_TOOLS=DIR` drives it in a disposable
  Lodge in headless Firefox (`dev/lodge/ui-smoke.py`, plan 0021), and
  with `DEB=FILE` drives what a `.deb` installs. The browser test runs
  by hand, on the host: no CI job has Lodge's test tools. A change of the
  UI's Lodge code (`frontend/src/lodge`, `rpc/transport/lodge.ts`, the
  reader's `ContentFrame.tsx`) runs both.
- `make nsgo-test` runs the NSGo client's workflows headless on fixture mail
  (`cmd/frostmail-nsgo`, `-tags integration`); `make nsgo-live` runs the same
  suite in a real GTK 4 window under Xvfb. A change of the client's look runs
  `make nsgo-pictures` and commits the changed PNGs of
  `cmd/frostmail-nsgo/comparison/linux`
  ([design/testing.md](docs/design/testing.md#the-nsgo-clients-live-suite)).
- `make vulncheck` runs govulncheck (pinned in the Makefile; needs the
  network). It is not part of `check`, `verify` or `ci`; the CI job
  "Vulnerabilities (make vulncheck)" runs it. Keep it at 0 reachable findings.
- Fix a lint finding rather than loosening `.golangci.yml`.

## Releases and dependencies

- Tags look like `v1.2.3` (`.svu.yml`: prefix `v`, `v0: true`). The next version is
  `svu next`, from Conventional Commits; on v0 a breaking change gives a minor. It names
  the candidate `vX.Y.Z-rc.N`; the release takes the candidate's version.
- A pushed `v*` tag runs `.github/workflows/release.yml`: it checks the tag is
  `vX.Y.Z` on the commit of a `vX.Y.Z-rc.N` tag, builds the web UI and
  `frostyard-maild_X.Y.Z_amd64.deb` (`make deb`, nfpm) from that commit,
  attests it, and makes the GitHub release with `gh release create` (generated notes).
- The Flatpak releases by promotion (plan 0013, Phase 10). A `vX.Y.Z-rc.N` tag
  publishes and attests a candidate (`flatpak.yml`); a `vX.Y.Z` tag publishes no
  image, and `release.yml` ignores candidates. After the gate and `make bump`,
  Brian runs `.github/workflows/promote.yml` by hand: it copies the attested
  candidate's digest to `vX.Y.Z` and `latest`, and builds nothing.
- The `.deb` and the Flatpak of `vX.Y.Z` hold the same code (ADR-0048): the git tag
  `vX.Y.Z` is the candidate's commit, and `release.yml` and Promote refuse it on any other.
- Who tags and releases: Brian tags and releases. Besides him, only the
  chief-of-staff agent may tag, push a tag or release, and only on Brian's
  explicit request for that specific tag or release. No other agent role may
  tag, push a tag or release. Brian alone runs Promote; the machine account's
  token is not permitted to dispatch it.
  `make bump CANDIDATE=vX.Y.Z-rc.N` runs `make verify` on the candidate's commit, tags
  that commit `vX.Y.Z` and pushes the tag; Brian runs it, or the chief-of-staff
  agent on such an explicit request.
- A plan or ADR that adds to what a release publishes says how the release finds
  the candidate that passed the gate (`make bump`'s annotated tag names it:
  `Version vX.Y.Z (candidate vX.Y.Z-rc.N)`), and how the release checks,
  before it publishes, that it ships the bytes the gate installed: an
  attestation proves where bytes were built, not that a gate installed them.
  It keeps every pre-release check of an Accepted ADR
  (ADR-0038's reader checks on WebView2 for a Windows artifact), or an ADR
  supersedes that check.
- Internal Go modules (`go.mod`): `github.com/frostyard/clix` v0.5.0,
  `github.com/frostyard/lodge/kit` v0.6.0, `github.com/frostyard/std` v0.5.0 (direct:
  `problems`; clix needs it too). Neither `go.mod` requires MyGo
  (`github.com/egoist/mygo`) or frostui's root module
  (`github.com/frostyard/frostui`) since plan 0017's Phase 3.
- The NSGo client's own module (`cmd/frostmail-nsgo/go.mod`) also requires
  `github.com/frostyard/frostui/workspaceui` v0.6.0, the kit it shared with
  Frostnotes and PocketGo before Frostnotes dropped its desktop window
  and PocketGo was retired (plan 0017), and `github.com/nsgo-dev/nsgo`
  v0.4.0, which frostyard does not own. The kit is a module of its own in
  frostui (tags `workspaceui/vX.Y.Z`; frostui's `docs/design/workspaceui.md`).
- The Wails client's own module (`cmd/frostmail-wails/go.mod`) requires
  `github.com/wailsapp/wails/v3` v3.0.0, which frostyard does not own, and
  needs cgo with GTK 4 and WebKitGTK 6.0. Its UI
  (`cmd/frostmail-wails/frontend/package.json`) takes `@wailsio/runtime`
  3.0.0, `@frostyard/lodge-client` `client/v0.3.2` and
  `@frostyard/lodge-ui` `ui/v0.7.0`.
- `app/` has no npm package since plan 0021's Phase 3: the loader that
  took `@frostyard/lodge-client` is gone, and the UI's `package.json`
  above is the only one.
- The generated `packaging/flatpak/go-sources.json` (`make flatpak-sources`) mirrors
  the Go versions above; it changes with every bump. Run `make flatpak-sources`
  after a change to `go.mod` or `go.sum`. A dependency bump also updates every
  current-state version in `AGENTS.md`, ADRs and plans; dated historical text
  stays unchanged when it still describes the recorded fact.
  `mise.toml`, the other `packaging/` files, the workflows and `scripts/` pin no
  frostyard or bketelsen module.
- Users: lodge hosts maild as its `mail` app, and Porter calls `/mcp/mail`. Other users:
  not stated.

## Conventions

- Go: `ctx` first; errors are lowercase, wrapped with `%w`; `slog` for logs;
  `encoding/json/v2`; no mutable package state; modern idioms (`t.Context()`,
  `wg.Go`, `omitzero`). Tests use temp dirs, `rpctest`, `imapxtest`; no
  sleeps for synchronization.
- A test stops what it starts: a `live.Mail` it connects gets
  `t.Cleanup(m.Disconnect)` (its Follow Up ticker runs on
  `context.Background()`, so closing the client does not end it), and a
  call it holds is released in a cleanup too, so a failure leaves nothing
  blocked.
- Every write goes through `store.DB.Tx`; emit durable events with `Tx.Emit`
  in the same transaction as the change.
- An update of optional fields reads the row inside the `store.DB.Tx` that
  writes it (`IdentityUpdate`, `SnippetUpdate`): a read before the
  transaction can undo a concurrent change.
- API changes: edit `schema/rpc/*.yaml`, run `make gen`, implement. Changes
  within protocol 1 are additive only. Quote doc strings inside inline YAML
  `{...}` mappings.
- The app never fetches remote content. In the desktop app, message HTML is
  shown only in a web view with JavaScript off, in a page under a CSP that
  allows no script and no fetch (`internal/desktop/mail`, `page.go`;
  [ADR-0005](docs/adr/0005-html-mail-rendering.md),
  [ADR-0063](docs/adr/0063-make-the-nsgo-client-the-only-client.md)).
  Its links open in the system browser, after `internal/desktop/opener`'s
  check, and never make a window. A web view of the Wails client has no
  route to the network: its proxy for every address is the shell's sink,
  and no change takes a web view off it or adds a host it leaves out
  (ADR-0071).
  In lodge's web build, the reader frame loads the page from lodge's content
  origin instead, under its sandbox policy, which allows no script and no
  same-origin access ([specs/lodge-app.md](docs/specs/lodge-app.md)).
- SQLite databases never live on `/mnt/host` (WAL needs shared memory).
- Downloads in scripts are version-pinned and checksum-verified
  (frostyard/core ADR-0023).

## Repository baseline

The repository follows core's baseline (frostyard/core ADR-0071, its spec
`docs/specs/repository-baseline.md`, rows B1 to B16; [org-adrs.md](docs/org-adrs.md)).
`internal/workflowcheck` fails `make verify` when one of these files breaks:

- The instruction symlinks above (B1). Edit `AGENTS.md`, never a link.
- `.memory/corrections/` (B2, core ADR-0081): 1 file for each correction
  record, named `<date>-<slug>.json` (from a PR: `<date>-pr-<N>-<words>.json`),
  with exactly `date`, `scope`, `correction`, `evidence` and `promoted_to`, in
  canonical form (`JSON.stringify(record, null, 2)` and a newline; core's
  `scripts/new-correction.mjs` writes it). The old single corrections file
  must not come back (the test fails while it exists); its lines are the
  `legacy-` records. A record is permanent: never remove or rename a file,
  and change only an empty `promoted_to` (no test checks this). A fix of a
  blocking review point adds its guard and 1 record file.
- `.github/risk-paths.json` (B6, core ADR-0068): schema version 2
  (core ADR-0078): each glob has a level, `L1` to `L4`, and the default is
  `L3`. The caller `.github/workflows/risk-paths.yml` runs core's
  `pr-triage.yml` (ADR-0077, ADR-0078). It adds `level:L1` to `level:L4`, and
  `risk:high` at L1 and L2. It removes `ready-for-human` when the head moves
  after the label, or when CI is not green at the label. The PR body names
  each matched path and why the change is safe. A new release workflow,
  install script, privileged helper, secrets store or sign-in path joins the
  list in the PR that adds it, at a level by the grading rule: `L1` for the
  risk categories, `L2` for governance. A glob that matches no file fails.
- `.github/dependabot.yml` (B13, core ADR-0089): exactly 1 entry for each
  ecosystem. Each schedule has only `interval: monthly`. The entries are
  `github-actions` at `/`, `gomod` with `/`, `/cmd/frostmail-nsgo` and
  `/cmd/frostmail-wails` in its `directories`, `npm` with
  `/cmd/frostmail-wails/frontend`, and `cargo` at `/app/notify`.
  A new manifest joins its ecosystem's entry. A new ecosystem gets an
  entry. Each entry has 1 group with `patterns: ["*"]`, no `group-by`
  and no `applies-to`.
  Groups take only minor and patch updates; a major comes as its own PR.
  Each cargo git crate of frostyard or bketelsen has an `ignore` entry
  (Dependabot cannot resolve it; internal bumps go by hand). A gomod PR
  fails the Flatpak sources check until the owner runs
  `make flatpak-sources` on its branch and pushes the result during triage.

`.github/pull_request_template.md` (B7) holds the risk tier. Vulnerabilities
are reported privately ([SECURITY.md](SECURITY.md), B14). No `CODEOWNERS`
file (B15), and no other agent framework's tree (B16): the task-card loop
(`docs/tasks/`, ADR-0008, ADR-0021) is this repository's own.

## Repository boundary

Never commit `build/`, `node_modules`, the UI's `dist`, Rust targets,
credentials or real mail. Test credentials exist only for the
`frostmail-mailtest` container, which never delivers outside
`mailtest.test`. Use conventional commit subjects.

## Documentation

Docs follow core's four-category shape (frostyard/core ADR-0025): `adr/`
for why, `design/` for how, `specs/` for exact contracts, `plans/` for order.
Start new docs from the category's `TEMPLATE.md` and index them in
`docs/README.md`. Record repo-local decisions as ADRs before changing the
design they shape. Frostmail is pre-release: rewrite designs, specs and code
in place when decisions change.

A plan's "Done when" names, for each check, what the check observes, and
proves a failure case with an input that reaches the guarded code
unchanged and fails on an assertion of the guarded behavior; a success
case stays a success control. A test whose observation method is not
known yet gets its properties in the plan, and its design in the phase's
first step.

A check's record (a plan's gate or VM check) states what its evidence
shows: the observed times, counts and texts. Never state a limit, a cause
or a pass that the samples do not establish.

A confirmation that a step happened does not close a phase whose "Done
when" asks for more evidence: record the step as done and keep the phase
open. The record that closes an item without its "Done when" evidence
(the plan's phase and status) names each missing piece and who accepted
closing without it. Every other line that marks the item done (a
roadmap row, a status line) names who accepted it and points to that
record. A change that takes a deployment's details (a host, a unit's
state) out of such a record keeps the record itself: each missing piece
and who accepted closing without it.
