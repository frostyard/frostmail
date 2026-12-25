# Plan 0021: The React UI in Lodge

- **Status:** Accepted (Brian, 2026-12-03), with
  [ADR-0068](../adr/0068-serve-the-react-ui-as-lodges-mail-app.md)
  (Accepted, Brian, 2026-12-03). Phase 1 is done (2026-12-03): its test
  passed 2 times and its 4 failure cases failed where they should (Phase
  1, The record). Phase 2 is done (2026-12-03): its table is in the plan,
  and Brian chose the rows built before the switch, "Row A only" (Phase
  2, The owner's choice), from a table that did not yet have row M, a
  hidden tab's reminders after its socket closes, which he then left as
  it is ("1 is fine", The owner's answers), or row N, the modules' URLs, which the switch builds. Phase 3 is built (2026-12-03) and not released:
  row A (Phase 3, Row A's record) and the switch (Phase 3, The switch's
  record), merged on 2026-12-03 (frostmail#493). Phase 4 is in progress:
  main's snapshot `.deb` is installed on the owner's Lodge (2026-12-03,
  Phase 4, The install's record). Phase 4 is closed (2026-12-03) on
  the owner's word: Brian read and sent a message with it on a desktop
  and a phone and said to close the phase, without some of its "Done
  when" evidence (Phase 4, Closed on the owner's word, which names each
  missing piece). The bug he found, a new message always from the first
  account, is frostmail#495, not fixed in the phase. Its fix
  (frostmail#496) is merged and on his Lodge since 2026-12-03 (Phase 4,
  The fix on the owner's Lodge); he has not said that he tried it.
  Brian asked for the plan on 2026-12-03, after the NSGo client's removal from the Flatpak
  and before Windows, and the same day accepted the ADR and said to
  continue with the planned work ("Accept ADR-0068, continue with the
  planned work").

This plan makes the React UI of the Wails client
(`cmd/frostmail-wails/frontend`) Lodge's mail app again, in place of the
NSGo client's web build, so that the Linux desktop and Lodge show 1 UI.
It follows [plan 0020](0020-the-wails-client.md), which brought that UI
to the desktop, and ends what
[plan 0017](0017-nsgo-as-the-only-client.md)'s Phase 3.5 built. Nothing
that a release holds changes before Phase 3. "What is true today" below
is the state of 2026-12-03 before Phase 3; Phase 3's records say what
changed.

## What is true today (2026-12-03)

- Lodge serves the NSGo client's web build: `make web-build` builds it
  and its loader (`app/`) into `build/web`, `make deb` puts it in the
  `.deb`, and `make deb-check` refuses a React app's files.
- The React UI has its Lodge code (`src/lodge`, `src/rpc/transport/lodge.ts`),
  used when Vite's mode is `lodge`. A build in that mode compiles: `vite
  build --mode lodge --base /app/mail/` exited 0 and wrote `index.html`, 1
  stylesheet, 3 scripts and 7 font files, 1.5 MiB. Phase 1's test showed
  that build in a disposable Lodge, in headless Firefox (Phase 1, The
  record). No run has shown it in another browser, or in a Lodge that
  people use.
- `dev/lodge/nsgo-smoke.py` drives the NSGo build in a disposable Lodge in
  headless Firefox, and `dev/lodge/ui-smoke.py` the React build. The React
  app had no browser test of its own in this repository when it left
  (2026-11-26).
- The UI's calls of the desktop shell go through `src/shell/core.ts`; 17
  modules make them, and 9 modules outside `src/lodge` name `IN_LODGE`.

## Beside the suite kit

This is the original rollout brief, from 2026-12-03. Both React builds now
use Frostmail's local primitives and theme
([ADR-0073](../adr/0073-own-the-web-ui-primitives.md)).

At the time, frostui planned a shared kit for frostyard's Wails apps
([its plan](https://github.com/frostyard/frostui/blob/main/docs/plans/suite.md),
frostui's ADR-0015 to ADR-0017 and lodge's ADR-0027; frostui #114 and
lodge #127, both merged on 2026-12-03). This client was its first user.
Its planner's brief, which Brian passed on on 2026-12-03, set these rules:

- **The look** uses only what `@frostyard/lodge-ui` `ui/v0.7.0` has. This
  plan asks for no change of lodge's `ui/`; new look work belongs to
  frostui's `suite/web`.
- **No new generic control** (a dialog, a toast, a field, a palette) is
  built for Lodge, unless a row of Phase 2 needs one and the owner
  chooses it. One that is built holds nothing of mail: the kit's controls
  replace it later.
- **In Lodge's frame** the title bar shows no window buttons and window
  commands do nothing, as the kit's browser adapter will have it (Phase
  1, item 7).
- **This plan does not change** `Shell`'s generic method names, the quit
  protocol (`frostmail:quitting`, `QuitSaved`), the file-drop modes,
  `window.json`, the page policy, or the Flatpak's UI path (ADR-0067).
- **Phase 1's fixes stay small** in `frontend/src/shell`, which the kit's
  plan moves later (its P5-S10), and in the Go files its P5-S9 names. A
  rename, a move or a split of one of them is told to the maintainer
  before it is made.
- **The kit's first step here** (its P1-S8) re-pins the UI from
  `@frostyard/lodge-ui` to `@frostyard/frostui`: the package, the lock,
  the imports and the `@source` path. It and this plan's Phase 3 build
  from the same `frontend/package.json`. Neither waits for the other; the
  second to land builds the web build and the Flatpak's UI again.

## Phase 1 — The build runs in a disposable Lodge (M)

- `make lodge-ui-app` builds the UI in its Lodge mode into a directory of
  its own and stages it as Lodge's mail app (`build/lodge-ui/apps/mail`),
  beside `make nsgo-lodge-app`. `make web-build` and the `.deb` do not
  change.
- A browser test, `dev/lodge/ui-smoke.py`, drives the staged build in a
  disposable Lodge, in headless Firefox, on fixture mail, as
  `dev/lodge/nsgo-smoke.py` drives the NSGo build. Its first step is this
  test's design: what it asserts, by which element or message it sees
  each thing, and how it hides a page and puts another Lodge app in
  front.
- What the run finds wrong is fixed here: a shell call a page in Lodge
  still makes, a window that should be a route.
- **Done when:** the test passes 2 times on the staged build, and its
  record holds what it observed:
  1. **Mail shows.** The frame shows All Inboxes with the fixture's
     messages, read through `/app/mail/api`. The test reads the rows'
     subjects.
  2. **The reader frame is the narrow one.** With a message open, the
     reader's `iframe` has `sandbox="allow-popups
     allow-popups-to-escape-sandbox"` and `referrerpolicy="no-referrer"`,
     its page is on Lodge's content origin, and it holds 0 scripts.
     **The failure case:** the same test on a build whose frame is
     given `allow-same-origin` (1 changed line of
     `features/reader/ContentFrame.tsx`, not committed) passes item 1,
     reaches this assertion and fails on it.
  3. **Routes keep step.** Opening a message moves the shell's address to
     `/mail/…/message/<id>`. In a wide window the list stays beside the
     message, and the message's route takes the list's place in history
     (`lodge/shell.ts`; [specs/ui.md](../specs/ui.md), Narrow windows). In
     a narrow window, under 600 CSS pixels, the message is shown in the
     list's place, its route is pushed, and the shell's Back shows the
     list again. The test observes both, by the count of the shell's
     history entries before and after the message opens: the same count
     in a wide window, 1 more in a narrow one. This item first asked Back
     for the list in every window; the first run showed the wide window's
     rule, which is the spec's.
  4. **Windows are routes.** New Message shows Compose in the frame at
     `/mail/compose/<id>?fresh`, and no second window or tab opens.
  5. **Attendance follows the page, through a hide and a return.** maild
     counts a client attended from its `events.subscribe`, after a hello
     that names `frostmail-app`, until that connection closes
     (`rpcserver`, `countApp`), and a reminder goes to the desktop's or
     the page's notifications only while no client is attended
     (`internal/reminders`). `@frostyard/lodge-client` opens the socket
     only while the document is visible, and a hidden page sends no
     ping; its source says lodge ends a session after 90 s without a
     frame (`rpc.ts`). On 1 page that stays open, the test observes each
     of these, and its record holds the times it saw:
     1. the page visible: attended;
     2. the tab hidden: attended until the socket closes, then not
        attended;
     3. the tab visible again: attended again, on 1 connection;
     4. another Lodge app in front, with the tab still visible: whether
        maild still counts mail attended. The code read says it does:
        lodge-client and the UI's reminder announcement
        (`app/announce.ts`) read the document's visibility alone, where
        the NSGo build's bridge also reads lodge's `visible`. If the run
        shows that, it is a row of Phase 2's second part;
     5. the page closed: not attended.

     How the test reads maild's count is part of its design. **The
     failure case:** the same test on a build that pings from a hidden
     page too (a few changed lines of `rpc/transport/lodge.ts`, not
     committed) reaches step 2 and fails on it, because the socket never
     closes.
  6. **No desktop call leaves the page.** A call of the desktop shell is
     a fetch of `/wails/runtime` on the page's origin (`@wailsio/runtime`).
     In Lodge the app's content policy blocks that fetch (`connect-src`)
     before a request exists, so the browser's list of the page's
     requests never holds one. The test hears the fetch itself and the
     policy's block, with the page's errors, warnings and rejected
     promises, and finds none: during the steps above, again after the
     tab's return, and again with the second app in front. The frame
     stays 1 document through all of it. **The test hears from the
     moment the frame is found: a call or a warning during the page's
     start is not heard.** By the code, each call at the start is behind
     `isDesktop()`.
  7. **The frame has no window of its own.** The title bar shows no
     window buttons. A double click and a right click on the title bar,
     which on the desktop are the window's maximize and its menu, call
     the shell for nothing, show no menu, and leave the browser's window
     and the shell's address as they were. By the code, no other control
     of the page makes a window command in Lodge (`ToolbarContainer.tsx`,
     `shell/chrome.ts`).

### The test's design

`dev/lodge/ui-smoke.py TOOLS` builds maild and the fixture
(`tools/uifixture`) from the tree, starts Lodge's development build
(`lodge-e2e`) on a root of its own, with the staged app directory as its
`mail` app, and drives headless Firefox over WebDriver (`geckodriver`).
`make lodge-ui-smoke LODGE_TOOLS=DIR` runs it with `--attendance`.

- **What it sees each thing by:** the list's rows are `[role="option"]`
  elements with a message's id, and their third line is the subject; the
  reader is `iframe[title="Message"]`, read by its attributes and then
  from inside; the shell's address is WebDriver's; Compose is the New
  Message button, then a Subject field in the same frame, with the count
  of the browser's windows before and after.
- **A narrow window** is the browser's window set to 480 CSS pixels wide.
- **A hidden page** is the mail tab with a second tab opened in front of
  it. The page itself notes each change of its `visibilityState`, since a
  question to it over WebDriver would show the tab again.
- **Another Lodge app in front** is a second app staged in the same
  Lodge, `aside`: a manifest and 1 page, with no daemon. Lodge lists it as
  down and still shows its frame when its button is pressed. The test
  checks that mail's frame is kept and not drawn.
- **maild's count** comes from a debug line that `rpcserver` now writes
  at each change, `msg="attended apps" count=N`
  (`TestAttended` holds the line). The test starts maild with `-debug`
  and reads its log.
- **The failure cases** run the same test on another staged directory
  (`--staged DIR`, built with `make lodge-ui-app LODGE_UI_STAGE=DIR` from
  a tree with the change, which is then restored).
- **`--keep DIR`** keeps a run's Lodge root, for its logs, in a directory
  that does not exist yet or is empty. The test removes nothing there
  (`internal/lodge`, `TestUISmokeKeepRemovesNothing`).

### The record (2026-12-03)

On `55aee542` with this phase's changes, on the host, with Lodge's tools
as cached there (`lodgectl` names itself `ui/v0.7.0-dirty (6217d07)`;
`geckodriver` 0.37.1, Firefox 153.8.0esr, headless). The build was `make
lodge-ui-app`'s, 1.5 MiB.

**The test passed 2 times** in its final form, and both runs observed the
same. Earlier forms of the test passed 4 more times with the same
observations of items 1, 2, 4, 5 and 7; this table is the last 2 runs'.

| Item | What the run observed |
| --- | --- |
| 1 | 14 rows; the first 4 subjects were "Invitation: Release planning", "Re: Aurora launch checklist", "Standup moved to 10:30", "Your trip to Lisbon: itinerary". maild's log has a `client connected` line with `client=frostmail-app caller=session` |
| 2 | `sandbox="allow-popups allow-popups-to-escape-sandbox"`, `referrerpolicy="no-referrer"`, the page at `<content origin>/mail/r/<hash>.html`, its origin `null`, 0 scripts |
| 3 | the list at `/mail`; the message at `/mail/message/6` in the wide window, with the list's rows still shown and the shell's history at 1 entry before and after; in the 480 px window the page's Back button went to `/mail`, the row to `/mail/message/6` with the history from 1 entry to 2, and the shell's Back to `/mail` with the rows shown and no reader frame |
| 4 | `/mail/compose/1?fresh`, a Subject field in the frame, 1 browser window before and after |
| 5 | see below |
| 6 | 0 calls of the desktop shell (no fetch under `/wails/`, no block by the content policy), 0 errors, warnings and rejections, 1 document (`/app/mail/`): during the steps, after the tab's return, and with the second app in front |
| 7 | 0 window buttons; after the double click and the right click: no call of the shell, no warning, no menu, the same window and address |

Item 5, by maild's log and the test's clock:

| Step | Run 1 | Run 2 |
| --- | --- | --- |
| 1. visible | count 1 | count 1 |
| 2. the tab hidden | count 0 after 91 s (the test's clock, from the second tab's opening) | count 0 after 90 s |
| 3. visible again | count 1 after 1.1 s; the counts in order were 1, 0, 1, and the page saw `visible`, `hidden`, `visible`; maild logged 2 connections of `frostmail-app` in the run, 1 before the hide and 1 after | count 1 after 0.9 s; the same counts, visibility and connections |
| 4. a second app in front for 100 s | mail's frame kept, not drawn, hidden by the shell's `section`; the count stayed 1 | the same |
| 5. the page closed | count 0 at the test's first reading after the page left | the same |

What step 4 shows: **with another Lodge app in front, maild still counts
mail attended,** for the 100 s the test waited. A reminder then goes to
mail's page, which is not drawn, and not to a notification. It is a row
of Phase 2's second part. The test records the count there and does not
fail on it.

What the runs do not show: how long a hidden page stays attended on
another browser, or with lodge's own limit changed (the 6 full runs saw
90 or 91 s on the test's clock); a hidden page in a browser that freezes
background tabs; a phone; a call of the shell or a warning during the
page's start (item 6).

**The failure cases,** each on a build from a tree with the change, which
was not committed:

1. **The reader frame with `allow-same-origin`** (1 changed line of
   `features/reader/ContentFrame.tsx`): the run passed items 1 and 7 and
   failed on item 2's first assertion, `the reader frame's sandbox is
   'allow-same-origin allow-popups allow-popups-to-escape-sandbox'`.
2. **A page that pings while hidden** (3 added lines of
   `rpc/transport/lodge.ts`, an `rpc.ping` every 20 s whatever the
   visibility): the run passed items 1 to 4, 6 and 7 and step 1 of item
   5, and failed on step 2 after its 240 s, `Timed out waiting for the
   hidden page no longer attended`. maild's count stayed 1 from the
   page's subscribe until the failed test ended, 242 s later.
3. **A message's route pushed in a wide window** (1 changed line of
   `lodge/shell.ts`, `replace: false`): the run passed items 1, 7 and 2
   and failed on item 3, `opening a message in a wide window took the
   shell's history from 1 entries to 2: its route must replace the
   list's`.
4. **A call of the desktop shell when the page returns** (5 added lines
   of `rpc/transport/lodge.ts`: on `visibilitychange` to visible, the
   shell's `badge`, with its failure caught): the run passed every step
   before the tab's return and failed on item 6's reading after it, `the
   page called the desktop shell after the tab's return: ['fetch
   http://127.0.0.1:45355/wails/runtime', 'blocked by connect-src:
   http://127.0.0.1:45355/wails/runtime']`.

Cases 1 and 2 ran on the test's first form, and case 3 on its form before
item 6's change; the assertions they failed on did not change after.

**What the runs found, and what changed:**

- No fix of the UI was needed: no page in Lodge called the desktop
  shell, and no window opened in place of a route, in the steps the test
  takes. The steps are the 7 items; the rest of the UI in Lodge is Phase
  2's and Phase 4's.
- **In Lodge a call of the desktop shell cannot leave the page:** the
  app's content policy blocks the fetch, and the caller gets a network
  error (case 4, and a probe that sent the fetch by hand).
- **Item 6 was first read wrong.** The test's first form looked for a
  request under `/wails/` in the browser's list of the page's requests,
  and this record said that list covered the document from its start.
  Case 4 passed on that form: the policy blocks the fetch, so the list
  never holds it. The test now hears the fetch and the block, and case
  4 fails on it. The 2 passing runs above are of that form.
- The test's own first form was wrong 2 more times, and this plan with
  it: item 3 (above), and item 7, whose first check took the page's
  block of the browser's own menu, which it does everywhere outside a
  text field (`MainWindow.tsx`), for a window menu.
- **The review of `0da3a1cc`** (openbotgit[bot], 3 points) changed the
  test: `--keep` cleared the directory it was given, and now removes
  nothing; item 3 checked the wide window's layout and not its history
  rule (case 3); item 6 was not read through the attendance steps (case
  4).
- maild got its debug line, in `internal/rpcserver`. Nothing under
  `cmd/frostmail-wails` changed.

## Phase 2 — The comparison (S)

- A table in this plan, read from the code and seen in Phase 1's test
  where it can be, in 2 parts:
  1. **Plan 0017's 11 items** (Phase 3.5, "What the React app did that
     the NSGo web build does not"): for each, what the React build does
     today, and how that was seen.
  2. **What the NSGo web build does that the React build does not:** what
     NSGo's build gained since 2026-11-26, and what the desktop has from
     its Go shell that a browser has not (GTK's menus, the save dialog,
     thumbnails, spelling in the system's languages), with what the React
     build shows in each one's place in Lodge.
- What happens to a browser's old `mail:` local-storage keys, and to the
  NSGo build's.
- **Done when:** the table is in the plan with a row for each item, each
  row says how it was observed or that it was read in the code alone, and
  the owner has said which rows are built before the switch.

### The comparison (2026-12-03)

The table, and under it the owner's choice of rows, which closed the
phase. "Seen" is Phase 1's test, in
headless Firefox in a disposable Lodge (Phase 1, The record). "Read" is
the code alone, on `55aee542`: the React UI under
`cmd/frostmail-wails/frontend/src`, the NSGo client under
`cmd/frostmail-nsgo`, the loader under `app/src`. No row was tried by a
person in a browser.

**Part 1: plan 0017's 11 items.** Each is a thing the NSGo web build
lacked on 2026-11-26.

| # | The item | The React build | How |
| --- | --- | --- | --- |
| 1 | A due calendar reminder notifies a hidden page | In part. While the tab is hidden and its socket is still open: a browser notification for each due reminder not announced before, whose click opens the reminders (`app/announce.ts`, `remind`). The event comes over the page's socket, which a hidden page loses (item 8): a reminder that falls due after that is not notified until the page is seen again (Part 2, row M). Not while another Lodge app is in front: Part 2, row A | Read. No test of the UI covers it. Not seen: the fixture has no due reminder, and headless Firefox grants no notification |
| 2 | A notification's click brings Mail forward in Lodge | Yes: `lodge.open("/mail" + route)` (`app/announce.ts`, `show`) | Read; `announce.test.ts`, for a new mail's note. No click was made in a browser |
| 3 | The reader frame's narrow `sandbox` and its `referrerpolicy` | Yes | Seen: item 2 |
| 4 | Links of mail's own UI open through the shell | Yes: `lodge.open`, by `openOutside` (`ReaderContainer.tsx`, `openLink`; `settings.ts`, `openInBrowser`). An unsubscribe page still opens after `message.unsubscribe` answers, not in the click | Read. Whether a browser blocks that tab was not tried, as on 2026-11-26 |
| 5 | Files dropped on Compose are attached | Yes: outside the desktop the page takes the drop and sends the bytes (`ComposeWindow.tsx`, `draft.attachData`) | Read. No drop was made in a browser |
| 6 | `/compose/<id>?fresh` | Yes: the route has it, and a new draft closed untouched is deleted (`ComposeWindow.tsx`) | Seen: item 4, the route. The delete at close: read |
| 7 | Raw Source has its own Save As | Yes: the whole message, as a download from the content route (`RawSourceSheet.tsx`, `saveMessage.ts`) | Read; `RawSourceSheet.save.test.tsx` |
| 8 | The socket closes for a hidden page | Yes: maild's count was 0 after 90 or 91 s hidden, in each run | Seen: item 5, steps 2 and 3 |
| 9 | maild counts the client as the app | Yes: the hello names `frostmail-app`, and maild's count follows it | Seen: items 1 and 5 |
| 10 | The saved layout | The React build keeps it under `mail:frostmail.ui`, the key and the 8 kept fields of the React app that left on 2026-11-26 (`data/stores.ts`, compared with `29e5865f`) | Read. See "Old keys" below |
| 11 | Tests | 323 test files under `frontend/src` run in `make wails-ui-check`, 3 of them of `src/lodge`; the browser path is Phase 1's test | Counted. The rows of [parity.md](../specs/parity.md) were not read again for this table |

**Part 2: what the NSGo web build does that the React build does not,
and what the desktop's shell does that a browser cannot.**

| Row | The thing | The NSGo web build | The React build in Lodge | How |
| --- | --- | --- | --- | --- |
| A | A due reminder while another Lodge app is in front | A notification: its bridge's `hidden` is true when the tab is hidden or lodge's `visible` is false (`app/src/notices.ts`) | None: `app/announce.ts` reads the document's visibility alone, and the reminders open in mail's frame, which is not drawn. maild still counts mail attended | Read; the count is seen: item 5, step 4. `@frostyard/lodge-client` gives the page lodge's `visible` |
| B | maild's activity (ADR-0055) | The Activity module, from the navigation's foot (`shell.go`, `activity.go`) | None: the Activity window is the desktop's, and its lines come from the Go shell's formatter (`activity.ts`, `Shell.ActivityLines`) | Read |
| C | Verify an account (`account.verify`) | In an account's dialog (`accounts.go`) | Not called. On the desktop the owner left it out for good (plan 0020, Phase 3, row 7) | Read |
| D | The palette lists mailboxes to go to | Yes (`palette.go`) | Commands only. On the desktop the owner left it out for good (plan 0020, Phase 3, row 13) | Read |
| E | A confirmation (delete a mailbox, a contact, a draft, a rule, an account, a snippet, an address; close without saving) | NSGo's alert dialog (plan 0016, Phase 4a) | The browser's own `window.confirm`, with its OK and Cancel (8 places, each `isDesktop() ? ask(...) : window.confirm(...)`). The desktop has GTK's alert | Read |
| F | Menus | NSGo's | A React menu, where the desktop has GTK's (`shell/ContextMenu.tsx`, `nativeMenus`); originally from lodge-ui, now local ([ADR-0073](../adr/0073-own-the-web-ui-primitives.md)) | Read |
| G | Save an attachment or a message | A download | A download from Lodge's content route (`?download=1`), where the desktop has GTK's save dialog | Read |
| H | A thumbnail of an image attachment | None (`platform_web.go`, `partThumbnail`) | None: the desktop's shell draws it (`ReaderContainer.tsx`) | Read |
| I | Spelling in Compose | Not read | The browser's own, in the browser's languages (the `spellcheck` attribute), where the desktop's shell sets the system's languages | Read |
| J | Attach a file | A file picker | A file input, and a drop (Part 1, item 5), where the desktop has GTK's file chooser | Read |
| K | The message text size, and the appearance choice | Neither on the web: both settings are the desktop's (`settings_view.go`, `desktopServer`) | Neither: the text size is the desktop's (`SettingsWindow.tsx`), and the look follows Lodge's theme (`lodge/shell.ts`) | Read. No difference |
| L | Get Mail in the Mail toolbar (NSGo's since 2026-12-01) | Yes | Yes (`Toolbar.tsx`) | Read. No difference |
| M | A reminder that falls due after the tab has been hidden a while | A notification: its socket stays open, with a ping every 30 s whether the page is visible or not (plan 0017, Phase 3.5, item 8), so the event reaches a hidden tab | None once the socket is gone. lodge-client pings only a visible page, lodge ends the session, and the page reconnects only when it is visible again. maild's count was 0 after 90 or 91 s hidden (item 8). No event reaches the tab after that, so no notification is made at the due time | The React side is seen for the socket (item 5, steps 2 and 3) and read for the reminder. The NSGo side is read; how long a browser lets a hidden tab's timer run was not observed |
| N | A URL for Calendar, People and Tasks | Yes: `/mail/calendar`, `/mail/people` and `/mail/tasks` go into Lodge's history and open their module (`cmd/frostmail-nsgo/routes.go`, `location` and `applyRoute`), and so does `/mail/activity` (row B) | The same 3 routes, built with the switch (`lodge/routes.ts`, `lodge/shell.ts`). Before that the module was not in the route, and each of those URLs showed All Inboxes. `/mail/activity` shows All Inboxes: the build has no Activity (row B) | The React side is seen in a browser (the switch's record, item 8). The NSGo side is read |

What only a desktop has, and neither web build shows: the window's kept
size, the tray, the launcher's count, the Server pane, `--reply-message`,
the quit that waits for a draft's save. In Lodge the unread count is
lodge's own badge, from maild's `/health`.

**Old keys.** A browser that used the React app before 2026-11-26 still
has `mail:frostmail.ui`, and the React build reads it again: the same key
and the same fields, so its old layout returns. The NSGo build's keys
(`nsgo:org.frostyard.Frostmail:`) are not read, and nothing removes them.
Proposed: leave both as they are. The old layout is the same store's, and
the NSGo keys are a few values of 1 origin that no code reads.

**What was proposed to the owner.** Rows C and D follow his word for the
desktop unless he says otherwise for Lodge. Row A is the 1 thing the
React build takes away from what Lodge's users have today that a small
change gives back (`app/announce.ts`, with lodge's `visible`; no file of
the suite kit's plan). Rows B and E need a new window or a new generic
control, which this plan leaves to the kit (Beside the suite kit). Rows F
to J are how a browser does what the desktop's shell does.

**Row M was not in the table when the owner chose.** A review of the
table found it afterwards (frostmail#491, 2026-12-03): Part 1's item 1
said a hidden tab is notified, and item 8 that its socket closes, and
the 2 were not read together. Row M follows from ADR-0068's decision,
point 2: the React build's socket opens only while the page is visible,
and a hidden page sends no ping. Giving a hidden tab its reminders
means keeping its socket, which changes that point and what maild
counts as attended. It was the owner's to decide, and he left it as it
is (The owner's answers, 2026-12-03): no change builds it.

**Row N was not in the table either.** A review of the switch found it
(frostmail#493, 2026-12-03): the NSGo build gave each module a URL, and
the React build read those URLs as All Inboxes, so a bookmark or a
history entry of Calendar, People or Tasks would have opened the mail.
It is built with the switch, since it keeps what Lodge's users have and
changes no decision. `/mail/activity` is the 1 module URL that still
shows All Inboxes, with row B.

### The owner's choice (2026-12-03)

Asked which rows are built before the switch, with row A only, none, or
another set as the answers, Brian said: **"Row A only"**.

- **Row A is built before the switch** (Phase 3's first item; built
  2026-12-03, Phase 3, Row A's record).
- **Rows B to J are not built before the switch.** Rows C and D stay as
  on the desktop, where he left them out for good. Rows B and E are not
  decided beyond that: they wait for the kit, or for his word.
- **The old keys** were not asked about apart from the rows. They stay
  as they are, which needs no change.
- **Row M was not put to him:** it was written after his answer. His
  choice covers rows A to L. Asked later the same day, he left row M as
  it is (The owner's answers): it is a difference of the switch.
- **Row N was not put to him** either: it was written after his answer,
  in the review of the switch, and built with the switch without a word
  of his for it. It keeps URLs the NSGo build made. It is his to take
  back.

## Phase 3 — The switch (M)

- **Row A, the 1 row Phase 2 chose:** a due reminder notifies while
  another Lodge app is in front. The page counts itself hidden when the
  document is hidden or lodge's `visible` is false, as the NSGo build's
  bridge does (`app/src/notices.ts`). It is a change of its own, before
  the switch's.
- `make web-build` builds the React UI in its Lodge mode into `build/web`;
  the `.deb` holds it. `make deb-check` requires its files and refuses
  the NSGo build's (`nsgo.json`, a `.wasm` file).
- The loader (`app/index.html`, `app/src/`), the NSGo client's `js/wasm`
  build and its web files, and `dev/lodge/nsgo-smoke.py` go; Phase 1's
  test takes `--deb`. `app/notify` stays.
- **Every caller of the NSGo web build changes with it,** so that none is
  left on a build that is gone:
  - `make nsgo-test` no longer compiles the NSGo client for `js/wasm`;
  - `make nsgo-lodge-app` goes, and CI's job "Desktop app (Linux e2e,
    cross-builds)" no longer calls it (`.github/workflows/ci.yml`, "Build
    the Lodge app with the shared client");
  - `make lodge-ui-app` stages `make web-build`'s output;
  - `make ui-check` goes with `app/src/`, and CI's job "App UI (make
    ui-check)" keeps its name, which is a required check of the branch
    (2 rulesets, read on 2026-12-03), and runs the React UI's checks
    (`make wails-ui-check`) and `make lodge-ui-app` in the loader's
    place. **A required check so runs the Lodge-mode build:** that job,
    and "Snapshot .deb (make deb)", which runs `make web-build` and
    `deb-check`. "Wails client (UI checks, live window)" is in no
    ruleset, so the Lodge build is not left to it. The owner changes no
    rule; renaming the check is his, later.
- The browser test has no CI run, as `dev/lodge/nsgo-smoke.py` has none:
  it needs Lodge's tools, a geckodriver and a Firefox. It runs by hand,
  as `make lodge-ui-smoke` (Open questions holds Phase 1's answer).
- [specs/lodge-app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/specs/lodge-app.md#the-web-build) and
  [design/app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/design/app.md) describe the React build.
  `.github/risk-paths.json` and `.github/dependabot.yml` follow the files
  that moved.
- **Done when:**
  0. **Row A.** A test of the UI gives the page a `calendar.reminders`
     event with a count above 0 and the fixture's due reminders, in 3
     states, and observes the notifications the page makes: the document
     visible and lodge's `visible` true, none; the document hidden, 1 for
     each due reminder; the document visible and lodge's `visible` false,
     1 for each, and none more when the same event comes again. **The failure case:** the same test on
     `app/announce.ts` without the change fails on the third state's
     assertion. No browser shows it: the fixture has no due reminder, and
     headless Firefox grants no notification. Phase 4 asks the owner what
     he saw of it.
  1. `make deb-check` passes on the new `.deb`. **The failure cases:** it
     fails on a `.deb` made with the NSGo web build in `build/web`, and
     names the file it refuses; and it fails on a `.deb` made with the
     desktop's build of the same UI in `build/web`, and names the script
     and the style sheet that are not under `/app/mail/`.
  2. Phase 1's test with `--deb` passes 2 times on what that `.deb`
     installs, with the same 7 observations in its record, and an 8th
     since the review of the switch: `/mail/calendar`, `/mail/people`
     and `/mail/tasks`, entered directly and reloaded, each show their
     module with that address. **The failure case:** on a build without
     the modules' routes the test fails on that item, and names the
     module shown and the address.
  3. CI's snapshot `.deb` job builds the package with the new web build.
  4. No workflow and no make target names the NSGo web build. A test of
     `internal/workflowcheck` holds it. **The failure case:** the test
     fails on a `ci.yml` that still calls `make nsgo-lodge-app`, and on a
     Makefile whose `nsgo-test` still builds for `js/wasm`.

### Row A's record (2026-12-03)

**The change.** `app/announce.ts` has `pageHidden`: the document is
hidden, or the page's lodge connection says `visible` is false. The
`calendar.reminders` handler asks it where it read the document's
visibility alone. Outside Lodge the page has no lodge connection, so the
desktop's rule is the same as before. No file of the suite kit's plan
changed, and no call of the shell.

**The click** (`showReminders`). A review found that the notification's
click closed the reminders in Lodge (frostmail#492). The main window
opens them on the same event, as the frame's route `/reminders`, behind
another app too. The click asked the shell for the mail's own route, and
the shell's `navigate` to it closed them; with Compose or Settings in
the frame it closed that window and showed no reminders. The click now
asks the shell for `/mail/reminders`, after it opens them in the frame.
With a window the person is in, it asks for that window's route and
leaves it: the reminders never cover one (`reminders.ts`). The React app
before 2026-11-26 had the same fault for a hidden tab.

**The test,** `app/announce.reminders.test.ts`, on the mock's fixture,
which has 2 due reminders (`reminder-standup`, `reminder-review`), with
a stand-in for the browser's `Notification`. It passed, 5 of 5:

| The state | What the test observed |
| --- | --- |
| The document visible, lodge's `visible` true | `pageHidden()` false; after the event the page did not read the due reminders, and made 0 notifications |
| The document hidden, lodge's `visible` true | 2 notifications, tagged `reminder:reminder-standup` and `reminder:reminder-review` |
| The document visible, lodge's `visible` false | `pageHidden()` true; the same 2 notifications. After the same event again, the page read the due reminders a second time and the notifications were still those 2 |
| The same, then a click on the first notification, in a build that is not Lodge's | `lodge.open("/mail/")`, and the reminders opened as a window named `reminders` at `#/reminders` |
| The document visible, no lodge connection | `pageHidden()` false; the page did not read the due reminders |

**The click in Lodge's build,** `app/announce.reminders.lodge.test.ts`,
with `IN_LODGE` true, the page wired by `wireShell`, and a stand-in
shell that does what lodge's does with `lodge.open`: it sends `navigate`,
as a later task, when the route differs from the one mail last reported.
It passed, 3 of 3:

| Before the click | After it |
| --- | --- |
| The main window's `watchReminders` had opened the reminders, behind another app | The frame still shows the reminders, the shell's route is `/reminders`, and the 1 call was `lodge.open("/mail/reminders")` |
| The frame shows the mail | The frame shows the reminders, and the shell's route is `/reminders` |
| Compose is open in the frame | Compose is still open, the shell's route is `/compose/5`, and the 1 call was `lodge.open("/mail/compose/5")` |

With the click as it was (`show()`, then `openReminders()`), the first
failed on `expected null to deeply equal { kind: 'reminders' }` and the
third on `expected null to deeply equal { kind: 'compose', draftId: 5,
…(1) }`: the frame showed no window. The second passed, as it did
before.

**The failure case.** With the handler's condition put back to
`document.visibilityState === "hidden"`, the same file failed 2 of 5: the
third state, on `expected [] to deeply equal [ 'reminder:reminder-standup',
…(1) ]`, and the click, on `expected 0 to be greater than 0`. The other 3
passed.

**The gates,** on the change: `make wails-ui-check` (325 files, 1866
tests passed, 1 skipped, with the click's tests), `make wails-build`,
`make wails-test` and `make wails-live` exited 0. `make lodge-ui-app` built the Lodge build
with the change, and `dev/lodge/ui-smoke.py --attendance` passed 1 time
on it with the 7 observations of Phase 1's record: 0 calls of the
desktop shell, 0 errors and warnings, and maild's count stayed 1 through
100 s with the second app in front.

**What this does not show:**

- **No browser showed a reminder's notification, or its click.** The
  browser test's fixture has no due reminder, and headless Firefox
  grants no notification. The click's test runs against a stand-in
  shell, not lodge's. Phase 4 asks the owner what he saw.
- **A click on a new-mail notification** still asks the shell for the
  message's route, which closes a window open in the frame. It was not
  changed.
- **Lodge's `visible` in a real shell was read, not observed.** The
  shell sends `visible` straight after `init` when a frame is ready
  (`@frostyard/lodge-client`, `shell.ts`), and the client's flag is false
  before it. No run measured the time between the 2, or whether an event
  can reach the page in it.
- **maild's count is as before:** it still counts mail attended while
  another Lodge app is in front (Phase 1, What the runs found). Row A
  changes the page's notification of a due reminder only.

### The switch's record (2026-12-03)

**What changed.** `make web-build` builds the React UI in its Lodge mode
into `build/web`, and `make deb` packages it. Gone: the loader (`app/`'s
`index.html`, `src/`, its `package.json` and lockfile), the NSGo client's
3 `js/wasm` files and its `web` target (`nsgo.yaml`),
`dev/lodge/nsgo-smoke.py`, `make nsgo-lodge-app`, and `make ui-check`,
`ui-test`, `ui-vitest` and `ui-fmt`. `app/notify` stays. The callers:

- `make nsgo-test` builds nothing for `js/wasm`.
- CI's job "Desktop app (Linux e2e, cross-builds)" stages no web build
  and installs no Node.
- `make lodge-ui-app` stages `build/web`.
- CI's job "App UI (make ui-check)" keeps its name and runs `make
  wails-ui-check`, then `make lodge-ui-app`, where it ran the loader's
  checks.
- The task runner's UI gate is `make wails-ui-check`, for a card that
  touches `cmd/frostmail-wails/frontend/` (`tools/taskrun`,
  `opencode.json`, `docs/tasks/EXECUTOR.md`).
- `.github/risk-paths.json` names the React UI's Lodge bridge where it
  named the loader's, and Dependabot's npm entry has the UI's directory
  alone.

**The required checks.** "App UI (make ui-check)" is a required check in
2 of the repository's rulesets ("frostyard: required checks" and
"required checks", read on 2026-12-03), and "Wails client (UI checks,
live window)" is in neither. So the job keeps the name, and 2 required
checks run the Lodge-mode build: it, and "Snapshot .deb (make deb)". The
name says `make ui-check`, a target that is gone:
`internal/workflowcheck`'s guard passes a workflow's `name:` lines for
it, and still fails on a `run:` line that calls the target. The owner
changes no rule. Renaming the check, and adding "Wails client" to the
rules, are his, later.

**Done when, item by item:**

| Item | What was observed |
| --- | --- |
| 1. `make deb-check` on the new `.deb` | `make deb` at `34eb7f98`, which holds row A, its click and the review's 2 fixes (below), built `frostyard-maild_0.0.0-34eb7f98-snapshot_amd64.deb` (sha256 `35b60229…158271`), and its `deb-check`, with the page's check, said the package is ok |
| 1, the failure case | On `665bec4d`'s tree, whose `deb-check` recipe is the same: with the NSGo web build of `30ae4bdf` (the commit before the switch, built by its `make web-build`) in `build/web`, `make deb` exited 2 at `deb-check`, with 6 errors: no `assets/index-*.css`, no `assets/*.woff2`, and `nsgo.json`, `assets/app.6b822b7059.wasm`, `assets/nsgo.455f930283.js` and `assets/wasm_exec.0c949f4996.js` each named as a file the package must not hold |
| 1, the second failure case | With the desktop's build of the UI (`make wails-ui`) copied into `build/web`, `make deb` exited 2 at `deb-check`, with 2 errors: `index.html loads /assets/index-NN8YIhZ_.js, which is not under /app/mail/`, and the same for `/assets/index-trzBEwKa.css` |
| 2. Phase 1's test with `--deb` | `dev/lodge/ui-smoke.py --deb` with `--attendance` passed 2 times on that `.deb`, whose maild served its web build, with the 8 observations (below) |
| 2, the failure case | On the staged build of `ff00e212`, without the modules' routes, the test failed at item 8: `at /mail/calendar the module shown is 'Mail', after a reload 'Mail', and the shell's address is /mail` |
| 3. CI's snapshot `.deb` job | The check "Snapshot .deb (make deb)" passed on the pull request's head, `b3ae0109` (frostmail#493), and so did "App UI (make ui-check)", which runs `make lodge-ui-app`. Their logs were not read |
| 4. No workflow and no make target names the NSGo web build | `TestNothingCallsTheNSGoWebBuild` (`internal/workflowcheck/webbuild_test.go`) read the Makefile and 5 workflows and passed |
| 4, the failure cases | On `665bec4d`'s tree: with the step `run: make nsgo-lodge-app IN_NSL='sh -c'` back in `ci.yml`, the test failed and named `ci.yml:209`; with `GOOS=js GOARCH=wasm go build` back in `nsgo-test`'s recipe, it failed and named `Makefile:398`. On `ff00e212`'s tree: with `run: make ui-check IN_NSL='sh -c'` in place of `make wails-ui-check`, it failed and named the 2 `run:` lines, `ci.yml:240` and `ci.yml:275`, and not the job's `name:` line, `ci.yml:260`. `TestNSGoWebBuildCallers` holds both lines, the old `web-build` recipe and the loader's targets as cases, with comments and the React build's lines as the cases that must pass |

**The 2 runs on the `.deb`,** in headless Firefox 153.8.0esr:

| Item | Run 1 | Run 2 |
| --- | --- | --- |
| 1 | 14 rows; the fixture's subjects | the same |
| 2 | `sandbox="allow-popups allow-popups-to-escape-sandbox"`, `referrerpolicy="no-referrer"`, the page's origin `null`, 0 scripts | the same |
| 3 | `/mail`, `/mail/message/6`; history entries wide 1 then 1, narrow 1 then 2; Back to `/mail` | the same |
| 4 | `/mail/compose/1?fresh`, 1 window | the same |
| 5 | hidden, not attended after 90 s; attended 1.1 s after the return; counts 1, 0, 1; a second app in front 100 s, the count stayed 1; closed, 0 | 90 s; 1.1 s; the same |
| 6 | 0 calls of the desktop shell, 0 errors and warnings, 1 document; the same after the return and with the second app in front | the same |
| 7 | 0 window buttons; nothing from a double click or a right click on the title bar | the same |
| 8 | `/mail/calendar`, `/mail/people` and `/mail/tasks`: entered directly, the module bar showed Calendar, People and Tasks pressed; after a reload the same, each with its own address. The module bar's Mail took the address to `/mail`, and Back to `/mail/tasks`, with Tasks shown. 0 errors, warnings and shell calls there | the same |

In these 2 runs item 6's line listed 7 documents: the 1 of the steps,
which item 6 read, and the 6 of item 8's entries and reloads, since the
line was printed from the list at the end. The test now prints item 6's
own; no run has shown that line yet.

2 earlier `.deb`s passed the first 7 items 2 times each with the same
observations: of `665bec4d`, before row A's click was merged in (0.9 s
and 1.1 s at the return), and of `ff00e212`, before the review's fixes
(1.1 s and 1.1 s).

**After the review of the switch** (frostmail#493, 2026-12-03), 2 fixes
in `34eb7f98`:

- **The modules' URLs** (Phase 2, row N). `lodge/routes.ts` and
  `lodge/shell.ts` put the module in the route. On the route code as it
  was, 5 of `lodge/shell.test.ts`'s 12 cases failed: the 3 direct
  entries on `expected 'mail' to be 'calendar'` (and `'people'`,
  `'tasks'`), and the 2 of a module pushed and of a module under a
  window on the routes reported. Item 8 above is the same in a browser.
- **The page's base.** `deb-check.py --page` reads the entry page (item
  1's second failure case). `TestDebCheckFailsAnotherWebBuild` feeds the
  check 13 bad packages, 7 of them pages, and each failed on its own
  error. The checker's web tests had still been the NSGo build's (a
  `.wasm` file required, a font refused), which the switch had missed.

**The other gates,** on `34eb7f98`'s tree: `make verify` exited 0.
`make wails-ui-check` (325 files, 1872 tests passed, 1 skipped), `make
wails-build`, `make wails-test` and `make wails-live` exited 0. `make
lodge-ui-app` staged `build/web`. `make nsgo-test`, `make nsgo-build`
and `make nsgo-build-windows` exited 0 on `ff00e212`'s tree, after the
client's web files went; no file of the NSGo client changed since. `TestWebBuildIsTheReactUI` holds the
recipes of `web-build`, `lodge-ui-app` and `deb-check`, and
`TestUISmokeDebNeedsAFile` the `--deb` argument's check.

**What this does not show:**

- **No person used the build in a browser.** Phase 4 is that.
- **`release.yml` has not built it.** The pull request's jobs built it
  (item 3). `release.yml`'s build runs at the next tag, and no run
  exercises it before a tag.
- **No release holds it.** The `.deb` of the next release is the first.
- **The NSGo client keeps its stubs of the web's hooks:** `pageHidden`
  and `showInLodge` answer false, and `desktopServer` and `dragRows` are
  true, in a client that Windows alone has. They were left as they are.
- **The specs' text for the React build** (`specs/lodge-app.md`, The web
  build) is the text of 2026-11-26 brought up to date by reading the
  code. The 8 items above are what a browser showed of it.
- **Inside a module, nothing is in the route:** a day of the calendar, a
  contact or a task is not kept by a reload, as before.
- **The module's route in a narrow window,** and with Compose open over
  a module in a browser, were not driven: the unit tests hold the
  second.

## Phase 4 — On the owner's Lodge (S)

- The snapshot `.deb` of Phase 3's commit is installed on the owner's
  Lodge, with the `.deb` before it kept as the way back (ADR-0068).
- What he finds wrong is fixed here, before a release holds the build.
- The release steps do not change: a candidate, `make bump`, the release
  ([plan 0013](0013-m6-the-standalone-desktop-flatpak.md)).
- **Done when:** the owner says, of a named build, that he read and sent
  mail with it in Lodge in a browser, and the record holds his words. The
  record also says what he saw of each of these, or that he did not try
  it: a narrow window or a phone, a notification and its click, an
  attachment opened and saved, a link in a message, a second Lodge app
  in front while mail arrives, a due reminder while a second Lodge
  app is in front (row A), and a reminder that falls due while the tab
  has been hidden for more than 2 minutes (row M).

### The install's record (2026-12-03)

Asked whether to start the phase by installing main's snapshot `.deb` on
his Lodge, Brian said: "Yes, install it".

**The build.** `make web-build` and `make deb` at main's `39ef19dc`, the
merge of the switch (frostmail#493), built
`frostyard-maild_0.0.0-39ef19dc-snapshot_amd64.deb` (sha256
`2f787db4…a46c89`), which `deb-check` passed. `dev/lodge/ui-smoke.py
--deb` with `--attendance` passed 1 time on it before the install, with
the 8 observations of the switch's record (attended 0.9 s after the
return).

**The install,** by hand, as the host's unit is in `/etc`
([specs/lodge-app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/specs/lodge-app.md), Hand deploy, the first
case), at 17:40 UTC: the `.deb`'s `maild`, `mailctl` and app directory
took the place of the installed ones, and `/etc` was left as it is.
maild was stopped for 17 s. Before it the host had maild
`0.0.0-f8f26e8f-snapshot`, installed on 2026-11-27, with the NSGo web
build.

**The way back** is a root-only archive on the host, made with maild
stopped: the store, the 2 binaries and the app directory as they were
(242 MB). Main's maild has 1 store migration that the old one lacks
(`0024_draft_copy_tags.sql`, in `v0.13.0`), so going back restores the
archive's store with its binaries; mail that came after the install
syncs again.

**What was observed after it:**

- `frostmail.socket` and `frostmail.service` were active, with 0
  restarts, and `maild --version` said `0.0.0-39ef19dc-snapshot`.
- After `lodgectl reload`, `lodgectl apps` listed `mail` at
  `0.0.0-39ef19dc-snapshot`, up, with `content,contentLinks,mcp`; Notes,
  Bookmarks and Porter were up as before.
- The installed page names its script and style sheet under
  `/app/mail/assets/`, and the directory has no `nsgo.json`.
- `mailctl account list` printed 4 lines before and 4 after.
- maild's journal had 7 lines of maild's in the 16 s from its start:
  the sealed secrets read, new mail announced to clients for want of a
  session bus, lodge's app socket served, `maild started` with the
  version, and 3 lodge sessions started. None was at WARN or ERROR.
- Lodge's shell, opened in a browser, showed the Mail app's button with
  an unread count, and Mail's frame.

**What this does not show:**

- **Nothing inside the frame was read on the owner's Lodge.** A
  script's read of the frame needed an approval that nobody gave. No
  message was opened and nothing was sent.
- **The migration's own line was not looked for** beyond a search of
  the journal for "migrat", which found none; maild started and listed
  the accounts.
- **The phase's "Done when" was open** at the install: the owner's
  words on the build, and what he saw of each listed thing (below).

### The owner's words (2026-12-03)

After the install, of the build on his Lodge (`0.0.0-39ef19dc-snapshot`,
the only one installed there since), Brian wrote: "tried on desktop and
phone, notification (and reminder) work, attachment saved. link opens.
did not wait for mail arriving or reminder checks."

| The "Done when" asks | His words |
| --- | --- |
| That he read and sent mail with it in Lodge in a browser | "tried on desktop and phone". He did not say that he read or sent a message |
| A narrow window or a phone | Tried on a phone |
| A notification and its click | "notification (and reminder) work". He did not say what a click did |
| An attachment opened and saved | "attachment saved". He did not say that he opened one |
| A link in a message | "link opens" |
| A second Lodge app in front while mail arrives | Not tried: "did not wait for mail arriving" |
| A due reminder while a second Lodge app is in front (row A) | Not tried: "did not wait for … reminder checks". A reminder's notification worked; he did not say where mail was then |
| A reminder that falls due while the tab has been hidden for more than 2 minutes (row M) | Not tried, by the same words |

He named nothing wrong then, and the phase stayed open: those words do
not say that he read and sent mail, which the "Done when" asks first.

Asked whether he read and sent a message, he wrote: "read and sent a
message. one bug: I can't select my gmail account as send-from, it's not
an option no matter where I am when I click on the compose button.
Probably pre-existing bug though. close p4, file the issue, let's
continue".

### Closed on the owner's word (2026-12-03)

Phase 4 is closed. Brian said that he read and sent a message with the
build on his Lodge, on a desktop and a phone, and said to close the
phase. What the "Done when" asks and the record does not hold, which he
accepted closing without:

- **What a notification's click did.** He said the notification and the
  reminder work, not what a click opened.
- **An attachment opened.** He said one was saved.
- **Which browsers.** He named none (Open questions).

The 3 things he did not try are recorded as not tried, as the "Done
when" allows: mail arriving with a second Lodge app in front, a due
reminder with a second app in front (row A), and a reminder due in a
tab hidden for more than 2 minutes (row M).

**The bug he found is not fixed in this phase,** which said that what he
finds wrong is fixed here before a release holds the build. On his word
("file the issue") it is frostmail#495: a new message is always a draft
of the first account, and From offers only that account's identities.
He thought it older than the switch. The code says otherwise, by
reading, with no test yet: the NSGo client gave a new message the
selected mailbox's account (`cmd/frostmail-nsgo/compose.go`, `newDraft`),
and the React UI gives `draft.create` none
(`frontend/src/app/compose.ts`, `startDraft`). So Lodge has it since the
switch, and the Linux desktop since `v0.13.0`. Neither comparison of the
2 clients had the row.

### The fix on the owner's Lodge (2026-12-03)

The fix came after the phase closed: frostmail#496, merged on Brian's
word ("Yes, merge 496"), gives a new message the selected mailbox's
account when that account can send, and otherwise names none, so that
maild takes the first account (`frontend/src/app/commands.ts`,
`newMessageAccount`; [specs/compose-ui.md](../specs/compose-ui.md), Entry
points). Its tests read what `draft.create` is asked; no test sends a
message. Asked whether to install main's snapshot again so that his
Lodge has it, he said: "Yes, redeploy".

**The build.** `make web-build` and `make deb` at main's `e99c3f53`, the
merge of the fix, built
`frostyard-maild_0.0.0-e99c3f53-snapshot_amd64.deb` (sha256
`76d66f0a…84035a`), which `deb-check` passed. `dev/lodge/ui-smoke.py
--deb` with `--attendance` passed 1 time on it before the install, with
the 8 observations of the switch's record (attended 1.1 s after the
return). That test does not click New Message from a second account's
mailbox.

**The install,** by hand as before, at 18:20 UTC: the script started at
18:20:08 and maild was active again at 18:20:22, so maild was stopped
for less than 14 s. Before it the host had `0.0.0-39ef19dc-snapshot`, above. No file
of maild's or of the store's differs between the 2 commits (`git diff
39ef19dc e99c3f53` over `cmd/maild`, `internal/store`, `internal/engine`
and `schema` is empty), so this install has no store migration.

**The way back** is a second root-only archive on the host, made with
maild stopped: the store, the 2 binaries and the app directory as they
were (234 MB). The archive of the first install is still there.

**What was observed after it:**

- `frostmail.socket` and `frostmail.service` were active, with 0
  restarts, and `maild --version` said `0.0.0-e99c3f53-snapshot`.
- After `lodgectl reload`, `lodgectl apps` listed `mail` at
  `0.0.0-e99c3f53-snapshot`, up, with `content,contentLinks,mcp`; Notes,
  Bookmarks and Porter were up as before.
- The installed `maild` and `mailctl` have the sha256 of the `.deb`'s,
  and the app directory's 14 files have the sha256 of the `.deb`'s 14.
  The page names `/app/mail/assets/index-B0Zc6KIy.js` and
  `/app/mail/assets/index-BBaH3pQk.css`, and the directory has no
  `nsgo.json`.
- `mailctl account list` printed the same 4 lines before and after.
- The unit's journal had 14 lines from 18:20:00 to 18:20:55 UTC, a span
  with the old maild's stop and the new one's start. None was at WARN or
  ERROR; the lines themselves were not read.

**What this does not show:**

- **Nobody has used the fix on his Lodge.** No browser was opened on it
  after this install, and no message was written or sent there. Whether
  Compose from his second account's mailbox now offers that account's
  address is his to see.
- **A page already open keeps the old script** until it is loaded again;
  no run looked at what an open tab did across the install.
- **From still lists 1 account's identities,** the draft's. A From that
  lists every account's, as Mail's does, is the open question of
  frostmail#495.

## The owner's answers

- **No held way back in Lodge (2026-12-03).** Brian accepted ADR-0068 as
  written ("Accept ADR-0068"): Lodge holds no second web build, and the
  `.deb` before a release with this build is the way back.
- **Row A only (2026-12-03).** Of Phase 2's comparison, row A is built
  before the switch, and no other row (Phase 2, The owner's choice).
- **Row M stays as it is (2026-12-03).** Asked whether a tab hidden for
  a while should still get its due reminders, with 2 answers, (1) leave
  it as ADR-0068's point 2 has it, so a reminder that falls due after
  the socket closes notifies when the tab returns, or (2) keep a hidden
  page's socket, which changes that point, Brian said: "1 is fine".
  ADR-0068 does not change. Phase 4 still asks what he saw of it.

## Later / ideas

- The NSGo client's removal from the repository, once Windows no longer
  holds it (plan 0020, Later).
- Splitting the desktop's code out of the browser's bundle: the kit's
  browser adapter is where that belongs (Beside the suite kit).

## Open questions

- **Does CI run the browser test?** Not yet (Phase 1, 2026-12-03). It
  needs Lodge's development build, its shell's files, a geckodriver and a
  Firefox on the runner, pinned and checksummed (core ADR-0023), and no
  script of this repository makes that directory: the runs of Phase 1
  used one built by hand. The test is a hand run, `make lodge-ui-smoke`,
  as `dev/lodge/nsgo-smoke.py` was. A CI step waits for a pinned source of
  Lodge's test build, which is lodge's to publish.
- **Which browsers does Phase 4 name?** The owner's, by Phase 4. Phase 1
  and 3 run headless Firefox alone.
- **Row M: does a hidden tab get its due reminders?** Answered
  (2026-12-03, The owner's answers): no, it stays as ADR-0068's point 2
  has it. With the switch, a tab hidden for more than about 90 s gets
  none until it is seen again, where the NSGo build's hidden tab keeps
  its socket. Nothing notifies with no page open in either build (Web
  Push, lodge's decision).

## References

- Implements: [ADR-0068](../adr/0068-serve-the-react-ui-as-lodges-mail-app.md),
  [specs/lodge-app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/specs/lodge-app.md#the-web-build),
  [design/app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/design/app.md)
- Follows: [plan 0020](0020-the-wails-client.md),
  [plan 0017](0017-nsgo-as-the-only-client.md) (Phase 3.5),
  [plan 0011](0011-m8-mail-in-lodge.md)
