# The app in Lodge

Living document. Rationale: [ADR-0068](../adr/0068-serve-the-react-ui-as-lodges-mail-app.md),
[ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md),
[ADR-0005](../adr/0005-html-mail-rendering.md).
Contracts: [specs/lodge-app.md](../specs/lodge-app.md#the-web-build),
[specs/ui.md](../specs/ui.md), [specs/rpc-api.md](../specs/rpc-api.md).

## Overview

Lodge's `mail` app is the React UI of the Wails client
(`cmd/frostmail-wails/frontend`), built in its Lodge mode
([plan 0021](../plans/0021-the-react-ui-in-lodge.md), Phase 3). On the
Linux desktop the same sources run in the Wails client's window
([design/desktop.md](desktop.md#the-wails-client)); in Lodge they run in
the shell's frame, with no Go shell under them. From
[plan 0017](../plans/0017-nsgo-as-the-only-client.md)'s Phase 3.5 until
the switch, Lodge had the NSGo client's web build, compiled to
WebAssembly under a loader in `app/`; both are gone, and so is the NSGo
client itself ([plan 0022](../plans/0022-the-wails-client-on-windows.md),
Phase 6).

The web build reaches maild only through Lodge, and holds no mail of its
own: lists are views kept by maild, messages are fetched when shown, and
every change goes back to maild as an API call, as on the desktop.

The message list requests missing pages with `view.range` in live mode.
Maild keeps the unread count for the rows it has sent. `view.delta` moves
and removes rows by index and replaces changed rows already in the cache
by message ID; it does not trigger a read of a complete page. Live ranges
include snapshot indices so an expunge between the query and the delta
cannot shift a short page into the wrong positions. With an older maild
that rejects the live option, the list uses ordinary ranges and refreshes
changed cached messages by ID.

```
lodge's shell ── frame /app/mail/ ── index.html, assets/index-*.js (the React UI)
                                         │ @frostyard/lodge-client (src/lodge/)
                                         ▼
                 /app/mail/api (WebSocket, a session) ──► maild --lodge
```

## The build

The web build uses the same local primitives and theme as the desktop build
([ADR-0073](../adr/0073-own-the-web-ui-primitives.md)).

`make web-build` writes `build/web/`, which `make deb` installs as
`/usr/share/lodge/apps/mail/web/`:

1. In the nsl machine (CI runs it on the runner, `IN_NSL='sh -c'`), `pnpm
   install --frozen-lockfile` in `cmd/frostmail-wails/frontend`, then
   `vite build --mode lodge --base /app/mail/`: `index.html`, and in
   `assets/` 1 stylesheet, the scripts and Inter's fonts.
2. `packaging/icons/icon.svg` goes beside `index.html`.

Vite's mode is what makes a build Lodge's: `IN_LODGE`
(`src/lodge/lodge.ts`) is `import.meta.env.MODE === "lodge"`. The
desktop's build (`make wails-ui`, mode `production`, into
`frontend/dist`) is the same sources with it false. `make deb-check`
holds the layout: the page, the icon, an `index-*.js`, an `index-*.css`
and a font are there, and no file of the NSGo build is (`nsgo.json`, a
`.wasm` file, NSGo's scripts; `packaging/deb-check.py`'s `--glob` and
`--absent`). It also holds the base: the page's script and style sheet
are named under `/app/mail/` and are files of the package (`--page`), so
a desktop build left in `build/web`, whose page names `/assets/…`, fails
the check. `make lodge-ui-app` stages `build/web` as Lodge's app
directory, `build/lodge-ui/apps/mail`, for the browser test; CI's job
"App UI (make ui-check)", a required check, builds it after the UI's
checks. The job keeps the name the loader's job had: `make ui-check`
went with the loader.

## The UI in Lodge's frame

What `IN_LODGE` changes, in `src/`:

| Where | In Lodge |
| --- | --- |
| `main.tsx`, `lodge/start.ts` | `connectLodge({app: "mail"})`, then maild's API through `rpc/transport/lodge.ts`: lodge-client's `connectLodgeAPI`, a WebSocket to `/app/mail/api` that opens while the page is visible and pings every 30 s. The hello names `frostmail-app` (`data/session.tsx`) |
| `lodge/shell.ts`, `lodge/routes.ts` | The route follows the sidebar's source and the selection, replacing within a source and pushing a new one; a message a narrow window (under 600 CSS pixels) shows in place of its list pushes, and Back undoes it by history. `navigate` moves them, and the theme follows the shell's |
| `lodge/frameWindow.ts` | Compose, Settings, the event editor and the reminders are routes the frame shows in place of the main window, not windows |
| `features/reader/ContentFrame.tsx` | The reader's frame loads the page maild keeps from `contentURL(contentPath)`, on Lodge's content origin, with `sandbox="allow-popups allow-popups-to-escape-sandbox"` and `referrerpolicy="no-referrer"` |
| `app/ReaderContainer.tsx` | Attachments and Save As open or download content URLs with `lodge.open`. No thumbnails |
| `app/announce.ts` | Notes of `message.announced` are the browser's notifications, once Settings → General has the permission. A page the person cannot see (`pageHidden`: the tab is hidden, or lodge's `visible` is false) also notifies each due calendar reminder once |
| `lodge/lodge.ts` | Local storage under `mail:` |

**No call of the desktop's shell leaves the page.** Each call of
`shell/core.ts` is behind `isDesktop()`, which is false without Wails'
runtime, or behind a Lodge path that comes first; the app's content
policy in Lodge would refuse the request (plan 0021, Phase 1's record).
What the Go shell does on the desktop is the browser's in Lodge: its own
`window.confirm`, local React menus, a file input, a download, its
spelling. There is no window frame, tray, launcher count, Server pane or
Activity window.

## Dev and test

The app runs only in lodge, so it is developed in lodge's development build
([lodge's specs/lodge-http.md](https://github.com/frostyard/lodge/blob/main/docs/specs/lodge-http.md),
The development build), with the sibling checkout `../lodge`:

1. In `../lodge`: `make e2e-build`, `make shell-build` (nsl), then
   `FAKE_APPS=0 dev/e2e.sh ROOT`. Keep ROOT short: a socket's path is at
   most 108 bytes.
2. In this repository: `make web-build` builds the app for lodge's
   `/app/mail/`, and `dev/lodge/run.sh ROOT` stages it with maild, then
   runs `maild --lodge` on generated mail under ROOT.
3. `LODGE_ROOT=ROOT ../lodge/build/lodgectl reload` picks the app up; open
   `http://127.0.0.1:8480/mail`. After a change, stop `dev/lodge/run.sh`,
   run `make web-build` and start it again: it stages the new build, and
   lodge serves it at the next page load.

`tools/lodgeprobe -socket ROOT/run/lodge/apps/mail.sock` checks that
maild as lodge's app answers: health, a session, and a reader page from
the content route ([specs/lodge-app.md](../specs/lodge-app.md)).
`dev/lodge/run.sh` shows the environment `maild --lodge` runs with under a
lodge root. Run it with `FROSTMAIL_SECRETS=file`, or its test passwords
move into the desktop's keyring (docs/design/accounts.md, Secrets);
`dev/incus/mailtest.sh demo USER` delivers realistic demo mail.

- `dev/lodge/ui-smoke.py TOOLS` runs a disposable Lodge on `make
  lodge-ui-app`'s staged directory and a maild built from the tree, and
  drives it in headless Firefox
  ([design/testing.md](testing.md);
  [plan 0021](../plans/0021-the-react-ui-in-lodge.md), Phase 1, holds
  what it observes). With `--deb DEB` it runs on what the `.deb`
  installs, maild and the web build. `make lodge-ui-smoke
  LODGE_TOOLS=DIR` runs it with its attendance steps, and with
  `DEB=FILE` on a `.deb`. It runs by hand: no CI job has Lodge's tools.
- `make wails-ui-check` runs Biome, the TypeScript check and Vitest on
  the UI, in the nsl machine; the tests of `src/lodge` and of the Lodge
  paths run there, with no browser.

## Operational notes

- A browser keeps the window's panes and how the list is shown in its
  local storage (`mail:frostmail.ui`); clearing it resets them. A browser
  that used the React app before 2026-11-26 still has that key, and the
  build reads it again.
- If maild is not running, the client shows the connection's state and
  keeps retrying; a maild started later is picked up without a reload.
