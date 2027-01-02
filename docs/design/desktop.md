# Running on the desktop

The desktop now uses only the local Unix socket. See
([ADR-0075](../adr/0075-use-only-the-local-mail-daemon.md),
[ADR-0085](../adr/0085-leave-a-retired-server-from-the-window.md)).

## Installing Frostmail Dev

[ADR-0089](../adr/0089-separate-the-development-flatpak.md) separates the
local development bundle from the released Flatpak. No root is needed.

1. Install the runtime (`flatpak --user install flathub org.gnome.Platform//51`).
2. Run `make build` for host maild and mailctl, and `make install-app`
   to build the Wails client in nsl and install it for this user as
   `org.frostyard.FrostmailDev`. The desktop entry and icon use that ID;
   the app menu and main window say **Frostmail Dev**.
3. Run `packaging/flatpak/dev-mail.sh maild` from the checkout in a host
   terminal. Keep it running while using the app. In another terminal,
   run `packaging/flatpak/dev-mail.sh mailctl hello` to check the connection.
4. Open Frostmail Dev from the app menu or run `~/.local/bin/frostmail-dev`.
   If you changed `PREFIX` for installation, use the same `PREFIX` for the
   host maild helper, so notification clicks find the installed wrapper.

The development window uses its own Flatpak state under
`~/.var/app/org.frostyard.FrostmailDev/`. The daemon’s data and file secrets
stay under `$XDG_DATA_HOME/frostmail-flatpak-dev` (default base
`~/.local/share`). The bundle only grants access to the daemon’s socket
directory under `$XDG_RUNTIME_DIR/frostmail-flatpak-dev` and read-only
access to `$XDG_CACHE_HOME/frostmail-flatpak-dev` (default base `~/.cache`)
for decoded parts. Install and run it from the same desktop environment:
the installer records these socket and cache paths. The bundle does not
use the regular host maild service or the release daemon.

### Retiring the old development bundle

Before opening the release or Frostmail Dev, retire the old setup even if
its Flatpak has already been replaced:

1. Quit the old development app, including from the tray if needed. If
   `make install` or a manual setup installed the host service for it, stop
   and disable it with `systemctl --user disable --now maild.service`. If
   you ran its host maild by hand, stop that process too. Dismiss old
   notifications without opening or replying: their message IDs refer to
   the host store and can select unrelated mail in the release.
2. If `~/.local/bin/frostmail` is the old bundle’s wrapper, remove it with
   `rm ~/.local/bin/frostmail` (use the actual install prefix if different).
   Keep any launcher you installed separately.
3. If the old bundle still occupies the release ID as a user install,
   reinstall the user release from its intended remote with `--reinstall`,
   or remove just the old user bundle with
   `flatpak uninstall --user org.frostyard.Frostmail` to reveal an existing
   system release or to leave no app installed under that ID. **Do not use
   `--delete-data`.** Do not open a store with an older release if an
   incompatible newer release already opened it.

These steps leave both stores on disk. To move host mail into a fresh
release store, see [Moving from a host maild](#the-flatpaks-own-maild).
Frostmail Dev starts fresh and does not migrate either store.

### Installing maild as a host service

`make install` is separate from the development bundle. It installs maild
and mailctl under `~/.local/bin`, CLI licences under
`~/.local/share/licenses/frostmail-cli/`, and enables and restarts the
usual `maild.service`. `make uninstall` reverses it and leaves the data.
Neither Flatpak uses this service’s store. Its notifications omit Open,
Reply and the `desktop-entry` hint (`FROSTMAIL_APP=off`); Archive, Trash,
Snooze and Dismiss still work where offered.

## The Flatpak in CI

Rationale: [ADR-0045](../adr/0045-the-desktop-app-builds-as-a-flatpak-in-ci.md),
and core's
[Plan 0010, Phase 5](https://github.com/frostyard/core/blob/main/docs/plans/0010-suite-packaging.md).
`packaging/flatpak/org.frostyard.Frostmail.json` builds the app inside the
GNOME 51 SDK, offline: maild and mailctl, and the Wails client
(`scripts/build-wails-native.sh`, with cgo on the SDK's GTK 4 and
WebKitGTK 6.0). The Flatpak held the NSGo client too for 1 release,
`v0.13.0`
([ADR-0067](../adr/0067-the-flatpak-takes-the-ui-as-built-files.md)),
and its build holds it no longer.

- **The UI.** The Wails client embeds its built UI, which the Flatpak's
  build cannot make: it has no network and no Node. The workflow's `ui`
  job builds it first, from the frozen lockfile (`make wails-ui`), and the
  `flatpak` job puts the built files at `cmd/frostmail-wails/frontend/dist`,
  where the manifest's directory source takes them with the checkout
  (ADR-0067). A local build runs `make wails-ui` first. A build without the
  UI fails: the build script refuses a checkout with no built page, and
  the manifest's tests run `/app/libexec/frostmail-wails -version`, which
  fails on a program that embeds no page, or a page that names a script
  or a stylesheet the build does not hold (`main.go`, `builtUI`). The
  `ui` job keeps its files for 30 days, so a failed `flatpak` job can be
  run again without it.
- **Sources.** `go-sources.json` comes from `go.mod` and `go.sum`, and from
  the 2 clients' modules (`tools/flatpakgo`, `scripts/flatpak-sources.sh`).
  `make flatpak-sources` writes it; CI fails when it is stale. Go itself is Go's own tarball, pinned by checksum, as Flathub's
  golang extension can lag `go.mod`; `GOTOOLCHAIN=local` makes a mismatch
  fail the build.
- **Licence texts.** The release and development Flatpaks put them in
  `/app/share/licenses/` under their respective app IDs. The Go collector
  copies root licence and notice files for modules recorded in the built binaries
  (including local replacements) and for the Go toolchain. The UI collector
  identifies npm packages from Vite's JavaScript chunk modules and reported
  asset origins, plus Tailwind's CSS banner, and stages their texts with the
  UI artifact. CSS-only imports need not be reported as asset origins.
  A module or package the collectors identify must supply a licence text;
  an SPDX identifier alone does not count. The `@wailsio/runtime` tarball
  omits its licence, so the build uses the upstream release's text for that
  exact version.
  The Flatpak build needs no new downloads.
- **Sandbox.** `--socket=wayland`, `--socket=fallback-x11`, `--share=ipc`,
  `--device=dri`, `--share=network`,
  `--talk-name=org.freedesktop.Notifications`,
  `--talk-name=org.freedesktop.secrets` and
  `--talk-name=org.kde.StatusNotifierWatcher`.
  It does not get access to the host maild's socket or cache, or general
  access to the home directory
  ([ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md),
  [ADR-0083](../adr/0083-drop-the-flatpaks-home-permission.md)). A running
  instance, including maild, keeps its old sandbox until it exits.
  The secrets permission goes with the Flatpak's own keyring namespace: see
  [The Flatpak's own maild](#the-flatpaks-own-maild) and
  [design/accounts.md](accounts.md#secrets).
- **Tests.** The module runs `maild -version`, the Wails client's
  `-version`, `mailctl --help`,
  `desktop-file-validate`, `appstreamcli validate --no-net`, a load of the
  libraries the app opens at run time (GTK 4, WebKitGTK 6 and its
  JavaScriptCore, libsoup 3), a compile of
  the Background helper, an import of PyGObject and
  `packaging/flatpak/smoke-test.sh`.
- **Publishing.** `.github/workflows/flatpak.yml` builds on every pull
  request and push to main. A `v*` tag starts the publish job, but only a
  `vX.Y.Z-rc.N` tag, a release candidate, publishes an image: its version
  and `sha-` tags, and an attestation of its digest. It leaves `latest`
  alone (plan 0013, Phase 8). A `vX.Y.Z` tag builds and tests, and
  publishes nothing; any other `v*` tag fails before it pushes.
- **The version.** Before a `v*` tag's build,
  `packaging/flatpak/stamp-version.sh` stamps `X.Y.Z`, the tag without its
  `v` and its `-rc.N`, into the build: maild's and mailctl's
  `-X main.version` and `-X main.commit`, and a first `<release>` in the
  metainfo, dated with the build's UTC date. A candidate is stamped with
  the version that Promote releases it as, so `flatpak info` and software
  centres show `X.Y.Z`, and `maild -version` prints it. The committed files
  keep `flatpak` and 0.0.0, which builds of main and of pull requests
  report.
- **Release by promotion.** A release is a candidate that passed the
  clean-install gate (plan 0013, Phases 9 and 10). Brian runs
  `.github/workflows/promote.yml` by hand with the candidate's tag and the
  version, after `make bump CANDIDATE=vX.Y.Z-rc.N` tagged the candidate's
  commit `vX.Y.Z`, so the release notes and promoted Flatpak refer to the same code
  ([ADR-0048](../adr/0048-tag-each-release-on-its-tested-candidates-commit.md)).
  It checks that the release tag is the
  candidate's commit and that the candidate's digest has an attestation
  from `flatpak.yml` on the candidate's tag, the one flatpak-index accepts.
  Then it copies that digest to `vX.Y.Z` and `latest`, builds and attests
  nothing, and asks flatpak-index to refresh. It refuses when the version
  tag already names another digest.
- `make install-app` builds Frostmail Dev; its own maild runs on the host.

## The Flatpak's own maild

Rationale: [ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md).
The Flatpak runs its own maild.

- **Layout.** `/app/bin/frostmail` is the launcher
  (`packaging/flatpak/frostmail.sh`, the manifest's `command`),
  `/app/bin/maild` and `/app/bin/mailctl` are static Go binaries, and
  `/app/libexec/frostmail-wails` is the app the launcher starts, the Wails
  client ([ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md)),
  a Go binary linked to the runtime's GTK 4 and WebKitGTK 6.0, with
  `/app/libexec/frostmail-request-background` (a PyGObject helper) and
  `/app/libexec/frostmail-open` (a POSIX sh helper, `packaging/flatpak/open.sh`,
  which a notification's click runs).
  `flatpak run --command=mailctl org.frostyard.Frostmail` works.
  The NSGo client
  ([ADR-0063](../adr/0063-make-the-nsgo-client-the-only-client.md)), the
  app before this one, stayed for 1 release after the switch (ADR-0067),
  `v0.13.0`, where `FROSTMAIL_UI=nsgo` started it. The build holds it no
  longer, and no `/app/libexec/frostmail-nsgo`. The MyGo client, which
  `FROSTMAIL_UI=mygo` started up to `v0.10.0`, is gone too. The launcher
  ignores each of the 2 values, says so on its error output, and
  starts the Wails client.
- **Legacy server selection.** `maild -check-desktop-config` checks `app.json`.
  If it still selects a server, the launcher opens the window, without
  starting or replacing maild, and the window offers Use This Computer
  ([ui.md](../specs/ui.md#first-run-m6)). `Shell.UseThisComputer` then
 renames the file and, in the release Flatpak only,
  runs `frostmail --start-maild` (`start.go`). A malformed
  or unreadable file also blocks launcher-side daemon startup; a normal
  launch still opens the window to show the error. A preflight timeout is
  inconclusive, so the launcher can continue. In every case a new Flatpak
  maild checks under its data lock before opening the database. Neither
  the launcher nor maild changes this file.
- **Paths.** The socket is
  `$XDG_RUNTIME_DIR/app/org.frostyard.Frostmail/frostmail/maild.sock`, the one
  directory Flatpak shares between the app's sandboxes (`FROSTMAIL_SOCKET`
  still wins; `internal/config` derives it, with tests).
  The window reads decoded parts from its own `XDG_CACHE_HOME`, which is
  maild's. Data, cache, config and `maild.log` (state) are under
  `~/.var/app/org.frostyard.Frostmail/`.
- **One maild.** maild holds an exclusive `flock` on `<data dir>/maild.lock`
  from before it opens the database to its exit; a second maild exits with
  "another maild uses <dir>". `maild -log PATH` rotates PATH to `PATH.1`
  past 1 MiB once it holds the lock, then writes there.
- **The launcher.** `frostmail --background` runs maild and
  nothing else, and names the click's helper (`/app/libexec/frostmail-open`)
  in its `FROSTMAIL_APP` ([Notifications](#notifications)). A normal start
  starts maild when none answers, with `flatpak-spawn --latest-version
  frostmail --background`, waits about 10 s for `mailctl hello`, and ends
  `flatpak-spawn` with `SIGKILL`, so the maild of the new sandbox outlives
  the window. It then asks the Background portal to run `frostmail
  --background` at login, and `exec`s the app. When the user refuses the
  Background portal, nothing starts at login, and maild and its instance
  end when the app's last window closes (on GNOME 48 with
  xdg-desktop-portal 1.20.3, within a second, with no "maild stopped" in
  its log; the cause was not traced): maild then runs only while a window is open, and the next
  window starts it again. This is the accepted behaviour (Brian, T491c,
  2026-10-29; ADR-0046). `frostmail --start-maild` does the same start and the same request
  without the app, and exits 0 once maild answers (1, with a last line
  that says why, when it does not). Without `flatpak-spawn` it starts no maild. Every call that waits on
  maild or the portal is bounded (`timeout`: 2 s for a probe, 10 s for the
  latest build, 35 s for `mailctl shutdown`, about 10 s in all for the
  start; `SIGKILL` 1 s after a `SIGTERM` that does not end the call), so a maild that never answers cannot keep the window from
  starting, and no `flatpak-spawn` outlives the launcher. The state
  directory and the logs are made private (0700, 0600).
- **Updates replace the engine, only forward.** `rpc.hello`'s `build` (and
  `maild -build`) is the `app-commit` of the instance's `/.flatpak-info`.
  When the running maild's build differs from the latest installed
  deployment's, the launcher calls `mailctl shutdown` and starts the latest;
  when either is unknown, it keeps the maild that runs.
- **First run.** A store with no account opens on account setup: the
  window shows a welcome in place of Mail, Calendar, People and Tasks, with
  "Add Account…"; the first look at a connection with no account
  opens the account's dialog over the welcome itself, once
  (`cmd/frostmail-wails/frontend/src/app/FirstRun.tsx`;
  [ui.md](../specs/ui.md#first-run-m6)).
  Closing the main window can end the app, hide it in the tray, or ask
  what to do with [unsaved contact edits](../specs/pim-ui.md#editing-a-contact-contacteditor-photowell)
  or [unsaved task text](../specs/pim-ui.md#task-drafts-on-close-and-quit).
- **Secrets.** maild keeps them in the Secret Service
  (`--talk-name=org.freedesktop.secrets`), in a namespace of its own:
  `application=org.frostyard.Frostmail`, `store=<store id>`, the id kept in
  its database, so it never reads or replaces a host maild's items. With no
  Secret Service and `FROSTMAIL_SECRETS` unset, maild keeps no plain file:
  it runs, and adding an account (`account.create` probes the store first)
  or any secret write fails with a message that names
  `flatpak override --user --env=FROSTMAIL_SECRETS=file
  org.frostyard.Frostmail`. A `secrets.json` that the Flatpak's maild kept
  before this moves into the namespace once, when a Secret Service answers.
  Details: [design/accounts.md](accounts.md#secrets).
- **Files.** Save As uses GTK's native file chooser, which goes through the
  file chooser portal in the Flatpak; the path it answers is
  under the document portal, which every instance of the app can write.
  Maild writes the message there with `message.save`. The compose
  chooser uses the portal for opening, and the app sends attachment bytes
  to maild rather than a path. See [ADR-0083](../adr/0083-drop-the-flatpaks-home-permission.md).
- **Compose drops.** Files can be dragged from Files into the Flatpak's
  compose editor without granting home access. GTK resolves the drop
  through Wails. The shell reads the dropped files from the document portal
  in chunks, and the compose page sends the bytes to maild, not the paths.
  Use Attach Files if the drag source does not provide a document-portal
  path. Wails' target would also take a dragged web link, so the shell
  reads what the drag holds and leaves links and text to the page
  (`native_linux.go`, `fm_on_drag`). See
  [ADR-0084](../adr/0084-take-compose-file-drops-through-gtk.md) and
  [Compose UI: Attachments](../specs/compose-ui.md#attachments).
- **Moving from a host maild** (plan 0013, Phase 7). The app never reads,
  copies or stops a host maild, and never touches the host's data or its
  keyring items. When the release Flatpak's store has no account, the
  welcome offers the steps without checking for a host install. The user
  can dismiss the note. The development bundle, whose own maild runs on the
  host, does not offer the move ([ui.md](../specs/ui.md#first-run-m6)). If you
  have a host install to move, run these commands in a host terminal, with
  the window open or not:
  1. `systemctl --user disable --now maild.service` (if you started the
     host's maild without the service, stop it before exporting);
  2. `mailctl export ~/frostmail-export`, the host's mailctl (it refuses
     while that maild runs);
  3. `flatpak run --filesystem="$HOME/frostmail-export:ro" --command=mailctl org.frostyard.Frostmail import "$HOME/frostmail-export"`.
     This gives the import sandbox read-only access to the export
     directory. To use a different directory, give its absolute path in
     both places.
  4. `flatpak run org.frostyard.Frostmail --start-maild`, as a separate
     command from the host terminal, without the export grant. Open
     windows can reconnect; open Frostmail if no window is open.

  `mailctl import DIR` (`cmd/mailctl/import.go`) runs `export --check`'s
  validation and stops on any problem; stops the Flatpak's maild
  (`rpc.shutdown`, as `mailctl shutdown` does) and takes the data lock,
  30 s at most, and holds it to the end, so a maild that a launcher starts
  meanwhile exits with "another maild uses …"; checks under the lock that
  the store is pristine (no database, or one with no account, message,
  draft or outbox entry), else changes nothing; stages the export's
  database (its checksum checked again, and a new store id), blobs and
  `secrets.json` (0600) in `.import-<stamp>` in the data directory; moves
  what the store held aside as `frostmail.db.before-import-<stamp>` (with
  its `-wal` and `-shm`), `blobs.before-import-<stamp>` and
  `secrets.json.before-import-<stamp>`; renames the staged files into
  place, the database last; and releases the lock. It does not start
  maild, on success or failure: the Flatpak portal would pass the grant
  through to a daemon launched from the import sandbox. In the Flatpak,
  successful imports and failures that may have stopped the daemon both
  print the separate host command in step 4. The next maild migrates the
  database and moves the plain secrets into the Flatpak's
  namespace under the new store id ([accounts.md](accounts.md#secrets)).
  Import never changes or deletes DIR, and says that DIR holds the secrets
  in plain text. The host maild must stay disabled after the move: a
  second engine on the same accounts, and a Microsoft refresh token that
  rotates (ADR-0039).
- **Tests.** `packaging/flatpak/smoke-test.sh` runs the launcher, maild and
  mailctl against a fake `flatpak-spawn`, with no portal, display or session
  bus: the socket, the lock, a write through mailctl, the replacement and
  the keeping of a maild by build, the retired configuration, the held launcher, the log's
  turnover, and a maild with no Secret Service that refuses to add an
  account and keeps no secrets file, and `frostmail --start-maild` (a start
  without the app, a maild kept, a retired configuration, a failed portal). The maild of
  `--background` names the click's helper in `FROSTMAIL_APP`, and the helper
  asks the portal for the latest `frostmail`, or runs `frostmail` here when
  it is not there.
  `FROSTMAIL_BIN_DIR` points it at host-built binaries. It also holds that
  the launcher runs the Wails client with a notification's arguments,
  and that `FROSTMAIL_UI=nsgo` and `FROSTMAIL_UI=mygo` are each ignored
  with a line on the error output: the start runs the Wails client with
  those arguments, and never a `frostmail-nsgo` or a `frostmail-app`,
  though the test puts both there. `TestLegacyServerSelectionBlocksBridge`
  checks refusal with a live local socket and verifies the file is untouched.
  The file chooser portal itself needs
  the real-desktop checks of plan 0013.

## Flatpak command line

The bundled mailctl runs in the sandbox too. Scripts that passed paths in
home to `rules import`, `import`, `export --check` or `send --attach` can
no longer assume those paths are readable. `export` needs a writable,
persistent destination; being writable in the sandbox is not enough.

- For rules, have the **host shell** open the file and pass it on stdin:

  ```sh
  flatpak run --command=mailctl org.frostyard.Frostmail rules import - < "$HOME/rules.json"
  ```

- To export mail **from** the Flatpak to the host, close Frostmail, stop
  its maild, and grant write access to an existing private host parent on
  persistent storage. The export directory itself must not exist. For
  example, with a private `$HOME/frostmail-backups` already created, run
  from the host shell:

  ```sh
  flatpak run --command=mailctl org.frostyard.Frostmail shutdown
  flatpak run --filesystem="$HOME/frostmail-backups:rw" --command=mailctl org.frostyard.Frostmail export "$HOME/frostmail-backups/frostmail-export"
  ```

  Without the grant, the sandbox's home may be writable but disappear
  when the sandbox exits. Export refuses memory-backed destinations and
  paths under the sandbox's temporary and runtime directories, even if
  writable. Check the backup at the host path before relying on it, and
  keep it private: it contains plain secrets.
- For `mailctl import` or `mailctl export --check` of a host export,
  grant read-only access to just its directory. Both give a grant hint
  if they cannot open `MANIFEST`. After import, start maild with the
  separate host command without the grant, as in the move steps above.
  Delete the export once the imported accounts sync if it was only for
  the move.
- For `send --attach`, the path must be readable in **maild's** sandbox.
  Granting access with `flatpak run --filesystem=… --command=mailctl`
  only changes the CLI's sandbox, not the daemon's. A file in the default
  Flatpak's private data directory (`$HOME/.var/app/org.frostyard.Frostmail/data/`)
  can be passed by absolute path. If a script stages a private copy there,
  it can remove its copy after mailctl reports the message was queued. For
  files the daemon cannot read, use the desktop attachment chooser.

## Application icon

The icon is a faceted ice-blue envelope carrying a snowflake-marked letter,
on a chamfered dark tile ([ADR-0015](../adr/0015-use-a-frostyard-mail-icon.md)).
Its colors come from core's `frostyard-design/tokens/colors.css`; the SVG
master records the token names and values in a comment.

Edit `packaging/icons/icon.svg`, then run `python3 scripts/render-icons.py`
with PyGObject, librsvg and GdkPixbuf installed. Commit the master and all three
rendered RGBA PNGs (32, 128 and 512 pixels). Inspect them at native size on
light and dark backgrounds. The Flatpak uses these PNGs; rebuilding and reinstalling the app updates the
desktop icon.

## Notifications

- maild notifies through `org.freedesktop.Notifications` (godbus,
  `internal/notify/desktop_unix.go`) when new unread mail arrives in an inbox
  (Gmail: the `\Inbox` label). Only folders synced before collect new
  mail, so an account's first sync, and a folder resynced after a
  UIDVALIDITY change, announce nothing; mail that arrived while maild was
  stopped is announced at its next start. Announcements go out when a pass
  settles (`internal/mailsync/announce.go`).
- One notification per message: the sender's name as the summary, the
  subject and the start of the preview as the body and the app icon.
  Frostmail Dev’s host daemon uses the Frostmail Dev name, desktop entry
  and icon. Only a daemon with an app launcher sends the `desktop-entry`
  hint and offers a default action. Four or more in one pass become one
  notification: "N new messages" with the first senders' names.
- A group notification replaces the account's previous group notification
  (`replaces_id`), so a busy inbox does not fill the shade; one-message
  notifications stay until dismissed.
- Clicking one (`ActionInvoked`, action `default`) runs
  `frostmail --open-message <id>` (a group runs `frostmail`);
  `FROSTMAIL_APP` names another binary. With `FROSTMAIL_APP=off`, mail
  and reminder notifications omit Open and the `desktop-entry` hint, and
  mail notifications also omit Reply. Without the hint, GNOME Shell cannot
  use it to activate the Flatpak on a body click.
- **Buttons** (parity P-805): a one-message notification can also have
  Reply, Archive and Trash (`Desktop.OnMail`; the D-Bus actions `reply`, `archive`
  and `trash`). A group notification has none.
  - Reply runs `frostmail --reply-message <id>` (through `FROSTMAIL_APP`,
    as a click does): the app starts a reply to the message in its compose
    dialog, once it is connected.
  - Archive and Trash are maild's own (`mailsync.ActOnAnnounced`): the
    message moves to its account's archive mailbox (All Mail on Gmail) or
    its Trash, at once in the store and then on the server, as
    `message.move` and `message.delete` do. The app need not run, and there
    is no undo.
  - A button only moves. The user clicks it without seeing where the
    message is now, so in one transaction maild reads the message's
    mailboxes and does nothing to one that is gone or already in Trash,
    where `message.delete` would erase it. Each of Archive and Trash is
    offered only when the account has its mailbox, and does nothing
    without it.
  - Only maild's D-Bus notifications have the buttons. Clicking a one-message
    fallback notice acts like `--open-message` (see [One app instance](#one-app-instance)).
    Clicking a grouped fallback notice only brings the main window forward.
- In the Flatpak, `frostmail --background` names
  `/app/libexec/frostmail-open` in its maild's `FROSTMAIL_APP` (unless the
  user set one), so a click runs `flatpak-spawn --latest-version frostmail
  --open-message <id>`. The window then opens in a sandbox of its own, made
  from the latest installed deployment, not inside maild's sandbox, where it
  would be a child of maild and `flatpak ps` would show no instance. An old
  maild's notification therefore never brings back an old build. Without
  `flatpak-spawn` (a host maild, a test) the helper runs `frostmail` in the
  same sandbox.
- If maild cannot open the notification service, it sends `message.announced`
  to connected windows. A desktop window relays the notes via `Shell.NotifyMail`.

## Launcher count

The desktop app shows the All Inboxes unread count on its
launcher icon (parity P-113), in the docks that read Unity's LauncherEntry
API: KDE Plasma's task manager, Ubuntu's dock, Dash to Dock and Plank.
GNOME's own dash shows no count.

- The count is the sidebar's All Inboxes count: the unread messages of
  every inbox.
- `internal/desktop/launcher` sends it as the signal
  `com.canonical.Unity.LauncherEntry.Update` on the session bus (godbus):
  the app URI and the properties `count` (int64) and `count-visible`
  (false for 0, which hides the badge). The URI is
  `application://org.frostyard.Frostmail.desktop` for Frostmail or
  `application://org.frostyard.FrostmailDev.desktop` for Frostmail Dev.
  The object path is libunity's,
  `/com/canonical/unity/launcherentry/<g_str_hash of the URI>`.
- The client calls `Changed` after each change of the count the page
  gives it (`setUnread` in `cmd/frostmail-wails/host.go`), so the count
  follows the same `mailbox.changed` and `account.changed` events as the
  sidebar. One goroutine reads the count and sends only when it changes.
- When the app's scope ends at a quit, `Close` sends count 0 with
  `count-visible` false. A second instance, which hands its arguments to
  the first and exits, sends nothing.
- The entry dials the session bus's unix socket itself (from
  `DBUS_SESSION_BUS_ADDRESS`, else `$XDG_RUNTIME_DIR/bus`; never
  `dbus-launch`), with a 2 s limit on the handshake. So a quit never waits
  on a stalled bus: `Close` waits 500 ms for the last signal, then closes
  the socket under a blocked write and waits 500 ms more, and closes the
  godbus connection only after its writer has stopped.
- Without a session bus, the app sends nothing and logs one Debug line. A
  failed signal logs once at Debug until one succeeds again. A signal needs
  no listener: a desktop with no such dock gives no error.
- The entry names the app's own desktop entry whatever its executable is
  called and however it started (a terminal, autostart, a notification).
- **Flatpak:** the manifest needs no permission for it. The signal is a
  broadcast (no destination), and xdg-dbus-proxy gives every client TALK
  to a message with no destination
  ([`flatpak-proxy.c`](https://github.com/flatpak/xdg-dbus-proxy/blob/72b40c8f6d9d585cfbdb249690724f740d207087/flatpak-proxy.c#L1919-L1925),
  `flatpak_proxy_client_get_max_policy_and_matched`). Checked on
  2026-11-15 with xdg-dbus-proxy 0.1.6 in `--filter` mode with only the
  manifest's two `--talk` names: `dbus-monitor` on the bus behind the proxy
  saw the signal with its URI, `count` 3 and `count-visible` true, and a
  call to a name the proxy does not allow failed with `ServiceUnknown`.
## Tray icon

While the app runs, it shows an icon in the panel's tray, on Wails' tray (`startTray` in
`cmd/frostmail-wails/host.go`;
[ADR-0060](../adr/0060-close-to-the-tray-is-an-opt-in-setting.md)).

- **The menu:** Open Frostmail, New Message, Get Mail and Quit Frostmail;
  a press of the icon opens the window. The tooltip is
  "Frostmail · N unread", the same All Inboxes count as the launcher.
  The development bundle uses "Frostmail Dev" in its menu and tooltip.
- **The icon** is `packaging/icons/128x128.png` in color
  (`internal/desktop/icons/tray.png`, a copy that a test keeps equal).
  GNOME's top bar is dark in both modes, so it is never a template icon.
  Wails gives the panel its pixels over D-Bus as a StatusNotifierItem.
- **Close to tray** is a switch in Settings, off by default, kept as the
  file `close-to-tray` beside `app.json` (`internal/desktop/settings`).
  With it on, closing the window hides it and leaves the app running only
  if `org.kde.StatusNotifierWatcher` has an owner on the session bus
  (`internal/desktop/trayhost` waits at most half a second). A second
  launch, clicking a notification or choosing its Reply action shows the
  hidden window.
- **No tray:** where no panel hosts the icon, a close of the window ends
  the app as before, and Settings shows the switch only while the choice
  is on.
- **Flatpak:** the manifest may talk to `org.kde.StatusNotifierWatcher`.
  The launcher sets the app's `TMPDIR` to `$XDG_RUNTIME_DIR/app/$FLATPAK_ID`,
  which the host sees at the same path: the MyGo client gave the panel its
  icon as a file there. This client needs no file, and keeps that
  `TMPDIR` for its temporary files.

## Text size

P-957; the spec is [ui.md](../specs/ui.md), Tokens. maild keeps
`settings.textSize` (`smaller`, `default`, `larger`, `largest`), and
`textScale` in `frontend/src/lib/textSize.ts` turns it into 0.9, 1, 1.15 or 1.3.

- **Where it applies:** the page reads maild's settings into its text
  scale (`useTextScale`, `lib/textSize.ts`), and the list's summary rows
  take it.
- **The reader:** the frame's style carries `zoomStyle(scale)`:
  `@layer text-size{@media screen{:root{zoom:X!important}}}`, and nothing at
  Default, so the Default document is as it always was. The rule is
  `!important` in a layer of its own, which comes before any layer the
  message has (the sanitizer renames those): a layered important
  declaration beats an unlayered one, so a message's own
  `:root{zoom:1 !important}` cannot undo it. The rule does not scale
  printed text, but it can change the screen height that printing starts
  with. The page is built again when the scale changes.
- **Reading font:** maild keeps `settings.readingFont` as `default`, `system`
  or `serif`. Plain text uses a screen-only CSS rule unless fixed width is
  on; HTML sets the frame's fallback font family inside `@media screen`.
  Printing uses the same fonts as at Default and the print-height path
  below, without a separate measurement for Reading font.
- **The reader's page height:** at normal width, `MessageFrame` measures
  the document's scroll height on load and on root or body resize, not
  on the frame's own resize. Full width measures height once after
  widening; turning it off reopens the same mail at the current reader
  width and measures it on load, without carrying over a height. While Full
  width is on, a change in the reader pane's border-box width takes that
  same path. A scrollbar or a height-only change does not turn it off.
- **The HTML body's print height:** `beforeprint` appends an empty app-owned
  frame, after the reader's sandboxed frames. WebKitGTK delivers the empty
  frame's print media change synchronously, after measuring the mail at the
  paper width and applying print media in the mail document. The reader reads
  that layout's scroll height and grows a too-short frame in print CSS only.
  It does not shrink the viewport, which could hide mail positioned relative
  to it. `afterprint` removes the temporary frame and height overrides. No
  mail is loaded into the empty frame and nothing changes the mail sandbox.
- **Opt-in full width** ([ADR-0087](../adr/0087-show-full-width-on-request.md)):
  at Larger and Largest, the reader inspects the existing same-origin
  `srcdoc` for text cut off by a horizontal overflow clip at the page
  edge, including columns completely beyond the edge. It uses layout and
  hit testing, not the document's scroll width alone. The measurement never
  changes the mail's layout. On request the parent page widens the existing
  iframe by the measured overflow and adds a focusable horizontal scroll
  region for that body. It leaves the document, zoom, sandbox and CSP in
  place. The expanded width is for screen only.

<a id="windows"></a>

The former Windows build and installer are retired ([ADR-0072](../adr/0072-build-the-desktop-app-only-for-linux.md)).

## One app instance

The app is single-instance: a second launch passes its arguments to the
running app of the same identity, which shows and focuses its window,
and exits. Frostmail Dev has its own identity and never forwards to the
release. Outside Frostmail Dev, `FROSTMAIL_INSTANCE` can suffix the
identity for unbundled development and tests. For notifications, the
client reads `--open-message <id>` and `--reply-message <id>` from the
arguments (`cmd/frostmail-wails/host.go`). `--open-message <id>` shows the
window, selects the message's inbox (or All Inboxes) and the message, and
focuses the window; with no running app it starts on that message. In a running window it switches to Mail only if the current
module has no unfinished edit or pending question and no editor window is
open. `--reply-message <id>`, a notification's Reply, starts a reply to the
message in the compose dialog instead. It waits for a
connection too, but only until its `draft.create` is sent: that call makes
a draft each time, and one that ends with the connection may have made it,
so the app never sends it again. A Reply lost that way starts nothing; the
user replies from the app.

A notification request waits for the connection to maild. The window drops
its client while maild is away, but its `open-message` listener stays, so the
window keeps the latest request until it is connected again. A request
that fails because the connection broke is kept too; one that maild
refuses is dropped. This matters after an update: a click on a
notification of the old maild runs the new launcher, which replaces maild
and runs the app while the window reconnects (issue #149). The message
opens once the window has its new connection.

The desktop entries register Frostmail and Frostmail Dev as possible
`mailto:` handlers. If chosen, the launcher passes the URI as one argument.
Both the first launch and a later launch filter it with `SanitizeMailto`
([ADR-0056](../adr/0056-filter-mailto-links-before-opening-them.md)) before
decoding the retained values. The Go shell queues the result until the
connected main page takes it. The page uses the New Message account and
opens a fresh draft; with no account, there is no draft. An unreadable
link just opens or raises the main window.

## The Wails client

`cmd/frostmail-wails` is the desktop app on Wails v3
([ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md),
accepted 2026-12-02; [plan 0020](../plans/0020-the-wails-client.md)). The
Flatpak's build holds it as the app since plan 0020's Phase 4
([ADR-0067](../adr/0067-the-flatpak-takes-the-ui-as-built-files.md)),
and `v0.13.0` is the first release whose Flatpak holds it.
The desktop build targets Linux only ([ADR-0072](../adr/0072-build-the-desktop-app-only-for-linux.md)). This section says how it works; the sections above describe what a desktop client does, and
hold for it unless this section says otherwise.

It has 2 halves. The UI is a React app (`frontend/`), which Vite builds
into `frontend/dist` and the Go program embeds. The shell is a Go program
on Wails, GTK 4 and WebKitGTK 6.0, which serves the UI at
`wails://localhost/`. A page reaches the shell in 2 ways only:

- **The stream `maild`** (`bridge.go`, `frontend/src/rpc/transport/wails.ts`).
  A window opens it for its connection to maild. The shell dials the maild
  over the local Unix socket after `conn.Socket` checks the saved settings.
  The greeting reports whether the window is in the Flatpak, or why the
  connection failed, with `serverMode` for a saved server selection. If the socket is absent or refused and maild's last
  start refused a newer mail store, the shell sees its empty marker next
  to the socket and the window shows update or backup restore advice. The
  next maild start clears the marker under the data lock. Every later
  frame is one line of maild's, and every frame the page sends is one line
  for maild. The shell parses none of them. Each window has its own
  stream, connection and views. The stream's end is the
  connection's; the page's session then connects again. A local socket
  that ends under a window, by maild's close or a failed read, is the
  problem record `bridge.socket_lost`.
- **The service `Shell`** (`shell.go`, `frontend/src/shell/core.ts`): the
  methods the page calls by name, which open windows, open links and ordinary
  attachments after `opener`'s check, read an attached message inside the app,
  save an attachment and make its
  thumbnail, show notifications, read and change
  the close-to-tray choice, leave a saved server selection, write the activity
  entries' lines, and ask GTK for a menu or the window menu.
  `TestShellMethods` holds the page's list and the service's together.
  Every method is any page's to call, so each checks what it is given.

The desktop uses the local primitives and theme under
[`frontend/src/ui`](../../cmd/frostmail-wails/frontend/src/ui/README.md)
([ADR-0073](../adr/0073-own-the-web-ui-primitives.md)).

### Live mail views

The message list requests missing pages with `view.range` in live mode.
Maild keeps the unread count for the rows it has sent. `view.delta` moves
and removes rows by index and replaces changed rows already in the cache
by message ID; it does not trigger a read of a complete page. Live ranges
include snapshot indices so an expunge between the query and the delta
cannot shift a short page into the wrong positions. With an older maild
that rejects the live option, the list uses ordinary ranges and refreshes
changed cached messages by ID.

### App windows

The main window, each compose window (`compose-<draft>`), each event
editor (`event-<id>`), Settings, the reminders and Activity are GTK
windows that load the same page. The shell says in the page's query which window it
is, as 1 JSON value (`windows.go`, `role`; `frontend/src/shell/role.ts`):
the draft, the event or the pane.
The first module the page loads reads it. A window starts hidden and
shows when its page has rendered, or after 1.5 s. Settings closes with
the main window; the others outlive it, and the app ends with its last
window. With the tray chosen and hosted (ADR-0060), closing the main
window hides it. Otherwise Close gives the main page a chance to protect
its [contact edits](../specs/pim-ui.md#editing-a-contact-contacteditor-photowell)
and [task drafts](../specs/pim-ui.md#task-drafts-on-close-and-quit)
(`main_close.go`). The same watcher gives an event window a chance to ask
about its [event edits](../specs/pim-ui.md#event-editor-window-eventeditor)
before a desktop Close.

Quit, from the tray or Ctrl+Q, asks the event editors first. If those
answers let Quit proceed, it asks the main page about contact and task
edits and the compose windows then open about their drafts (`quit.go`). Quit can
proceed without an acknowledgement from a main or event page. An
acknowledged question has no fixed decision deadline; a repeated Quit
asks the page to acknowledge again. Compose windows still wait for the
save in flight and edits queued behind it. A compose save failure or no
answer within 30 seconds holds Quit and brings a compose window forward.
Send, Send Later and Close wait for the same compose answer: nothing is sent from
a draft maild did not take, and Close asks before it loses one.

Every window draws its own title bar. The shell gives the window GTK's
client-side frame with a hidden title bar, so the desktop draws the
window's shadow and resize border (`native_linux.go`, `fm_prepare`);
`FROSTMAIL_CSD=0` leaves no frame. A title bar's empty space drags the
window (`data-drag-region`; the CSS property `--wails-draggable`, which
is registered as not inherited, so a control inside a region does not
drag). `Shell.Chrome` gives the page GTK's decoration layout and title
bar double click action, and the settings portal's accent color: a title
bar draws the window buttons the layout names, a double click does what
the setting says, and a right click shows the compositor's window menu.
A press on a title bar starts the window's move, after which the page
hears no double click of its own, so the shell tells the page of a double
press it sees on the web view (`fm_on_pressed`), and the page acts when
the point is a title bar's own space. A title's text is such space too:
it drags the window, as a native title bar's does.

### The reader and the app's policy

The 3 layers of [ADR-0005](../adr/0005-html-mail-rendering.md), and
under them the web view's proxy, which sends nothing on
([The no-forward proxy](#the-no-forward-proxy)):

1. maild's sanitizer, unchanged.
2. The frame: `MessageFrame` shows the message in a `srcdoc` frame whose
   sandbox allows no script. The frame inherits the app's content
   security policy, which the shell sends with every page (`assets.go`,
   `appCSP`): scripts, styles and fonts from the app alone, images from
   the app and `data:` URLs, and no other source for anything.
3. The web view's navigation policy (`native_linux.go`; `allowNavigation`): only
   `wails://localhost/` and the empty pages a
   frame starts as load in a window. A request for a new window, which
   every link of a message makes, gets no window; on the user's own
   press, and after `opener`'s check, the link opens in the system's
   handler.

Mail parts load from the page's own origin: maild writes
`mailpart://localhost/<path>`, the page turns that into `/mailpart/<path>`
(`frontend/src/lib/partURL.ts`), and the shell serves the file from
maild's parts cache with a sandbox policy of its own, after resolving the
path inside the cache (`resolvePart`).

An attachment's Save is the shell's (`parts.go`, `Shell.SavePart`): the
page names the part and a file name to suggest, the shell shows GTK's
save dialog on the calling window, and writes the part to the place the
user chose, from the parts cache (including files decoded from attached mail).
The page never names a destination, so no page can write
a file the user did not choose. The bytes go to a temporary file beside
the choice, which takes the choice's place once it is whole
(`conn.WriteFrom`): a copy that fails leaves the file that was there. An image attachment shows a thumbnail in
the strip: `Shell.PartThumbnail` answers a PNG of at most 320 by 185 as a
`data:` URL (`mail.Thumbnail`, which reads at most `mail.MaxPreviewBytes`
and decodes PNG, JPEG and GIF), and the strip shows nothing else it is
given.

The text size (the section above) is the page's here. `useTextScale`
reads maild's `textSize` and sets `--text-scale` on the window's root;
the list's rows and a plain-text message take it as a CSS zoom (the class
`text-scale`), the list's virtual rows are measured at the same scale,
and an HTML message's frame carries the rule `zoomStyle` writes
(`frontend/src/lib/textSize.ts`), in a layer of its own
before the message's. Settings → General shows Text size, Reading font and
**Use a fixed-width font for plain-text messages** in the desktop app only. The
checkbox saves `settings.plainTextFixedWidth` in maild, off by default or
when absent on an older daemon. On `settings.changed`, open windows read
the preference again. `PlainText` uses the app's `font-mono` utility when
on, with the same text scale and wrapping for the body and its quotes.
The HTML frame and compose editor do not use this preference.

The main window opens as it was left: its size, and maximized if it was
(`windowstate.go`). The shell reads the size GTK would open the window at
again (`gtk_window_get_default_size`, which follows the user's resizing
and stays the size before a maximize), writes it to `window.json` beside
`app.json` once the window rests and when it closes, and opens the next
main window at it. A kept size under the window's least is not used. The
window's place on the screen is not kept: a Wayland compositor tells no
window where it is.

A notification launch can ask the main window for a message: `--open-message <id>`
selects it, switching to Mail when the current module is idle and no
editor window is open. `--reply-message <id>`, which the Reply of maild's own
notification runs, shows it and starts a reply. The first launch's
request waits for the main window, which takes it once
(`Shell.StartupMessage`); a later request reaches the running app
through the single instance and arrives as the `open-message` event
(`host.go`, `openLaunch`; `frontend/src/app/openMessage.ts`).

<a id="no-route-to-the-network"></a>

### The no-forward proxy

The app sets the web view's proxy for every address to a local sink
([ADR-0071](../adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md)).
Nothing the web view shows needs a remote connection: the app's pages
come from the app, mail parts from the shell's parts cache, and maild is
reached by the shell. The sink does not intercept DNS questions the
engine sends outside the proxy.

**Why the 3 layers are not enough.** A web view opens a connection in
places where no policy of the page's and no handler of the shell's is
asked first. A press on a link connects to the link's host while the
navigation policy refuses the navigation and hands the link to the
opener. A hint of the page's (`<link rel="preconnect">`) connects
with no press, under the app's content security policy. The connection
carries no request, and tells its host the machine's address, the time,
and for `https` the host's name. ADR-0071 holds the runs.

**The sink** (`sink.go`). When the app is made (`newApp`), the shell
listens at a loopback port the system picks. The listener closes each
connection and sends nothing on. The app does not start when the port
does not open. A developer's run (`FROSTMAIL_DEV_URL`) has no sink,
since its pages come from a server on that machine.

**How a web view is given it.** The proxy applies to every address,
including loopback:

- `fm_prepare` sets it on the web view's network session
  (`webkit_network_session_set_proxy_settings`: a custom proxy, with no
  host left out), when the shell prepares the window, before its first
  page commits. Wails gives every window WebKit's default network
  session, so the first window's preparing sets it for all.
**What the tests observe** (`live_test.go`,
`TestWebViewConnectionsStopAtTheSink`; [design/testing.md](testing.md#the-observer-at-the-sink)).
The canary is a loopback port that records every connection made to it,
with or without a request. The test shows a `preconnect` hint to an
`https` and to an `http` address and a `prerender` hint in the reader's
frame, and presses an `https` and an `http` link there, each naming the
canary. It observes the canary's connections (none), and prints what the
sink was asked for each. Its control is a window with no policy of the
app's that asks for an image of the canary's: the request must be seen at
the sink. With the sink left off (`FROSTMAIL_LIVE_SKIP=proxy`), the test
fails on the canary's connections, and on the control's request, which
the sink did not see. `TestHostileMailInTheFrame` and
`TestALinkOpensOutsideOnThePress` fail on a connection to their canary
too.

Linux's [DNS observer](testing.md#the-dns-observer) separately counts
questions for names shown in the reader's frame and in the app document.
Those runs do not cover the Flatpak, administrator-set proxies or other
non-TCP traffic (ADR-0071).

<a id="the-page-policy-on-webview2"></a>

The former WebView2 implementation is historical; see [ADR-0070](../adr/0070-read-the-web-view-out-of-wails-window-on-windows.md) and [ADR-0072](../adr/0072-build-the-desktop-app-only-for-linux.md).

### Activity

The Activity window (`frontend/src/app/ActivityWindow.tsx`; Ctrl+Alt+0,
and Activity in the palette) shows what maild does in the background
([ADR-0055](../adr/0055-maild-streams-its-activity-as-typed-entries.md)):
maild's recent entries and each new one as it comes, newest first, a
filter by level, and each account's sync state with Sync Now. On each
connection it subscribes first and reads the recent entries after, so no
entry falls between them; maild's `seq` starts again with maild, so
entries of an earlier run are dropped when the recent ones are all
older-numbered. An entry holds no text: the page hands the entries to
`Shell.ActivityLines`, which writes each line with the one formatter of
every client (`internal/activity/entry`, `Line`), by the names the page
gives for the accounts and mailboxes. A mailbox is named as the sidebar
shows it: a role's fixed label (`Inbox`, `Sent`, `Trash`), else its name.
Account sync rows and their tooltips use the same sidebar label, looked up
by account and server path, falling back to the server path until known.
For a kept draft copy, the formatter matches the entry's server path to a
mailbox and uses that label; if two accounts give one path different
labels, the path uses the mailbox name. An
unknown path is shown without control characters; a missing path is "a
mailbox", and only an explicitly empty path says "a mailbox that no longer
exists". A maild older than the activity domain shows a line that says so.

### What is the desktop's own

- **Menus.** A menu at a point is a GTK popover menu
  (`frontend/src/shell/ContextMenu.tsx`, `Shell.ContextMenu`). The call
  answers the item chosen, or nothing at the menu's close. A narrow
  window's sheet, and a browser, keep the UI kit's menu.
- **Dialogs.** Questions and the file chooser are GTK's
  (`frontend/src/shell/dialog.ts`), which in the Flatpak are the
  portals'.
- **Spelling** is WebKitGTK's, in the system's languages.
- **Settings' search.** The Settings window's toolbar has a search field
  (`frontend/src/features/settings/SettingsSearch.tsx`): it lists the
  settings whose words match, each with its pane, and a choice shows the
  pane and goes to the row. The list is written by hand
  (`settingsIndex.ts`): a new setting adds its entry there, and its row
  carries the entry's mark (`data-setting`), one mark for each form the
  row takes. A setting the window does not show now (the text size in a
  browser, the tray row without a tray, an account's own rows without an
  account) is not found.
- **Reminders on the user's ask.** The reminder window opens when an
  alert is due, and also from Calendar's toolbar, the palette's Show
  Reminders and Ctrl+Alt+B; with none due it says "No Reminders".
- **The tray icon, the launcher's count and notifications**: Wails'
  tray, `internal/desktop/launcher`, and Wails' notification service.
  Settings, General has the close-to-tray choice (ADR-0060), which the
  shell keeps beside `app.json` (`Shell.TrayChoice`); the row shows while
  a panel hosts the tray icon. Maild shows mail notifications.

### Building and testing

The host has no GTK headers, so the targets run in the nsl machine
(`dev/nsl/provision.sh` installs GTK 4 and WebKitGTK 6.0):

- `make wails-ui` builds the UI; `make wails-build` builds
  `build/frostmail-wails`.
- `make wails-ui-check` runs Biome, the type check and Vitest.
- `make wails-test` vets and tests the shell.
- `make wails-live` builds the UI, then runs the same tests with the live
  ones, in a real GTK 4 window under Xvfb
  ([design/testing.md](testing.md)). On Ubuntu 24.04, AppArmor refuses
  the user namespace WebKitGTK's sandbox needs, and the app ends at its
  start; CI's job allows it with a sysctl, so the tests run with the
  sandbox on.
- `make ci` runs the build, UI, shell, and live checks.
- `make wails-shot` takes pictures of the client on made-up mail, and
  `make readme-pictures` the README's
  ([testing](testing.md#readme-screenshots)).

**The production tag.** Every program a person runs is built with
`-tags production`, which is Wails' own tag: `scripts/build-wails-native.sh`
(the Flatpak's build), `make wails-build`.
Without it Wails runs in its debug mode, where:

- every web view has the engine's developer tools (WebKit's
  `enable-developer-extras`), so the
  engine's own menus have "Inspect Element" or "Inspect";
- Wails tells the page that it is a debug build, and its runtime then
  lets the engine's own menu show on every element, where a production
  build shows it in a text field and on selected text alone;
- the app's pages come from the server that the environment's
  `FRONTEND_DEVSERVER_URL` names, when it is set, fetched by the Go
  program, which the web views' sink does not stand before.

The live tests are built with the tag too (`scripts/wails-live.sh`), so they run what a person runs, and
`TestNoDeveloperTools` reads the engine's setting from the main window's
web view and Wails' mode from the page. `WAILS_LIVE_TAGS=integration`
builds without the tag: the run
in which that test fails. `internal/workflowcheck` holds the tag on the
build commands and in the live scripts' defaults
(`TestTheWailsClientIsBuiltForProduction`). `go run` and `go test`, and
`make wails-test`, build without the tag.

`FROSTMAIL_DEVTOOLS=1` enables the engine's inspector (Ctrl+Shift+I) in a
build without the production tag. In a production build Wails' calls
for the developer tools are empty, so it does nothing. `FROSTMAIL_WEBKIT_SAFE=1` selects WebKitGTK's CPU paths.
