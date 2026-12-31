# 0071 — Give every web view a proxy that sends nothing on

- **Status:** Accepted (Brian, 2026-12-03)
- **Date:** 2026-12-03

## Context

The app never fetches remote content. In the Wails client
([ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md),
[ADR-0069](0069-make-the-wails-client-the-windows-desktop-app.md)) 3
layers hold that for a message
([ADR-0005](0005-html-mail-rendering.md)): maild's sanitizer, the reader's
frame under the app's content security policy, and the web view's
navigation policy. On WebView2 the shell also answers every request that
is not the app's own
([ADR-0070](0070-read-the-web-view-out-of-wails-window-on-windows.md);
[design/desktop.md](../design/desktop.md#the-page-policy-on-webview2)).

[Plan 0022](../plans/0022-the-wails-client-on-windows.md)'s Phase 2 asks
for an observer of every request a web view starts. Its first step gave
the web view a proxy of the test's own, and beside it a canary that
records every TCP connection to a loopback port, where the canary of the
tests until then recorded HTTP requests alone. The facts below were run on
2026-12-03, on main's code (`196347f1`) with the tests' changes, in the
reader's frame as `MessageFrame` makes it, with a message's HTML raw (no
sanitizer):

- **A press on a link connects from the web view.** The navigation policy
  refuses the navigation and hands the link to the opener, and the web
  view opens a connection to the link's host all the same. On WebKitGTK
  2.54.0 an `https` link's press gave the canary 1 connection with a TLS
  hello, and an `http` link's 1 connection with no request. On WebView2
  158.0.4370.45 an `https` link's press gave it 2 connections with a TLS
  hello, and an `http` link's 1 with no request.
- **On WebView2 the button's going down is enough.** With the button held
  down on an `https` link and never let go on it, the canary got 2
  connections with a TLS hello, and the opener was given nothing. With
  the test's proxy, a link's being shown and the pointer's moving over it
  asked the proxy for nothing. Neither was run on WebKitGTK.
- **A hint of the page's connects with no press.** `<link
  rel="preconnect">` to an `https` address gave the canary a connection
  with a TLS hello on both engines (1 on WebKitGTK, 2 on WebView2), and to
  an `http` address 1 connection with no request on both. `<link
  rel="prerender">` gave it 4 connections on WebView2 and none on
  WebKitGTK. The content security policy was on in each run. `prefetch`,
  `preload`, `modulepreload`, `dns-prefetch` and an `<img>` gave the
  canary no connection on either engine.
- **The hostile corpus reached the canary.** The 53 files of
  `internal/render/testdata/hostile`, shown raw in the frame with no
  press, gave the canary 2 connections with no request on WebView2. On
  WebKitGTK they gave it none in 3 runs, and 1 connection with no
  request in a fourth. One file of the corpus holds a `preconnect` hint.
- **The shell's handlers were on in these runs.** The navigation was
  refused and the opener got the link, or nothing, as the policy says,
  and on WebView2 the request handler was answering every request that
  is not the app's. The connections were made all the same: they carry
  no request for a handler to answer.
- **WebView2's runtime asks for a name of its own.** With the test's
  proxy, each browser process asked the proxy once for
  `config.edge.skype.com:443`, a name no page of the tests holds.
- **With a proxy that sends nothing on, nothing reached the canary.**
  Each engine takes a proxy for every address: WebKitGTK on a web view's
  network session, WebView2 from its browser arguments, with
  `<-loopback>` in the bypass list for loopback addresses. In every run
  above repeated with such a proxy, the canary got 0 connections, the
  proxy was asked instead (`CONNECT` for an `https` address, a connection
  with no request for an `http` one), and the app's own pages loaded.

What a connection tells its host: the address of the user's machine, the
time, and for `https` the host's name. A message the sanitizer has
rewritten holds its links, so the press's connection is in the app as
it is used. The release `v0.13.0` (Linux) was not run. From it to
`196347f1` the files of the Linux policy gain a function that WebView2
alone uses and one that does nothing on Linux, and `MessageFrame` does
not change.
The hints are not in a sanitized message: the sanitizer removes `<link>`
(`internal/render/sanitize.go`), so they reach the frame only past a
fault of the sanitizer's.

## Decision

Every web view of the desktop app has a proxy for every address, loopback
addresses too, and the proxy is the shell's **sink**: a listener at a
loopback port the system picks, which closes each connection and sends
nothing on (`cmd/frostmail-wails/sink.go`).

- **On Linux** the shell sets it on the web view's network session when
  it prepares a window, before the window's first page commits
  (`webkit_network_session_set_proxy_settings`, a custom proxy with no
  host left out).
- **On Windows** the shell names it in WebView2's browser arguments
  (`--proxy-server`, and `--proxy-bypass-list=<-loopback>`), which Wails'
  options pass to the environment every window's web view is made in.
- **The app does not start without it.** When the sink's port does not
  open, the app ends with an error.
- **A developer's run has none.** With `FROSTMAIL_DEV_URL` set, the pages
  come from a server on the developer's machine, which the sink would
  keep out.

The sanitizer, the frame's policy, the navigation policy and WebView2's
request handler stay as they are. The sink is not a reason to loosen one:
each of them refuses what it refused, and the sink ends what none of them
is asked about.

## Consequences

- A connection that a press or a hint opens ends at the sink, on this
  machine. The link's host hears from the user's browser alone, after the
  opener's check, when the press is whole.
- No page of the app can ever load from the network. The app's pages come
  from the app, mail parts from the shell's parts cache, and maild is
  reached by the shell; a later feature that wants an address loaded goes
  through the shell or maild.
- WebView2's own asking for `config.edge.skype.com` ends at the sink.
  What the runtime does without its answer is not known; in the runs the
  app's pages loaded and the tests passed.
- A loopback port is open while the app runs. Any program of the machine
  can connect to it, and gets the connection closed.
- The page policy grows on both platforms, which frostui's kit of the
  Wails apps is to take
  ([plan 0022](../plans/0022-the-wails-client-on-windows.md#beside-the-suite-kit)):
  its planner hears of the finding and of the sink.
- The live tests open the sink with an observer that records what each
  connection asked before it closes it, so a test sees a request to any
  name, whether or not the name exists. The tests' canary records every
  connection, and a connection that reaches it went past the proxy.
- The Linux live tests also observe DNS questions to their private resolver
  ([design/testing.md](../design/testing.md#the-dns-observer)). With the
  sink in place, an app-document `dns-prefetch` hint reached the resolver
  in [plan 0022's Linux run](../plans/0022-the-wails-client-on-windows.md#linux-dns-observation).
  The sink stops connections sent to it, not every DNS question.
- **Not shown by any run:**
  - whether WebView2 looks up a page's name with the sink in place;
  - non-TCP traffic apart from the Linux DNS check (e.g. QUIC, WebRTC);
    the reader's frame runs no script;
  - the app in its Flatpak, where WebKitGTK's network process runs in a
    sandbox;
  - a machine whose administrator sets the engine's proxy by policy;
  - the original connection findings on other versions (the runs in
    Context used WebKitGTK 2.54.0 and WebView2 158.0.4370.45);
  - a held button on a link, on WebKitGTK.

## Alternatives considered

- **Turn each engine's early connections off.** Chromium's are behind
  feature names that change with the runtime, which updates itself, and
  WebKitGTK has no setting for a connection at a navigation's start. Each
  new way to connect would need its own switch, found after the fact.
- **Remove the hints in the sanitizer alone.** It removes them already.
  The links must stay, and the press is what connects.
- **Links that are no anchors,** opened by a script of the frame's. The
  frame runs no script (ADR-0005).
- **A proxy address where nothing listens.** Another program can listen
  at any fixed port, and would then be asked what the web views ask.
- **The system's firewall or a network namespace of the app's own.**
  Neither is the app's to set in a Flatpak or on Windows without an
  administrator.
- **`--host-resolver-rules` on WebView2,** to fail every lookup. The Linux
  DNS observer does not test WebView2, so this stays an open question of
  plan 0022.

## References

- Shapes: [design/desktop.md](../design/desktop.md#the-no-forward-proxy),
  [design/testing.md](../design/testing.md#the-observer-at-the-sink),
  [plan 0022](../plans/0022-the-wails-client-on-windows.md)
- Builds on: [ADR-0005](0005-html-mail-rendering.md),
  [ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md),
  [ADR-0069](0069-make-the-wails-client-the-windows-desktop-app.md),
  [ADR-0070](0070-read-the-web-view-out-of-wails-window-on-windows.md)
