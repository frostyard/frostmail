# 0068 — Serve the React UI as Lodge's mail app

- **Status:** Superseded by [0076](0076-remove-the-server-build.md)
- **Date:** 2026-12-03

## Context

Frostmail has 2 clients over maild's one API, and 3 places that show one:

- **The Linux desktop** has the Wails client
  ([ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md)): the React
  UI of `cmd/frostmail-wails/frontend`, in a Go shell. The Flatpak holds it
  since `v0.13.0` ([plan 0020](../plans/0020-the-wails-client.md)).
- **Lodge** has the NSGo client's web build, compiled to WebAssembly under
  a loader (`app/`), since [plan 0017](../plans/0017-nsgo-as-the-only-client.md)'s
  Phase 3.5 (2026-11-26), which took the React app's place there
  ([ADR-0063](0063-make-the-nsgo-client-the-only-client.md), step 3).
- **Windows** has the NSGo client.

ADR-0066 superseded ADR-0063 for the Linux desktop alone, and left Lodge
and Windows to later decisions. Brian asked for this ADR and its plan on
2026-12-03, in this order: the NSGo client's removal from the Flatpak,
then Lodge, before Windows.

What is known about the React UI and Lodge:

- **It was Lodge's mail app until 2026-11-26,** built from `app/` by `vite
  build --base /app/mail/`
  ([specs/lodge-app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/specs/lodge-app.md#the-web-build) held its
  contract).
- **The restored UI keeps its Lodge code.** A build in Vite's mode `lodge`
  sets `IN_LODGE` (`src/lodge/lodge.ts`): the page connects to the shell
  with `@frostyard/lodge-client` (`client/v0.3.2`, the version the loader
  takes today), reaches maild through `/app/mail/api`
  (`src/rpc/transport/lodge.ts`), keeps the shell's route in step
  (`src/lodge/shell.ts`, `routes.ts`), and shows Compose, Settings, an
  event and the reminders as routes in the frame, not as windows
  (`src/lodge/frameWindow.ts`). 9 modules outside `src/lodge` name
  `IN_LODGE`. Its hello names `frostmail-app`, which maild counts as the
  attended app.
- **A build in that mode compiles.** On 2026-12-03, `vite build --mode
  lodge --base /app/mail/` of the UI exited 0 and wrote `index.html`, 1
  stylesheet, 3 scripts and 7 font files, 1.5 MiB in all. **No run has
  shown that build in Lodge.** The UI changed for the desktop since it
  was restored (plan 0020's Phases 1 and 3): its calls of the shell go
  through Wails' runtime (`src/shell/core.ts`), and 17 modules make
  them. Whether each is kept from a page in Lodge is not known. The
  tests of `src/lodge` pass in `make wails-ui-check`; they run no
  browser.
- **The NSGo web build does less than the React app did.** Plan 0017's
  Phase 3.5 lists 11 things; 2 are built since. The 9 left are in the
  spec as gaps: among them the reader frame's wider `sandbox` list and
  its missing `referrerpolicy`, links of mail's own UI that open a tab
  and not the shell, no drop of a file on Compose, no `?fresh` draft
  route, no Save As in Raw Source, and a hello that maild does not count
  as the attended app.
- **A change of the product lands in 2 clients,** or in 1 first
  (ADR-0066's consequences). With Lodge on the NSGo client, the desktop
  and Lodge differ in what they do and in how they look.
- **The `.deb` holds the web build** (`make web-build`, then `make deb`),
  and `make deb-check` refuses a package with a stylesheet, a font or a
  file that holds React's names. Lodge serves 1 `web/` directory for an
  app.

## Decision

**Lodge's mail app is the React UI of `cmd/frostmail-wails/frontend`,
built in its Lodge mode.** The Linux desktop and Lodge then show 1 UI,
from 1 source.

1. `make web-build` builds that UI with `vite build --mode lodge --base
   /app/mail/` into `build/web`, from the frozen lockfile, and the `.deb`
   holds it.
2. The contract of the web build in `specs/lodge-app.md` is the React
   app's again where the spec marks a gap of the NSGo build: the reader
   frame's `sandbox="allow-popups allow-popups-to-escape-sandbox"` and
   `referrerpolicy="no-referrer"`, `lodge.open` for links of mail's own
   UI, dropped files, the `?fresh` draft route, Raw Source's Save As, and
   the hello that names `frostmail-app`, on a socket that opens only while
   the page is visible and gets no ping from a hidden page.
3. **The switch waits for a run in Lodge.** Before `make web-build`
   changes, a test drives the React build in a disposable Lodge, in a
   browser, and passes; [plan 0021](../plans/0021-the-react-ui-in-lodge.md)
   holds what it observes. What that run finds wrong is fixed first.
4. **The NSGo web build leaves with the switch:** the loader (`app/`'s
   `index.html` and `src/`), the client's `js/wasm` build and its web
   files, and `make deb-check`'s rule against React's files, which turns
   into a rule against the NSGo build's (`nsgo.json`, a `.wasm` file).
   `app/notify`, the Windows notifier, stays.
5. **Lodge holds no second web build.** The way back from a release with
   this build is the `.deb` before it.

This ADR supersedes ADR-0063's step 3, the NSGo web build in Lodge.
ADR-0063 then stands for Windows alone.

The release steps do not change, and nothing new is published: the
`.deb` of a release has the same name and is built by the same job from
the candidate's commit (`release.yml`), with another web build inside.

## Consequences

- 1 UI to change, test and draw for the Linux desktop and Lodge. The
  NSGo client is left for Windows alone, so 2 clients exist until Windows
  is decided.
- The 9 gaps go by the UI changing, not by 9 changes. Each still has to
  be seen: the plan compares them one by one, and also lists what the
  NSGo web build does that the React build does not.
- What the desktop gets from its Go shell is not in a browser: GTK's
  menus, the save dialog, thumbnails made by the shell, spelling in the
  system's languages. In Lodge the UI needs its own way for each, or goes
  without; the plan's comparison names them.
- The build of 2026-12-03 is 1.5 MiB with its fonts and stylesheet. The
  NSGo build's size was not measured for this ADR.
- A browser that used the React app before 2026-11-26 may still hold its
  `mail:` local-storage keys, which the build reads again; the NSGo
  build's keys (`nsgo:org.frostyard.Frostmail:`) are not read. The plan
  decides what happens to old keys.
- The UI's desktop code (Wails' runtime, the shell's calls) is in the
  browser's bundle, unused, unless the build splits it out.
- `make web-build` needs the UI's npm packages on a runner with the
  network, as the Flatpak's `ui` job does (ADR-0067).
- The NSGo client stops building for `js/wasm`: `make nsgo-test` no
  longer compiles it for Lodge, and `dev/lodge/nsgo-smoke.py` goes or is
  rewritten for the React build.
- A release with this build changes what every Lodge user of mail sees,
  with no switch back in place.

## Alternatives considered

- **Keep the NSGo web build and build its 9 gaps:** each is work in a
  client that only Windows and Lodge then use, and the desktop and Lodge
  still differ. Rejected.
- **Serve both builds, with a choice:** Lodge serves 1 `web/` directory
  for an app, so a choice needs a change in Lodge or a second app.
  Rejected: the previous `.deb` is the way back.
- **Decide Windows first:** Windows needs the shell's GTK-only code
  written for WebView2, ADR-0038's reader checks there, and an installer,
  which [plan 0018](../plans/0018-the-windows-installer-on-each-release.md)
  has not started. Lodge needs none of them. Rejected as the order.
- **A new web UI for Lodge:** the React UI has Lodge's paths and was
  Lodge's app. Rejected.

## References

- Shapes: [specs/lodge-app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/specs/lodge-app.md#the-web-build),
  [design/app.md](https://github.com/frostyard/frostmail/blob/b4db12e0ff841217a9c7c638c34865c0272d245b/docs/design/app.md),
  [plan 0021](../plans/0021-the-react-ui-in-lodge.md)
- Builds on: [ADR-0066](0066-draw-the-desktop-app-in-a-wails-window.md),
  [ADR-0067](0067-the-flatpak-takes-the-ui-as-built-files.md),
  [ADR-0063](0063-make-the-nsgo-client-the-only-client.md),
  [ADR-0061](0061-share-the-mail-client-with-nsgo.md)
