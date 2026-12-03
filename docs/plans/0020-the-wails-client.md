# Plan 0020: The Wails client

- **Status:** Its 4 phases are done or closed (2026-12-03), with
  [ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md)
  (Accepted, Brian, 2026-12-02). Phase 1 is built and merged (#473,
  2026-12-02). Phase 2 is closed (2026-12-02): Brian accepted closing it
  on his word, without its "Done when" evidence (Phase 2, Closed on the
  owner's word, names what is missing). Phase 3 is done (2026-12-02): its
  comparison is made, 12 of its 15 rows are built, and Brian left rows 6,
  7 and 13 out (Phase 3, Left out on the owner's word). Phase 4 is
  closed (2026-12-03): the Flatpak holds this client
  ([ADR-0067](../adr/0067-the-flatpak-takes-the-ui-as-built-files.md),
  Accepted, Brian, 2026-12-03; merged in #482), and `v0.13.0`
  (2026-12-03) is the first release whose Flatpak holds it. Brian reported
  that the clean-install gate passed in a fresh VM, and accepted closing
  the phase on his word, without its "Done when" evidence (Phase 4,
  Closed on the owner's word, names what is missing).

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

The 2 open questions were this phase's to answer and were not answered
at its close; the next record answers them.

### The owner's answers (2026-12-02)

After the phase closed, Brian wrote: "the client kept the desktop accent
color, the frame worked perfectly. Keep this behavior."

So both stay as ADR-0066 decided them: the client takes the desktop's
accent color when the settings portal names one, and the window keeps
GTK's client-side frame. His words also give 2 of the observations the
phase closed without: on his desktop the client showed the desktop's
accent color, and the window's frame worked. They do not say which
compositor, or what of the frame he tried (the shadow, a resize by its
border, the window menu).

## Phase 3 — What the NSGo client has that this one lacks (done 2026-12-02)

- The comparison below is this phase's list. Each row is built here, or
  left out on the owner's word.
- **Done when:** the comparison is in this plan, and each of its rows is
  built or has the owner's word that it is left out.

### The comparison (2026-12-02)

How it was made: 2 read-only inventories, one of `cmd/frostmail-nsgo`'s
non-test Go files and one of this client's shell and UI, each a list of
what a user can do with the file and line that does it. The rows below
are the capabilities the NSGo client's inventory names that this client
lacked; each was then checked by a search of this client's sources. An
inventory can miss a capability, so a capability that is in no row is not
shown to be in both clients. Not compared: turning single address books
and task lists on and off, and which is the default.

Three things this plan named before the comparison proved not to be
missing. This client has the first run's welcome and the Flatpak's move
note (`frontend/src/app/FirstRun.tsx`), and it keeps the panes' widths,
how the list is shown and the To-Do Bar's state (the browser storage key
`frostmail.ui`, `frontend/src/data/stores.ts`). No live run observed
either here.

Built (2026-12-02, with this comparison):

| # | The NSGo client has | In this client |
| --- | --- | --- |
| 1 | maild's activity (ADR-0055): the entries, a filter by level, each account's sync state with a sync button | The Activity window (`ActivityWindow.tsx`; Ctrl+Alt+0, and Activity in the palette), a window of its own as Mail.app's is. Its lines come from the one formatter (`Shell.ActivityLines`, `internal/activity/entry`). Observed: the page's tests against a scripted maild, `TestActivityLines`, and a live run under Xvfb on the fixture maild, whose window showed 2 accounts as offline with their errors and 12 entries of maild's ("IMAP cannot be reached (network); retrying" and the like), newest first. Sync Now and a live new entry were not pressed or seen there. |
| 2 | The window's size, kept between runs | `windowstate.go`: the main window's size and whether it is maximized, in `window.json` beside `app.json`. Observed live under Xvfb, with and without a compositor: a window resized to 1010 by 720, quit with Ctrl+Q, opens at 1010 by 720. The maximized state was not observed live. Its place on the screen is not kept: a Wayland compositor gives and takes none. |
| 3 | `--reply-message <id>`, which the Reply of maild's own notification runs | The shell takes it at a first and at a later launch, shows the message and starts a reply (`host.go`, `openMessage.ts`). Observed: `TestOpenRequest` and the page's tests; no live notification. |
| 4 | The close-to-tray choice in Settings (ADR-0060) | Settings, General: "Keep Frostmail in the tray", shown while a panel hosts the tray icon (`Shell.TrayChoice`). Observed: `TestTrayChoice` and the pane's tests; no live tray host. |

Built (2026-12-02, on Brian's list). Brian wrote: "build: 5, 8, 9, 10,
11, 12, 14, 15." Each row says what its tests and a live run under Xvfb
on the fixture maild showed, and what no run showed.

| # | The NSGo client has | In this client |
| --- | --- | --- |
| 5 | The message text size: Smaller, Default, Larger, Largest (maild's `textSize`) | Settings, General: "Text size", in the desktop app only. The list's rows and the reader take it, as a zoom of 0.9, 1, 1.15 or 1.3 (`lib/textSize.ts`, `useTextScale.ts`); the reader's frame carries the same rule as `mail.ZoomStyle`. Observed: `textSize.test.ts` and `GeneralPane.textsize.test.tsx`; live, with `settings.set {"textSize":"largest"}` sent on maild's socket, the list's rows, a plain-text message and an HTML message drew larger, and the HTML message's frame grew with its text, with no scroll bar in the picture. Smaller and Larger were not seen live, and the row in Settings was not pressed there. |
| 8 | Save an attachment to a file, and a thumbnail of an image attachment | `parts.go`. `Shell.SavePart` shows GTK's save dialog itself, so a page names no destination, and writes the part from maild's parts cache, or from lodge, through a temporary file beside the choice, so a copy that fails leaves the file that was there (`conn.WriteFrom`). `Shell.PartThumbnail` answers a PNG of at most 320 by 185 (`mail.Thumbnail`), which the strip shows beside the attachment's chip. Observed: `TestSavePart`, `TestPartThumbnail` and `AttachmentThumbnail.test.tsx`; live, the fixture's "Photos from Saturday's hike" showed a thumbnail of `ridge.png`, a press on Save opened GTK's dialog (821 by 360), and a typed path got a file of 1,064 bytes whose SHA-256 is the fixture part's. A save over a file that exists, and one that fails part way, are in `TestSavePart` and `TestWriteFromKeepsTheFileWhenTheCopyFails`. Not observed: a save from a maild behind lodge, and the portal's dialog in the Flatpak, where the temporary file and its rename go through the document portal (Phase 4 checks that). |
| 9 | Insert an inline image in a draft | Compose's insert menu: "Image…", which takes a PNG, JPEG or GIF of at most 6 MiB and 32 megapixels into the draft's HTML as a `data:` URL, while the draft stays under 8 MiB (`inlineImage.ts`; the type and size are read from the file's bytes). The draft is measured where the image goes in, with the image in it, in UTF-8 bytes (`composeEditor.ts`, `insertImage`). maild makes it a part of the message at the send, as it does for the NSGo client's (`internal/mailsync/outgoing.go`). Observed: `inlineImage.test.ts`, `insertImage.test.ts` and `ComposeInsert.test.tsx`. No live run, and no sent message was read. |
| 10 | Insert a signature by hand in a draft | Compose's insert menu: "Signature", the chosen identity's, at the cursor; the item is absent when the identity has none. Observed: `ComposeInsert.test.tsx`. No live run. |
| 11 | A new subtask of a task | The task's pane has a "New Subtask" field under a task that is no subtask itself and whose list can be written (`TaskPane.tsx`, `useTasks.ts`, `createSubtask`). The field keeps its title until the subtask is made, and says why under it when it is not. Observed: `TaskPane.subtask.test.tsx` and `TasksModule.subtask.test.tsx`. No live run. |
| 12 | Microsoft's sign-in client in Settings, Sign-In | The pane has both clients (`OAuthClientForm.tsx`, `provider`). Observed: `OAuthClientForm.microsoft.test.tsx`; live, the pane showed "Microsoft Client" under Google's, with "Frostmail's built-in client" as its state. Save was not pressed there. |
| 14 | A search across the settings | A search field in the Settings window's toolbar (`SettingsSearch.tsx`, `settingsIndex.ts`): it lists the settings whose words match among those the window shows now, each with its pane, and a choice shows the pane and goes to the row, which carries the setting's mark (`data-setting`). Observed: `settingsIndex.test.ts`, `SettingsSearch.test.tsx` and `SettingsWindow.search.test.tsx`, which chooses every result a browser's window with an account finds against the panes as they render; live, in a build from before the rows had marks, typing "client" listed "Google sign-in client" and "Microsoft sign-in client", each marked Sign-In, and Down with Return showed the Sign-In pane. The list is written by hand: a new setting needs its entry. |
| 15 | The due calendar reminders, opened on the user's ask | Calendar's toolbar has a Reminders button, the palette has Show Reminders, and the key is Ctrl+Alt+B; the window says "No Reminders" when none is due. Observed: `ReminderPanel.empty.test.tsx` and the keymap's tests; live, Ctrl+Alt+B in Calendar opened a second window named Reminders (380 by 300) that said "No Reminders". The button was not pressed there, and no due reminder was listed on the ask: the fixture had none due. |

### Left out on the owner's word (2026-12-02)

Brian's list named 8 of the 11 open rows. Asked about the other 3, he
wrote: "leaving 6,7,13 out intentionally (permanently)." So these rows
are not built in this client, and no later phase of this plan builds
them. He gave no reason.

| # | The NSGo client has | This client |
| --- | --- | --- |
| 6 | The appearance, on this device: Light, Dark or System | Follows the desktop, with no choice. |
| 7 | Verify an account: the local and the server's counts for each mailbox (`account.verify`) | Not called. `mailctl` still calls it. |
| 13 | The palette lists the sidebar's mailboxes to go to, and opens with Ctrl+K | Commands only, with Ctrl+Shift+P. |

With that, each of the comparison's 15 rows is built or has the owner's
word that it is left out, which is this phase's "Done when". What each
built row's record says no run showed is still not shown.

## Phase 4 — The Flatpak holds this client (closed 2026-12-03, on the owner's word)

- The Flatpak's manifest builds `cmd/frostmail-wails` (cgo, on the GNOME
  runtime's GTK 4 and WebKitGTK 6.0) and its UI, offline, in place of the
  NSGo client. An ADR says how the UI's npm packages reach an offline
  build.
- The release steps do not change (plan 0013): a candidate, the
  clean-install gate, `make bump`, Promote.
- **Done when:** the clean-install gate passes on a candidate that holds
  this client, and its record names the candidate and what was observed.
  The gate saves an attachment in the Flatpak over a file that exists,
  through the file chooser portal, and observes that the file then holds
  the attachment's bytes: the save writes a temporary file beside the
  choice and renames it (`conn.WriteFrom`), which there goes through the
  document portal, and no run has shown that yet (#481's review asked for
  the check).

### Built (2026-12-02)

Brian asked for this phase on 2026-12-02 ("continue to phase 4").

- **The ADR:** [ADR-0067](../adr/0067-the-flatpak-takes-the-ui-as-built-files.md).
  The UI's npm packages do not reach the Flatpak's build: the workflow's
  `ui` job builds the UI from the frozen lockfile, and the `flatpak` job
  hands the built files to the build, which stays without network. It
  was Proposed when #482 merged; Brian accepted it on 2026-12-03, after
  the merge ("Accept ADR-0067"), as written, with the NSGo client held
  in the Flatpak for 1 release.
- **The manifest** builds the client with cgo in the SDK
  (`scripts/build-wails-native.sh`) and installs it as
  `/app/libexec/frostmail-wails`; `make flatpak-sources` takes the
  client's Go modules too (5 more).
- **The launcher** starts this client. `FROSTMAIL_UI=nsgo` starts the NSGo
  client, which the Flatpak holds for 1 release (ADR-0067).
- **A build without the UI fails:** the build script refuses a checkout
  with no built page (`TestBuildWailsRefusesACheckoutWithoutItsUI`), and
  the program's `-version`, which the manifest's tests run, fails on a
  program that embeds no page, or a page whose script or stylesheet is
  not in the build, as a stale `dist` has (`TestBuiltUI`).

Observed, in a local build of the manifest with its tests on, by
flatpak-builder's own exit code (`org.flatpak.Builder`, GNOME 51 SDK,
after `make wails-ui`): the build and every test command passed. The
client compiled with no network; `/app/libexec/frostmail-wails -version`
printed `frostmail-wails flatpak`; the smoke test passed. The SDK has
WebKitGTK 2.54.3 and GTK 4.24.1; the machine this client was built and
checked on until now has 2.54.0 and 4.18.6. The smoke test, run on the
host too, fails on a launcher without the `FROSTMAIL_UI=nsgo` branch and
on one that starts the NSGo client by default.

Not observed: the client's window in the Flatpak. No run started the
installed app: the build's tests have no display, and a start on the
owner's desktop would use his own configuration. So nothing here shows
that the page renders on the runtime's WebKitGTK, that the frame, the
menus and the tray work on its GTK, that a link, an attachment or a file
dialog goes through its portal, that one instance holds, or that a
notification's click opens the window. The gate observes those.

### What the gate observes

The clean-install gate of plan 0013, on a candidate Brian tags, with this
client as the app. Beside that gate's own list:

1. The window shows mail from the Flatpak's own maild, and from a maild
   behind lodge.
2. The frame: the shadow, a resize by the border, the window buttons, the
   title bar's double click, the window menu.
3. A link opens in the system browser; an attachment opens in its
   application; Save writes the file, and over a file that exists (the
   "Done when" above).
4. A second start brings the running window forward, and `--open-message`
   from a notification's click shows the message.
5. The tray icon and the close-to-tray choice, where a panel hosts the
   icon.
6. `FROSTMAIL_UI=nsgo` starts the NSGo client.

### The first release with this client (2026-12-03)

Brian tagged the candidate `v0.13.0-rc.1`, released `v0.13.0` from it and
ran Promote. His words: "promoted v0.13.0, clean install gate passed
locally in a fresh vm."

What the repository's and the registry's records show, read on
2026-12-03 (times in UTC):

- **The candidate.** `v0.13.0-rc.1` is an annotated tag on 96deba4c,
  `main` at #485's merge, tagged at 11:20:48. It is the only `v0.13.0-rc.N`
  tag. `flatpak.yml`'s run on it (47095051229) passed. Its `ui` job built
  the UI, and its build ran the manifest's tests: `maild 0.13.0
  (96deba4c1355)`, `/app/libexec/frostmail-wails -version`, which printed
  `frostmail-wails 0.13.0`, and the smoke test, which passed. Its Publish
  job ended at 11:27:05. The image's digest is
  `sha256:7286f20e51d3e64a898105910aafed57efd6b5bff981aa985ba1ffce7ea1edac`,
  and its attestation names `flatpak.yml` at `refs/tags/v0.13.0-rc.1` and
  that commit (`gh attestation verify`).
- **The release.** `v0.13.0` is an annotated tag on the same commit, tagged
  at 11:44:01, with `make bump`'s message: "Version v0.13.0 (candidate
  v0.13.0-rc.1)". `release.yml` passed on it, and the GitHub release holds
  `frostyard-maild_0.13.0_amd64.deb`.
- **Promote** (run 47100934231, started at 11:57:48, with `v0.13.0-rc.1`
  and `v0.13.0`) passed. In the registry, `v0.13.0-rc.1`, `v0.13.0` and
  `latest` name that one digest, and flatpak-index's catalogue lists it
  for `org.frostyard.Frostmail` under `latest`.

So `v0.13.0` is the first release whose Flatpak starts this client, with
the NSGo client behind `FROSTMAIL_UI=nsgo`. By ADR-0067 the release after
it removes the NSGo client from the Flatpak. The `.deb` of `v0.13.0` holds
the NSGo client's web build, as before, and no Windows artifact changed.

What Brian's report shows: he ran the clean-install gate in a fresh VM,
it passed, and he promoted the release. What it does not say, and no
record holds:

- the candidate and the digest the VM installed (the tags name 1
  candidate, `v0.13.0-rc.1`);
- the VM: its distribution, its desktop, and whether a panel there hosts
  a tray icon;
- what was observed of each item of plan 0013's gate, and of each of the 6
  items above: the window with mail from the Flatpak's own maild and from
  a maild behind lodge, the frame, a link, an attachment and Save, a
  second start and a notification's click, the tray, and
  `FROSTMAIL_UI=nsgo`;
- the save over a file that exists, through the file chooser portal,
  which this phase's "Done when" asks for by name.

The phase's "Done when" asks for a record of what was observed, so this
report did not close it; the next record does.

### Closed on the owner's word (2026-12-03)

Asked whether Phase 4 closes on his word or on a record of what the gate
observed, Brian answered: "Close it on my word". Brian accepted closing
the phase without this evidence, which its "Done when" asks for and no
record holds:

- the candidate and the digest the VM installed;
- the VM: its distribution, its desktop, and whether a panel there hosts
  a tray icon;
- what was observed of each item of plan 0013's gate;
- what was observed of each of the 6 items of "What the gate observes":
  the window with mail from the Flatpak's own maild and from a maild
  behind lodge; the frame; a link, an attachment and Save; a second
  start and a notification's click; the tray icon and the close-to-tray
  choice; `FROSTMAIL_UI=nsgo`;
- the save of an attachment over a file that exists, through the file
  chooser portal, and that the file then held the attachment's bytes
  (#481's review asked for the check). No run has shown
  `conn.WriteFrom`'s rename through the document portal.

What the phase does have: his report that the clean-install gate passed
in a fresh VM, and the records above: 1 candidate, `v0.13.0-rc.1`, whose
build's tests printed `frostmail-wails 0.13.0` and passed the smoke test,
and whose attested digest the registry's `v0.13.0` and `latest` name.

## After the phases

- **The NSGo client is out of the Flatpak's build (2026-12-03), and no
  release holds that yet.** ADR-0067 sets the removal for the release
  after `v0.13.0`. The manifest builds and installs the Wails client
  alone, `make flatpak-sources` no longer takes the NSGo client's
  modules (178 entries before, 138 after), and the launcher ignores
  `FROSTMAIL_UI=nsgo` as it ignores `mygo`: it says so on its error
  output and starts the app. The smoke test holds that, with a
  `frostmail-nsgo` beside the app that must not run; run on the host, it
  fails on a launcher that still runs that file ("FROSTMAIL_UI=nsgo did
  not start the Wails client with the notification arguments") and on
  one that says nothing ("FROSTMAIL_UI=nsgo said nothing on the error
  output"). `TestFlatpakManifestBuildsAndChecksTheWailsClient` fails on a
  manifest that names the NSGo client. A local build of the manifest
  with its tests on (`org.flatpak.Builder`, GNOME 51 SDK, after `make
  wails-ui`) passed by flatpak-builder's exit code: the client compiled
  with no network from the 138 entries, `/app/libexec` held
  `frostmail-wails` (13.7 MiB) and the 2 helpers and no
  `frostmail-nsgo`, and the installed files were 48 MiB, where the build
  with both clients had 75 MiB. A first run of the same build stopped
  before the client's build with the host's "Extension
  org.freedesktop.Platform.GL.default has invalid merge-dirs"; the
  second, unchanged, passed. No run started the installed app.

## Later / ideas

- Windows: Wails builds on WebView2. ADR-0038's reader checks on WebView2
  apply before any Windows artifact holds this client.
  [Plan 0022](0022-the-wails-client-on-windows.md) (Proposed,
  2026-12-03) holds it.
- Lodge: the React UI keeps its Lodge paths (`frontend/src/lodge`), and
  could be Lodge's web app again, which would end the NSGo client there.
- The NSGo client's removal from the repository, once no artifact holds
  it: Windows' installer and Lodge's build still do.
- `packaging/flatpak/install.sh`, the development bundle with a host
  maild, still wraps the NSGo client.

## Open questions

None. The 2 questions of Phase 2 are answered (Phase 2, The owner's
answers), as ADR-0066 decided them.

## References

- Implements: [ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md),
  [design/desktop.md](../design/desktop.md#the-wails-client),
  [specs/ui.md](../specs/ui.md)
