# Plan 0021: The React UI in Lodge

- **Status:** Accepted (Brian, 2026-12-03), with
  [ADR-0068](../adr/0068-serve-the-react-ui-as-lodges-mail-app.md)
  (Accepted, Brian, 2026-12-03). No phase is done. Brian asked for the
  plan on 2026-12-03, after the NSGo client's removal from the Flatpak
  and before Windows, and the same day accepted the ADR and said to
  continue with the planned work ("Accept ADR-0068, continue with the
  planned work").

This plan makes the React UI of the Wails client
(`cmd/frostmail-wails/frontend`) Lodge's mail app again, in place of the
NSGo client's web build, so that the Linux desktop and Lodge show 1 UI.
It follows [plan 0020](0020-the-wails-client.md), which brought that UI
to the desktop, and ends what
[plan 0017](0017-nsgo-as-the-only-client.md)'s Phase 3.5 built. Nothing
that a release holds changes before Phase 3.

## What is true today (2026-12-03)

- Lodge serves the NSGo client's web build: `make web-build` builds it
  and its loader (`app/`) into `build/web`, `make deb` puts it in the
  `.deb`, and `make deb-check` refuses a React app's files.
- The React UI has its Lodge code (`src/lodge`, `src/rpc/transport/lodge.ts`),
  used when Vite's mode is `lodge`. A build in that mode compiles: `vite
  build --mode lodge --base /app/mail/` exited 0 and wrote `index.html`, 1
  stylesheet, 3 scripts and 7 font files, 1.5 MiB. No run has shown that
  build in Lodge, in any browser.
- `dev/lodge/nsgo-smoke.py` drives the NSGo build in a disposable Lodge in
  headless Firefox. The React app had no browser test of its own in this
  repository when it left (2026-11-26).
- The UI's calls of the desktop shell go through `src/shell/core.ts`; 17
  modules make them, and 9 modules outside `src/lodge` name `IN_LODGE`.

## Beside the suite kit

frostui plans a shared kit for frostyard's Wails apps
([its plan](https://github.com/frostyard/frostui/blob/main/docs/plans/suite.md),
frostui's ADR-0015 to ADR-0017 and lodge's ADR-0027; frostui #114 and
lodge #127, both merged on 2026-12-03). This client is its first user.
Its planner's brief, which Brian passed on on 2026-12-03, gives what this
plan keeps to:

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
     `/mail/…/message/<id>`; the shell's Back shows the list again.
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
  6. **No desktop call leaves the page.** The browser's console holds no
     error from a call of the desktop shell during the steps above.
  7. **The frame has no window of its own.** The title bar shows no
     window buttons, and a window command (close, minimize, the window
     menu) changes nothing in the page or the shell.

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

## Phase 3 — The switch (M)

- The rows Phase 2 chose.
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
  - `make lodge-ui-app` stages `make web-build`'s output, and CI's job
    "Wails client (UI checks, live window)", which has the UI's packages,
    calls it: that is the build's CI entry point;
  - `make ui-check` and CI's job "App UI (make ui-check)" go with
    `app/src/`. Where that job is a required check of the branch, the
    owner takes it out of the branch's rules in the same change.
- The browser test has no CI run today, as `dev/lodge/nsgo-smoke.py` has
  none: it needs Lodge's tools, a geckodriver and a Firefox. It runs by
  hand, as `make lodge-ui-smoke`, unless Phase 1 answers the open
  question below with a CI step.
- [specs/lodge-app.md](../specs/lodge-app.md#the-web-build) and
  [design/app.md](../design/app.md) describe the React build.
  `.github/risk-paths.json` and `.github/dependabot.yml` follow the files
  that moved.
- **Done when:**
  1. `make deb-check` passes on the new `.deb`. **The failure case:** it
     fails on a `.deb` made with the NSGo web build in `build/web`, and
     names the file it refuses.
  2. Phase 1's test with `--deb` passes 2 times on what that `.deb`
     installs, with the same 7 observations in its record.
  3. CI's snapshot `.deb` job builds the package with the new web build.
  4. No workflow and no make target names the NSGo web build. A test of
     `internal/workflowcheck` holds it. **The failure case:** the test
     fails on a `ci.yml` that still calls `make nsgo-lodge-app`, and on a
     Makefile whose `nsgo-test` still builds for `js/wasm`.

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
  attachment opened and saved, a link in a message, and a second Lodge
  app in front while mail arrives.

## The owner's answers

- **No held way back in Lodge (2026-12-03).** Brian accepted ADR-0068 as
  written ("Accept ADR-0068"): Lodge holds no second web build, and the
  `.deb` before a release with this build is the way back.

## Later / ideas

- The NSGo client's removal from the repository, once Windows no longer
  holds it (plan 0020, Later).
- Splitting the desktop's code out of the browser's bundle: the kit's
  browser adapter is where that belongs (Beside the suite kit).

## Open questions

- **Does CI run the browser test?** It needs Lodge's tools and a browser
  on the runner, pinned and checksummed (core ADR-0023). Phase 1 answers
  it, when the test exists; until then the test is a hand run.
- **Which browsers does Phase 4 name?** The owner's, by Phase 4. Phase 1
  and 3 run headless Firefox alone.

## References

- Implements: [ADR-0068](../adr/0068-serve-the-react-ui-as-lodges-mail-app.md),
  [specs/lodge-app.md](../specs/lodge-app.md#the-web-build),
  [design/app.md](../design/app.md)
- Follows: [plan 0020](0020-the-wails-client.md),
  [plan 0017](0017-nsgo-as-the-only-client.md) (Phase 3.5),
  [plan 0011](0011-m8-mail-in-lodge.md)
