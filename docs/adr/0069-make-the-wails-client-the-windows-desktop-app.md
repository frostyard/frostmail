# 0069 — Make the Wails client the Windows desktop app

- **Status:** Superseded by [0072](0072-build-the-desktop-app-only-for-linux.md)
- **Previous status:** Accepted (Brian, 2026-12-03)
- **Date:** 2026-12-03

## Context

Windows 10 and 11 on x64 are a supported platform
([ADR-0038](0038-windows-as-a-second-platform.md)). Its desktop app is the
NSGo client ([ADR-0063](0063-make-the-nsgo-client-the-only-client.md),
which stands for Windows alone). The Linux desktop's app is the Wails
client, the React UI with a Go shell
([ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md)), and Lodge's
mail app is the same UI
([ADR-0068](0068-serve-the-react-ui-as-lodges-mail-app.md)). So the
product has 2 clients written 2 times, and the NSGo client is kept for 1
platform. ADR-0066 and ADR-0068 left Windows undecided. The owner set the
order Lodge, then Windows, and on 2026-12-03 said to start Windows.

The facts below were read or run at main's `4a87946f` on 2026-12-03.

- **No release holds a Windows app.**
  [Plan 0018](../plans/0018-the-windows-installer-on-each-release.md) and
  [ADR-0064](0064-attach-the-candidates-windows-installer-to-each-release.md)
  are Proposed, and their reference build cannot run: NSGo v0.4.0 writes
  its own installer and no NSIS script, which Frostmail's steps were
  written into (plan 0018's status).
- **The React UI has run on WebView2 before.** ADR-0038's app was this UI
  under Tauri's shell, until
  [ADR-0054](0054-draw-the-desktop-app-natively-with-mygo-and-frostui.md)
  replaced it. No run since has shown it there.
- **The Wails client compiles for Windows without cgo.** On the Linux
  host, in `cmd/frostmail-wails`, `GOOS=windows GOARCH=amd64 CGO_ENABLED=0
  go build` exited 0 and wrote a program of 21.8 MB, and `go vet` and `go
  test -c` for Windows exited 0. Nothing has started that program: no
  run on Windows exists.
- **What the shell does outside Linux today** (`native_other.go`): it
  sets no navigation policy, shows no menu of the platform's (the call
  answers an error), does nothing to the window's frame, and reads no
  decoration settings. The accent color is asked of the desktop's
  settings portal over D-Bus (`chrome.go`), and the launcher's count is
  a signal of Linux launchers (`internal/desktop/launcher`).
- **Wails v3.0.0 gives an app no place to set the page's policy on
  WebView2,** by a reading of its source. Its handler of WebView2's
  "navigation starting" passes the app nothing and cannot refuse the
  navigation. It registers no handler of "new window requested". Its
  WebView2 bindings are in an `internal` package, which an app cannot
  import, and a window gives an app its window handle and not its web
  view. On Linux the shell reaches the web view through GTK's widget
  tree (`native_linux.go`); Windows has no such way from a window
  handle.
- **Every link of a message asks for a new window**
  ([ADR-0036](0036-reader-links-open-as-new-window-requests.md)): the
  reader's frame is sandboxed with `allow-popups`
  (`frontend/src/features/reader/MessageFrame.tsx`). By WebView2's
  documentation, a request that nothing handles opens a WebView2 window
  that loads the target. No run here has shown what this client does
  with one.
- **Wails rebuilds a window's web view after its process fails,** by the
  same reading. A handler the app adds to a web view is not on the web
  view that replaces it.
- **The shell has tests of the policy in a real window**
  (`live_test.go`, `make wails-live`): the page's policy, the hostile
  mail in the frame, a link that opens outside on the press, and a
  window that loads only the app. They run in a GTK 4 window under Xvfb,
  and have never run on Windows.
- **frostui's suite kit** plans the WebView2 frame, menus, accent and
  page policy for frostyard's Wails apps (its Phase 6), and will take
  the mail-free parts of this shell. Its planner's brief (2026-12-03,
  [plan 0021](../plans/0021-the-react-ui-in-lodge.md), Beside the suite
  kit) left the order of the 2 open, and said what Frostmail keeps to if
  it goes first. On 2026-12-03 the planner agreed that Frostmail goes
  first, and that the kit's Phase 6 takes this code
  ([plan 0022](../plans/0022-the-wails-client-on-windows.md), The
  planner's answers).

## Decision

**The Wails client becomes the Windows desktop app,** in place of the
NSGo client. It is the same program as on Linux: the React UI of
`cmd/frostmail-wails/frontend`, the same `Shell` methods and the same
`maild` stream, on WebView2, built with `CGO_ENABLED=0`.

- **Windows' code is in `*_windows.go` files that export nothing,** as
  `native_linux.go` is Linux's, so that the kit can take them. No file
  the kit's plan names is renamed, moved or split for it.
- **The page's policy is the same on WebView2, and the shell sets it on
  the web view:** only the app's own origin loads in a window; a request
  for a new window makes none, and on the user's press its target goes
  to `internal/desktop/opener`, which opens `http`, `https` and `mailto`
  alone; the app's content security policy goes with every page; a mail
  part keeps its own sandbox policy.
  [ADR-0005](0005-html-mail-rendering.md)'s 3 layers stand.
- **How the shell reaches the web view is chosen in the plan's first
  phase,** with a run in a real window as its evidence. An API of
  Wails' own is preferred, then a read of the web view out of Wails'
  window by reflection. A patched copy of Wails behind a `replace` is
  last: Go applies a `replace` in the main module alone, so the kit
  could not carry it, and every app on the kit would need the same one.
  A choice that reads what Wails does not export, or that keeps a
  patched copy, is recorded as an ADR before it is built, which for a
  patched copy says why the 2 others would not do.
- **No Windows artifact holds this client before its reader is proved on
  WebView2** (ADR-0038): the hostile mail makes no request, and the
  links go through the opener and make no window. The proof is in a real
  WebView2 window on a Windows desktop, not only on a hosted runner,
  with 4 checks of the policy: a navigation stays on the app's origin, a
  new window is refused, the opener refuses a scheme that is not listed,
  and the content security policy is enforced.
- **Where Windows has the thing, the app uses Windows'.** The window has
  Windows' resize border, shadow and snapping around a title bar the
  page draws; the title bar's buttons are Windows', at the right; a
  right click on it shows the window's system menu; menus at a point are
  Windows' menus; the accent color and the dark mode are Windows';
  spelling is WebView2's. The tray icon stays. Notifications stay
  maild's, by its notifier (ADR-0038), and a click starts this client
  with `--open-message`. The plan compares these with the Linux client
  and the NSGo client row by row, and the owner chooses the rows.
- **The installer is Frostmail's own NSIS script,** whose program is
  this client, with the steps of `packaging/windows/installer.nsh`. It
  ends the wait on NSGo's generator. Plan 0018 and ADR-0064 keep how a
  release gets its installer, and are revised to name this client
  before they are accepted.
- **The NSGo client stays in the repository until this client has
  passed the plan's check on the owner's Windows desktop.** Then it
  goes, with its module, the kit it pins, its pictures, its make targets
  and its CI jobs. No release holds a Windows app, so no release keeps
  the NSGo client beside this one.

This ADR supersedes ADR-0063 for Windows, which was the last host that
ADR stood for. The NSGo client stays Windows' app in the repository
until the plan removes it.

[Plan 0022](../plans/0022-the-wails-client-on-windows.md) holds the
order.

## Consequences

- One client on the 3 hosts. A change of the product is written 1 time,
  and the UI's tests (327 files on 2026-12-03) are Windows' too.
- Windows gets again what the NSGo client lacks there: windows for
  compose, an event, Settings and the reminders, the page's own print,
  and the rest of ADR-0066's list.
- The repository loses a Go module, NSGo, the `workspaceui` kit and the
  comparison pictures, once the NSGo client goes.
- The reader's safety is proved 2 times, on WebKitGTK and on WebView2,
  and kept proved as both update (ADR-0038). The proof on WebView2 is
  of this client's frame and policy; plan 0018's Phase 2, which set the
  same properties for the NSGo client's reader, is replaced by the
  plan's.
- **The policy on WebView2 may need what Wails does not give.** If no
  supported way exists, the choices are a change in Wails, which
  frostyard does not own, a patched copy kept in the repository as
  go-imap's is ([ADR-0004](0004-go-imap-fork.md)), or a read of Wails'
  private state that a version bump can break. Each has a cost, and the
  plan's first phase pays for the evidence before anything is built on
  it.
- The Windows build needs no cgo: the Linux host cross-builds it. Code
  in `*_windows.go` files is compiled there and runs only on Windows, so
  its tests run on CI's Windows runner and on the Windows VM.
- A check in a real window on the VM needs the owner signed in at its
  desktop, which locks after about 5 minutes without input. The plan's
  checks there run in 1 sitting.
- Code written here for the frame, the menus, the accent and the policy
  is the kit's to take in its Phase 6, as its Phase 5 takes
  `native_linux.go`. The plan's first phase writes its design and its
  runs where the kit can cite them.
- An install of the Tauri app, of the MyGo client (`v0.10.0` or before)
  or of an NSGo trial build can be on a machine. The installer installs
  over each, and the plan checks each.
- WebView2's runtime is a part of Windows 11. On Windows 10 it may be
  absent; what the installer does then is an open question of the plan.

## Alternatives considered

- **Keep the NSGo client on Windows:** 2 clients for good, a kit and a
  module kept for 1 platform, an installer that waits on a generator
  NSGo no longer has, and reader checks designed for a client only
  Windows runs.
- **Wait for the kit's Phase 6:** Windows has no release meanwhile.
  The owner said to start, and the kit's planner agreed that Frostmail
  goes first. This ADR keeps what the kit's brief asks of it.
- **A reader without new-window links on Windows** (a frame that allows
  no popups, with links that load a path of the app's own, which the
  shell hands to the opener): it needs no handler on the web view, but
  it is a second link mechanism beside ADR-0036's, it cannot tell the
  user's press from a page's own navigation, and the window would still
  have no rule for where it may navigate.
- **Tauri's shell again on Windows:** a second language and a second
  shell, which ADR-0054 and ADR-0066 ended.
- **Hold the NSGo client beside this one for 1 release,** as the Flatpak
  did ([ADR-0067](0067-the-flatpak-takes-the-ui-as-built-files.md)):
  there is no release with a Windows app to hold it for.

## References

- Shapes: [plan 0022](../plans/0022-the-wails-client-on-windows.md),
  [design/desktop.md](../design/desktop.md#the-wails-client),
  [design/testing.md](../design/testing.md#windows),
  [plan 0018](../plans/0018-the-windows-installer-on-each-release.md)
- Builds on: [ADR-0005](0005-html-mail-rendering.md),
  [ADR-0036](0036-reader-links-open-as-new-window-requests.md),
  [ADR-0038](0038-windows-as-a-second-platform.md),
  [ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md),
  [ADR-0068](0068-serve-the-react-ui-as-lodges-mail-app.md)
- Supersedes, for Windows:
  [ADR-0063](0063-make-the-nsgo-client-the-only-client.md)
