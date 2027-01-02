# frostyard/frostmail

Frostmail is a Linux mail client that works like Apple Mail.app without
looking like a GNOME or KDE app. A headless Go daemon, `maild`, owns sync,
storage and the RPC socket. The desktop app (the Wails client,
`cmd/frostmail-wails`, on Linux) and `mailctl`, a CLI, are
clients of that socket.
Start at [docs/README.md](docs/README.md);
the architecture entry point is
[docs/design/overview.md](docs/design/overview.md).

This is the canonical agent instruction file. `CLAUDE.md`, `GEMINI.md`,
`.cursorrules` and `.github/copilot-instructions.md` are relative symlinks
to it, and `.claude/skills` is a symlink to `.agents/skills/`; edit this
file only.

## Status

Frostmail is one local Linux desktop app. See the historical milestones in
`docs/plans/` and the current architecture in [the overview](docs/design/overview.md).
The no-forward WebKit proxy, GTK reader protections and live window tests
remain in place. Outlook and Exchange are account providers, independent of
the desktop platform.

## Two kinds of agent work

- **Planning and core work** (architecture, contracts, the sync engine,
  security-sensitive code, reviews): follow this file and the docs.
- **Task cards** (`docs/tasks/`, run by `make task T=NNNN` with a local
  executor model): follow [docs/tasks/EXECUTOR.md](docs/tasks/EXECUTOR.md)
  and the card. The card's `touch` list is the only set of files you may
  change. [docs/design/agent-workflow.md](docs/design/agent-workflow.md)
  explains the loop.

## Map

- `cmd/maild`: the daemon. `cmd/mailctl`: the CLI (clix/cobra; one
  `newXxxCmd(opts)` per file).
- `api/`: the RPC contract. `zz_generated.go` comes from `schema/rpc/*.yaml`
  via `tools/rpcgen` (`make gen`), and so does the Wails client's
  TypeScript client (`cmd/frostmail-wails/frontend/src/rpc/gen/api.ts`);
  `api.go`, `client.go` and `conn.go` name
  the runtime in `internal/jsonrpc` (ADR-0074).
  Never edit generated files.
- `internal/store`: SQLite (modernc, pure Go): migrations, the single-writer
  `Tx`, the durable `changes` log, queries.
- `internal/events`: fans committed events out to subscribers and replays
  the log. `internal/activity`: what maild does in the background, as
  typed entries with no text ([ADR-0055](docs/adr/0055-maild-streams-its-activity-as-typed-entries.md)):
  the only package that makes an `api.ActivityEntry`; `Classify` reads an
  error's type, never its text; clients write lines with `Line`. `internal/rpcserver`: the socket server, on the local
  JSON-RPC server, with its private Unix socket. `internal/engine`: the API
  domains over the store. `internal/rpctest`: a real server for tests.
- `internal/imapx`: the only production package that imports go-imap
  (`third_party/` and the probe `tools/msprobe` aside;
  `internal/workflowcheck` holds the rule).
  `third_party/go-imap` is a patched fork (Gmail X-GM-EXT-1); see its
  `FROSTMAIL-PATCHES.md` and [ADR-0004](docs/adr/0004-go-imap-fork.md).
- `internal/serversearch`: older mail in one folder, outside its applied
  sync window (All Mail's for Gmail labels). It uses disposable read-only
  IMAP sessions and the shared OAuth manager; search handles are tied to
  the RPC connection and the searched folder's UID generation.
- `internal/mimex`: message parsing and normalization helpers.
- Problem records ([ADR-0049](docs/adr/0049-record-problems-in-the-local-journal.md)):
  `internal/problemrec` makes the recorders of maild and mailctl (std's
  `problems`; the version rule); `cmd/maild` records `store.migrate_failed`,
  `secrets.unseal_failed` and crashes (`CrashOutput`), `internal/mailsync`
  `sync.apply_failed` (`apply.go`), `internal/render` `mime.parse_failed`;
  `cmd/frostmail-wails` is the app's (`bridge.socket_lost`). Tests read
  records from a test socket (`internal/problemstest`).
- `internal/compose`: outgoing mail (reply rules, the message builder).
  `internal/smtpx`: the only package that imports go-smtp.
- `internal/desktop/`: the desktop app's logic with no UI, which the Wails
  client uses: `conn` (local socket resolution and file saves),
  `mail` (attachment opening and thumbnails),
  `settings` (the close-to-tray choice),
  `announce` (notification IDs and reminder filtering),
  `opener` (what a link or an attachment may open), `trayhost` (whether a panel hosts the tray), `icons` (the tray
  icon) and `launcher`, which shows the All Inboxes count on the launcher
  icon on Linux (Unity's LauncherEntry signal; no Flatpak permission).
- `cmd/frostmail-wails`: the Linux desktop app, on Wails v3, with a module
  of its own (`cmd/frostmail-wails/go.mod`), cgo, GTK 4 and WebKitGTK 6.0.
  The Go shell: `bridge.go` (the `maild` stream, a line bridge per window
  that parses nothing), `shell.go` (`Shell`, the only methods a page may
  call), `windows.go` (windows and their roles), `assets.go` (the app's CSP
  and the parts cache), `parts.go` (GTK's save dialog and thumbnails),
  `host.go` (tray, launcher count and notifications),
  `dropped_files.go` (the Flatpak's reads of dropped files),
  `chrome.go` and `native_linux.go` (navigation policy, spelling, which
  drags are file drops, frame and GTK menus), and `sink.go` (the no-forward web view proxy, ADR-0071).
  `frontend/` is its React UI (Vite, Tailwind, local primitives and theme in `src/ui`):
  `src/shell/` is the only place that touches Wails' runtime,
  `src/rpc/gen/api.ts` comes from `make gen`, and `dist/` is the build the
  Go program embeds (only `dist/.gitkeep` is committed). It uses
  `internal/desktop/`'s packages, and uses a line bridge over the local Unix socket
  ([design/desktop.md](docs/design/desktop.md#the-wails-client)).


- `packaging/flatpak`: the app's Flatpak manifest, its metainfo and desktop
  entry, and the offline `go-sources.json` (`make flatpak-sources`;
  [ADR-0045](docs/adr/0045-the-desktop-app-builds-as-a-flatpak-in-ci.md)).
  The Flatpak holds the app, maild and mailctl (`/app/bin`, built from
  `go-sources.json`), the launcher `frostmail.sh`, the Background helper and
  a smoke test ([ADR-0046](docs/adr/0046-the-desktop-flatpak-carries-its-own-maild.md)).
  The app is the Wails client (`/app/libexec/frostmail-wails`,
  `scripts/build-wails-native.sh`), the only client it builds: `v0.13.0`
  held the NSGo client too, behind `FROSTMAIL_UI=nsgo`, which the launcher
  now ignores as it ignores `mygo`. The Flatpak's build has no network, so the
  workflow's `ui` job builds the client's UI first (`make wails-ui`) and
  the `flatpak` job puts it at `cmd/frostmail-wails/frontend/dist`
  ([ADR-0067](docs/adr/0067-the-flatpak-takes-the-ui-as-built-files.md));
  a local build of the manifest runs `make wails-ui` first.
  CI builds it in `.github/workflows/flatpak.yml`; on a `v*` tag,
  `stamp-version.sh` first stamps the version (without `-rc.N`) into the
  manifest, for maild's, mailctl's and the clients' builds, and the
  metainfo, which keep `flatpak` and 0.0.0 in git. `install.sh`
  installs Frostmail Dev (`org.frostyard.FrostmailDev`, ADR-0089);
  `dev-mail.sh` runs its separate host maild.
- `packaging/icons`: the app's icons.
- `dev/`: the nsl machine (`dev/nsl/provision.sh`) and the incus test mail
  server (`dev/incus/mailtest.sh`).
- `tools/rpcgen`, `tools/taskrun`: the contract generator and the task-card
  runner. `tools/testshard`: deals the packages into the shards of CI's race
  gate; `weights.txt` holds the measured seconds that balance them.
- `internal/workflowcheck`: tests of the repository's own files, not of
  product code: the workflows follow frostyard/core ADR-0021, and the
  baseline files (below) are complete, and only `internal/imapx` imports go-imap.

## Gates

- `make check` formats, then runs `make verify`: tidy, `gen-check`, vet,
  gofmt, the pinned golangci-lint (`mise install`), unit tests, and the fork's
  tests. Run it before claiming any Go change is complete.
- `make engine-it` runs integration tests against the Dovecot container
  (resetting it first). `make ci` is
  verify plus the race gate (`make race`) and the app checks, the Wails
  client's among them.
- `make race` is the race gate: `go test -race ./...`. CI runs it as 4 shards on
  runners of their own (`RACE_SHARD=I/4`, split by `tools/testshard`, which puts
  every package of `go list ./...` in exactly 1 shard), with `-count=1`. The
  required check "Race detector" passes only when every shard passed
  (`internal/workflowcheck` holds this).
- `make flatpak-sources` regenerates the Flatpak's `go-sources.json`. Run it
  after any change to the root's `go.mod` or `go.sum` or the Wails
  client's (`cmd/frostmail-wails`). CI's job
  "Flatpak sources (make flatpak-sources)" fails on a stale file.
- The Wails client's gates run where GTK 4 and WebKitGTK 6.0 are (the nsl
  machine, CI's job "Desktop app (Linux e2e, cross-builds)"), not on the
  host: `make wails-ui-check` (Biome, types, Vitest), `make wails-test`
  (the shell's vet and tests) and `make wails-live` (the same with the
  live tests, in a real GTK 4 window under Xvfb; it builds the UI first).
  `make ci` runs them too.
  Every build of the client that a person runs, and the live tests,
  take Wails' `production` tag: without it Wails runs in its debug mode,
  with the engine's developer tools in every web view
  (`TestNoDeveloperTools`; `internal/workflowcheck` holds the tag on the
  build commands).
  A change under `cmd/frostmail-wails` runs all 3; a change of the page's
  calls of the shell changes `frontend/src/shell/core.ts` and `Shell`
  together (`TestShellMethods`).
- `make vulncheck` runs govulncheck (pinned in the Makefile; needs the
  network). It is not part of `check`, `verify` or `ci`; the CI job
  "Vulnerabilities (make vulncheck)" runs it. Keep it at 0 reachable findings.
- Fix a lint finding rather than loosening `.golangci.yml`.

## Releases and dependencies

- Tags look like `v1.2.3` (`.svu.yml`: prefix `v`, `v0: true`). The next version is
  `svu next`, from Conventional Commits; on v0 a breaking change gives a minor. It names
  the candidate `vX.Y.Z-rc.N`; the release takes the candidate's version.
- A pushed `v*` tag runs `.github/workflows/release.yml`: it checks the tag is
  `vX.Y.Z` on the commit of its named `vX.Y.Z-rc.N` candidate before
  publishing the release notes.
- The Flatpak releases by promotion (plan 0013, Phase 10). A `vX.Y.Z-rc.N` tag
  publishes and attests a candidate (`flatpak.yml`); a `vX.Y.Z` tag publishes no
  image, and `release.yml` ignores candidates. After the gate and `make bump`,
  Brian runs `.github/workflows/promote.yml` by hand: it copies the attested
  candidate's digest to `vX.Y.Z` and `latest`, and builds nothing.
- Who tags and releases: Brian tags and releases. Besides him, only the
  chief-of-staff agent may tag, push a tag or release, and only on Brian's
  explicit request for that specific tag or release. No other agent role may
  tag, push a tag or release. Brian alone runs Promote; the machine account's
  token is not permitted to dispatch it.
  `make bump CANDIDATE=vX.Y.Z-rc.N` runs `make verify` on the candidate's commit, tags
  that commit `vX.Y.Z` and pushes the tag; Brian runs it, or the chief-of-staff
  agent on such an explicit request.
- A plan or ADR that adds to what a release publishes says how the release finds
  the candidate that passed the gate (`make bump`'s annotated tag names it:
  `Version vX.Y.Z (candidate vX.Y.Z-rc.N)`), and how the release checks,
  before it publishes, that it ships the bytes the gate installed: an
  attestation proves where bytes were built, not that a gate installed them.
  It keeps every pre-release check of an Accepted ADR unless another ADR
  supersedes that check.
- Internal Go modules (`go.mod`): `github.com/frostyard/clix` v0.5.3,
  `github.com/frostyard/std` v0.5.2 (direct:
  `problems`; clix needs it too). Neither `go.mod` requires MyGo
  (`github.com/egoist/mygo`) or frostui's root module
  (`github.com/frostyard/frostui`) since plan 0017's Phase 3.
  No module requires NSGo (`github.com/nsgo-dev/nsgo`) or frostui's kit
  (`github.com/frostyard/frostui/workspaceui`) since plan 0022's Phase 6
  (`internal/workflowcheck`, `TestNoModuleNeedsNSGo`).
- The Wails client's own module (`cmd/frostmail-wails/go.mod`) requires
  `github.com/wailsapp/wails/v3` v3.2.0, which frostyard does not own, and
  needs cgo with GTK 4 and WebKitGTK 6.0. Its UI
  (`cmd/frostmail-wails/frontend/package.json`) takes `@wailsio/runtime`
  3.2.0 and `@types/node` in the Node major the workflows' `NODE_VERSION`
  names. The UI's primitives
  and theme are local ([ADR-0073](docs/adr/0073-own-the-web-ui-primitives.md)).
- The Wails UI is the only npm package.
- The generated `packaging/flatpak/go-sources.json` (`make flatpak-sources`) mirrors
  the Go versions above; it changes with every bump. Run `make flatpak-sources`
  after a change to `go.mod` or `go.sum`. A dependency bump also updates every
  current-state version in `AGENTS.md`, ADRs and plans; dated historical text
  stays unchanged when it still describes the recorded fact.
  `mise.toml`, the other `packaging/` files, the workflows and `scripts/` pin no
  frostyard or bketelsen module.
## Conventions

- Go: `ctx` first; errors are lowercase, wrapped with `%w`; `slog` for logs;
  `encoding/json/v2`; no mutable package state; modern idioms (`t.Context()`,
  `wg.Go`, `omitzero`). Tests use temp dirs, `rpctest`, `imapxtest`; no
  sleeps for synchronization.
- A test stops what it starts: a `live.Mail` it connects gets
  `t.Cleanup(m.Disconnect)` (its Follow Up ticker runs on
  `context.Background()`, so closing the client does not end it), and a
  call it holds is released in a cleanup too, so a failure leaves nothing
  blocked.
- Every write goes through `store.DB.Tx`; emit durable events with `Tx.Emit`
  in the same transaction as the change. Queueing, cancelling, claiming and
  accepting an outbox message go through `store.DB.TxDurable`, which syncs
  the commit to disk ([ADR-0077](docs/adr/0077-sync-outbox-handoffs-to-disk.md)).
- An update of optional fields reads the row inside the `store.DB.Tx` that
  writes it (`IdentityUpdate`, `SnippetUpdate`): a read before the
  transaction can undo a concurrent change.
- API changes: edit `schema/rpc/*.yaml`, run `make gen`, implement. Changes
  within protocol 1 are additive only. Quote doc strings inside inline YAML
  `{...}` mappings.
- The app never fetches remote content. In the desktop app, the reader shows
  message HTML only in a frame sandboxed without scripts
  (`cmd/frostmail-wails/frontend/src/features/reader/MessageFrame.tsx`).
  A reply or forward draft quotes sanitized message HTML
  in the compose editor, in the app's own document. The frame inherits the app's CSP, which blocks network loads
  (`cmd/frostmail-wails/assets.go`; [ADR-0066](docs/adr/0066-draw-the-desktop-app-in-a-wails-window.md)).
  Its links go to the system's handler, after `internal/desktop/opener`'s
  check, and are never loaded in the reader. The proxy for every address in
  a Wails web view is the shell's sink, which forwards nothing. No change takes
  a web view off it or adds a host it leaves out. The proxy does not
  cover every DNS lookup (ADR-0071).
- SQLite databases never live on `/mnt/host` (WAL needs shared memory).
- Downloads in scripts are version-pinned and checksum-verified
  (frostyard/core ADR-0023).

## Repository baseline

The repository follows core's baseline (frostyard/core ADR-0071, its spec
`docs/specs/repository-baseline.md`, rows B1 to B16; [org-adrs.md](docs/org-adrs.md)).
`internal/workflowcheck` fails `make verify` when one of these files breaks:

- The instruction symlinks above (B1). Edit `AGENTS.md`, never a link.
- `.memory/corrections/` (B2, core ADR-0081): 1 file for each correction
  record, named `<date>-<slug>.json` (from a PR: `<date>-pr-<N>-<words>.json`),
  with exactly `date`, `scope`, `correction`, `evidence` and `promoted_to`, in
  canonical form (`JSON.stringify(record, null, 2)` and a newline; core's
  `scripts/new-correction.mjs` writes it). The old single corrections file
  must not come back (the test fails while it exists); its lines are the
  `legacy-` records. A record is permanent: never remove or rename a file,
  and change only an empty `promoted_to` (no test checks this). A fix of a
  blocking review point adds its guard and 1 record file.
- `.github/risk-paths.json` (B6, core ADR-0068): schema version 2
  (core ADR-0078): each glob has a level, `L1` to `L4`, and the default is
  `L3`. The caller `.github/workflows/risk-paths.yml` runs core's
  `pr-triage.yml` (ADR-0077, ADR-0078). It adds `level:L1` to `level:L4`, and
  `risk:high` at L1 and L2. It removes `ready-for-human` when the head moves
  after the label, or when CI is not green at the label. The PR body names
  each matched path and why the change is safe. A new release workflow,
  install script, privileged helper, secrets store or sign-in path joins the
  list in the PR that adds it, at a level by the grading rule: `L1` for the
  risk categories, `L2` for governance. A glob that matches no file fails.
- `.github/dependabot.yml` (B13, core ADR-0089): exactly 1 entry for each
  ecosystem. Each schedule has only `interval: monthly`. The entries are
  `github-actions` at `/`, `gomod` with `/` and `/cmd/frostmail-wails` in
  its `directories`, `npm` with
  `/cmd/frostmail-wails/frontend`.
  A new manifest joins its ecosystem's entry. A new ecosystem gets an
  entry. Each entry has 1 group with `patterns: ["*"]`, no `group-by`
  and no `applies-to`.
  Groups take only minor and patch updates; a major comes as its own PR.
  The npm entry ignores major updates of `@types/node`, which must keep the
  Node major the workflows' `NODE_VERSION` names; its 24.x updates still arrive.
  A gomod PR
  fails the Flatpak sources check until the owner runs
  `make flatpak-sources` on its branch and pushes the result during triage.

`.github/pull_request_template.md` (B7) holds the risk tier. Vulnerabilities
are reported privately ([SECURITY.md](SECURITY.md), B14). No `CODEOWNERS`
file (B15), and no other agent framework's tree (B16): the task-card loop
(`docs/tasks/`, ADR-0008, ADR-0021) is this repository's own.

## Repository boundary

Never commit `build/`, `node_modules`, the UI's `dist`,
credentials or real mail. Test credentials exist only for the
`frostmail-mailtest` container, which never delivers outside
`mailtest.test`. Use conventional commit subjects.

## Documentation

Docs follow core's four-category shape (frostyard/core ADR-0025): `adr/`
for why, `design/` for how, `specs/` for exact contracts, `plans/` for order.
Start new docs from the category's `TEMPLATE.md` and index them in
`docs/README.md`. Record repo-local decisions as ADRs before changing the
design they shape. Frostmail is pre-release: rewrite designs, specs and code
in place when decisions change.

A plan's "Done when" names, for each check, what the check observes, and
proves a failure case with an input that reaches the guarded code
unchanged and fails on an assertion of the guarded behavior; a success
case stays a success control. A test whose observation method is not
known yet gets its properties in the plan, and its design in the phase's
first step.

A check's record (a plan's gate or VM check) states what its evidence
shows: the observed times, counts and texts. Never state a limit, a cause
or a pass that the samples do not establish.

A confirmation that a step happened does not close a phase whose "Done
when" asks for more evidence: record the step as done and keep the phase
open. The record that closes an item without its "Done when" evidence
(the plan's phase and status) names each missing piece and who accepted
closing without it. Every other line that marks the item done (a
roadmap row, a status line) names who accepted it and points to that
record. A change that takes a deployment's details (a host, a unit's
state) out of such a record keeps the record itself: each missing piece
and who accepted closing without it.
