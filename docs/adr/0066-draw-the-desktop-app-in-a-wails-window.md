# 0066 — Draw the desktop app in a Wails window

- **Status:** Accepted (Brian, 2026-12-02)
- **Date:** 2026-12-02

## Context

FrostMail's first desktop app was a React UI in the system's WebKitGTK,
with a Rust shell on Tauri v2 ([ADR-0002](0002-daemon-and-thin-clients.md),
[ADR-0009](0009-ui-architecture.md)). It was the app the product's mandate
was written for: Apple Mail.app's way of working on Linux, with the
toolbar as the title bar, three panes, compose in windows of its own, and
none of GNOME's or KDE's look.
[ADR-0054](0054-draw-the-desktop-app-natively-with-mygo-and-frostui.md)
replaced it with a Go program drawn by MyGo, and
[ADR-0063](0063-make-the-nsgo-client-the-only-client.md) replaced that
with the NSGo client, which is the only client today. Neither decision
found a fault in the React UI: the first followed the suite's move to
MyGo, the second ended 3 clients written 3 times.

What those moves cost the desktop app, by ADR-0063's own list: compose,
an event, Settings and the reminders are dialogs in 1 window, where each
had a window; print is a text rendering; a reminder has 1 snooze.
[Plan 0017](../plans/0017-nsgo-as-the-only-client.md)'s Phase 3.5 lists 11
more things the React app did in Lodge that the NSGo web build does not.

What changed since ADR-0054:

- **Wails v3 is released** (v3.0.0). It is a Go library: the shell of a
  web-view app is a Go program, with no second language. On Linux it uses
  GTK 4 and WebKitGTK 6.0 by cgo. It gives an app windows, a tray icon,
  menus, GTK's dialogs (the portals' in a Flatpak), notifications over
  D-Bus, a single instance, key bindings, drops of files, printing, and
  streams: a connection between a page and a Go handler with a socket's
  shape.
- **The desktop's logic is Go already.** ADR-0054 and ADR-0063 moved what
  the Rust shell did into `internal/desktop/`, with no UI in it: the
  choice of maild and the change of mode (`conn`, `settings`), what a link
  or an attachment may open (`opener`, `mail`), the notifications' IDs
  (`announce`), the launcher's count (`launcher`), the tray's host
  (`trayhost`).
- **The React UI is in the history.** Its last state as Lodge's web app is
  the parent of commit 84477178 (2026-11-26), with every feature up to
  that day, and commit a85e9a91 (2026-11-10) says of its own removal of the
  desktop paths that it "reverts on its own".

On 2026-12-02 the owner asked for the frontend on Wails v3, with every
feature of Wails that makes it a native Linux application, in the spirit
of the first mandate, and without the present client's faults.

## Decision

**A Wails v3 client, `cmd/frostmail-wails`, is built beside the NSGo
client.** It is a module of its own, as the NSGo client is, because it
needs cgo, GTK 4 and WebKitGTK 6.0, which maild and mailctl must not.

- **The UI is the React app, restored** from the history into
  `cmd/frostmail-wails/frontend`: the state before commit 84477178, with
  the removals of commits a85e9a91, 96874b4c and b7cf6e76 reverted, so it
  has the desktop paths and every later feature. Its TypeScript client is
  generated again by `tools/rpcgen` from `schema/rpc`.
- **The shell is Go**, in place of Tauri's Rust, on the packages of
  `internal/desktop/`. A page reaches it in 2 ways only: the methods of
  one bound service, `Shell`, which the page calls by name
  (`frontend/src/shell/core.ts`), and the stream `maild`.
- **Each window has its own connection to maild**, as each Tauri window
  had: the stream is a line bridge to maild's socket, or to lodge's
  `/app/mail/api`. The shell parses no line. JSON-RPC stays in the page,
  so the bridge cannot drift from the API.
- **Compose, an event, Settings and the reminders are windows again.**
  Every window draws its own title bar and has none of the desktop's
  ([specs/ui.md](../specs/ui.md), Layout).
- **The reader keeps [ADR-0005](0005-html-mail-rendering.md)'s 3 layers.**
  maild's sanitizer is unchanged. The message shows in a frame sandboxed
  without scripts, under the app's content security policy, which the
  shell sends with every page and which lets nothing load from the
  network. The web view's navigation policy, which the shell sets on
  WebKitGTK directly, lets only the app's own origin load in a window; a
  link asks for a new window, gets none, and opens in the system's handler
  on the user's press after `opener`'s check
  ([ADR-0036](0036-reader-links-open-as-new-window-requests.md)). Mail
  parts load from the page's own origin under `/mailpart/`, each with a
  sandbox policy of its own.
- **Where the platform has the thing, the app uses the platform's.**
  Menus at a point are GTK popover menus, not drawn by the page. Dialogs
  are GTK's. The window has GTK's client-side frame with no title bar, so
  the desktop draws its shadow and resize border. A title bar's window
  buttons are the ones the desktop's decoration layout names, a double
  click on it does what the desktop's setting says, and a right click
  shows the compositor's window menu. The accent color is the desktop's
  when the settings portal names one. Spelling is WebKitGTK's, in the
  system's languages. The tray icon, the launcher's count and the
  notifications are as before.
- **The NSGo client stays the released client** until a plan moves the
  Flatpak and the Windows installer to this one.
  [Plan 0020](../plans/0020-the-wails-client.md) holds the order.

This ADR supersedes ADR-0063's choice of the NSGo client for the Linux
desktop. ADR-0063 stands for Windows and for Lodge, which this ADR does
not decide.

## Consequences

- The desktop app has again what the React app had: windows for compose,
  an event, Settings and the reminders, the page's own print, TipTap's
  editor, the virtual list, and its tests (306 files).
- 2 clients exist until the NSGo client goes, and a change of the product
  lands in 1 of them first: what ADR-0063 ended, for the length of plan
  0020.
- The desktop app needs cgo again, with GTK 4 and WebKitGTK 6.0 at build
  time. The host cannot build it; the nsl machine and CI can. The Flatpak
  needs them in its runtime (GNOME's has both).
- The repository gains a third Go module, a second npm package and the
  TypeScript output of `tools/rpcgen` again.
- Wails is a dependency frostyard does not own, as NSGo is. What the app
  needs of GTK and WebKitGTK that Wails does not give (the navigation
  policy, spelling, the client-side frame, the window menu, menus that say
  when they close) is the app's own cgo, in 1 file.
- The window's client-side frame was seen under Xvfb, with and without a
  compositor, before the decision. On 2026-12-02 the owner said that on
  his desktop the frame "worked perfectly" and that the client "kept the
  desktop accent color", and to keep both. `FROSTMAIL_CSD=0` leaves a
  window with no frame at all.
- Windows and Lodge are not decided here. Wails builds for Windows on
  WebView2, and the React UI has Lodge's paths still; plan 0020 names both
  as later phases.

## Alternatives considered

- **Write a new UI for Wails:** months of work to reach what the restored
  UI has on its first day, with none of its tests.
- **Port the NSGo client's view tree:** it is Go that draws through NSGo;
  nothing of it runs in a web view.
- **One connection to maild in the Go program, shared by the windows:**
  the shell would multiplex JSON-RPC and route view subscriptions, and
  would parse the API it now only carries.
- **Wails' generated bindings in place of calls by name:** the build would
  need Wails' command-line tool. 22 methods called by name at the decision, with a test
  that holds the 2 lists together, need only `go build` and Vite.
- **The page's own menus and dialogs, as the React app drew them:** they
  work, and stay for a narrow window's sheets and a browser. They are not
  the desktop's, which the owner asked for.
- **A window with no frame (`gtk_window_set_decorated(false)`), as the
  Tauri shell had:** no shadow and no resize border on a Wayland desktop.

## References

- Shapes: [plan 0020](../plans/0020-the-wails-client.md),
  [design/desktop.md](../design/desktop.md#the-wails-client),
  [design/app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/design/app.md), [specs/ui.md](../specs/ui.md)
- Builds on: [ADR-0002](0002-daemon-and-thin-clients.md),
  [ADR-0005](0005-html-mail-rendering.md),
  [ADR-0009](0009-ui-architecture.md),
  [ADR-0036](0036-reader-links-open-as-new-window-requests.md)
- Supersedes, for the Linux desktop: [ADR-0063](0063-make-the-nsgo-client-the-only-client.md)
