# Plan 0015: The desktop app in MyGo

Port Frostmail's desktop app from Tauri and React to a native Go app drawn
with MyGo and frostui ([ADR-0054](../adr/0054-draw-the-desktop-app-natively-with-mygo-and-frostui.md)),
on Linux and Windows. The React app stays as lodge's web app
([plan 0011](0011-m8-mail-in-lodge.md)). The orchestrating session's brief
of 2026-11-10 sets the rules: two UIs, thin clients, the suite's look, and
no ChairLift pattern where it does not fit.

- **One PR, a draft until parity.** The native app is built beside the
  Tauri shell on one branch, phase by phase. The branch is pushed and the
  PR opened as a draft once Phase 2 passes the gates; it stays a draft,
  with its gap list in its body, until the parity gate (Phase 10) passes,
  and only then deletes `app/src-tauri`. A human merges it.
- **frostui is a dependency, built elsewhere.** The orchestrating session
  builds the pieces Frostmail and Frostnotes share in
  `github.com/frostyard/frostui` ([below](#patterns-for-frostui)) and
  names a pseudo-version (a pushed commit) when they land; `go.mod` pins
  it. Commits carry no `go.work` and no `replace`; a local `go.work` on
  the frostui checkout is for experiments only. This repository never
  edits frostui.
- **Order** (the orchestrator's notes of 2026-11-10): first what needs no
  shared piece: Phase 2's maild side, the pure packages `conn`, `live`
  and `commands` of Phase 1, and Phase 0's spikes; the windows follow
  frostui's pseudo-versions.
- **Gates for every phase:** `make check` (with the view tests, which need
  Pango and cairo), a Windows cross-build of `cmd/frostmail`, and
  `make ui-test` for the web build while the React app changes. A phase
  that touches the reader also runs the hostile and link suites on
  WebKitGTK and WebView2.
- **Parity means today's desktop app,** as the inventory below records it:
  what it lacks today (a tray, an unread badge, a `mailto:` handler, `.eml`
  files, dragging attachments out, search tokens) stays out of this plan.
  The unread badge came later, on its own: on Linux, the launcher icon
  shows the All Inboxes count (P-113, [desktop.md](../design/desktop.md#launcher-count)).
  Windows' taskbar overlay is still later.

Status (2026-11-22): ADR-0054 and ADR-0055 are accepted, and the old ADRs'
statuses say which part each replaces: ADR-0002's Tauri bullet, ADR-0009 for
the desktop app, ADR-0005's iframe, ADR-0036's mechanism on the desktop,
ADR-0038's Tauri installer and ADR-0045's Tauri module. Phase 0's decisions
are done.

Status (2026-11-11): the app moved to frostui v0.5.0 and its Frostyard
look ([below](#the-frostyard-look); frostui's plan `frostyard-look.md`,
phase 4).

Status (2026-11-10, later): Phases 3 to 9 are built, each with its own
status below, and Phase 10's removal of Tauri is the branch's last commit.
The parity gate does not pass until the manual passes on real desktops are
done; that is the owner's decision.

Status (2026-11-10): Phase 0 is in review (this plan, ADR-0054 and
[ADR-0055](../adr/0055-maild-streams-its-activity-as-typed-entries.md),
Proposed). Phase 0's Linux and Flatpak spikes are run and recorded; its
Windows spike ran on 2026-11-10. Phase 1's window runs on Linux
against a real maild, on frostui v0.2.0's `PaneShell`. Phase 2's maild side and Phase 3 (sidebar, list, search) are built. The console of maild's activity (Phase 2) was
added on 2026-11-10 at the owner's request, relayed by the orchestrating
session ("it'd be fun to use that console view from chairlift to show
background activity in frostmail").

## The window

```
┌──────────────┬────────────────────┬────────────────────────────────────────────────────┐
│ ◧ ↻          │ Inbox  12 unread ✎ │ ⌫ ▣ ↩ ↩↩ ↪ ⚑▾ ✉ ⇥▾ » ☰ ⌕ Search or run a command ⌃K ▤ ⋮ – □ ✕ │ top bar 52
├──────────────┼────────────────────┼────────────────────────────────────────────────────┤
│ Favorites    │ ⌕ Search Inbox     │ (A) Sender                                   date  │
│  All Inboxes │ All Unread Flagged…│     Subject                                        │
│  Flagged     │ ● Sender     9:41  │ ────────────────────────────────────────────────── │
│ Work         │   Subject       3  │ web view (an untrusted page)                       │
│  Inbox    12 │   preview…         │                                                    │
│ ✉  ▦  👥  ☑  │ …                  │                                                    │
├──────────────┴────────────────────┴────────────────────────────────────────────────────┤
│ Activity  Info ✓ Warn ✓ Error ✓ Debug   ⌕ filter            (Ctrl J; closed by default) │ console
│ 9:41:02  Work   Inbox synced: 3 new, 12 changed (0.4 s)                                  │
│ 9:41:05  Work   sent 1 message (smtp, 1.2 s)                                             │
│ 9:41:30  Home   CardDAV pass: 2 changed                                                  │
├────────────────────────────────────────────────────────────────────────────────────────┤
│ ● Local · Work: Inbox synced 9:41 · Home: offline · Outbox 1    2 selected · 1,204 messages │ status bar 24
└────────────────────────────────────────────────────────────────────────────────────────┘
```

- **Hidden title bar** (`TitleBarHidden`), as ChairLift's: the top bar is
  the drag region, a double click maximizes, and the system's window
  controls sit in `c.TitleBar()`'s room (GTK's on Linux; MyGo's Windows 11
  caption buttons on Windows, which replace lodge-ui's `WindowControls`).
  The bar is 52 high, frostui's `TopBarHeight`.
- **The top bar is Mail.app's unified toolbar**, as today
  ([specs/ui.md](../specs/ui.md#layout)), in three segments that follow
  the panes' widths: the sidebar's (Show Sidebar, Get Mail), the list's
  (the source's title and subtitle, New Message) and the reader's (Delete,
  Archive, Reply, Reply All, Forward, Flag ▾, Mark, Move ▾ and », in the
  code's order; then the To-Do Bar toggle, the palette field, the
  console's button, the main menu and the window controls). Calendar, People and Tasks put their own
  actions in the same segments (New Event, Today, ‹ ›, the title, Day /
  Week / Month; New Contact; New Task, Show Completed).
- **The palette field** ("Search or run a command") is frostui's. Ctrl K
  opens the palette, as in ChairLift; Ctrl+Shift+P, today's key
  ([specs/ui.md](../specs/ui.md#command-palette)), stays as a second key.
  Ctrl+K is free in the main window today; the compose window keeps it
  for Link and opens the palette with Ctrl+Shift+P
  ([rule 1](#rules-shared-with-frostnotes)).
- **The mail search field** moves from the toolbar to the top of the list
  pane, over what it filters (as the narrow layout already places it), and
  the filter row, the sort menu, the scope bar and the coverage line stay
  under it. Ctrl+Alt+F, Ctrl+F with no message shown, and the palette's
  Search focus it.
- **The main menu** (frostui's `Frame.Menu`, ⋮) replaces the Settings
  button: Settings… (Ctrl+,), Server…, Keyboard Shortcuts (frostui's `Info`
  with `ShortcutsBody`), About Frostmail.
- **The status bar** (24 high, `RoleStatus`), new for Frostmail: at its
  start the connection (Local, or lodge's host; "Reconnecting to maild…"
  in the warning tone, with the reason in its tooltip), each account's
  sync (a spinner and its progress, Offline, Read-only, or an error that
  opens Settings › Accounts), with the account's newest activity as its
  text (a click opens the console), and the Outbox when it holds mail (it
  selects the Outbox). At its end the list's counts (selected, messages,
  unread), or the visible range in Calendar. The sidebar keeps its
  per-account spinner and alert icon.
- **The console** is frostui's `Console` and `ConsoleView`, as in
  ChairLift, under the panes in a vertical split: maild's background
  activity ([ADR-0055](../adr/0055-maild-streams-its-activity-as-typed-entries.md)),
  one line per mailbox pass, IDLE wake, fetch, push of flag changes, send,
  Send Later, Remind Me, rule run, CalDAV, CardDAV, Graph or Google Tasks
  pass, token refresh and failure, each with its time, level and source
  (the account's name, or the service). frostui's level toggles and text
  filter apply. It is closed by default and opens with Ctrl J (free
  today; Ctrl+Shift+J is Junk), the top bar's button and the palette's Show Activity. The app
  adds lines of its own about its connection to maild.
- **The module bar** stays at the foot of each sidebar
  ([specs/pim-ui.md](../specs/pim-ui.md#module-bar)); it is Frostmail's
  rail, and frostui's page rail is not used.
- **Toasts** are frostui's (Undo, Undo Send with its seconds, the refused
  changes' notices), **confirmations** are frostui's `Dialogs`, and the
  **sheets** are MyGo `Modal`s with lodge-ui `Sheet`'s look and Escape.
- **Other windows** (compose, event, settings, reminders) have the same
  hidden title bar and a top bar with their own actions, and no status
  bar.

### Rules shared with Frostnotes

The orchestrating session's consistency notes of 2026-11-10; both apps
follow them:

1. **Palette keys.** Ctrl K opens the palette in every main window, except
   inside a text editor (compose here, Frostnotes' editor), where Ctrl K
   is Insert Link. Ctrl+Shift+P opens the palette everywhere, editors
   included, so the compose window gains it.
2. **Status bar order.** The connection item first and always shown (a
   dot with "Local" or lodge's host; the warning tone, with the reason in
   its tooltip, while reconnecting); then sync and background state; then
   the app's items; the current view's counts at the end.
3. **Top bar.** The palette field is the same widget everywhere ("Search
   or run a command" with ⌃K); the main menu (⋮) is the last item before
   the window controls; the sidebar toggle is at the far left. Frostmail
   keeps its segmented, Mail.app-style toolbar between them.
4. **Console.** Frostmail's is the reference; a console in another app
   reuses ADR-0055's typed entries.

### Palette commands

One command table drives the keys, the menus and the palette
([specs/ui.md](../specs/ui.md#keyboard-map); `PALETTE` and `BINDINGS` in
`app/src/lib/keymap.ts` today), so each command has one ID, title, group,
keys and enabled rule, and the palette lists the current module's:

- **Message:** New Message, Reply, Reply All, Forward, Forward as
  Attachment, Redirect…, Archive, Delete, Mark as Spam / Not Spam, Mark as
  Read / Unread, Flag / Unflag, Flag Color ▸, Move to…, Copy to…, Mute /
  Unmute, Remind Me…, Apply Rules, Load Remote Content, Raw Source…, All
  Headers, Save As…, Print…, Find in Message.
- **Go to:** each favorite, mailbox and smart mailbox by name, Follow Up,
  Outbox, Send Later, Mail (All Inboxes), Calendar, People, Tasks.
- **View:** Show Sidebar, To-Do Bar, Conversations, Filter ▸, Sort ▸,
  Today, Day / Week / Month, Previous / Next Period, Show Completed.
- **Organize:** New Smart Mailbox…, New Mailbox…, New Rule…, New Event,
  New Contact, New Task.
- **App:** Get Mail, Search, Show Activity, Settings (each pane),
  Server…, Keyboard Shortcuts, About Frostmail.

## Inventory and mapping

What the desktop app does on 2026-11-10 (`c3ce9989`), and what each piece
becomes. "frostui" means the kit's API as of its extraction (`feat/extract`);
"uikit" means `internal/desktop/uikit` ([below](#patterns-for-frostui)).

### Windows

| Today | Native | Notes |
| --- | --- | --- |
| `main`, 1200 × 780, min 800 × 500, undecorated, shown after its first render | `mygo.NewWindow`, `TitleBarHidden`, `StateKey`; shown without a flash (MyGo's `docs/windows.md`) | the single-instance lock and `--open-message <id>` |
| `compose-<draftId>`, 720 × 560, min 480 × 360; focused if open | a window per draft, kept in a map | in-process, so no init-script globals |
| `event-<id>[-<occurrence>]`, `event-new-<ms>`, 480 × 600 | a window per event | the "Save changes?" prompt becomes a `Dialogs.Ask` |
| `settings`, 760 × 560, one; closes with `main`; works with no maild | one window; panes as a `Sidebar` | the `settings-pane` event becomes a method call |
| `reminders`, 380 × 300, always on top | a window with `AlwaysOnTop` | raised on `calendar.reminders` |
| Tauri events and `BroadcastChannel` between windows (`open-message`, `open-occurrence`, `settings-pane`, PIM restore) | calls inside one process | windows share one connection and the stores |
| `Connecting`, "Reconnecting to maild… (reason)", `LeftMaild` | the status bar's item and an empty state; windows of a left maild close | |

### The main window

| Today | Native | Notes |
| --- | --- | --- |
| Three panes with lodge-ui `Splitter` (220 [160–320], 360 [280–560], reader min 360; arrows move 16) | frostui's `Panes` over `ui.Split` | widths kept with MyGo's window state, not local storage |
| Persisted UI (`frostmail.ui`): sidebar, widths, conversations, sort, ascending, contact photos, To-Do Bar | a small JSON file in the app's config | |
| Sidebar `role=tree`: Favorites (All Inboxes, unified roles, VIPs, Flagged per color, favorites), Smart Mailboxes, accounts' trees with counts and sync state, Follow Up, Outbox, Send Later, the module bar | frostui's `SourceList` over `ui.Outline`, Follow Up and the Outbox as its last sections; Send Later under it | drop targets (move; Alt or Ctrl copies); PR #222's tree roles |
| Filter row (All, Unread, Flagged, Attachments, More ▾), sort menu, scope bar, coverage line | `Segmented`, `MenuButton`, `Banner`-like rows | overflow into More as today |
| Message list: virtual, 84 px rows, multi-select, unread dot, flag, VIP star, muted, paperclip, reminder, thread count, two preview lines, contact photo, hover actions, drag, Not Yet Saved drafts, empty states | uikit `SoftList` (a `ui.List` with `ListState.Selection`) and `SummaryRow`, `Drag` | hover actions hidden from assistive technology (PR #222) |
| Reader: conversation, newest first, 20 then "Show N Earlier", collapsed rows, header, six banners, body, All Headers, attachment chips | native header and banners, a web view per expanded HTML body, native text for text bodies | [hard part 1](#hard-parts) |
| To-Do Bar (280, Mail only): mini month, Upcoming, tasks and flagged mail | `ui.Calendar` (browse), lists | |
| Calendar: Day, Week, Month; mini month and calendars' checkboxes; time grid, all-day strip, now line, month grid, event pane (320); drag in 15-minute steps to move, resize and draw; month and all-day drag; double click to create | drawn by the app with `Box`, `Draw` and pointer drags | [hard part 3](#hard-parts) |
| People: address books, a lettered list with search, the person pane (contact, Recent Mail, Upcoming, Message), inline editor, photo well cropping to a 512 px JPEG | `Outline`, `List` with section headers, `Form`, `image/jpeg` | |
| Tasks: Today, All Tasks, Flagged Mail, lists; New Task field, subtasks, check circles, Show Completed; the task pane | `List`, `DateInput`, `Form` | PR #222's roles (`aria-checked` on the row) |

### Sheets, dialogs, popovers and toasts

| Today | Native |
| --- | --- |
| lodge-ui `Sheet`s: smart mailbox and rule (shared `ConditionEditor`, 22 fields; `ActionEditor`, 7 actions), mailbox (new, rename, move), time (Remind Me, Send Later, Change Time), Redirect, Raw Source, attachment reminder, unsubscribe confirm, repeat, scope (recurring edits), notify invitees | `ui.Modal` with a `Form`; Raw Source with frostui's `CodeDialog` look |
| The command palette (`CommandPalette.tsx`) | frostui `Palette` |
| Native `ask` confirmations (delete draft, mailbox, account, rule, snippet, address, contact; erase deleted, erase junk) | frostui `Dialogs.Ask` with `Destructive` |
| Native open and save dialogs; the Flatpak's save portal (`portal.rs`) | `mygo.Dialog.Open`, `Save` (off the UI thread); the portal in the Flatpak, [Phase 0](#phase-0--decisions-and-spikes-planner-m) checks which GTK's chooser uses |
| Contact popover (Message, Add to Contacts, VIPs, Block, Recent Mail, Upcoming); recipient suggestions | `ui.Popover`; uikit `TokenSuggest` |
| Find bar, compose link bar, compose error banner, scope bar | `ui.FindBar`, a `Popover` with `SetLink`, frostui `Banner` |
| Undo toasts (Sending "…", Undo, seconds left), refused-change notices (8 s) | frostui's `ActionToast` and toasts |

### Menus and keys

| Today | Native |
| --- | --- |
| lodge-ui `Menu`s: the list row's (reply family, Archive, Delete, Spam, Move ▸, Copy ▸, Flag Color ▸, Read, Mute, Remind Me ▸, Apply Rules), mailbox, favorite and smart mailbox rows, the reader's More Actions, the toolbar's Flag ▸ Move ▸ », Filter More, Sort, Send Later ▾, Snippets ▾, Snooze ▾, calendar rows | `ContextMenu` and `MenuButton` from the command table |
| The web view's own menu blocked except in text fields | `Page.OnContextMenu` keeps Copy and Select All only |
| `BINDINGS` (about 60 keys; Meta never bound; text fields pass only Escape, Tab, Ctrl+1–4, Ctrl+, and Ctrl with Alt or Shift) | `c.OnWindowShortcut` and `Element.Shortcut` from the command table, with the same text-field rule |
| Tab and Shift+Tab move between panes | a focus group per pane |
| Calendar keys (Ctrl+Alt+1–3, Ctrl+T, Ctrl+← →, arrows), compose keys (Ctrl+Enter, Ctrl+Shift+A, Ctrl+Shift+B, Ctrl+Backspace, Ctrl+W, Ctrl+K), recipient keys (`,` `;` Enter Tab, Backspace) | the same; `richtext`'s own keys checked against compose's |

### Compose

| Today | Native | Notes |
| --- | --- | --- |
| TipTap: paragraphs, bold, italic, underline, strike, bulleted and numbered lists, quote, links (`http`, `https`, `mailto`, autolink), images from `mailpart:` and `data:` only; no headings, code or rules | `richtext.Editor` with headings, code and tasks turned off, `OnLink` limited to the same schemes | `richtext` keeps all of TipTap's schema; [hard part 2](#hard-parts) |
| HTML only; maild builds the text part, the quote and the signature | `ParseHTML` in, `HTML` out to `draft.update` | maild unchanged |
| Saved 500 ms after an edit, flushed on close; a fresh draft closed untouched is deleted | the same, with a timer | |
| Recipients: tokens, `address.suggest` (8), Bcc toggle, From with several identities | `TokenField`, uikit `TokenSuggest`, `Select` | |
| Attachments: picker (paths, or bytes over `draft.attachData` in lodge mode and the Flatpak), drop anywhere, Remove, 25 MB warning | `Dialog.Open`, `OnFileDrop` | |
| Snippets ▾, Send Later ▾, attachment reminder, Delete Draft, Send then Undo in the main window | the same | |
| Spell check (subject and body; WebKitGTK's, set by `spell.rs`) | none in MyGo | [Phase 11](#phase-11--spell-check-m-after-parity), after parity |

### The reader

| Today | Native |
| --- | --- |
| `<iframe sandbox="allow-same-origin allow-popups" srcdoc>` around maild's sanitized HTML, under the app's CSP (no `connect-src`; images `mailpart:` and `data:`) | an untrusted `ui.WebView` page loaded with `LoadHTML`, the CSP as the template's first element, content rules, navigation and window-open handlers |
| Images as `data:` URLs (ADR-0014); remote content re-renders with `remote: true` | unchanged |
| Links: new-window requests to `open_link` (`http`, `https`, `mailto`), never a window (ADR-0036) | `SetWindowOpenHandler` and `OnWillNavigate` to `mygo.Shell.OpenExternal`; nil, so no window |
| The frame sized to its content (`ResizeObserver`) | `ScrollToContainer` and the height read with `Eval` after load and on resize |
| Text-only bodies as React (`PlainText`: quote bars, "See More", dimmed signature, links) | native text with the same rules |
| Find: the CSS Custom Highlight API across the app and each frame (ADR-0052) | `FindInPage` on each page plus a native search of text bodies, one count |
| Reply with the selection (ADR-0053) | `Eval` of the page's selection; `TextSelection` of a text body |
| Print: `window.print()` with print styles that leave the reader | a print page (headers and body) in an untrusted page, then `Page.Print` |
| Attachments: `open_part` (parts cache, or the content node in lodge mode), refusing executable extensions | the same rules in Go; `mygo.Shell.OpenPath` |
| Save As (`.eml` only): `message.save`, or `save_content` in lodge mode | the same |

### Settings, first run and modes

| Today | Native |
| --- | --- |
| General (notification scope, undo delay, flag names, blocked mail and senders), Accounts (identity, sign-in, servers, options, keep mail, erase old Trash and Junk, Contacts, Calendars, Tasks), Signatures, Snippets, Rules, Sign-In (Google client), Server | the same panes as `Form`s; frostui `SwitchRow` where a pane has switches |
| OAuth: `account.authorize` opens the browser; a pasted address finishes (ADR-0043) | `mygo.Shell.OpenExternal`, the same paste field |
| First run (`FirstRun.tsx`): Add Account…, Connect to lodge…, the Flatpak move note | a welcome view (frostui `Empty`, `Banner`) |
| Modes (`mode.rs`, `remote.rs`): `app.json`, the ordered change of mode, `server_facts`, `host_mail_found` | `internal/config` already reads `app.json`; the ordered steps ported to Go |

### The shell's Rust side (`app/src-tauri`, 3,838 lines, 68 tests)

| Today | Native |
| --- | --- |
| `bridge.rs`: a line bridge per window to the socket or pipe (maild started on Windows when no pipe), or `wss://LODGE/app/mail/api` with Origin; `bridge.socket_lost` | `api.Dial`, or the kit's JSON-RPC client over `coder/websocket`; one connection per process |
| `protocol.rs`: `mailpart://` from the parts cache | not needed: the reader uses `data:` images, and compose loads parts itself |
| `remote.rs`: `app.json`, lodge's address rules, `contentOrigin` from `/lodge/apps`, downloads (120 s, no redirects, 128 MiB, safe names) | `internal/desktop/conn` with `net/http` |
| `mode.rs`, `paths.rs` | `internal/config` (paths exist) and the ported steps |
| `portal.rs` (FileChooser SaveFile over D-Bus) | GTK's portal chooser, else `godbus` as maild uses |
| `announce.rs` (`notify_mail` in lodge mode: D-Bus with Open, or `frostmail-notify.exe`) | `mygo.NewNotification` on Linux; `frostmail-notify.exe` on Windows |
| `spell.rs` (WebKitGTK spelling languages) | see compose |
| `problems.rs` (`frostyard-problems`, component Shell) | `internal/problemrec` (std's `problems` in Go) |
| Plugins: single instance, opener, dialog; `FROSTMAIL_WEBKIT_SAFE`, `FROSTMAIL_OPEN_LOG`, `FROSTMAIL_DEVTOOLS_PORT` | MyGo's lock, shell and dialogs; `App.SetDMABUFRenderer`; the open log kept for tests |

### Notifications, deep links and files

| Today | Native |
| --- | --- |
| Local mode: maild notifies over D-Bus; a click runs `frostmail --open-message <id>` (`open.sh` in the Flatpak) | unchanged; the native app takes `--open-message` |
| Lodge mode: `message.announced` → `notify_mail` | `mygo.NewNotification` with an `ID` per message; Windows through the notifier |
| Windows: `frostmail-notify.exe` (Rust, WinRT), `frostmail-toast:` | kept (MyGo shows balloons without actions) |
| No tray, no badge (P-113 Later), no sounds, no `mailto:` handler, no `.eml` association, no drag out | none added here; the Linux launcher count came later, outside this plan (P-113, [desktop.md](../design/desktop.md#launcher-count)) |

### Packaging, CI and tests

| Today | Native |
| --- | --- |
| Flatpak module `frostmail`: `pnpm tauri build`, node24 and rust-stable, `cargo-sources.json`, `node-sources.json`, `cargo test` | a Go build from `go-sources.json`; the extensions and two sources files go; `go test` of the pure packages |
| `stamp-version.sh` stamps `tauri.conf.json` | stamps an `-X` version in the manifest's Go build |
| Windows: Tauri's per-user NSIS, `hooks.nsh` (AppUserModelID, `frostmail-toast:`, maild's autostart, the uninstaller's data choice), sidecars | MyGo's per-user NSIS with `installerInclude` macros; maild, mailctl and the notifier as helper executables; taking over a Tauri install |
| CI `app` (WebKitGTK, Rust) and `windows-app` (Rust, NSIS, WebView2 e2e) | Go builds; tester tests with Pango, cairo and fonts; the automation build's e2e under Xvfb and on Windows |
| `app/e2e` (WebKitWebDriver; smoke, compose, firstrun, hostile, links, lodge, mode, narrow, remote, scroll, window, screenshots) | the hostile, links, remote, compose, mode and smoke checks rewritten for the native app; lodge and narrow stay with the web build |
| Vitest: 287 files, about 1,470 tests | the React app keeps those of the web build; the desktop's are Go |
| `make screenshots`: 14 PNGs in `docs/images` (README, metainfo) | the native app's frames, with the reader's page captured by `WebView.CapturePage` |
| `internal/workflowcheck` (`governedPaths`, `TestRiskPaths`, `TestDependabotLeavesInternalGitCratesAlone`), `scripts/flatpak_stamp_test.go`, `.github/risk-paths.json`, `.github/dependabot.yml` | changed with the files they name |

## Hard parts

1. **HTML mail in a web view.** MyGo has no switch for JavaScript and no
   CSP setting, so the page's safety is the app's: an untrusted page, a
   CSP meta as the template's first element, content rules (emulated on
   WebView2, where WebSockets and popups pass them; the CSP still stops
   both), and handlers that cancel every navigation and window. Each
   expanded message is its own web view: a conversation of 20 needs
   measuring (memory, the WebKitGTK web process). Linux pages draw on the
   CPU unless `SetDMABUFRenderer(Auto)`. Find and Print span several pages
   and native text. The tester cannot see inside a page, so the reader's
   checks run in the built app.
2. **Compose.** `richtext` holds what TipTap's schema holds, except a
   quotation inside a quotation, which `ParseHTML` merges into 1 level
   ([Phase 0's records](#phase-0s-records-2026-11-10)). A small converter
   keeps the depth in the paragraph's `QuoteDepth`, independently of
   list `Indent`, and writes nested
   `<blockquote type="cite">` back. `mailpart:` images in a draft must be
   loaded for display and written back as their URLs, at their real
   size; pasted remote images must be dropped, as `SafeImage` does; and
   MyGo has no spell check.
3. **The calendar.** `ui.Calendar` is a month picker. The time grid
   (overlaps, the all-day strip, the now line), the month grid and their
   drags (move, resize, draw, in 15-minute steps) are the app's own
   drawing and pointer code, with keyboard equivalents and names for
   assistive technology (PR #222's full-date names).
4. **Accessibility.** MyGo gives AT-SPI and UI Automation trees, but the
   names and roles PR #222 fixes for axe (tree items holding their
   buttons, options carrying completion, the address buttons' names, the
   calendar's dates) must be rebuilt in the views and tested with
   `AccessByRole`. On Windows a web view's page sits in a window of its
   own for Narrator. Reduced motion is MyGo's (`SetPreferences`).
5. **First of its kind.** ChairLift ships neither a Flatpak nor a Windows
   build; Frostmail is the suite's first MyGo app in both, and frostui's
   icons read freedesktop themes that Windows lacks.

## No MyGo equivalent

- Spell check (none anywhere in MyGo).
- Day, week and month event views (only the month picker).
- Windows toasts with actions (balloons only); the notifier stays.
- A page's selection, height and CSP (through `Eval` and the template).
- Testing inside a web view's page with `ui.NewTester` (`WebViewAt` only).
- A shell without the page rail and with full-height content (frostui's
  `Shell` scrolls its content in a padded column capped at 1,320).
- lodge-ui's React parts (`Sheet`, `Menu`, `Splitter`, `WindowControls`)
  have MyGo counterparts, not equivalents: their look is rebuilt.

## Phase 0 — Decisions and spikes (planner, M)

- ADR-0054 and ADR-0055 accepted; the old ADRs' statuses updated in the
  same change.
- **Reader spike:** an untrusted `WebView` showing the hostile corpus
  (`app/e2e` and `internal/render`'s fixtures) through the reader's
  template: a CSP meta first (`default-src 'none'; img-src data:;
  style-src 'unsafe-inline'`), content rules that block every URL but
  `data:` and `about:`, `OnWillNavigate` cancelling, and a window-open
  handler that opens `http`, `https` and `mailto` through the system and
  makes no window. Run it against a canary server on WebKitGTK (the host
  and `org.gnome.Platform//51`) and on WebView2 (`frostmail-win11`), once
  with maild's sanitizer and once without it. Measure 20 web views in one
  conversation.
- **Eval spike:** `Eval` reads the page's height and selection, and
  `FindInPage` finds, under that CSP, on both engines.
- **Compose spike:** 30 reply and forward drafts (the showcase's and
  `internal/render`'s fixtures) through `richtext.ParseHTML` and `HTML`,
  compared with what TipTap keeps of the same drafts.
- **Flatpak spike:** a MyGo window with a web view in the GNOME 51
  runtime: GTK 3, libepoxy and WebKitGTK 4.1 present, the Wayland app ID,
  the hidden title bar on GNOME and KDE, the file chooser through the
  portal, notifications.
- **Windows spike:** `cmd/frostmail` cross-built with `CGO_ENABLED=0`, run
  on `frostmail-win11`: the title bar, the named pipe, a WebView2 reader,
  frostui's icons.
- **Specs follow the code** where the inventory found them apart:
  `tokens.css` (gone), the toolbar's action order, the keyboard table's
  missing keys (Ctrl+2–4, the calendar's, Menu and Shift+F10) and its
  "anywhere" for Ctrl+F and Ctrl+P, Tab on a collapsed message, design/app.md's
  stores and persisted state, and `open_part`'s refused extensions.
- **Done when:** the spikes' records are in this plan with their observed
  counts (requests, scripts run, losses per draft, memory of 20 views).

### Phase 0's records (2026-11-10)

Throwaway programs, not committed. MyGo v0.8.3.

**Reader, on Linux: run.** The 50 files of `internal/render/testdata/hostile`
without maild's sanitizer, plus 1 script probe, each loaded with `LoadHTML`
in an untrusted web view, against a canary server on loopback. Handlers
cancelled every navigation and made no window. Run on the host (WebKitGTK
2.54.0) and as a command inside the installed Frostmail Flatpak's sandbox
(GNOME 51, `libwebkit2gtk-4.1.so.0.24.4`); the two runs' counts were the
same:

| Defenses | Canary requests | Probe script | Navigations cancelled |
| --- | --- | --- | --- |
| None | 33, from 27 files | ran | 3 |
| CSP meta only | 0 | did not run | 1 |
| Content rules only | 0 | ran | 3 |
| CSP meta and content rules | 0 | did not run | 1 |

No window was opened and no load timed out in any variant. Under the CSP,
`Eval` read the height (1023) and a selection (`alpha needle beta`), and
`FindInPage` found 2 of 2 matches.

- Run in the bare `org.gnome.Platform//51`, with no app, the spike aborted:
  GTK's load of an icon reported that glycin's loader, started through
  `flatpak-spawn --sandbox`, exited early. It did not abort inside the
  Frostmail Flatpak's sandbox.
- MyGo's default session wrote `cookies.sqlite`, `hsts-storage.sqlite`,
  storage and compiled content rules under directories named after the
  program. Message pages use `mygo.NewEphemeralSession()`.
- `CompileContentRules` panics before the app is ready and blocks on the
  main thread: it runs from a goroutine, after `WhenReady`.

**Twenty web views, on the host.** Each held a message of about 40 KB,
5 s after loading; PSS of the process and its children:

| Web views | Processes | PSS |
| --- | --- | --- |
| 1 | 3 | 243 MB |
| 5 | 7 | 395 MB |
| 20 | 22 | 905 MB |

**Compose.** The 6 HTML mails in the repository's fixtures
(`dev/incus/seed/04`, `dev/incus/demo/01` and `06`, the showcase's INBOX
`03`, `04` and `06`), unsanitized, each as a reply's quote, through
`richtext.ParseHTML` and `Text.HTML`. That is fewer than the 30 this
phase asked for; the repository holds no more. Before and after:

| Kept | Before | After |
| --- | --- | --- |
| Words | 297 | 297 |
| Links | 6 | 6 |
| Images | 6 | 6 |
| Quotations | 6 | 6 |
| Headings | 4 | 4 |
| Tables | 6 | 0 |
| Elements with a color | 18 | 0 |

A hand-made draft showed 3 more things: `type="cite"` is dropped (the
TipTap editor's blockquote has no such attribute either); a quotation
inside a quotation merges into 1 level; and a `mailpart:` image with no
loaded picture is written with `width="1" height="1"`. What Phase 5 does
about each is in its work items.

**Windows: run on 2026-11-10,** on `frostmail-win11` (Windows 11 build
26300, WebView2 156.0.4314.50), with every path under `C:\fm\test`, a
named pipe of the check's own and fixture mail only; each run stopped
unless that pipe listed only fixture accounts.

- **The reader spike** (the 50 hostile files and a script probe, against
  a local canary):

  | Variant | Requests | Script ran |
  | --- | --- | --- |
  | none | 2,379 | yes |
  | CSP only | 1 (`29-meta-refresh.html`) | no |
  | rules only | 0 | yes |
  | CSP and rules | 0 | no |

  On WebView2 the CSP alone let the meta refresh through, which it did not
  on WebKitGTK; the rules stopped it. `Eval` read the height and the
  selection, and `FindInPage` reported 1 of 2.
- **Over SSH** MyGo makes no window: `DCompositionCreateDevice2 failed
  (HRESULT 0x80070005)`, in session 0. Windows need someone signed in at
  the console, as Brian was for these checks.

## Phase 1 — The skeleton and the data layer (L)

- `cmd/frostmail` and `internal/desktop/` (layout [below](#code-layout)):
  the app ID before the display (`frostui.SetAppID`), the single-instance
  lock with `--open-message <id>`, production build flags
  (`-tags mygo_noinspector`, `mygo.production=1`), and problem records
  through `internal/problemrec` (component `shell`; `bridge.socket_lost`
  keeps its name).
- **The connection** (`internal/desktop/conn`): `api.Dial` on the local
  socket or pipe (`internal/config`'s paths; on Windows, starting
  `maild.exe` beside the app when no pipe answers), or lodge's
  `wss://LODGE/app/mail/api` with its Origin and a 30 s ping
  ([plan 0011, Phase 6](../plans/0011-m8-mail-in-lodge.md#phase-6--the-desktop-app-as-a-lodge-client-planner-medium));
  reconnecting every second; one connection shared by the windows.
- **Live data** (`internal/desktop/live`, no MyGo import): the view model
  of [design/app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/design/app.md) in Go (sparse rows, pages of
  100, deltas, generations, `message.changed` refreshes), the mail store
  (accounts, mailboxes, sync, outbox, VIPs, blocked, settings, smart
  mailboxes, rules), the UI state, and the event fan-out; updates reach
  the windows through frostui's coalescing waker.
- **The shell:** frostui's frame without the rail (top bar segments,
  palette, status bar, console split, full-height content, dialogs,
  toasts), its `ConnectionStatus` and "connecting" screen, its
  `CommandTable`, its coalescing waker, and its embedded icons on
  Windows, from the pseudo-version the orchestrating session names.
- Tests: the view model against `rpctest` (a real maild), view tests with
  `ui.NewTester`, and a test that `uikit` imports only the standard
  library, MyGo, purego and frostui.
- **Done when:** the native window, against a maild serving
  `tools/uifixture`'s data, shows the mailbox tree and a 100,000-row Inbox
  that scrolls with every visible row filled, and comes back by itself
  after maild restarts; the Windows build starts and connects on
  `frostmail-win11`.
- **Status (2026-11-10): built, with its Linux and Windows checks run.**
  `conn`, `live`, `commands`, `mainwin`, `uikit.SummaryRow` and
  `cmd/frostmail`; the window uses frostui's `PaneShell`. There is no
  `internal/desktop/frame` package. The check, driven with
  `mygo-automation` on this
  desktop against a maild with `FROSTMAIL_SYNC=off`: the window showed
  `100000 messages`; after 8 wheel events of 50,000 DIPs, the 14 rows
  built around row 4,762 all held their text; killing maild showed
  `● Reconnecting to maild…`, and restarting it showed `● Local` and rows
  again, within the 4 s the check waited. `cmd/frostmail` cross-builds for
  Windows, and ran there on 2026-11-10
  ([Phase 0's records](#phase-0s-records-2026-11-10)).
- **Not in this phase after all:** `--open-message` needs the reader, so
  it moves to Phase 4; problem records and the production build flags
  move to Phase 9, with the build they belong to.

## Phase 2 — maild's activity stream and the console (M)

- [ADR-0055](../adr/0055-maild-streams-its-activity-as-typed-entries.md):
  `schema/rpc/activity.yaml` (`ActivityEntry` with no string field, its
  enums, `activity.recent`, `activity.subscribe`, `activity.unsubscribe`,
  the transient `activity.added`), `make gen`.
- `internal/activity`: the ring of 2,000 entries, the per-account limit
  and its `dropped` entry, the subscribers' buffers of 256, the typed
  constructors and `Classify`. The rpcserver serves the methods to
  `local` and `session` callers.
- Emit points: mailsync (connect, list, each mailbox pass, IDLE, fetch
  batches, pushes of offline ops, draft copies, sends and their failures,
  Send Later, rules, Remind Me, announcements, erasing), pimsync (each
  CalDAV, CardDAV, Graph and Google Tasks pass, refused changes) and
  oauth (refreshes, sign-in needed).
- The three tests of ADR-0055: no string field, one package builds
  entries, and the canary run (with `imapxtest`, `smtpsink`, `davtest` and
  the recorded Graph and Google sessions) whose entries hold no canary.
- `mailctl activity [-f]`: the newest entries, then (with `-f`) the live
  ones, as lines written by `activity.Line` from each kind, with the
  account's and the mailbox's names from `account.list` and
  `mailbox.list`. The desktop writes its lines with the same function.
  `--level` filters text and JSON alike. `--json` writes the recent
  entries as an array; with `--follow`, it writes one JSON object per
  line for both the recent entries and the live ones.
- **Done when (maild):** against the Dovecot container (`make
  engine-it`'s), entries are recorded for a mailbox pass, an IDLE wake, a
  flag push, a send, a refused send and a rule run, each naming its
  account, and `mailctl activity` prints them; an `agent` caller's
  `activity.recent` is refused; and the canary test passes.
- **Status of the maild side: built (2026-11-10).** `internal/activity`
  (the hub, the constructors, `Classify`, `Line`), the server's methods,
  the emit points, `mailctl activity`, and the tests:
  `TestAnEntryHasNoStringField`, `TestOnlyThisPackageMakesEntries` (which
  failed on a planted `api.ActivityEntry{}` literal in `internal/engine`,
  then passed with it removed), `TestErrorTextNeverReachesAnEntry`,
  `TestActivityHoldsNoCanary` (26 entries of 9 kinds, none holding a
  canary or a secret), `TestAgentsGetNoActivity`, and the Dovecot checks
  `TestActivityAgainstDovecot` and `TestActivityOfARefusedSendAgainstDovecot`.
  Their run of 2026-11-10 against `frostmail-mailtest` recorded, for
  test5: `mailbox 6 synced: 5 new`, `mailbox 6: the server reported
  changes (IDLE)`, `sent a message (0.1 s)`, `sent 2 offline changes to
  the server`, `rules acted on 1 message`, and with an unknown login
  `send failed: auth (535)`. A first run also showed a sign-in error
  recorded by a sync loop that a password change was stopping; the loop
  now records only while its context is live, and 3 runs after the
  change showed none.
- Two choices made while building: the limit is per account and kind,
  and warnings and errors are never limited (a burst of mailbox passes
  had hidden a failed send in the first canary run); a PIM pass counts
  the collections it changed, not the items.
- **Desktop console status (2026-11-11): built.** `mainwin` owns frostui's
  `Console`, shown by `PaneShell`; `live.Activity` loads `activity.recent`
  at connect and merges `activity.added` with the history by entry ID.
  Ctrl J, the button, the palette command and a click on the status bar's
  newest entry open it. `activity.Line` supplies the same wording as
  `mailctl activity`; frostui supplies the level and source filters.
  `TestConsoleShowsMailActivity` checks the recorded line in both the
  status bar and the opened console, with its account name.
- **Done when (console):** the native app's console shows the same lines
  as `mailctl activity`, filtered by level and by account.

## Phase 3 — Mail: sidebar, list and search (L)

- The sidebar and its menus; the list, its rows, menus, drags and empty
  states; the filter row, sort, search with its scope bar and coverage
  line; Follow Up, the Outbox and Send Later; Undo of moves (ADR-0028,
  ADR-0032).
- The command table, the keys, the menus and the palette.
- **Done when:** every [parity](../specs/parity.md) row of Mailboxes and
  the sidebar, of the message list and of search has a Go test that fails
  when it breaks, beside its React test.
- **Status (2026-11-10): built, except as below.** `internal/desktop/mail`
  holds the rules; `mainwin` the views. Parity's new Desktop test column
  names each row's test, run against a maild syncing the in-memory IMAP
  server.
- **Not in this phase after all:** New, Rename and Move Mailbox and Save
  as Smart Mailbox are sheets, so they go to Phase 6 with the others
  (P-107, P-602); the To-Do Bar needs Calendar and Tasks, so it goes to
  Phase 7; the reply family in the menus goes to Phase 5; opening a
  Follow Up row and moving between panes with Tab go to Phase 4, with
  the reader.
- Contact photos (P-209) are in the Sort menu's Contact Photos, with
  `TestContactPhotosInTheList`.

## Phase 4 — The reader (L)

- The header, the six banners, the conversation (collapsed rows, Show N
  Earlier), the page and its handlers from Phase 0, text bodies, All
  Headers, attachments (open, with the refused extensions), Save As,
  Raw Source, Print, find, reply with the selection, the contact popover.
- **Done when:** the hostile suite makes zero requests and runs no script
  in the built app on WebKitGTK and WebView2, a link opens only in the
  system's handler and never makes a window, and the reader's parity rows
  have tests (Go, or the built app's for the page).
- **Status (2026-11-10): built on Linux; the gate is not met.** The reader
  is `internal/desktop/mainwin/reader*.go` over `uikit.SafeHTMLView`, and
  its behaviors have headless tests over a stand-in page
  (`reader_test.go`).
- **Check of 2026-11-10, built app, WebKitGTK in the Frostmail Flatpak's
  sandbox, fixture maild:** the 50 files of the hostile corpus, their
  canary rewritten to a local server, were selected in turn, 0.7 s each;
  the server logged 0 requests. maild's sanitizer ran first, so this run
  does not separate it from the page's defenses; Phase 0's spike did, on
  the same CSP and rules. On the last message the find bar reported "1 of
  1" for text in its body, so that page had loaded.
- **Check of 2026-11-10, built app on Windows 11, WebView2, fixture
  maild:** the 50 files of the hostile corpus, selected in turn, 0.7 s
  each: the canary logged 0 requests. On the last message the find bar
  reported "1 of 1" for text in its body, and "No matches" for text not
  in it. A real mouse click on an `https` link in the page reached the
  link handler (the automation build logs it rather than opening a
  browser), and the window count stayed at 1. A `file:` link in the same
  message reached the page as plain text, since maild's sanitizer had
  removed the link.
- **Check of 2026-11-18, the script probe in the built app on WebKitGTK,
  fixture maild:** `TestReaderPageRunsNoScript` in `internal/desktop/e2e`
  (`make desktop-e2e`). The build: the e2e harness's automation build of
  `cmd/frostmail` (`-tags automation`, `CGO_ENABLED=0`, MyGo v0.10.0,
  frostui v0.10.0) from this check's branch. The engine: the host's
  `libwebkit2gtk-4.1-0` 2.54.0-1~deb13u3 (WebKitGTK 2.54.0), GTK on X11
  under Xvfb, with `WEBKIT_DISABLE_COMPOSITING_MODE=1`, as CI runs it. One
  message holds 22 ways to run script (inline, module, `data:` and remote
  scripts; image, body, SVG, animation, toggle, style and video handlers;
  `javascript:`, `srcdoc`, `data:` and remote frames; object, embed and a
  `javascript:` refresh). Each one that runs adds a mark to the page and
  requests a canary on loopback. The reader's find bar counts the marks:
  the page shows 1 itself, so its count less 1 is the scripts that ran. A
  script in a frame of another origin (the `data:` and remote frames, the
  object and the embed) marks only its own page: only its request shows
  it ran, and the content rules block that request. The test passes only
  when both counts are 0. Before the page, the test checks that the
  canary counts and names a request.

  | Runs of the final test | Path to the page | Scripts run | Canary requests |
  | --- | --- | --- | --- |
  | 3 | maild's sanitizer bypassed: the CSP and the rules | 0 | 0 |
  | 3 | maild's sanitizer, the CSP and the rules | 0 | 0 |

  Every run found the page's own mark ("1 of 1", twice, 2 s apart), so the
  page had loaded. Earlier versions of the test on the same branch gave the
  same counts in 5 more runs of each path. A control, with a local change
  that was not committed: with `uikit.PageCSP` empty and `uikit.PageRules`
  blocking nothing, 17 scripts ran and the canary logged 19 requests (17
  from scripts, the remote script and image), in 2 runs; with the CSP
  empty and the rules kept, 16 scripts ran and the canary logged 0, in 1
  run. Without either defense, the object, embed, `data:` and remote
  frames and the `javascript:` refresh left no mark and made no canary
  request on this engine. **Not run:** the same probe on WebView2 in the
  built app on `frostmail-win11`, and the control on WebView2. A link
  click on WebKitGTK is in Phase 9's check.
- **Differences from the React reader, to confirm at the gate:**
  - Find covers the message bodies only, not the native header and
    banners. Text bodies are drawn in a page too, so find, print and
    selection work the same for both kinds of body.
  - Print prints the selected message, with its header on paper, rather
    than every expanded message.
  - Attachments open by an allow-list (`mail.AttachmentOpener`), which is
    narrower than the old deny list: HTML and SVG, for example, no longer
    open. A chip's menu adds Save As… to keep such a file.
- **What only a real window checks in `SafeHTMLView`:** its `Untrusted`
  ephemeral session and compiled rules, the engines enforcing the CSP and
  the rules, navigation and `target=_blank` reaching the handlers, the
  measured height, find, print and selection. `safehtml_internal_test.go`
  covers the handlers and the order of loading through a fake page.
- **A limit of the page's measuring:** it measures on load, on a change of
  width and on a press in the page, then until 3 measures agree. While the
  page has the keyboard it is measured once a second, for as long as it is
  drawn; a page that is not drawn stops within 2 checks of 30 measures each. See More
  toggled from the keyboard therefore shows within a second.
- **Conversation pages** (the open question below): decided as proposed,
  one page per expanded message, destroyed when it collapses.
- **A trap for checks in the sandbox:** `flatpak run` resets
  `XDG_CONFIG_HOME` whatever `--env` says, so a test build reads the
  user's own `app.json`. Set it inside the sandbox, and stop the check
  unless the window reports `Connection: Local`.

## Phase 5 — Compose (L)

The quote-depth fix used the owner's pinned MyGo fork until its upstream
change landed in MyGo v0.9.1, which frostmail now requires
([ADR-0058](../adr/0058-pin-mygo-quote-depth-from-the-owners-fork.md)).

- The draft's HTML through a converter around `richtext`: a quotation's
  depth kept in `QuoteDepth`, independently of list `Indent`, and written back as nested
  `<blockquote type="cite">`, headings read as body paragraphs (TipTap's
  schema has none), and `mailpart:` images loaded so that they keep their
  real size.
- The compose window per draft: identities, recipients with suggestions,
  Bcc, the subject, `richtext` with the format bar and link bar, images
  of `mailpart:` parts, attachments (pick, drop; bytes in lodge mode and
  the Flatpak), snippets, the attachment reminder, Send, Send Later, Undo
  Send's toast in the main window, Delete Draft, saving (spell check is
  Phase 11).
- **Done when:** a reply, a reply with a selection, a forward and a new
  message with an attachment and an inline image are sent to `smtpsink`
  from the native app and match the React app's MIME structure; the
  compose parity rows have Go tests.
- **Status (2026-11-10): built on Linux; the gate is partly met.**
  `internal/desktop/compose` drives real drafts through a real maild to
  `smtpxtest`: a new message with a file (multipart/mixed, with its file
  name), a reply (To, In-Reply-To, multipart/alternative) and a forward
  (its Fwd: subject) are sent; a reply with a selection is checked in the
  saved draft, not sent.
- **Check of 2026-11-10, built app, GTK in the Frostmail Flatpak's
  sandbox, fixture maild:** Ctrl+N opened a second window titled "New
  Message" at 720 × 560 with its To, Cc, Subject and body fields, and
  Ctrl+W closed it.
- **Not done:** a part-by-part comparison with the React app's MIME
  output. A forward with an inline image is in Phase 9's check; maild's
  quoted rendering gave its small picture as a `data:` URL, so it went out
  that way, not as a `cid:` part (`design/send.md` describes `mailpart:`).
  **Known gap, not a difference from the React app:** the embedding is in
  maild (`internal/render`, since 2026-10-08) and the React editor keeps
  `data:` images too (`composeEditor.test.ts`); its send was not run for
  this record. Many mail clients do not show `data:` images.
- **Differences from the React window, to confirm at the gate:**
  - The actions are a row under the top bar, in compose and over the
    reader, rather than in the top bar. GTK's window controls took about
    224 of a window's width in the 2 real windows checked, and beside
    them and the palette field the bar has no room left.
  - With the focus in a one-line field, Ctrl+Shift+A stays with the field
    (MyGo's select all ignores Shift) and Ctrl+Backspace deletes a word.
    The toolbar's buttons and the same keys from the body work.
  - The recipient fields are MyGo's `TokenField`, which does not say what
    is being typed. The window asks `address.suggest` once as it opens,
    for each first letter (a to z, 0 to 9, at most 60 each), and offers
    those, merged by rank: not a live query, and a name starting with
    another letter is found only by its address. `;` commits through the
    parser on Enter or a comma, not by itself.

## Phase 6 — Organize (M)

- The smart mailbox and rule sheets over the condition and action
  editors ([specs/organize-ui.md](../specs/organize-ui.md)), VIPs, flags
  and flag names, mute and block, Remind Me, Send Later, Redirect, the
  mailbox sheet, erasing old Trash and Junk, the refused notices.
- **Done when:** the organize parity rows have Go tests.
- **Status (2026-11-10): built on Linux.** `internal/desktop/organize`
  holds the condition and action logic, the two editors and the smart
  mailbox, rule and mailbox sheets; the main window has New, Rename and
  Move Mailbox, Save as Smart Mailbox, Redirect, Remind Me… and the reply
  family in the row's menu. The rule sheet shows from Settings' Rules
  pane (Phase 8).
  Flag names are in Settings' General pane
  (`TestFlagNamesSaveOnEnterAndWhenLeft`, P-408), erasing old Trash and
  Junk in the sidebar's menu, and the refused notices in
  `internal/desktop/pim`.
- **Differences to confirm at the gate:** `is any of` is a menu of checks
  rather than a four-row list, as MyGo's `Select` chooses one. Redirect's
  To is a plain text field, not compose's token field with suggestions:
  MyGo's `TokenField` does not expose the text being typed, which Redirect
  must send without a comma.

## Phase 7 — Calendar, People and Tasks (L)

- Calendar: Day, Week and Month, the mini month and calendars, the event
  pane, the drags, the keys, the event window with its repeat, scope and
  notify sheets ([ADR-0031](../adr/0031-edit-a-recurring-event-in-three-scopes.md),
  ADR-0034), invitations, the reminders window and Snooze.
- People: address books, the list, the person pane, the editor, photos.
- Tasks: the sources, the list with subtasks, the task pane.
- **Done when:** [specs/pim-ui.md](../specs/pim-ui.md)'s behaviors have
  Go tests, and the week view of a 400-event fixture month draws a frame
  in under 16 ms on the CI runner.

- **Status (2026-11-10): built on Linux.** `internal/desktop/pim`, with
  the module bar, the To-Do Bar and the event and reminders windows
  wired in `mainwin` and `cmd/frostmail`. Its behaviors have headless
  tests.
- **Measured:** `TestWeekViewOfA400EventMonthFrameTime`, 400 events in a
  month and 101 in the week shown, at 1200 × 780, in `ui.Tester` on the
  development machine: a median of 0.884 ms and a maximum of 3.37 ms over
  200 frames. The test fails when the median is over 16 ms, outside the
  race detector, and CI's verify job passed it at `3f657fcd`. It draws on
  the CPU; it has not run on a real GPU.
- **Check of 2026-11-10, built app in the Flatpak's sandbox, showcase
  fixture:** Ctrl+2, 3 and 4 showed Calendar, People and Tasks; the week
  showed its events; Ctrl+N in Calendar opened a window titled "New
  Event". Dragging and the reminders window are in Phase 9's check.
- **Built but not tested:** choosing through the date, time, zone, repeat
  and calendar controls; the Menu key; Home and End in Tasks.
- **Differences to confirm at the gate:** a double click in Month creates
  an all-day event (the spec says both that and that it shows the day);
  the time zone list reads `/usr/share/zoneinfo`, so on Windows it offers
  only the app's and the event's; dates are in English only; the To-Do
  Bar is inside the reader's pane.

## Phase 8 — Settings, accounts and the desktop (M)

- The settings window and its seven panes, adding an account and OAuth
  sign-in through the system browser
  ([ADR-0043](../adr/0043-finish-a-sign-in-with-a-pasted-address.md)),
  first run and the move note, the change of mode, Save As through the
  portal in the Flatpak, notifications in lodge mode.
- **Done when:** a fresh profile goes through first run to a synced
  account in the native app, a change of mode from local to lodge and
  back keeps one maild, and a notification click opens its message.

- **Status (2026-11-10): built on Linux.** `internal/desktop/settings`
  (the 7 panes, first run, the ordered change of mode behind injected
  steps) and its window in `cmd/frostmail`; the rule sheet is
  `organize.RuleSheet` over it. In lodge mode `message.announced` shows
  through MyGo's notifications, and a click shows the message.
- **Check of 2026-11-10, built app in the Flatpak's sandbox, fixture
  maild:** Ctrl+, opened a window titled "Settings" with its 7 panes; the
  General and Accounts panes were read in a screenshot. The Server pane's
  change of mode is in Phase 9's check.
- **Check of 2026-11-11, built Linux app, fixture maild (#243):**
  `TestAccountFieldsDuringAnotherAccountsSave` held the first account's
  `account.update` while opening the second account. Before the fix, the
  real-window capture showed `imap.second.test` in its disabled IMAP
  Server field, while automation's accessibility tree reported empty
  values for both servers' host, port and user name. This sample does not
  establish a blank painted form. The fields now name their values
  explicitly for accessibility: the same real-window check reads
  `imap.second.test`, `993`, `in-second`, `smtp.second.test`, `465` and
  `out-second` during the held save, and `imap.second.test` after it ends.
  The save remains disabled. This was a host run, not a Flatpak or Windows
  check; it does not complete the manual desktop gate.
- **Differences to confirm at the gate:** a sidebar of panes instead of
  the toolbar's tabs; lists capped at 196 high above their forms; smart
  mailboxes in the notify scope as "Smart Mailbox: name", as `Select` has
  no groups; a second save is disabled, not queued. On Windows, in lodge
  mode, the app shows its notes through `frostmail-notify.exe`, as this
  plan's table has it (Phase 9's check).
- **Windows and a shared atlas:** MyGo's windows share one glyph atlas.
  With v0.8.3 a repack left a scene already built with old positions until
  its next frame: in the checks a new window's first frame, and an idle
  window captured after another drew, showed scrambled text, and one
  redraw cleared it. `cmd/frostmail/windows.go` repaints every window
  shortly after one opens, and a window as it takes the focus. v0.9.0
  records which atlas generation a scene was painted with; whether that
  makes the repaint unneeded has not been checked in a real window.

## Phase 9 — Packaging and CI (M)

- **Flatpak:** the `frostmail` module builds `cmd/frostmail` from
  `go-sources.json`; `cargo-sources.json`, `node-sources.json` and the
  node24 and rust-stable extensions leave the manifest; the launcher, the
  Background helper, `open.sh` and the smoke test stay; `stamp-version.sh`
  stamps the Go build.
- **Windows:** MyGo's per-user NSIS installer, with `installerInclude`
  macros for `hooks.nsh`'s steps and for taking over an install the Tauri
  installer made (its folder and uninstaller; `Data` and `Cache` kept),
  and maild, mailctl and `frostmail-notify.exe` as helper executables.
- **CI:** the `app` and `windows-app` jobs build and test the Go app; the
  React job keeps `ui-check`, `web-build` and the lodge e2e; the desktop's
  end-to-end checks drive the automation build (`-tags automation`,
  `mygo-automation`) under Xvfb and on Windows; the axe audit (PR #222)
  moves to the web build.
- `make screenshots`, `make app-build`, `make app-dev` and `make app-test`
  build the Go app; the nsl machine is needed only for the web build.
- `internal/workflowcheck`, `.github/risk-paths.json` (the installer
  hooks at L1), `.github/dependabot.yml` (no cargo entry for
  `app/src-tauri`), `scripts/flatpak_stamp_test.go` and AGENTS.md's
  internal-crate line change with the files they name.
- **Done when:** CI builds the Flatpak and the Windows installer from the
  Go app, and both install and run on the test machines.
- **The automation build stays out of what ships:**
  `TestShippedBuildsLeaveOutAutomation` checks the manifest, the installer's
  files, the release workflows and the Makefile.
- **Status (2026-11-10): built.** The Flatpak builds `cmd/frostmail`,
  maild and mailctl in one Go module; `make desktop-installer` builds
  MyGo's installer with `packaging/windows/installer.nsh`, and the `app`
  and `windows-app` jobs build and test the Go app. Those jobs keep their
  names, which the branch's required checks match on. `cmd/frostmail`
  records crashes and `bridge.socket_lost`
  (`TestLosingTheSocketIsRecorded`). In the Flatpak the single-instance
  socket goes in the app's shared runtime directory, since a
  notification's click starts the app in a new sandbox.
- **Not done:** `make screenshots` and the axe audit have no Go or web
  form yet. The README's and metainfo's images are the native app's, taken
  by hand on 2026-11-11 ([README screenshots](../design/testing.md#readme-screenshots)).
- **Check of 2026-11-10 on Windows 11, fixture maild:** the build from
  `GOOS=windows` ran: the main window with Windows' caption buttons and
  frostui's embedded icons, the reader, compose, Settings, and Calendar
  with its events. `maild.exe` and `mailctl.exe` ran on a named pipe of
  the check's own. `frostmail-notify.exe` showed a toast, which the
  toast history then held under its tag, and removed it. `--activate`
  with a message started a stand-in for the app with `--open-message 42`,
  and with a dismiss reached the fixture's maild, which answered `invalid
  reminder id`. The notifier was the installed copy, built 2026-10-16; its
  one later change is a dependency bump. A toast was not clicked: its
  handler is the real install's.
- **Check of 2026-11-10, the installer on Windows 11:** a build of the
  installer under another name and identifier (`Frostmail Check`, its own
  AppUserModelID, toast scheme, Tauri key and data folder), run silently
  into `C:\fm\test`, over a stand-in Tauri install with a fixture
  account. The stand-in's maild stopped; its `frostmail.exe`, `maild.exe`,
  `mailctl.exe`, `frostmail-notify.exe`, `frostmail.png` and
  `uninstall.exe` were gone; `Data` and `Cache` stayed; its uninstall and
  vendor keys were gone. The new install's maild ran, and its `mailctl`
  listed the fixture account. The installed app showed the fixture's mail
  with `Local` in its status bar, and `frostmail-notify.exe --activate`
  with a message reached the running app as a second instance, which
  opened that message; 1 app process remained. A silent uninstall (run
  with `_?=`, so the folder was removed by the check) left no process,
  uninstall key, AppUserModelID, toast scheme or shortcut, and kept
  `Data` and `Cache`; a variant answering yes removed them. Registry
  values, maild's process and the file times of the real install were the
  same before and after. **Not exercised:** the `maild -autostart on`
  step and the Run key's removal, which that build leaves out because
  they would change the real install's entry; taking over the real
  install; the uninstall's question in its dialog.
- **Check of 2026-11-10, lodge mode on Windows 11:** the same installed
  app with `app.json` naming a stand-in for lodge on loopback, which
  relayed `/app/mail/api` to the fixture's maild and added 2
  `message.announced` frames. The status bar showed `127.0.0.1:18480`, a
  toast appeared on screen, and the toast history held tags `m990001` and
  `a9901` with the frames' texts. After the notifier's `remove`, it held
  neither.
- **Check of 2026-11-10, `make desktop-e2e` under Xvfb on GTK and
  WebKitGTK, fixture maild:** 6 tests passed: every message of the hostile
  corpus shown with 0 requests to its canary; a real pointer click on a
  link reached the link handler with 1 window open; a forward with an
  inline image sent to `smtpsink` kept its picture; dragging an event
  down an hour moved it by an hour in maild; a due alert opened the
  reminders window, Dismiss answered 2 reminders and the window closed;
  the Server pane, with `FLATPAK_ID` set, a real `mailctl shutdown` and a
  stand-in for the launcher's `--start-maild`, stopped maild on the way
  to lodge and brought it back. Snooze's menu is a native popup that
  automation cannot reach; `TestRemindersRaiseListSnoozeDismissAndClose`
  covers it headless.
- **From plan 0010's Phase 5 (moved here on 2026-11-13):** after the
  parity gate ([#253](https://github.com/frostyard/frostmail/issues/253)),
  a clean install from the installer on one of the user's Windows
  machines reads, sends and edits all three of the user's test accounts
  (Outlook.com, Gmail and iCloud), and a reminder and a new-mail
  notification arrive with the app closed. Plan 0010's Phase 4 left its
  Gmail half to the same install. **Not run yet.** The friend's trial
  that follows it is issue
  [#320](https://github.com/frostyard/frostmail/issues/320).

## Phase 10 — The parity gate and removing Tauri (M)

- Every parity row and every [specs/pim-ui.md](../specs/pim-ui.md) and
  [specs/settings-ui.md](../specs/settings-ui.md) behavior has a desktop
  test, or a gap Brian accepted.
- Manual passes: GNOME and KDE (Wayland and X11), Windows 11 on
  `frostmail-win11`, Orca on Linux and Narrator on Windows.
- Delete `app/src-tauri`, the Tauri transport and the desktop-only code of
  `app/src`; rewrite [design/app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/design/app.md),
  [design/desktop.md](../design/desktop.md),
  [design/testing.md](../design/testing.md) and AGENTS.md's map.
- **Done when:** the PR is ready for review with no gap list, and a
  release candidate's Flatpak and Windows installer pass plan 0013's
  clean-install gate.
- **Status (2026-11-10): the code is removed; the gate is open.**
  `app/src-tauri`, `app/e2e` and the desktop-only code of `app/src` are
  gone in the branch's last commit, which reverts on its own. The React
  app builds for lodge. Still by hand: GNOME and KDE, Windows 11, Orca,
  Narrator, and clicking a real toast.
- **Status (2026-11-15): the gate is still open.** The owner reports,
  relayed on 2026-11-15, that he has used the native app every day on his
  own Linux desktop since its first release, `v0.6.0` (2026-11-11), and
  that no issue he found is open: he fixed each one he found. This is
  daily use, not a recorded manual pass: the report names no desktop,
  session type or step, and no observed result. It does not cover:
  - KDE, on Wayland and X11;
  - Windows 11 on `frostmail-win11`, with the installer;
  - Orca on Linux and Narrator on Windows;
  - Phase 4's direct probe for script in the built app's reader, on
    WebKitGTK and WebView2;
  - a release candidate's Flatpak and Windows installer in plan 0013's
    clean-install gate.

  Issue [#253](https://github.com/frostyard/frostmail/issues/253) tracks
  these passes. The tray of
  [#336](https://github.com/frostyard/frostmail/pull/336) has its own
  desktop check, on GNOME 48 on Wayland with that PR's Flatpak bundle
  (the PR's comment); its KDE and Windows trays are not checked.
- **Status (2026-11-18): the gate is still open.** Phase 4's direct probe
  for script passed on WebKitGTK: 0 scripts run and 0 canary requests
  ([Phase 4's check of 2026-11-18](#phase-4--the-reader-l)). CI's job
  "Windows app (installer, native e2e)" also ran the probe on WebView2, on
  a GitHub Windows runner, and passed (frostmail#352). That run logged no
  counts, and the control was not run on WebView2, so it does not show
  that the probe sees script on that engine. The WebView2 half stays open
  for the check on `frostmail-win11`, and so does every other pass that
  the 2026-11-15 status lists.

### Differences the owner accepted (2026-11-10)

Brian's words, relayed by the orchestrating session: "the differences are
fine". That covers these 5 from the native app's report:

- find covers the message bodies only;
- print prints the selected message only;
- HTML and SVG attachments need Save As;
- the action buttons sit in a row under the top bar;
- recipient completion loads when compose opens.

It passes nothing else on this gate. The other differences listed under
Phases 5 to 8 were not named in that report's list and have no decision
recorded.

## Phase 11 — Spell check (M, after parity)

Decided 2026-11-10 (the orchestrator's notes): spell check comes after
the parity gate and does not block it. MyGo has none.

- A checker over the system's Hunspell dictionaries (the Flatpak
  runtime's, and a bundled English one on Windows), its marks drawn with
  `richtext`'s `WavyUnderline`, suggestions in the editor's context menu,
  in compose's subject and body.
- **Done when:** a misspelled word in compose's body and subject is
  marked in the native app on Linux and Windows, and a suggestion from
  the context menu replaces it.

Windows notifications keep `frostmail-notify.exe` (decided the same day).

## The Frostyard look

frostui v0.5.0 draws frostyard's brand (frostui's ADR-0011, its spec
`docs/specs/frostyard-theme.md` and the API changes in its
`docs/design/frostui.md`), and Frostmail's desktop app takes it with that
version (frostui's plan `docs/plans/frostyard-look.md`, phase 4;
2026-11-11):

- **Themes.** `frostui.Adapt`, which `PaneShell.View` calls, sets
  Frostyard on a dark desktop and Frostyard light otherwise, with the
  desktop's high contrast and text size but not its accent. Colors that
  `ui.Theme` has no field for (`Chrome`, `Panel`, the selected fill,
  labels) come from `frostui.ColorsOf`.
- **Text.** No literal `FontSize` is left under `internal/desktop`: text
  takes a kit style (`Heading`, `Strong`, `Body`, `Muted`, `Caption`,
  `Label`) or `frostui.TextSize(c, n)`, a size at the platform's usual
  text size that follows the desktop's. Section headings in the PIM panes
  are the brand's uppercase `Label`, named as written.
- **Corners.** No literal `Radius` is left: cards, panels and popovers
  take `RadiusCard` (0); chips, fields, event blocks and the filter tabs
  `RadiusChip` (2); buttons, day markers and avatars the theme's `Radius`
  (4). Avatars are squares at that radius; dots stay round (`uikit.Dot`).
- **Lists.** `uikit.SoftList` draws the message, people, task and
  flagged-mail lists: a chosen row takes `frostui.SoftSelection`'s tint
  with square corners and a 1px accent rule on its leading edge, and keeps
  its own text colors, so a row no longer switches to the accent's text
  when chosen. `SummaryRow` sits over a hairline, shows a thread's count
  as an outlined pill, and keeps everything inside it: its text column
  can be narrower than its text, and the row clips (frostyard/frostmail#267).
- **The list header** shows the source's unread count; the message count
  is the status bar's end only (frostyard/frostmail#270).
- **The sidebar.** Follow Up and the Outbox are sections of the source
  list, with its rows, hover, selection, keys and collapse
  (frostyard/frostmail#271); Send Later stays under the tree with its
  rows' actions, under the brand's label.
- **The reader's page** stays white (`uikit.Document`: its CSP, content
  rules and printing depend on it). `uikit.PageFrame` sets it on the
  panel, inside a hairline, with room around it, and paints white behind
  the native view, so a part the view has not painted shows white, not
  the reader's dark ground (one cause frostyard/frostmail#269 lists; the
  issue is not reproduced, as the Tester has no native web view).
- **Not changed:** MyGo's `PrimaryButton` keeps the accent's face (the
  brand gradient is `frostui.LabeledButton`'s, which takes an icon). The
  README's pictures were retaken in this look afterwards, on 2026-11-11
  ([README screenshots](../design/testing.md#readme-screenshots)).
- **Done when:** `mainwin`'s `TestModulesInBothThemes` draws Mail,
  Calendar, People and Tasks in both themes (`FROSTMAIL_SNAPSHOT_DIR`
  writes them) and `make ci` passes.

## Code layout

| Path | What | Imports MyGo |
| --- | --- | --- |
| `internal/activity` (maild) | the activity ring, limits, constructors and `Classify` (ADR-0055) | no |
| `cmd/frostmail` | main: flags, the single instance, windows, notifications and platform hooks | yes |
| `internal/desktop/conn` | the maild connection: local, lodge, reconnect, ping, downloads | no |
| `internal/desktop/live` | view models, stores, events, the waker's input | no |
| `internal/desktop/commands` | the command table and keymap | yes |
| `internal/desktop/mail` | sources and queries, the mailbox tree, the actions' rules, undo, date formats | no |
| `internal/desktop/compose` | the compose window | yes |
| `internal/desktop/pim` | Calendar, People and Tasks, their editors, reminders and the To-Do Bar | yes |
| `internal/desktop/organize` | mail actions' sheets and editors: rules, smart mailboxes, labels, reminders and redirects | yes |
| `internal/desktop/settings` | the settings window, first run, modes | yes |
| `internal/desktop/icons` | Frostmail's embedded SVG icons | no |
| `internal/desktop/uikit` | SafeHTMLView and PageFrame, SummaryRow, SoftList, Dot and DecodeBitmap | yes (only std, MyGo, purego, frostui) |
| `internal/desktop/mainwin` | the main window: PaneShell, modules, panes, sidebar, list, search, activity and commands | yes |
| `internal/desktop/e2e` | real-window tests through the built app's automation socket | no (drives the app) |

Pure packages hold the decisions and are tested with `go test` alone; view
packages are tested with `ui.NewTester` against `rpctest`, and write PNGs
when `FROSTMAIL_SNAPSHOT_DIR` is set, as ChairLift's do.

## ChairLift's patterns

| Kept | Dropped |
| --- | --- |
| Hidden title bar, top bar as drag region, `SetAppID`, single instance | The page rail (the sidebar and module bar are Frostmail's) |
| Palette field and Ctrl K, `Command` and `Filter` | The job queue (maild owns sync, the outbox and rules) |
| Status bar and `StatusItem` | The console's command and dry-run levels (no commands run here) |
| The console (`Console`, `ConsoleView`, Ctrl J), for maild's activity | |
| `Dialogs`, `Info`, `ShortcutsBody`, `AboutBody`, `CodeDialog`'s look | Pipeline, gauges, charts, figures, tiles (dashboard parts) |
| Toasts, `Banner`, `Empty`, `Loading`, `Problem` | `PageHeader` and the padded, width-capped page scroll |
| Theme (`Adapt`, tones, spacing, `Chrome`, `Panel`), text styles, icons | `LaunchDesktopApp`, the wizard's hero |
| `Pill`, `DotPill` (flags, labels), `KeyValues`, `SwitchRow` (settings) | |
| `frostuitest.Loop`, snapshot PNGs, the automation build | |

## Patterns for frostui

**Built in frostui** by the orchestrating session, for Frostmail and
Frostnotes alike; Frostmail does not build them:

- the frame without the rail (full-height content, top-bar segments, the
  status bar, the console split), first sketched here as PaneShell;
- `Panes` (minimum and maximum widths, keyboard separators, kept widths,
  collapsible sides);
- `CommandTable` (the keymap, and palette sources asked per query);
- `ActionToast` (an action and a countdown: Undo, Undo Send);
- `ConnectionStatus`, with the "connecting to the daemon" screen;
- `SourceList` and its tree, on MyGo's outline;
- a settings window's layout;
- embedded icons for Windows;
- ChairLift's coalescing waker.

**In `internal/desktop/uikit` for now,** importing only the standard
library, MyGo, purego and frostui, so they can move by changing a path:

1. **SafeHTMLView:** an untrusted web view for HTML the app did not write:
   the CSP template, content rules that allow only `data:`, links to the
   system's handlers, no windows, its height, selection and find through
   `Eval` and `FindInPage`. frostread needs it as much as mail does.
   **PageFrame** sets such a page in a window of either theme: white, on
   the panel, inside a hairline.
2. **SummaryRow:** a list row of title, date, subtitle, two lines of
   preview and badges, at a fixed height. **SoftList** is the list it goes
   in, and any list of rows: the brand's soft selection, with the accent
   rule, over rows built in the page's theme. **Dot** is a round mark.
3. **DecodeBitmap:** checks an untrusted picture's dimensions before
   asking MyGo to decode its pixels.

**Not built:** `TokenSuggest`. MyGo's `TokenField` does not expose the
text being typed, so compose uses `TokenField` with suggestions loaded
when the window opens, querying `address.suggest` for a to z and 0 to 9.
The event editor uses a text input and suggestion buttons for invitees;
Redirect uses a plain text field. There is no shared autocomplete wrapper
in `uikit` (see Phases 5 and 6 for the remaining differences).

## Open questions

- **Conversation pages:** each web view measured about 35 MB of PSS and
  1 process ([Phase 0's records](#phase-0s-records-2026-11-10)). Built as
  proposed, a page only for an expanded message, destroyed when it
  collapses; how many a real conversation expands has not been measured.

## References

- Implements: [ADR-0054](../adr/0054-draw-the-desktop-app-natively-with-mygo-and-frostui.md),
  [ADR-0055](../adr/0055-maild-streams-its-activity-as-typed-entries.md)
- Specs it keeps: [specs/ui.md](../specs/ui.md),
  [specs/compose-ui.md](../specs/compose-ui.md),
  [specs/pim-ui.md](../specs/pim-ui.md),
  [specs/settings-ui.md](../specs/settings-ui.md),
  [specs/organize-ui.md](../specs/organize-ui.md),
  [specs/search.md](../specs/search.md), [specs/parity.md](../specs/parity.md)
- Designs it changes: [design/app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/design/app.md),
  [design/desktop.md](../design/desktop.md),
  [design/rendering.md](../design/rendering.md),
  [design/testing.md](../design/testing.md)
- Related plans: [plan 0011](0011-m8-mail-in-lodge.md) (the web build),
  [plan 0013](0013-m6-the-standalone-desktop-flatpak.md) (the Flatpak and
  its gates)
- MyGo's docs (in the module cache, v0.10.0 since 2026-11-18): `docs/ui/web-view.md`,
  `docs/frontend.md` (untrusted pages), `docs/windows.md` (pages, find,
  printing, blocking content), `docs/ui/rich-text-editor.md`,
  `docs/ui/testing.md`, `docs/native.md` (notifications),
  `docs/distribution.md` (the Windows installer)
- ChairLift's ADR-0017 and `docs/design/frostui.md`
  (frostyard/chairlift#282)
