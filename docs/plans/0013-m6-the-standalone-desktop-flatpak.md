# Plan 0013: M6 The standalone desktop Flatpak

M6 makes `org.frostyard.Frostmail` a Flatpak that works on its own: the
app, maild and mailctl in one package, local mail by default, and lodge as
a connection the user chooses
([ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md)).
It builds on the CI Flatpak of
[ADR-0045](../adr/0045-the-desktop-app-builds-as-a-flatpak-in-ci.md) and
reuses frostnotes' pattern
([ADR-0031](https://github.com/frostyard/frostnotes/blob/main/docs/adr/0031-the-desktop-app-ships-as-a-flatpak-with-its-own-notesd.md)).
It is frostmail's part of the suite's standalone Flatpak program
(Odrade's desk; core
[plan 0010](https://github.com/frostyard/core/blob/main/docs/plans/0010-suite-packaging.md)),
whose steps 3 (Mail) and 6 (the clean-install gate) it carries. It
replaces the roadmap's M6 row for packaging; Google and Microsoft
verification stay there.

The local engine exists. This plan is packaging, lifecycle, permissions
and onboarding, not new mail features. Tests use generated mail and the
`frostmail-mailtest` container, as plan 0011 does, unless a phase says
otherwise.

Status: **done** (2026-10-30). Phase 1's last step, core's amendment,
merged on 2026-10-29 ([core#175](https://github.com/frostyard/core/pull/175):
ADR-0058, ADR-0062 and plan 0010 link ADR-0046). Core's plan 0010 records
Mail's `v0.4.0` release, listing and install
([core#176](https://github.com/frostyard/core/pull/176), merged 2026-10-30).
Phases 2 to 10 are done, as the status below says. Issue
[#149](https://github.com/frostyard/frostmail/issues/149), the gate's open
finding, is closed: [PR #151](https://github.com/frostyard/frostmail/pull/151)
fixed it (merged 2026-10-30). The open question on lodge mode with the
window closed stays open.

Status (2026-10-29): **Phase 1 is open:** Brian accepted ADR-0046 on
2026-10-28, and ADR-0013, 0041 and 0045 say that it amends them in part;
core's amendment of ADR-0058 and plan 0010 is still to come.
**Phases 2 and 3 are built** (PR #126, merged 2026-10-28): maild and
mailctl in the Flatpak's build, the launcher, the lock, `-log`, `rpc.shutdown`, `build`,
the paths and the smoke test. CI's "Flatpak build and test" runs the smoke
test; the desktop VM checked the portals, Background and `flatpak-spawn` on
2026-10-28 (below). **Phase 4's secrets part is built (PR #130, merged
2026-10-28):** `--talk-name=org.freedesktop.secrets`, the Flatpak's keyring
namespace and the store id, the no-fallback rule with `ErrNoKeyring`'s
message, the probe in `account.create`, and the unit tests on `dbustest`.
**Phase 4 is done:** the notification click (#136, merged 2026-10-28), and
the OAuth check passed on the VM on 2026-10-29 ([below](#oauth-check-2026-10-29)).
**Phase 5's code is built (PR #132, merged 2026-10-28):**
Save As through the file chooser portal in both modes, attaching by bytes
in both modes, with the portal's Rust tests and the Vitest tests. **Phase 6 is built (PR #131,
merged 2026-10-28):** the first-run welcome, the Server pane's notes, the
ordered change of mode in the shell (`mailctl shutdown`, the write-back,
`frostmail --start-maild`), the settings window without a maild, and their
unit, smoke and end-to-end tests. **Phase 7's code is built (PR #135, merged 2026-10-28):** `mailctl import DIR`, the
welcome's move note (`host_mail_found`) and the steps in
[design/desktop.md](../design/desktop.md#the-flatpaks-own-maild), with unit
tests on staged exports.
**The desktop VM checks of Phases 4 to 7 ran on 2026-10-28**
([VM check 2026-10-28](#vm-check-2026-10-28)): Phases 5 and 6 pass; Phase 4
passes items 1, 2, 5 and 6, fails item 3 (the click, not built) and did not
run item 4 (OAuth); Phase 7 fails, because a window left open during the
import does not reconnect, though its other checks pass. Fix PRs: #136 (the
click), #137 (the setup's error text) and #138 (import starts maild again).
The CI bundles of #136 and #138 passed the failed checks on the VM the same
day (below), and all 3 are merged. The OAuth check (item 4) passed on
2026-10-29, so every desktop VM check of Phases 4 to 7 passes.
**Phase 8's workflow part is built (PR #143):** a `vX.Y.Z-rc.N` tag
publishes and attests a candidate without moving `latest`, with a dry-run
test. **Phase 10's workflows are built (PR #145, and PR #147 for the release tag):** the Promote workflow
copies the tested candidate's digest to `vX.Y.Z` and `latest`, a
`vX.Y.Z` tag no longer publishes the Flatpak, and `make bump
CANDIDATE=vX.Y.Z-rc.N` tags the candidate's commit, so the `.deb` holds the
same code ([ADR-0048](../adr/0048-tag-each-release-on-its-tested-candidates-commit.md)).
**Phase 8 is done (2026-10-29):** Brian pushed `v0.4.0-rc.1` and
`v0.4.0-rc.2`, and the clean VM installed rc.1 from flatpak-index's staged
catalogue with its attested digest ([below](#phase-8-check-2026-10-29)).
**Phase 9 is done on rc.2 (2026-10-29,
[Clean-install gate 2026-10-29](#clean-install-gate-2026-10-29)):** items 1
to 4, 6 and 7 passed, and item 5 passed with an update of the same schema;
items 1 to 4 ran on rc.1 and items 6 and 7 on rc.2. Brian decided that rc.2
counts as tested as it is, that the update of the same schema satisfies
item 5 for this release, and that maild's end with the last window when the
Background portal is refused is the accepted behaviour, which ADR-0046 and
[design/desktop.md](../design/desktop.md) now say
([Decisions](#decisions-2026-10-29)). One finding stays open as issue #149: a
click on the old build's notification after the update replaced maild but
did not open its message in the open window.
**Phase 10's release and its install check are done (2026-10-29):** Brian
tagged `v0.4.0` on rc.2's commit and ran Promote, so `v0.4.0` and `latest`
name rc.2's digest; flatpak-index lists it (flatpak-index#6), and a fresh VM
installed it with the README's commands
([Phase 10 check](#phase-10-check-2026-10-29)). Left: core's plan 0010
Mail row records it (Lucilla).

## Who helps

- **Brian:** accepts ADR-0046; pushes the candidate and release tags;
  runs the promotion (Phase 10); makes the GHCR package public (ADR-0045); answers the plan's open
  questions.
- **Lucilla** (package delivery): core's amendment of ADR-0058 and plan
  0010; a test remote for a release candidate (Phase 8); the listing in
  `flatpak-index/apps.json` (Phase 10).
- **Duncan** (nsl and test machines): `make flatpak-sources` with a third
  generator in the nsl machine; a disposable desktop VM for Phases 4 to 10:
  Snow (GNOME on Wayland, real xdg-desktop-portal, Flatpak, a user install
  of `org.gnome.Platform//51`), with snapshots, and a route to the
  `frostmail-mailtest` container.

## Phase 1 — Decide (planner, small)

- [ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md) and
  this plan, indexed in [docs/README.md](../README.md).
- On acceptance, link-only changes to the Status lines of ADR-0013, 0041
  and 0045: "Accepted; amended in part by 0046".
- Core amends ADR-0058's "not shipped" line and plan 0010's Mail row (a
  core change, with Lucilla).
- **Done when:** Brian accepts ADR-0046, and core's amendment is merged.

## Phase 2 — maild and mailctl in the build (planner, medium)

- The manifest's `maild` module: the Go SDK extension, `CGO_ENABLED=0`,
  `go build` of `./cmd/maild` and `./cmd/mailctl` into `/app/bin`,
  offline from `go-sources.json` with a `file://` `GOPROXY`.
- A Go sources generator: port frostnotes' `tools/flatpakgo` (it must skip
  the local `replace` of `third_party/go-imap`). `make flatpak-sources`
  writes 3 files; `scripts/flatpak-sources.sh` and CI's "Flatpak sources"
  job check all 3.
- The install layout: `/app/bin/frostmail` (a launcher that only `exec`s
  the app in this phase), `/app/bin/maild`, `/app/bin/mailctl`,
  `/app/libexec/frostmail-app`.
- The build's tests add `maild -version` and `mailctl --help`.
- **Done when:** CI's "Flatpak build and test" passes on a PR, and the
  bundle it uploads runs `flatpak run --command=mailctl
  org.frostyard.Frostmail --help`.

## Phase 3 — One local maild (planner, large)

- `internal/config` and `paths.rs`: the shared socket under
  `$XDG_RUNTIME_DIR/app/org.frostyard.Frostmail/`, and the window's cache
  from its own `XDG_CACHE_HOME` in the Flatpak, with unit tests.
- maild: the `flock` on `<data dir>/maild.lock`; in the Flatpak, the mode
  check of `app.json` under the lock; `-log` with rotation past 1 MiB once
  it holds the lock; `rpc.shutdown` (caller `local`) and `rpc.hello`'s
  optional `build` (`schema/rpc/rpc.yaml`, `make gen`); `-build`, which
  prints the instance's `app-commit`.
- The launcher: `--background`; the start through `flatpak-spawn
  --latest-version` and its `SIGKILL`; the forward-only replacement by
  `build`; the Background request helper (PyGObject).
- `finish-args` as ADR-0046 lists; `install.sh` keeps its own for the
  development bundle with a host maild.
- The smoke test in the build, without portals: `frostmail --background`
  at the Flatpak's socket; a second maild on the same data directory
  exits; `mailctl` reads and writes through it; the launcher with a
  stand-in `flatpak-spawn` ends it, and maild lives on; with `app.json`
  naming lodge, `--background` exits 0 and starts nothing; a launcher
  held after it read "local", while `app.json` changes to lodge, starts a
  maild that exits without opening the database; a running maild whose
  `build` differs from the stand-in latest commit is shut down and
  replaced, and one that matches is kept, also when both builds report the
  same version; the log turns over.
- **Done when:** the smoke test passes in CI, and `make check` passes.

## Phase 4 — Secrets, sign-in and notifications in the sandbox (planner, medium)

- `--talk-name=org.freedesktop.secrets`; the Flatpak's item namespace
  (`application=org.frostyard.Frostmail`, `store=<store id>`) and the
  store id in the database; the no-fallback rule and `ErrNoKeyring`'s
  message; the probe before account setup saves an account. **Decided:**
  the probe runs inside `account.create`, before the insert: it writes,
  reads back and deletes a probe secret (`secrets.Probe`), and fails with
  `unavailable`, adding no account, when the store cannot keep one. It is an
  existing method, so there is no new IDL method and no app change: the
  setup screen already shows `account.create`'s error. Unit tests on
  `dbustest`: two stores with an account 1 each on one service keep
  their own secrets.
- A notification's click through `flatpak-spawn --latest-version`.
- [design/accounts.md](../design/accounts.md#secrets) and
  [design/desktop.md](../design/desktop.md) follow.
- **Done when,** on Duncan's desktop VM with a CI bundle:
  1. a password account on the mailtest container is added, and its secret
     is in the keyring under the store's namespace (`secret-tool search
     application org.frostyard.Frostmail store <store id> key
     account/<id>/password`), not in a file;
  2. in a session with only the `session` collection, setup asks for a new
     "Default keyring", and a cancel fails the setup with no account saved;
  3. a new message notifies with the window closed, and its click opens the
     window at the message, in its own sandbox (`flatpak ps`);
  4. an OAuth sign-in completes through the loopback redirect (see Open
     questions for the account);
  5. with a host maild (from `make install`) and the Flatpak each holding
     an account 1 with different passwords, both sync, and neither item
     changes when the other store writes;
  6. after `flatpak uninstall --delete-data` and a new install, the new
     store asks for its account's password and does not read the old
     items.

## Phase 5 — Files in the sandbox (planner, medium)

- Save As through `FileChooser.SaveFile` in the Flatpak, in both modes;
  Tauri's dialog elsewhere.
- Attaching by `draft.attachData` in the Flatpak, in both modes.
- ADR-0045's Save As limit is closed in [design/desktop.md](../design/desktop.md).
- **Built (PR #132):** `app/src-tauri/src/portal.rs` (the portal's call
  and its unit and session-bus tests), the commands `in_flatpak` and
  `portal_save_file`, `filesAsBytes` in the window's transport,
  `saveMessage.flatpak.test.ts` and `ComposeDrop.flatpak.test.tsx`.
- **Done when,** on the desktop VM (the checks wait for it): Save As writes
  a message into `~/Documents` in local mode and in lodge mode (lodge's
  development build on the VM); a 25 MB attachment is sent in both modes; a
  cancelled Save As writes nothing.

## Phase 6 — First run and the modes (planner and Codex, medium)

- A store with no account opens on account setup, with "Connect to
  lodge…" as a secondary action.
- The Server pane's texts (ADR-0046), from local facts only; the ordered
  stop (write `app.json`, `rpc.shutdown`, take the data lock, or write
  local back after 30 s); saving local starts maild through the launcher.
  [Historical settings decision](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md#decision) first, then the card.
- An e2e test in the nsl machine: local, then lodge (maild stops, the
  local data stays), then local again (the pane warns that the accounts
  resume, then the same accounts return); the warning also with lodge
  unreachable; a maild that will not stop leaves the mode local, with the
  pane's error.
- **Done when:** the e2e test passes, and on the desktop VM a switch to
  lodge leaves no maild in `flatpak ps`, and a login with the autostart
  still registered starts none.

## Phase 7 — The optional move from a host maild (planner, medium)

- `mailctl import DIR`, with `export --check`'s validation and its
  refusals; tests with a staged export.
- The app's note when the store is empty. Originally it also required the
  host's data directory to exist; [ADR-0083](../adr/0083-drop-the-flatpaks-home-permission.md)
  removes that check.
- The steps in [design/desktop.md](../design/desktop.md).
- **Decided in the build:** the note sits in the first-run welcome
  ([ui.md](../specs/ui.md#first-run-m6)), its dismissal is kept in the
  window's `localStorage`, and it does not show in the development bundle
  (then distinguished by its `FROSTMAIL_SOCKET` override; see
  [ADR-0089](../adr/0089-separate-the-development-flatpak.md) for the separate
  development ID). Import stages the export in the data directory first,
  and also moves aside the store's `blobs` and `secrets.json` when
  they exist, with the database's stamp.
- **Done when,** on the desktop VM with a host maild from `make install`
  and generated mail, after the Flatpak's first launch (its maild running,
  its store empty): nothing changes until the user runs the move steps
  (originally three; [ADR-0083](../adr/0083-drop-the-flatpaks-home-permission.md)
  adds a separate daemon start). After them, with the window left open
  during the import, the Flatpak's maild lists the same accounts and syncs
  without a new sign-in, the host's maild is disabled, the host's keyring
  items and data and the export directory are untouched, and the pristine
  database sits aside. An import into a store with an account refuses and
  changes nothing.

### Export grant check 2026-12-28

On an isolated staged Flatpak (Flatpak 1.16.6, GNOME Platform 51),
`flatpak enter` showed that the daemon started by `3f953a0f` could read
the source `secrets.json` after both a successful import and a refusal
for a non-empty store. With the separate start from ADR-0083, no daemon
answered `mailctl hello` between either import and the host start. After
each start, the test account was listed and the actual daemon sandbox
could not see the source `secrets.json`. The three export file checksums
were unchanged. This check used synthetic data and the file secrets
backend; it did not exercise desktop reconnection, the keyring or sync.

## VM check 2026-10-28

On Duncan's desktop VM `frostmail-desktop` (Snow `20261028172907`, GNOME 48
on Wayland, real portals), with the CI bundle of main at `1fb303c`
(Flatpak run 40758470007, commit "Built from 1fb303c"; flatpak-index has no
`frostmail` yet) and the `frostmail-mailtest` container. The container's
certificate is self-signed, so each maild ran with `FROSTMAIL_INSECURE_TLS=1`
(`flatpak override --user --env=…`, and a drop-in for the host's
`maild.service`). Lodge mode used lodge's development build (`lodge-e2e`, lodge
`e76a17c`) on the VM's loopback and `maild --lodge` with a mailtest account,
staged as `app/e2e/lodge.e2e.ts` stages it. The screenshots and the check
scripts are in Irulan's home, `evidence/plan-0013-vm-2026-10-28/`.

**Phase 4.**

1. Pass. test1, added on the setup screen, has its item in the login
   collection: `application=org.frostyard.Frostmail`, `store=b5cc3370…` (the id
   in `frostmail.db`), `key=account/1/password`. There is no `secrets.json`,
   and no file under `~/.var/app/org.frostyard.Frostmail` holds the password.
2. Pass, with a wrong text. With only the `session` collection (the login
   keyring moved away, gnome-keyring restarted), Add Account asked "Choose
   password for new keyring … called 'Default keyring'". Cancel added no
   account, and maild logged "the Secret Service's prompt was dismissed"; but
   the setup screen said "Set up your Google client under Sign-In first." Fix:
   #137, the setup shows `account.create`'s own error.
3. Fail (not built). With no window, a new message notifies (from maild), and
   the click opens the window at the message; but that window
   (`frostmail-app --open-message 13`) is a child of maild, in maild's sandbox,
   and `flatpak ps` shows no new instance. Fix: #136, the click through
   `flatpak-spawn --latest-version`.
4. Not run on 2026-10-28: it needs a Google account that may sign in from
   the VM. It passed on 2026-10-29 ([OAuth check](#oauth-check-2026-10-29)).
5. Pass. The host's maild (`make install`, test1) and the Flatpak's (test2,
   another password), each with an account 1, both synced a new message. A
   write of a new value in one store changed only its own item; the other
   item kept its Modified time and its secret's hash. The host's item has
   `application=frostmail` and no store.
6. Pass. After `flatpak uninstall --delete-data` and a new install, test1
   added with no password in the new store (`store=5ebad2fe…`) showed "Sign in
   again" ("no password is stored"), though the old store's item
   (`store=5058caad…`, the same key) was still in the keyring, unchanged.
   `--delete-data` leaves the old store's items in the keyring.

**Phase 5.** Pass, in both modes.

- Save As opened the portal's "Save Message" dialog and wrote the message
  into `~/Documents`: mode 0600 in local mode (`message.save`), 0644 in lodge
  mode (`save_content`). A cancelled Save As wrote nothing, with no error.
- A 25,000,000-byte attachment (`AttachmentLimit`), attached through the
  portal, was sent in each mode; test2's copies decode to the file's SHA-256.
  A 25 MiB file (26,214,400 bytes) is refused: "would take the draft's
  attachments past the 25 MB limit".

**Phase 6.** Pass.

- The first run showed the welcome ("Add Account…", "Connect to lodge…") and
  the settings window on Accounts.
- A switch to lodge (`http://127.0.0.1:8470`) wrote `app.json` and stopped
  maild; no maild ran. After a log out and in, the autostart entry
  (`frostmail --background`) ran and started no maild (`flatpak ps`).
- With lodge down, the window offered "Server Settings…"; the switch back
  showed the pane's local-mode text, started maild, and brought back test1
  with its mail. `app/e2e/mode.e2e.ts` passed in CI at `1fb303c`.
- In this run, `flatpak ps` still listed maild's old instance after the
  switch, because the window of item 3 above ran in it; no maild ran.

**Phase 7.** Fail: a window left open during the import does not reconnect.
The other checks pass.

- The host's maild (`make install`) held test1 with 311 generated messages.
  The Flatpak's first launch showed the welcome with the move note and its
  3 commands; its store stayed empty, and the host's maild ran until step 1.
- The 3 steps: `export` (311 blobs, 1 secret, schema 19); `import`, with the
  window open, validated the export, stopped the Flatpak's maild, placed the
  export and put the earlier database aside
  (`frostmail.db.before-import-20261028T204240Z`, and its blobs).
- At the next start, maild moved the secret into its namespace and synced a
  new message with no sign-in. The host's `maild.service` stayed disabled;
  the host's database, its keyring item and the export directory kept their
  checksums.
- The gap: the window left open did not reconnect. Import stopped maild and
  nothing started it, and "open Frostmail again" from the shell only focused
  the open window, so the launcher did not run. Closing the window and
  opening it again started maild. Fix: #138, import starts the Flatpak's
  maild again (`frostmail --start-maild`).
- A second import, into the store with the account, refused ("holds 1
  account, 312 messages … nothing was moved", exit 1), and every file kept
  its checksum (SQLite added an empty `-wal` and its `-shm`). It also left
  maild stopped (the same fix, #138).

**The fix PRs, checked again on the VM (2026-10-28).**

- #136's bundle: maild's `FROSTMAIL_APP` is `/app/libexec/frostmail-open`.
  With no window, a click opened the window at the message in a new
  instance (`flatpak ps`), in another PID namespace than maild. After an
  update (main's bundle installed as the latest deployment while #136's
  maild ran), the click on the old maild's notification ran the latest
  launcher: it replaced the old maild with the latest, and the window opened
  with the latest `app-commit` and lived on. Until that window closed,
  the old instance stayed in `flatpak ps`, holding only the `flatpak-spawn`
  that waits for it.
- #138's bundle: with the window open, `import` printed "maild started with
  the imported accounts; open windows reconnect." The window reconnected by
  itself and listed the imported mail, and a new message synced. A second
  import refused and printed "maild started again"; maild answered after it.

For Phase 8: the Flatpak's maild reports the version `flatpak`, and the
bundle's version is 0.0.0. (Fixed for the next candidate: see Phase 8,
"The candidate names its version".)

### OAuth check 2026-10-29

Phase 4 item 4 passed, with the CI bundle of main at `8c5a5a7` (Flatpak run
40878636033). The account is the Google test account Brian named on the
desk (T421c); its address stays out of this record.

- The VM needed 2 things first. The clean Snow image has no web browser, so
  Firefox from Flathub became the default, for the OpenURI portal. The
  bridge's resolver answered `192.0.0.88` for `accounts.google.com`, so the
  VM used public resolvers for this check only (Duncan fixes the bridge).
- Brian entered his own Google Desktop-app client in Settings, Sign-In
  (Frostmail has no verified client yet), added the account as Gmail with
  OAuth, and signed in. Firefox went through Google's sign-in, the
  unverified-app warning and the consent page, then to
  `http://127.0.0.1:<port>/`: the loopback redirect reached maild, with no
  pasted address (ADR-0043).
- The account is `signedIn`, and it synced: INBOX 12, All Mail 16, Sent 2,
  Drafts 1, Spam 6, Trash 11 and a label; Google's "new sign-in" alert of
  the minute arrived in the INBOX.
- The keyring holds `account/1/refresh-token` and
  `oauth/google/client-secret` under `application=org.frostyard.Frostmail`
  and the store's id; the data directory has no `secrets.json`.
- maild logged "sync stopped: sign in again" once, in the same millisecond
  as the account's creation, before the sign-in: the setup creates the
  account, then authorizes it. The account synced after the sign-in.
- Afterwards the VM went back to its `clean` snapshot; no snapshot keeps the
  client's secret or the token.

## Phase 8 — A release candidate (Brian and Lucilla, small)

The clean-install gate comes before the public release, so the gate tests
a candidate, and the release promotes that same digest.

- The publishing workflow learns pre-release tags: Built (PR #143). In
  `.github/workflows/flatpak.yml`, the step "Name the OCI tags" sorts the
  tag: `vX.Y.Z-rc.N` pushes the version and `sha-` tags and attests the
  digest, and leaves `latest` and the Frostyard remote alone; any other
  `v*` tag fails before it pushes. (PR #143 also let `vX.Y.Z` publish and
  move `latest`; Phase 10 took that away: a `vX.Y.Z` tag now publishes
  nothing, and the promotion moves `latest`.) `release.yml` ignores `v*-*` tags, so a candidate makes
  no `.deb` and no GitHub release. `scripts/flatpak_publish_test.go` runs
  the publish job's steps with stub `skopeo` and `gh` for each kind of tag.
- The candidate names its version: Built (2026-11-02). `v0.4.0` and
  `v0.4.1` installed as 0.0.0 (`flatpak info`), because nothing put the
  tag into the build. Now the flatpak job's step "Stamp the release
  version" runs `packaging/flatpak/stamp-version.sh` on a `v*` tag before
  the build: `X.Y.Z`, without `-rc.N`, goes into maild's ldflags and, with
  the build's UTC date, first into the metainfo's `<releases>`. The
  promoted digest is the candidate's, so the release shows `X.Y.Z`. The
  build's `appstreamcli validate` checks the stamped metainfo before
  anything is published. `scripts/flatpak_stamp_test.go` runs the step for
  each kind of tag and tests the script.
- A test remote that serves the candidate's digest only: Lucilla chose
  flatpak-index's staged catalogue
  ([Stage a candidate](https://github.com/frostyard/flatpak-index#stage-a-candidate),
  core [ADR-0062](https://github.com/frostyard/core/blob/main/docs/adr/0062-make-desktop-suite-apps-standalone-flatpaks-with-opt-in-lodge.md)):
  `scripts/build-index.py` builds it with the candidate's digest as the tag,
  and the VM serves it at `127.0.0.1:8765`. Lucilla writes the VM's steps
  (T488).
- Brian pushes 2 candidate tags: `v0.4.0-rc.1` for the gate, and
  `v0.4.0-rc.2` on a later commit of main for Phase 9's update check
  (item 5). `svu next` gave `v0.4.0` for them. The release tag `v0.4.0`
  goes on the commit of the candidate that passes the gate (Phase 10).
- **Done when:** the VM installs the candidate from the test remote, and
  `flatpak info` shows the attested digest.

### Phase 8 check 2026-10-29

Pass. The candidate `v0.4.0-rc.1` is
`ghcr.io/frostyard/frostmail@sha256:db7b2d97b06b2b7da8806375bdefc35a2dbce3e22023fe5c86eff3ccec60645a`
("Built from ddad3ba", attested by `flatpak.yml` on the tag).

- The staged catalogue was built on the team VM, where `gh` is signed in,
  from a fresh clone of flatpak-index at `36eafa7`, with that digest as the
  only tag: `build-index.py` verified the attestation and wrote 1 image.
  The VM served it at `127.0.0.1:8765` and needed no credentials.
- On the clean VM, `flatpak install --user frostyard-staged
  org.frostyard.Frostmail` installed it (a listed download below 18.9 MB; the runtime
  `org.gnome.Platform//51` was already there). `flatpak info`: origin
  `frostyard-staged`, branch `master`, version 0.0.0, commit `71d31938…`,
  Alt-id `db7b2d97b06b2b7da8806375bdefc35a2dbce3e22023fe5c86eff3ccec60645a`,
  the digest without its prefix.
- The Flatpak's version is still 0.0.0 and its maild still reports the
  version `flatpak`: the tag does not reach the build (see
  [VM check 2026-10-28](#vm-check-2026-10-28)).

## Phase 9 — The clean-install gate (planner, with Duncan)

On a fresh Snow VM from Duncan, with real portals, against the candidate
of Phase 8. Each check is recorded here with the candidate's digest and the
date.

1. Nothing else is installed: no lodge, Tailscale, host maild, sysext or
   other suite app (`flatpak list`, `systemctl --user list-units`, `which
   maild`).
2. Install from the test remote.
3. The core local workflow: add an account (mailtest), receive, read, reply
   with an attachment, Save As, search, a rule that moves a message, Send
   Later.
4. Close and reopen the window; maild keeps syncing while it is closed.
   Log out and in: maild starts at login (Background portal allowed), and
   a Send Later due during the logout goes at login. Refuse the portal on a
   second VM: maild starts with the first window only.
5. `flatpak update` to the second candidate, with a window and a
   notification of the first still open: the old maild is replaced by the
   new build, never the reverse; the database migrates; nothing is lost.
6. Opt into lodge (lodge's development build reachable from the VM):
   read, send, Save As, and a notification while the window is open.
7. Disconnect lodge, then switch modes both ways: no data moves or
   disappears, no second maild runs, and the pane's texts match what
   happened.

- **Done when:** all 7 pass on one candidate digest.

### Clean-install gate 2026-10-29

Items 1 to 4, 6 and 7 passed, and item 5 passed in part, with 2 findings
(items 4 and 5). As run, Phase 9 was not done: its "Done when" needs all 7
on one candidate digest, and item 5's migration was not exercised. Brian's
[decisions](#decisions-2026-10-29) close both points: **Phase 9 is done on
rc.2.** Items 1 to 4 ran on rc.1
(`sha256:db7b2d97…c60645a`), item 5 updated to rc.2
(`sha256:89980a48d4492400636022d8db44ef64dcc16e3c405f501617d4357f7b90cf2a`,
Flatpak run 40932553706, "Built from 32d764c", attested), and items 6
and 7 ran on rc.2. rc.2 differs from rc.1 only by a test file (`4ccacba`).
So no single digest has run all 7.

#### Decisions 2026-10-29

Brian answered the gate's 3 questions on Odrade's desk (T491):

- **T491a, the gate's digest:** "rc.2 as is". Phase 10 promotes
  `v0.4.0-rc.2`
  (`sha256:89980a48d4492400636022d8db44ef64dcc16e3c405f501617d4357f7b90cf2a`,
  commit `32d764c`). Items 1 to 4 do not run again on rc.2.
- **T491b, item 5's migration:** "same-schema update is sufficient". Item 5
  passes for this release; a release that changes the schema tests its
  migration in its own gate.
- **T491c, the refused Background portal:** "the ADR and design". maild's
  end with the last window, when the portal is refused, is the accepted
  behaviour; ADR-0046 and [design/desktop.md](../design/desktop.md) say so.

The VM: Duncan's `frostmail-desktop`, restored to its `clean` snapshot at
14:43 EDT. It runs Snow `20261028172907`, GNOME Shell 48.7 on Wayland,
xdg-desktop-portal 1.20.3, Flatpak 1.16.6 and kernel 7.2.12+deb14-amd64.
The mail server: `frostmail-mailtest`, reset to its `clean` snapshot. The
only override: `FROSTMAIL_INSECURE_TLS=1`, for the container's self-signed
certificate. Test messages came from the container's SMTP port 25.
Afterwards both went back to `clean` (`80-sources-and-final-reset.txt`). The screenshots and command outputs
are in Irulan's home, `evidence/plan-0013-gate-2026-10-29/`.

1. **Pass.** The user installation held only the GNOME 51 runtime and
   its extensions (Mesa, codecs); no lodge, Tailscale, host maild or mailctl, sysext or other
   suite app (`which`, `systemctl --user list-units`, `systemd-sysext
   status`). One leftover: the permission store has a `background` entry
   `yes` for `org.frostyard.Frostnotes`, from the VM's origin; Frostnotes
   is not installed.
2. **Pass.** The install of the [Phase 8 check](#phase-8-check-2026-10-29).
3. **Pass.** Each step through the app's window:
   - test1 added on the setup screen by hand (Find Settings found no
     servers).
   - A rule "From contains test3@mailtest.test, move to Archive" moved
     test3's message to Archive; test2's stayed in the INBOX.
   - test2's message read.
   - A reply sent with a 528,894-byte attachment, chosen through the file
     chooser portal; test2's copy decodes to the file's SHA-256, and the
     Sent copy is on the server.
   - Save As: the portal's "Save Message" wrote the `.eml` into
     `~/Documents`, mode 0600.
   - A search for a word in the body found the conversation.
   - Send Later at 3:05 PM, from the time sheet, waited in the Send Later
     section and reached test2 at 15:05:00.
4. **Pass, with a finding.**
   - With the window closed, maild kept running, synced a new message and
     notified. The window opened again on the same maild.
   - A Send Later due at 3:10 PM was queued; then a logout at 15:07
     (maild stopped at 15:07:36), and at 15:10:40 test2 had not received
     it. At the login, the autostart entry (`frostmail --background`,
     Background portal allowed) started maild at 15:10:49 with no window,
     and the message reached test2 at 15:10:50.
   - **Refused,** on the same VM restored to `clean` instead of a second
     VM: rc.1 installed again, and `flatpak permission-set background
     background org.frostyard.Frostmail no` before the first start. The
     launcher's request got response 1 (`background` and `autostart`
     false), and no autostart entry was written. maild started with the
     first window, and none started at the next login: maild starts with
     the first window only.
   - **Finding:** with the portal refused, maild ended within 1 s of the
     last window's close, with no "maild stopped" in its log, and its
     instance left `flatpak ps`. With the portal allowed, it lived on. So
     a refusal stops more than the start at login, and ADR-0046's "maild
     still runs from the first window of a session until logout" does not
     hold here. The likely cause is xdg-desktop-portal's background
     monitor, which ends a refused app's instances once it has no window;
     this is inferred, not traced. Decided (T491c, Brian, 2026-10-29): the
     accepted behaviour; ADR-0046 and design/desktop.md now say so.
5. **Pass in part, with a finding.** With rc.1's window open and rc.1's
   notification shown, `flatpak update` (after removing the 2 cached index
   files, as flatpak-index's README says) installed rc.2 (commit
   `b6a266a5…`, Alt-id `89980a48…`). rc.1's maild ran on until the click
   on rc.1's notification: the latest launcher, in a new rc.2 instance,
   stopped it (`rpc.shutdown`) and started rc.2's maild. The window
   reconnected and listed the next message, which rc.2's maild synced; the
   account, mailboxes and messages were all there. rc.1's launcher, run
   again in rc.1's sandbox, left rc.2's maild running: never the reverse.
   - **Not exercised:** the migration. rc.2 has rc.1's schema (they
     differ only in `internal/secrets/file_test.go`), so no migration ran;
     this shows an update with the same schema, not a migration. Decided
     (T491b, Brian, 2026-10-29): sufficient for this release.
   - **Finding:** that click did not open its message in the open rc.1
     window, which stayed on All Inboxes with no message selected. A later
     click on an rc.2 notification opened its message in the same window.
     It stays open as issue #149; it does not block the release.
6. **Pass,** with the windows of rc.2 (closed and opened again after the
   update). Lodge's development build (lodge `dd0cb0f`, `lodge-e2e`) and
   `maild --lodge` (built from `v0.4.0-rc.1`), built on the team VM, ran on
   the VM's loopback with mailtest's test4, staged as
   `app/e2e/lodge.e2e.ts` stages it. The Server pane switched to
   `http://127.0.0.1:8470`: `app.json` names lodge, and the local maild
   stopped. The window read test4's message, saved it through the portal
   (`~/Documents`, mode 0644), sent a reply (test2 received it), and a new
   message notified with the window open.
7. **Pass.** With lodge stopped, the window showed "Reconnecting to
   maild… (connect to maild through lodge at http://127.0.0.1:8470: …
   Connection refused)" and "Server Settings…".
   - Lodge to local, lodge down: the pane said "This computer's maild
     starts again with the accounts it had…"; Save started 1 local maild,
     with test1 and the same counts.
   - Local to lodge, lodge still down: the pane said "This computer's
     maild stops. Its accounts and mail stay on this computer, not synced,
     until you switch back. Nothing moves to lodge." Save stopped maild,
     and none ran. The local data's checksum did not change while in lodge
     mode, and lodge's maild held only test4.
   - With lodge started again, the window reconnected and listed test4's
     mail. Back to local: 1 local maild, test1 with the same counts.
   - At no step did a second app maild run.

### Clean-install gate 2026-11-07 (v0.5.0-rc.1)

**Pass: all 7 items on one candidate digest.** The candidate is
`v0.5.0-rc.1`
(`sha256:0e6f1e07c475224c4a315d2705e9c867d2f6a19b33d5a83807c7257b747ec07b`,
commit `88d71ce`, Flatpak run 41846843974, attested; Flatpak commit
`e9b50fa9…`, "Built from 88d71ce", version 0.5.0). Item 5 updates to that
digest from `v0.4.1`, so it exercises migration `0020_messages_unseen`,
the only schema change since `v0.4.1` (T491b: a release that changes the
schema tests its migration in its own gate). There are 3 findings, and
none blocks the release.

The VM: Duncan's `frostmail-desktop`, restored to its `clean` snapshot
at 09:35 EST (Snow `20261028172907`, GNOME Shell 48.7 on Wayland,
Flatpak 1.16.6). The mail server: `frostmail-mailtest`, reset to its
`clean` snapshot. Each build came from flatpak-index's staged catalogue
(flatpak-index `9df122f`, `scripts/build-index.py`), served on the VM at
`127.0.0.1:8765` as the user remote `frostyard-staged`. The only override:
`FROSTMAIL_INSECURE_TLS=1`. Test messages came from the container's SMTP
port 25. Afterwards both went back to `clean` at 10:12 EST. The
screenshots and command outputs are in Irulan's home,
`evidence/plan-0013-gate-v0.5.0-rc.1-2026-11-07/`.

1. **Pass.** The user installation held only the GNOME 51 runtime and
   its extensions, the system installation only Snow's apps. There was no
   lodge, Tailscale, maild or mailctl on the PATH, no suite unit and no
   sysext. The permission store keeps the leftover `background` entry
   `yes` for `org.frostyard.Frostnotes`, which is not installed.
2. **Pass.** `flatpak install` from `frostyard-staged`: `flatpak info`
   shows version 0.5.0, commit `e9b50fa9…`, Alt-id `0e6f1e07…`.
3. **Pass.** Each step through the app's window:
   - test1 was added on the setup screen by hand (IMAP 993 TLS, SMTP 587
     STARTTLS). Its 5 messages synced.
   - A rule "From contains test3@mailtest.test, move to Archive" moved
     test3's message to Archive. test2's message stayed in the INBOX, and
     it notified.
   - test2's message was read. A reply went out with a 528,894-byte
     attachment, chosen through the file chooser portal. test2's copy and
     the Sent copy decode to the file's SHA-256 (`b493cc44…`).
   - Save As: the portal's "Save Message" wrote the `.eml` into
     `~/Documents`, mode 0600.
   - A search for a word in the body (`aurora-gate`) found the message.
   - Send Later at 9:48 AM, from the Send Later sheet, waited in the
     Send Later section and reached test2 at 09:48:00.
4. **Pass, with a finding.**
   - With the window closed, maild kept running, synced a new message
     and notified (09:45:38). A click on the notification opened a window
     on the same maild, showing that message.
   - A Send Later due at 9:54 AM was queued. The logout was at 09:49:23,
     and maild stopped at 09:49:33. At 09:55:15 test2 had not received
     the message. At the login, the autostart entry
     (`frostmail --background`, Background portal allowed) started maild
     at 09:55:51 with no window, and the message reached test2 at
     09:55:52.
   - **Refused,** on the VM restored to `clean`: rc.1 was installed again,
     and `flatpak permission-set background background
     org.frostyard.Frostmail no` ran before the first start. The
     launcher's request got response 1 (`background` and `autostart`
     false), and it wrote no autostart entry. maild started with the
     first window. The last window closed at 10:07:22. maild still ran
     at 10:07:27.1 and was gone at 10:07:28.1 (samples 1 s apart), with no
     "maild stopped" in its log, as ADR-0046 says. No maild started at
     the next login.
   - **Finding:** with no account, a close of the main window left the
     Add Account settings sheet open as its own window. That window kept
     the app, and so maild, running until the logout.
5. **Pass, with the migration.** On the VM restored to `clean`, `v0.4.1`
   (`sha256:2482b2ab…`, the promoted `v0.4.1-rc.2`) was installed from
   the staged catalogue. Then test1 was added (schema at `0019`), and a
   message notified with the window open.
   - The catalogue was staged again with rc.1, and the 2 cached index
     files were removed. Then `flatpak update` installed `e9b50fa9…`.
     v0.4.1's window and maild ran on.
   - A click on v0.4.1's notification ran the latest launcher. It stopped
     v0.4.1's maild (`rpc.shutdown`, 10:10:46.768) and started rc.1's
     (10:10:47.024). rc.1's maild applied `0020_messages_unseen` at start.
     The account and all 6 messages were there, and v0.4.1's window
     reconnected and opened the notified message.
   - v0.4.1's launcher, run again in v0.4.1's sandbox
     (`flatpak run --commit=b1627738…`): its maild stopped at the data
     lock ("another maild uses …"), and rc.1's maild ran on. The old build
     never replaced the new one.
   - A new message synced on the migrated store, and `mailctl verify`
     reported "INBOX: 7 on the server, 7 here".
6. **Pass.** Lodge's development build (lodge `6966a91`, `lodge-e2e`) and
   `maild --lodge` (built from `v0.5.0-rc.1`, `88d71ce`) were built on the
   team VM. They ran on the VM's loopback (`127.0.0.1:8470` and `:8471`)
   with mailtest's test4, staged as `app/e2e/lodge.e2e.ts` stages them.
   The Server pane switched to `http://127.0.0.1:8470`: `app.json` names
   lodge, and the local maild stopped (`rpc.shutdown`). The window read
   test4's message and saved it through the portal (`~/Documents`, mode
   0644). It sent a reply (test2 received it), and a new message notified
   with the window open.
7. **Pass, with a finding.** With lodge stopped, the window showed
   "Reconnecting to maild… (connect to maild through lodge at
   http://127.0.0.1:8470: IO error: Connection refused (os error 111))"
   and "Server Settings…".
   - Lodge to local, lodge down: the pane said "This computer's maild
     starts again with the accounts it had. It runs their rules, Send
     Later and reminders here. If lodge's maild has the same accounts,
     both run them." Save started 1 local maild, with test1.
   - Local to lodge, lodge still down: the pane said "This computer's
     maild stops. Its accounts and mail stay on this computer, not synced,
     until you switch back. Nothing moves to lodge." Save stopped maild,
     and none ran. The local data's checksum (`565dc3f1…`) did not change
     while in lodge mode.
   - With lodge started again, the window reconnected and listed test4's
     mail. Back to local: 1 local maild, test1 with the same counts (INBOX
     7, 4 unread; Sent 3; Archive 1), and an empty outbox.
   - At no step did a second app maild run.
   - **Finding:** after the switch from lodge to local, the window
     selected the local message with id 1 (test1's "Welcome to the
     frostmail test server") and marked it read. In lodge mode, the
     selected message was test4's message with id 1 in lodge's maild. The
     selection seems to be kept by message id across a change of mode, so
     it can open, and mark read, an unrelated message of the other maild.
     No mail moved or disappeared.

A third finding, in items 3 and 5: right after the account was added,
maild logged once "sync stopped … no password is stored; use
account.setPassword", in `v0.4.1` and in rc.1. Sync ran normally from the
next pass.

### Clean-install gate 2026-12-02 (v0.12.0-rc.2)

**Pass: all 7 items on one candidate digest.** The candidate is
`v0.12.0-rc.2`, built from source
`76f7accd661a30214b0cae3df710ade67b3ade29`:

- OCI digest
  `sha256:d334a567db09fab9ad334590730fe10fb9d8a0230332488a541a2f71e96d3221`
- Flatpak OSTree commit
  `cabd20e4ccd32956d22ce1ead00b40c60e195b4092387429fc9bbf956ed4104f`
- [Flatpak workflow run
  46865892354](https://github.com/frostyard/frostmail/actions/runs/46865892354);
  GitHub attestation verification returned one verified entry for the
  candidate digest and its tag ref.

No rerun and no promotion is claimed here. One notification navigation
issue is recorded as
[#462](https://github.com/frostyard/frostmail/issues/462).

The VM: a reusable Incus desktop VM, restored to its `clean` snapshot,
running Debian 13, GNOME Shell 48.7 on Wayland, Flatpak 1.16.6, real GNOME
and GTK portals, and the user-installed GNOME 51 runtimes. The preflight
machine had no Lodge, host maild, Tailscale, suite app or sysext. The mail
fixture was restored to its `clean` snapshot separately, and its
certificate was trusted with a per-app CA bundle; the guest login sessions
were disposable and held only mailtest accounts. After the gate both
fixtures were restored to their clean snapshots and stopped.

1. **Pass.** The clean VM had Debian 13, GNOME Shell 48.7 on Wayland,
   Flatpak 1.16.6, the real GNOME and GTK portals, and the user-installed
   GNOME 51 runtimes. There was no Lodge, host maild, Tailscale, suite app
   or sysext on the preflight machine (`flatpak list`, `systemctl --user
   list-units`, `which maild`).
2. **Pass.** A user installation from the `frostyard-staged` test
   catalogue resolved to the candidate digest and OSTree commit above.
3. **Pass, with one exception.** Every step ran through the app's window
   except the rule, which was imported through the candidate's `mailctl`:
   - test1 synced 5 messages after a manual IMAP/SMTP setup (IMAP 993 TLS,
     SMTP 587 STARTTLS). A fresh message was received and read.
   - The reply carried an attachment chosen through the GNOME file
     picker; the recipient's copy has the source file's SHA-256
     (`62bb6021880ef1cda17b86c730f7186efd31f0f0e966bc85aac77c5f2217a6d4`).
   - Save As used the portal and wrote a 604-byte `.eml`.
   - The app's full-text search found both probe messages by a word in
     their bodies.
   - An enabled "From contains test3, move to Archive" rule was imported
     through `mailctl`; the new test3 message appeared under Archive on
     the server.
   - The Send Later picker scheduled item 4's message.
4. **Pass, with a finding (#462).** With the window closed, the same
   maild synced and notified about a newly delivered message, and clicking
   the notification reopened the window. The message was present and
   readable. The startup notification left it unselected on two runs
   (#462). The allowed Background portal gave response 0 and configured
   autostart. After a logout before the 11:28 UTC send time, the recipient
   had no matching message at 11:28:06; the login started maild at 11:28:24
   with no window, and SMTP delivered at 11:28:27. The refused run set the
   Background permission to `no` before first launch on a separate, fresh
   desktop login on the same VM: the portal returned 1 with background and
   autostart false, the first window started maild, closing the last
   window stopped it, and it stayed absent at the next login.
5. **Pass, same schema.** The VM started with promoted `v0.11.0` (OCI
   digest
   `sha256:ea46b8915427a6b2c6da236d18203b00a904c1d64a76df6f9a10c7a1a5155406`,
   OSTree commit
   `dc44732a929cab0aaa1a6bb9ab863cf57897c3f393e1fcea46a35d4bbc37d642`), and
   the migration files matched at both source revisions. The update ran
   through the staged catalogue while `v0.11.0`'s window and notification
   were up. Flatpak updated first and the old daemon stayed alive;
   clicking its notification replaced the daemon with rc.2 and opened the
   message in the original window, so the old notification during the
   upgrade did open its message. Invoking the older launcher again left
   the rc.2 daemon's PID intact. The account and mailbox totals survived,
   a post-update delivery synced, and `mailctl` verified 10 Inbox, 2 Sent
   and 1 Archive message both on the server and locally.
6. **Pass.** Lodge's development revision
   `323490ed587b6aab2036db857fab69b890db4b3f` was built with the
   Frostmail web client from the candidate source, and Lodge and the
   candidate's packaged maild ran on guest loopback with an independent
   test4 store. The desktop Server settings opted into Lodge, and the
   local maild stopped. A test4 message was read, the 597-byte `.eml` was
   saved through the portal, a reply reached test2, and a notification
   appeared for a new remote message while the window was open.
7. **Pass.** Stopping Lodge showed Reconnecting. While Lodge was down,
   switching to Local started one local daemon with test1; switching back
   to Lodge stopped that daemon, leaving only Lodge's separate daemon.
   After Lodge restarted, test4's messages reappeared. The local
   database's checksum stayed identical during that Lodge interval. The
   final return to Local restored one local daemon with 8 Inbox (6
   unread), 2 Sent, 1 Archive and an empty outbox. The Server pane said
   that each server keeps its own mail and drafts and explained when local
   sync, rules and outbox stop or start, which matched the observed state.

The clean VM's first keyring login could not complete even a native Secret
Service write. The recommended Debian keyring package was installed and a
password login used after a reboot; a newly created second login also
needed a second login before its keyring accepted writes. This affected
fixture setup, not the gate verdict, and the restore discards these
temporary guest changes.

The screenshots and command outputs were kept outside this repository
with the gate record.

## Phase 10 — Release (Brian and Lucilla, small)

A Flatpak release is always a promoted candidate: the digest that passed
Phase 9 becomes the release, and nothing is built again.

- **The promotion workflow:** Built (PR #145).
  `.github/workflows/promote.yml` (Promote) runs only by hand
  (`workflow_dispatch`), with the inputs `candidate` (`vX.Y.Z-rc.N`) and
  `version` (`vX.Y.Z`). It runs on a GitHub-hosted runner, has no
  `id-token` and no `attestations: write`, and uses no action. In order:
  1. The inputs: `candidate` is `vX.Y.Z-rc.N`, `version` is `vX.Y.Z`, and
     the candidate is a candidate of that version.
  2. The candidate's digest, from its OCI tag (`skopeo inspect`).
  3. The git tag `vX.Y.Z` exists and is the candidate's commit (the
     compare API answers `identical`; `ahead` is refused): the release
     tag is `make bump`'s, below.
  4. The attestation: `gh attestation verify` on the digest, with
     `--signer-workflow` `flatpak.yml`, `--source-ref
     refs/tags/vX.Y.Z-rc.N` and `--deny-self-hosted-runners`, and an
     attestation whose `buildSignerURI` is `flatpak.yml` on the candidate's
     tag, as flatpak-index's `build-index.py` checks (T488). An attestation
     from another workflow file does not count. The promotion makes no
     second attestation: an attestation binds the digest, so a copy by
     digest keeps it.
  5. The OCI tag `vX.Y.Z` is free, or already names the candidate's digest
     (a run again after a failure passes).
  6. `skopeo copy --preserve-digests` of the digest to `:vX.Y.Z`, then to
     `:latest`.
  7. With `FLATPAK_INDEX_DISPATCH_TOKEN`, the refresh of flatpak-index
     (`gh workflow run publish.yml`), as a release did before.

  It refuses, before any copy, when a check fails: bad inputs, no
  candidate image, no release tag or one on another commit than the
  candidate's, no valid attestation from `flatpak.yml`, or `vX.Y.Z` on
  another digest. `scripts/flatpak_promote_test.go` runs the job's steps
  with stub `skopeo`, `gh` and `docker` for each case.
- **A `vX.Y.Z` tag no longer publishes the Flatpak** (PR #145). In
  `flatpak.yml`, the step "Name the OCI tags" lets a `vX.Y.Z` tag build
  and test, and publish nothing, with a notice; only a `vX.Y.Z-rc.N` tag
  publishes and attests. So the release tag cannot replace the tested
  digest with a new build, and only the promotion moves `vX.Y.Z` and
  `latest`. `scripts/flatpak_publish_test.go` checks it.
- **The .deb and the GitHub release come from the candidate's commit:** Built (PR #147)
  (Brian, T492a, 2026-10-29: "vX.Y.Z should have same code in both
  versions";
  [ADR-0048](../adr/0048-tag-each-release-on-its-tested-candidates-commit.md)).
  `make bump` stays the only way to tag a release (core ADR-0012), and
  now takes the candidate: `make bump CANDIDATE=vX.Y.Z-rc.N`. It takes
  the version from the candidate's tag (no `svu next`), and refuses a
  candidate tag that is missing or not on `origin/main`, a version tag
  that exists locally or on origin, and a version that is not newer than
  the last `vX.Y.Z` tag. It runs `make verify` on the candidate's commit
  in a temporary worktree, then tags that commit `vX.Y.Z` and pushes the
  tag. `release.yml` ignores the candidates' tags; on the release tag its
  first job, "The tag is a tested candidate's commit", refuses unless a
  `vX.Y.Z-rc.N` tag names the same commit (GitHub's API, before any
  build), and its build job checks that its checkout is that commit. Then
  it builds `frostyard-maild_X.Y.Z_amd64.deb`, attests it and makes the
  GitHub release, as before; it builds and publishes no Flatpak.
  `scripts/release_candidate_test.go` runs the check with a stub `gh`.
  So the `.deb` and the Flatpak of `vX.Y.Z` hold the same code, and
  `release.yml` and Promote each refuse a release tag on another commit.
  The order for Brian:
  1. Phase 9 passes on a candidate `vX.Y.Z-rc.N`.
  2. `make bump CANDIDATE=vX.Y.Z-rc.N`, from any clean checkout: it
     tags the candidate's commit, and the tag builds the `.deb`.
  3. Promote, with `candidate` `vX.Y.Z-rc.N` and `version` `vX.Y.Z`
     (GitHub, Actions, Promote, Run workflow; or `gh workflow run
     promote.yml -f candidate=vX.Y.Z-rc.N -f version=vX.Y.Z`).

  A consequence: every release, a fix for the server only too, starts
  with a candidate tag, which builds and publishes a candidate Flatpak.
- **For `v0.4.0`** (T491a): the candidate is `v0.4.0-rc.2`
  (`sha256:89980a48…cf2a`, commit `32d764c`), so the steps are
  `make bump CANDIDATE=v0.4.0-rc.2`, then Promote with `candidate`
  `v0.4.0-rc.2` and `version` `v0.4.0`. Done (2026-10-29): the tag
  `v0.4.0` is commit `32d764c`, the same as `v0.4.0-rc.2`; Release (run
  40950765175) made `frostyard-maild_0.4.0_amd64.deb` and the GitHub
  release; Promote (run 40951117442) passed; and Flatpak made no run for
  the tag ([Open questions](#open-questions)).
- **For `v0.5.0`:** the candidate is `v0.5.0-rc.1`
  (`sha256:0e6f1e07…ec07b`, commit `88d71ce`), which passed the
  [gate of 2026-11-07](#clean-install-gate-2026-11-07-v050-rc1). The steps
  are `make bump CANDIDATE=v0.5.0-rc.1`, then Promote with `candidate`
  `v0.5.0-rc.1` and `version` `v0.5.0`.
- Brian makes `ghcr.io/frostyard/frostmail` public (ADR-0045). It
  answers anonymous pulls: the VM's install below needed no credentials.
- Lucilla lists `org.frostyard.Frostmail` in `flatpak-index/apps.json`.
  Done: flatpak-index#6, merged 2026-10-29 (`ec8b85e`).
- **Done when:** `flatpak install frostyard org.frostyard.Frostmail` on a
  fresh VM installs the digest that passed Phase 9, and plan 0010's Mail
  row in core records it. The install passed on 2026-10-29 (below); core's
  row is left, for Lucilla.

### Phase 10 check 2026-10-29

Pass. The release `v0.4.0` is
`ghcr.io/frostyard/frostmail@sha256:89980a48d4492400636022d8db44ef64dcc16e3c405f501617d4357f7b90cf2a`,
rc.2's digest, which passed Phase 9. GHCR names that digest for
`v0.4.0`, `latest` and `v0.4.0-rc.2` (anonymous manifest requests), and
flatpak-index's public catalogue lists it with the ref
`app/org.frostyard.Frostmail/x86_64/master`.

- The VM: Duncan's `frostmail-desktop`, restored to its `clean` snapshot
  at 19:55 EDT, as in the [gate](#clean-install-gate-2026-10-29), with no
  Frostmail and no system remote `frostyard` before the first command. The
  mail server was not used. As the user `tester`, in a Ptyxis window of
  the GNOME session, the commands of flatpak-index's README, as typed:
  1. `flatpak remote-add --if-not-exists frostyard https://frostyard.github.io/flatpak-index/frostyard.flatpakrepo`
     asked for the user's password (polkit, "configure software
     repositories") and added the system remote `frostyard`.
  2. `flatpak install frostyard org.frostyard.Frostmail` asked "Remote
     'frostyard' found in multiple installations: 1) system 2) user"; the
     answer `1` (the remote of step 1) installed it, `< 18.9 MB`, with no
     password and no credentials.
- `flatpak info org.frostyard.Frostmail`: origin `frostyard`, installation
  `system`, ref `app/org.frostyard.Frostmail/x86_64/master`, commit
  `b6a266a5…`, subject "Built from 32d764c1dfd59d5178621bcf17290a6e6dc68963",
  Alt-id `89980a48d4492400636022d8db44ef64dcc16e3c405f501617d4357f7b90cf2a`,
  the digest without its prefix. The version is still 0.0.0
  ([Phase 8 check](#phase-8-check-2026-10-29)).
- The app started from the Activities search: the window showed All
  Inboxes and Add Account, `/app/libexec/frostmail-app` and the Flatpak's
  maild ran, and `mailctl account list` answered with no accounts. No
  host maild or mailctl.
- A finding for the README, not for frostmail: Snow's `clean` image
  already has a user remote `frostyard`, so the README's
  system remote makes a second one, and step 2 asks which. Both remotes
  use the same URL. This check used the system remote; the user remote
  was not tested.
- Afterwards the VM went back to `clean` at 20:00 EDT: no Frostmail and no
  system remote `frostyard`. The screenshots and command outputs are in
  Irulan's home, `evidence/plan-0013-phase10-2026-10-29/`.

### Phase 10 check 2026-12-02 (v0.12.0)

Pass for publication and digest verification. The stable GitHub release
[`v0.12.0`](https://github.com/frostyard/frostmail/releases/tag/v0.12.0) is
published from `76f7accd661a30214b0cae3df710ade67b3ade29`, the candidate
commit the Phase 9 gate of 2026-12-02 installed (that gate's record is in
[PR #463](https://github.com/frostyard/frostmail/pull/463)). The stable tag
was pushed by `make bump CANDIDATE=v0.12.0-rc.2` on Brian's explicit request
for it, under [AGENTS.md's release rule](../../AGENTS.md):

- Release
  [46874193638](https://github.com/frostyard/frostmail/actions/runs/46874193638)
  succeeded on that commit.
- Promote
  [46875462699](https://github.com/frostyard/frostmail/actions/runs/46875462699),
  run by Brian, succeeded.
- Catalogue Publish
  [46875519957](https://github.com/frostyard/flatpak-index/actions/runs/46875519957)
  in flatpak-index succeeded.

Anonymous GHCR manifest requests returned one digest for `v0.12.0-rc.2`,
`v0.12.0` and `latest`:
`sha256:d334a567db09fab9ad334590730fe10fb9d8a0230332488a541a2f71e96d3221`,
the digest that passed the gate. The public catalogue
(`https://frostyard.github.io/flatpak-index/index/static`) lists it for
`frostyard/frostmail` on `amd64`.

Not exercised: Phase 10's "Done when" install, a fresh install of `v0.12.0`
from the production remote on a new VM. This record establishes the
publication and the single digest, not that install.

## Later / ideas

- A switch in Settings for maild in the background, beside the portal's.
- Notifications in lodge mode with the window closed (see Open questions).
- Home access was kept for Phase 7's note (T387a, Brian, 2026-10-28).
  [ADR-0083](../adr/0083-drop-the-flatpaks-home-permission.md) supersedes
  that decision: the welcome offers the move without checking for host
  mail, and the import gets read-only access to the export. It does not
  start maild; run the launcher from the host in a separate Flatpak
  invocation without the grant.
- The Secret portal, if the suite moves to it together.

## Open questions

- ~~**Attestation of a candidate:** flatpak-index lists a digest that the
  release workflow attested on a tag. Lucilla confirms that a
  `-rc.N` tag's attestation, and a promotion by digest, satisfy it, by
  Phase 8.~~ Decided (T488, Lucilla, 2026-10-29): yes. `build-index.py`
  accepts an attestation from `flatpak.yml` on a GitHub-hosted runner whose
  ref matches `refs/tags/v[0-9][^/]*`, which `refs/tags/v0.4.0-rc.1` does.
  An attestation binds the digest, so Phase 10's copy by digest keeps it;
  an attestation from another workflow file would not count.

- **Lodge mode with the window closed:** nothing notifies (ADR-0041,
  ADR-0046). Brian decides whether a background connection is wanted, by
  Phase 6.
- ~~**The Background portal refused** (gate item 4): maild ends with the
  last window, not at logout.~~ Decided (T491c, Brian, 2026-10-29): "the
  ADR and design"; ADR-0046 and design/desktop.md say so.
- ~~**The gate's digest:** items 1 to 4 passed on rc.1 and items 6 and 7 on
  rc.2; and item 5's migration.~~ Decided (T491a and T491b, Brian,
  2026-10-29): "rc.2 as is", and "same-schema update is sufficient".
- ~~**The release tag on rc.2's commit runs that commit's `flatpak.yml`.**
  GitHub runs a tag's workflows from the tagged commit. `32d764c` predates
  PR #145, so its `flatpak.yml` still publishes a `vX.Y.Z` tag: it would
  build again, push `v0.4.0` and move `latest` to that new, untested
  digest, and Promote would then refuse (`v0.4.0` on another digest).
  Its `release.yml` builds the `.deb` from that commit, as wanted, but
  without PR #147's check that the tag is a candidate's commit.
  Brian decides, before `make bump CANDIDATE=v0.4.0-rc.2`: disable the
  Flatpak workflow while the tag is pushed (a repository setting), or tag a
  new candidate from main and run the gate on it. Later candidates carry
  PR #145's `flatpak.yml` and do not have this problem.~~ Settled for
  `v0.4.0` (observed 2026-10-29): Brian tagged rc.2's commit, Flatpak made
  no run for the tag, the workflow is active again, and `v0.4.0` and
  `latest` name rc.2's digest.
- ~~**The OAuth check of Phase 4:** it needs a Google account that may sign
  in from the test VM.~~ Decided (T421c, Brian, 2026-10-28): his test
  account; he signs in himself. Passed on 2026-10-29.

## References

- Implements: [ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md)
- Context: [design/desktop.md](../design/desktop.md), [design/accounts.md](../design/accounts.md#secrets), [current settings spec](../specs/settings-ui.md), [ADR-0045](../adr/0045-the-desktop-app-builds-as-a-flatpak-in-ci.md), [plan 0011](0011-m8-mail-in-lodge.md)
- Model: frostnotes [ADR-0031](https://github.com/frostyard/frostnotes/blob/main/docs/adr/0031-the-desktop-app-ships-as-a-flatpak-with-its-own-notesd.md), with its Snow evidence
- Core: [plan 0010](https://github.com/frostyard/core/blob/main/docs/plans/0010-suite-packaging.md), [ADR-0058](https://github.com/frostyard/core/blob/main/docs/adr/0058-ship-suite-desktop-apps-as-flatpaks-and-services-as-sysexts.md)
