# Plan 0020: The Wails client

- **Status:** In progress, with
  [ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md)
  (Accepted, Brian, 2026-12-02). Phase 1 is built and merged (#473,
  2026-12-02). Phase 2 is closed (2026-12-02): Brian accepted closing it
  on his word, without its "Done when" evidence (Phase 2, Closed on the
  owner's word, names what is missing). No later phase has started.

This plan brings the desktop app to Wails v3: the React UI of the first
desktop app, restored, with a Go shell in place of Tauri's Rust
(`cmd/frostmail-wails`). It runs beside the NSGo client
([plan 0017](0017-nsgo-as-the-only-client.md)) until Phase 4, and changes
nothing the Flatpak, the Windows installer or Lodge hold before then.

## Phase 1 — The client, on Linux (built 2026-12-02)

- The React UI in `cmd/frostmail-wails/frontend`, from the history
  (ADR-0066), with its TypeScript client generated from `schema/rpc`
  again (`make gen`, `make gen-check`).
- The Go shell: the `maild` stream (`bridge.go`), the windows and their
  roles (`windows.go`), the bound service `Shell` (`shell.go`), the app's
  policy and the parts cache (`assets.go`), the tray, the launcher's
  count and the notifications (`host.go`), and GTK's and WebKitGTK's own
  side (`native_linux.go`, `chrome.go`)
  ([design/desktop.md](../design/desktop.md#the-wails-client)).
- The gates: `make wails-ui-check`, `make wails-test`, `make wails-live`,
  and CI's job "Wails client (UI checks, live window)".
- **Done when**, each observed on 2026-12-02 in the nsl machine
  `wails3-dev` (Debian 13, GTK 4.18.6, WebKitGTK 2.54.0), under Xvfb:
  - **The app shows fixture mail.** `scripts/wails-shot.sh` starts maild
    on `tools/uifixture`'s showcase and the client, and its picture shows
    All Inboxes with 15 messages, and a message's HTML in the reader after
    a press on its row. Seen in the run's pictures, which the repository
    does not keep (`make wails-shot` takes them again).
  - **A compose window is a window.** After Ctrl+N, `xdotool` lists 2
    windows of the app, named `Frostmail` and `New Message`. Seen.
  - **Settings is a window.** After Ctrl+, a picture shows the settings
    window with its 7 panes over the main window. Seen.
  - **A menu is GTK's, and its choice acts.** A right press on a read
    message's row shows a popover menu with the row's actions; a press on
    its Mark as Unread closes it. The pictures before and after show the
    row's unread dot back and the toolbar's count go from 3 unread to 4.
    Seen.
  - **A double click on the title bar maximizes.** 2 presses 120 ms apart
    on the toolbar's title, in a window of 1000 by 700 on a screen of 1280
    by 860: `xprop` then shows `_NET_WM_STATE_MAXIMIZED_VERT` and
    `_NET_WM_STATE_MAXIMIZED_HORZ`, and the window is 1280 by 860. Seen,
    under openbox. Before the title's text was a drag region, the same
    presses changed nothing: the React app's title did not drag its window.
  - **Hostile mail reaches nothing.** `TestHostileMailInTheFrame` shows
    each of the 53 files of `internal/render/testdata/hostile`, without
    maild's sanitizer, in the frame `MessageFrame` makes, with a script
    added that would mark its run. It observes the canary server's
    requests, the mark, the file `FROSTMAIL_OPEN_LOG` names and the count
    of windows: no request but the control's, no mark, nothing opened, no
    window made. Failure case: with `img-src *` in the app's policy the
    same test fails on "a hostile message reached the network: GET
    /remote-img.png" and 7 more requests (run on 2026-12-02). Controls: the
    frame draws a `data:` image, and a window with no policy reaches the
    canary.
  - **Only the app loads in a window.** `TestZTheWindowLoadsOnlyTheApp`
    asks the page to go to the canary. It observes the canary's requests
    and the page's address: none, and `wails://localhost/`. Failure case:
    with a navigation policy that allows every address the same test fails
    on "the window loaded [GET /top]" (run on 2026-12-02).
  - **A link opens outside, on the press.**
    `TestALinkOpensOutsideOnThePress` presses, with the X server's
    pointer, a link that would load in the frame, a `file:` link and an
    `https:` link. It observes `FROSTMAIL_OPEN_LOG`, the canary and the
    count of windows: the `https:` link alone is in the log, the canary
    has no request, and no window was made.
  - **The page and the shell name the same calls.** `TestShellMethods`
    reads `frontend/src/shell/core.ts` and `Shell`'s methods, and fails
    when either has a name the other lacks.
  - **The UI's own tests pass:** 306 files, 1,792 passed and 1 skipped
    (`make wails-ui-check`).

What Phase 1 did not observe: the app on a Wayland desktop, with a panel
that hosts a tray icon, a settings portal that names an accent color, or
a notification server. The window's client-side frame was seen under Xvfb
with `xcompmgr` only, where its shadow does not show in a picture of the
root window. Nothing observed a title bar's window menu, a window's drag
or resize by its frame, spelling, a dropped file, the launcher's count,
Quit with an open draft in a window (its waiting is tested without one:
`ComposeWindow.quit.test.tsx`, `TestQuitWaitsForEverySave`), sending
mail, or a maild behind lodge.
The shell passes `go vet` for Windows and was built for no Windows
artifact. No person has used the app.

## Phase 2 — On the owner's desktop (closed 2026-12-02, on the owner's word)

- The owner runs the client on his desktop against a maild of fixture
  mail, then against his own.
- What he finds wrong is fixed here, before anything ships.
- **Done when:** the owner says, of a named build, that he read and sent
  mail with it on his desktop, and the record holds his words. The record
  also says, of each item Phase 1 did not observe, what he saw.

### The owner's first run (2026-12-02)

Brian built Phase 1's change on his machine (`make wails-build`, before
its commit) and ran it. His words: "everything I tested worked perfectly
connected to my live lodge session".

What this shows: the client ran outside Xvfb, on his desktop, on a maild
behind lodge, which Phase 1 did not observe. What it does not say: what
he tested, whether he sent mail, and what he saw of each other item
Phase 1 did not observe (the window's frame on his compositor, the tray
icon, the accent color, notifications, spelling, a dropped file, the
launcher's count, Quit's saving of a draft). The phase stays open until
the record has them.

### The owner's second report (2026-12-02)

After #473 merged, Brian accepted ADR-0066 with these words: "desktop
testing all succeed, draft saved on quit".

What this shows: on his desktop, Quit with a draft open saved the draft,
which neither Phase 1 nor his first run observed; and his own testing of
the client on his desktop found nothing wrong. What it does not say: the
build he ran (Quit's wait for a compose window's save came with commit
5c33ac64), what his testing held, whether he sent mail, and what he saw
of each other item Phase 1 did not observe (the window's frame on his
compositor, the tray icon, the accent color, notifications, spelling, a
dropped file, the launcher's count). The 2 open questions below are not
answered by it.

### Closed on the owner's word (2026-12-02)

Asked whether Phase 2 closes on his word or on a record of what he
tested, Brian answered: "close it on my word". Brian accepted closing the
phase without this evidence, which its "Done when" asks for and no record
holds:

- the build he ran;
- what his testing held, and whether he read and sent mail with it;
- what he saw of each item Phase 1 did not observe, other than a maild
  behind lodge and Quit's saving of an open draft: the window's frame on
  his compositor, the tray icon, the accent color, notifications, the
  title bar's window menu, a drag or resize by the frame, spelling, a
  dropped file, and the launcher's count.

What the phase does have: his 2 reports above, that everything he tested
worked on a maild behind lodge, that his desktop testing succeeded, and
that Quit saved an open draft.

The 2 open questions below were this phase's to answer and are not
answered: the client keeps the desktop's accent color and GTK's
client-side frame until he says otherwise.

## Phase 3 — What the NSGo client has that this one lacks

- maild's activity console
  ([ADR-0055](../adr/0055-maild-streams-its-activity-as-typed-entries.md)):
  the React UI was removed from the desktop before it.
- The first run's welcome and the Flatpak's move note, as the NSGo client
  shows them ([plan 0017](0017-nsgo-as-the-only-client.md), Phase 2).
- The kept window size, panes' widths and list view
  (`cmd/frostmail-nsgo/window.go`).
- A comparison, command by command, of `cmd/frostmail-nsgo` with the UI,
  whose result is this phase's list.
- **Done when:** the comparison is in this plan, and each of its rows is
  built or has the owner's word that it is left out.

## Phase 4 — The Flatpak holds this client

- The Flatpak's manifest builds `cmd/frostmail-wails` (cgo, on the GNOME
  runtime's GTK 4 and WebKitGTK 6.0) and its UI, offline, in place of the
  NSGo client. An ADR says how the UI's npm packages reach an offline
  build.
- The release steps do not change (plan 0013): a candidate, the
  clean-install gate, `make bump`, Promote.
- **Done when:** the clean-install gate passes on a candidate that holds
  this client, and its record names the candidate and what was observed.

## Later / ideas

- Windows: Wails builds on WebView2. ADR-0038's reader checks on WebView2
  apply before any Windows artifact holds this client.
- Lodge: the React UI keeps its Lodge paths (`frontend/src/lodge`), and
  could be Lodge's web app again, which would end the NSGo client there.
- The NSGo client's removal, once no artifact holds it.

## Open questions

- **Does the desktop's accent color replace Frostyard's?** The client
  takes the desktop's when the settings portal names one. Phase 2 closed
  without his answer; it does, until he says otherwise.
- **Does the window keep GTK's client-side frame?** It gives the shadow
  and the resize border. `FROSTMAIL_CSD=0` turns it off. Phase 2 closed
  without his answer; it does, until he says otherwise.

## References

- Implements: [ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md),
  [design/desktop.md](../design/desktop.md#the-wails-client),
  [specs/ui.md](../specs/ui.md)
