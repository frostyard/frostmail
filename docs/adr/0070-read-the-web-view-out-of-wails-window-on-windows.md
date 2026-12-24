# 0070 — Read the web view out of Wails' window on Windows

- **Status:** Superseded by [0072](0072-build-the-desktop-app-only-for-linux.md)
- **Previous status:** Accepted (Brian, 2026-12-03)
- **Date:** 2026-12-03

## Context

[ADR-0069](0069-make-the-wails-client-the-windows-desktop-app.md) makes
the Wails client the Windows desktop app, with the same page policy as on
Linux, set by the shell on the web view. It leaves how the shell reaches
the web view to [plan 0022](../plans/0022-the-wails-client-on-windows.md)'s
first phase, and says that a choice that reads what Wails does not export
is recorded as an ADR before it is built. This is that ADR. The facts
below were read or run on 2026-12-03.

- **Wails v3.0.0 has no supported way.** Its handler of WebView2's
  "navigation starting" gets the sender alone and cannot refuse. It
  registers no handler of "new window requested". Its WebView2 bindings
  are in `internal/webview2/pkg/edge`, which an app cannot import. A
  window gives an app its window handle (`NativeWindow`), and Windows has
  no call from a window handle to its web view. v3.1.0 was read too, and
  has none either.
- **A window keeps its web view in 3 fields it does not export:**
  `impl` (the platform's window), its `chromium`, and that one's
  `webview`, a pointer to WebView2's `ICoreWebView2`.
- **WebView2's interfaces are COM's:** a published interface never
  changes, so a method's place in it is fixed. A Go program calls one
  with `syscall.SyscallN`, and receives an event in a table of functions
  made with `syscall.NewCallback`, without cgo.
- **A spike was run in a real WebView2 window,** on a Windows 11 desktop
  (build 26300, WebView2 runtime 158.0.4370.45, Wails v3.0.0, go1.27.4).
  It read the web view by reflection and added handlers to it. Plan
  0022's Phase 1 record holds each run. In short: the 4 live tests of
  the policy pass, and each fails when its handler is left off.
- **A refused navigation's request is still sent.** With the navigation
  handler alone, the window stayed on the app, and the test's server was
  asked for the page all the same: 9 ms after the handler had refused,
  in the 1 run that timed it. Refusing "navigation starting" keeps a
  page out of the window. It does not keep the request in.
- **Wails makes a window a new web view when the browser process of its
  web view has exited** (`rebuildWebView`). In the runs, the window had
  the new one 240 to 364 ms after the process was ended, at another
  address, and none of the first one's handlers were on it.
- **The suite kit takes this code** in its Phase 6. A patched copy of
  Wails behind a `replace` would not carry to it: Go applies a `replace`
  in the main module alone (plan 0022, The planner's answers).

## Decision

**On Windows the shell reads a window's `ICoreWebView2` out of Wails'
`WebviewWindow` by reflection, and sets the page's policy on it with
WebView2's own COM calls,** in `cmd/frostmail-wails/native_windows.go`,
which exports nothing.

- **The read is 3 names, and only a read:** `impl`, `chromium`,
  `webview`. Nothing of Wails' is written. The web view's environment,
  which makes a refusal's answer, is asked of the web view itself
  (`ICoreWebView2_2`), not read from Wails.
- **The calls are by a method's place in its interface,** from pure Go:
  no cgo, no import of Wails' internal package, and no new module.
- **5 handlers are on every web view of every window:**
  - "navigation starting" and "frame navigation starting": a navigation
    that `allowNavigation` refuses is cancelled;
  - "new window requested": the request is marked handled, so no window
    is made, and on the user's press its target goes to
    `internal/desktop/opener`;
  - "web resource requested", with a filter for every address: a request
    that `allowRequest` refuses is answered in the app, with a 403 and
    no body, so it is never sent;
  - "process failed": when the browser process has exited, the policy is
    put on the web view Wails makes next.
- **`allowRequest` lets through the app's own origin, the empty pages a
  frame starts as, and `data:` and `blob:` addresses,** which never
  leave the program. It is the page policy's addition on Windows, and is
  what "before a request leaves" needs there (plan 0022, Phase 1,
  property 1).
- **A Wails that keeps the web view elsewhere is an error that names the
  field,** never a nil. `TestTheWebViewIsFound` runs in a real window
  and fails then, and so do the 4 tests of the policy.
- **A bump of Wails runs the live tests in a WebView2 window before it
  merges:** in CI's Windows job once it runs them (plan 0022, Phase 1),
  and by hand on the Windows VM until then.
- **When Wails gives an app a supported way,** the read is replaced by
  it, and this ADR is superseded.

## Consequences

- The Windows client gets its policy with no fork, no cgo and no second
  shell, and the kit can take the file as it takes `native_linux.go`.
- **A minor version of Wails can break the read.** The names are not
  part of any contract. The guard is a test in a real window, so a bump
  that is merged without that run would ship a client whose windows
  have no navigation policy: the app logs the error at each window and
  runs on, as the Linux client does when it finds no web view. The frame's
  sandbox and the app's content security policy stand without it; what
  is lost is the refusal of a new window and of a window's own
  navigation.
- The policy has a part on Windows that Linux does not have: every
  request of a web view is answered by the shell's rule. What the
  content security policy refuses is refused here a second time. No run
  has shown whether a WebSocket reaches this handler.
- Between a new web view's making and the policy, nothing of the shell's
  refuses. Wails loads the app's own address in that time. In the 1 run
  whose log was read for it, the policy was on the new web view at the
  first asking after the failure.
- The shell keeps its own small COM layer: the method places, 1 handler
  shape, and reference counts that never free a handler. It is tested
  only on Windows, in a window.
- The handlers answer `QueryInterface` for any interface with
  themselves, as Wails' own handlers answer it. WebView2 calls them on
  the window's thread, in the app's process.
- The finding on refused navigations is for the kit's Windows work too:
  a kit that cancels "navigation starting" alone lets the request out.

## Alternatives considered

- **Wait for an API of Wails':** preferred by ADR-0069, and there is
  none in v3.0.0 or v3.1.0. Asking for one costs nothing and is the
  owner's to do, since it is a public post. Windows does not wait on it.
- **A patched copy of Wails behind a `replace`:** it would make the
  handlers first-class, but the kit could not carry it, every app on the
  kit would need the same `replace`, and each Wails bump would be a
  merge. The reflection read does the job.
- **Cancel "navigation starting" alone,** as the first spike did: the
  request is sent (above).
- **Find the web view from the window handle:** WebView2 has no such
  call, and its child windows give no interface.
- **A web view of the shell's own, beside Wails:** the window, the
  bridge and the asset server would be written a second time.
- **A reader without new-window links on Windows:** refused in ADR-0069.

## References

- Shapes: [plan 0022](../plans/0022-the-wails-client-on-windows.md),
  [design/desktop.md](../design/desktop.md#the-page-policy-on-webview2)
- Builds on: [ADR-0005](0005-html-mail-rendering.md),
  [ADR-0036](0036-reader-links-open-as-new-window-requests.md),
  [ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md),
  [ADR-0069](0069-make-the-wails-client-the-windows-desktop-app.md)
