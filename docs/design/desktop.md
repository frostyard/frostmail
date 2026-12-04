# Running on the desktop

Living document. How Frostmail runs as the user's daily client before
M6's release packaging: maild as a user service, the app as a local
Flatpak, notifications, and one app instance. Rationale: [ADR-0002](../adr/0002-daemon-and-thin-clients.md).

On lodge's host, maild runs instead as a system service under the user
`frostmail`, with no session bus: no Secret Service and no notifications
of its own. The desktop app then reaches it through lodge
([ADR-0041](../adr/0041-maild-runs-as-a-lodge-app.md),
[specs/lodge-app.md](../specs/lodge-app.md),
[plan 0011](../plans/0011-m8-mail-in-lodge.md)'s Phase 6).

[ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md)
(accepted 2026-10-28) puts maild and mailctl inside the Flatpak, runs that maild by
default, and keeps lodge as a connection the user chooses. The released
Flatpak then never uses a host maild.
[Plan 0013](../plans/0013-m6-the-standalone-desktop-flatpak.md) builds it;
this document changes with each of its phases. Built so far (Phases 2 to
4, Phase 5's files, Phase 6's first run and modes, and Phase 7's move from a
host maild): [The Flatpak's own maild](#the-flatpaks-own-maild).

## Installing for one user

No root is needed. This is the development path, with maild and mailctl on
the host and the app in a local Flatpak, because the host may have no
WebKitGTK ([ADR-0013](../adr/0013-app-as-a-local-flatpak.md)). The release
Flatpak does not use it (see below).

- `make install` builds release binaries and installs maild and mailctl
  in `~/.local/bin`, `packaging/systemd/maild.service` in
  `~/.config/systemd/user/`, then enables and restarts the service.
  `make uninstall` reverses it and leaves the data.
- `make install-app` builds the app, the Wails client (`make wails-build`,
  in the nsl machine), and runs `packaging/flatpak/install.sh`: the binary,
  which finds the runtime's GTK 4 and WebKitGTK 6.0, the desktop entry
  (`org.frostyard.Frostmail.desktop`) and icons go into a Flatpak on
  `org.gnome.Platform//51`, installed for the user, and
  `~/.local/bin/frostmail` runs it. The runtime must be installed
  (`flatpak --user install flathub org.gnome.Platform//51`). This bundle has
  no launcher and no maild. It sets `FROSTMAIL_SOCKET` and
  `FROSTMAIL_CACHE_DIR` in its sandbox to the host's paths, computed at
  install time, since the app's own defaults in a Flatpak are the release's.
  It has the release's app ID: install one of the two at a time.

maild's data stays in `$XDG_DATA_HOME/frostmail`, its cache in
`$XDG_CACHE_HOME/frostmail`, its socket in
`$XDG_RUNTIME_DIR/frostmail/maild.sock`. The Flatpak sees the socket's
directory and, read-only, the cache and the home directory.

`maild.service` is a simple service: `ExecStart` maild,
`Restart=on-failure`, `RestartSec=2`, `FROSTMAIL_APP` set to
`~/.local/bin/frostmail`, started with the user's session
(`WantedBy=default.target`). maild keeps syncing, sending and notifying
while the app is closed.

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
- **Sandbox.** `--socket=wayland`, `--socket=fallback-x11`, `--share=ipc`,
  `--device=dri`, `--share=network`,
  `--talk-name=org.freedesktop.Notifications`,
  `--talk-name=org.freedesktop.secrets` and `--filesystem=home:ro`.
  It no longer sees the host's socket directory or cache (ADR-0046).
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
  commit `vX.Y.Z`, so the `.deb` of the version holds the same code
  ([ADR-0048](../adr/0048-tag-each-release-on-its-tested-candidates-commit.md)).
  It checks that the release tag is the
  candidate's commit and that the candidate's digest has an attestation
  from `flatpak.yml` on the candidate's tag, the one flatpak-index accepts.
  Then it copies that digest to `vX.Y.Z` and `latest`, builds and attests
  nothing, and asks flatpak-index to refresh. It refuses when the version
  tag already names another digest.
- `make install-app` stays the way to run a local build, with a host maild.

## The Flatpak's own maild

Rationale: [ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md).
The Flatpak runs its own maild, in local mode; lodge is a mode the user
chooses. Built so far: the layout, the launcher, the lock, the update rule,
the secrets, the files, the first run, the change of mode, the notification
click and the move from a host maild.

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
- **Modes.** `maild -mode` prints `local` or `lodge`, from `app.json` in the
  config directory: a non-empty `lodge` key is lodge mode, anything else
  local. maild reads it (never writes it) under its data lock, only when
  `FLATPAK_ID` is the app's, and in lodge mode exits 0 before it opens the
  database. The launcher reads it too, to skip a needless start.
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
- **The launcher.** `frostmail --background` (local mode) runs maild and
  nothing else, and names the click's helper (`/app/libexec/frostmail-open`)
  in its `FROSTMAIL_APP` ([Notifications](#notifications)); in lodge mode it
  exits 0. A normal start in local mode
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
  2026-10-29; ADR-0046). In lodge mode it runs the app
  only. `frostmail --start-maild` does the same start and the same request
  without the app, and exits 0 once maild answers (1, with a last line
  that says why, when it does not); in lodge mode it starts nothing. The
  Server pane runs it when the user returns to local mode. Without `flatpak-spawn` it starts no maild. Every call that waits on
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
  "Add Account…" and, on this computer's maild, "Connect to lodge…", which
  opens Settings on Server; the first look at a connection with no account
  opens the account's dialog over the welcome itself, once
  (`cmd/frostmail-wails/frontend/src/app/FirstRun.tsx`;
  [ui.md](../specs/ui.md#first-run-m6)).
  Nothing about lodge, Tailscale or a host maild is asked. The app is 1
  window, so its close ends the app (unless it closes to the tray).
- **Changing the mode.** Only the Server pane writes `app.json`, and only
  when the user saves; before that, the pane says what the change does,
  from local facts only (whether `frostmail.db` exists), so it says the
  same while lodge is unreachable
  ([settings-ui.md](../specs/settings-ui.md#server-pane)). To lodge, the
  shell writes `app.json`, then runs `mailctl shutdown` (which calls
  `rpc.shutdown`, asks again while a maild answers, and waits for the data
  lock, 30 s in all); when maild does not stop, it writes the previous
  `app.json` back and the pane says "This computer's maild did not stop.
  Frostmail still uses it." To local, it writes `app.json`, then runs
  `frostmail --start-maild`. Either way it ends every window's connection,
  and each reconnects to the maild now chosen. A change of mode never
  copies, moves, merges or deletes data: the local data stays on disk,
  unsynced, while lodge is the mode, and the same accounts return with
  local mode. A window with no maild offers "Server Settings…", so the
  pane is reachable while lodge is down, and Settings shows its Server
  pane without a maild.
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
  file chooser portal in the Flatpak, in both modes; the path it answers is
  under the document portal, which every instance of the app can write.
  Local mode writes the message there with `message.save`, lodge mode
  downloads it there. See
  [ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md),
  Files in the sandbox.
- **Moving from a host maild** (plan 0013, Phase 7). The app never reads,
  copies or stops a host maild, and never touches the host's data or its
  keyring items. When the store has no account and the host's database
  exists (`~/.local/share/frostmail/frostmail.db`, seen through
  `home:ro`), the welcome shows a note with the steps, which the user can
  dismiss; `settings.FactsFrom` reads the file's metadata only,
  and answers false in the development bundle, whose maild is the host's
  ([ui.md](../specs/ui.md#first-run-m6)). The move is 3 commands, which
  the user runs with the window open or not:
  1. `systemctl --user disable --now maild.service`, on the host;
  2. `mailctl export ~/frostmail-export`, the host's mailctl (it refuses
     while that maild runs);
  3. `flatpak run --command=mailctl org.frostyard.Frostmail import
     ~/frostmail-export`. The directory must be in the home folder, which
     the sandbox reads; the sandbox's `/tmp` is its own.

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
  place, the database last; and releases the lock. In the Flatpak it then
  runs `/app/bin/frostmail --start-maild` (60 s at most), so maild runs on
  the imported accounts and a window that was open reconnects by itself;
  when that start fails, import says why and keeps its line that asks the
  user to open Frostmail, and it still exits 0. In lodge mode it starts
  nothing, because the launcher does not there, and says that the imported
  accounts wait on this computer until the user chooses "maild on this
  computer" in Settings, Server; import never changes the mode. An import
  that stops a maild and then fails, in the lock or after it, starts that
  maild again the same way, and returns its own error. The next maild
  migrates the database and moves the plain secrets into the Flatpak's
  namespace under the new store id ([accounts.md](accounts.md#secrets)).
  Import never changes or deletes DIR, and says that DIR holds the secrets
  in plain text. The host maild must stay disabled after the move: a
  second engine on the same accounts, and a Microsoft refresh token that
  rotates (ADR-0039).
- **Tests.** `packaging/flatpak/smoke-test.sh` runs the launcher, maild and
  mailctl against a fake `flatpak-spawn`, with no portal, display or session
  bus: the socket, the lock, a write through mailctl, the replacement and
  the keeping of a maild by build, lodge mode, the held launcher, the log's
  turnover, and a maild with no Secret Service that refuses to add an
  account and keeps no secrets file, and `frostmail --start-maild` (a start
  without the app, a maild kept, lodge mode, a failed portal). The maild of
  `--background` names the click's helper in `FROSTMAIL_APP`, and the helper
  asks the portal for the latest `frostmail`, or runs `frostmail` here when
  it is not there.
  `FROSTMAIL_BIN_DIR` points it at host-built binaries. It also holds that
  the launcher runs the Wails client with a notification's arguments,
  and that `FROSTMAIL_UI=nsgo` and `FROSTMAIL_UI=mygo` are each ignored
  with a line on the error output: the start runs the Wails client with
  those arguments, and never a `frostmail-nsgo` or a `frostmail-app`,
  though the test puts both there. The change of mode has unit tests on its
  order (`internal/desktop/settings`). The file chooser portal itself needs
  the real-desktop checks of plan 0013.

## Application icon

The icon is a faceted ice-blue envelope carrying a snowflake-marked letter,
on a chamfered dark tile ([ADR-0015](../adr/0015-use-a-frostyard-mail-icon.md)).
Its colors come from core's `frostyard-design/tokens/colors.css`; the SVG
master records the token names and values in a comment.

Edit `packaging/icons/icon.svg`, then run `python3 scripts/render-icons.py`
with PyGObject, librsvg and GdkPixbuf installed. Commit the master and all three
rendered RGBA PNGs (32, 128 and 512 pixels). Inspect them at native size on
light and dark backgrounds. The Windows installer and the Flatpak share
these PNGs; rebuilding and reinstalling the app updates the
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
  subject and the start of the preview as the body, the app icon, and a
  default action. Four or more in one pass become one notification:
  "N new messages" with the first senders' names.
- A group notification replaces the account's previous group notification
  (`replaces_id`), so a busy inbox does not fill the shade; one-message
  notifications stay until dismissed.
- Clicking one (`ActionInvoked`, action `default`) runs
  `frostmail --open-message <id>` (a group runs `frostmail`);
  `FROSTMAIL_APP` names another binary.
- **Buttons** (parity P-805): a one-message notification also has Reply,
  Archive and Trash (`Desktop.OnMail`; the D-Bus actions `reply`, `archive`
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
  - Only maild's D-Bus notifications have the buttons. A Windows toast has
    none: its activation is a `frostmail-toast:` URI that any program the
    user runs may send, so it only opens. The notes a client shows for a
    maild behind lodge (`message.announced`) have none either.
- In the Flatpak, `frostmail --background` names
  `/app/libexec/frostmail-open` in its maild's `FROSTMAIL_APP` (unless the
  user set one), so a click runs `flatpak-spawn --latest-version frostmail
  --open-message <id>`. The window then opens in a sandbox of its own, made
  from the latest installed deployment, not inside maild's sandbox, where it
  would be a child of maild and `flatpak ps` would show no instance. An old
  maild's notification therefore never brings back an old build. Without
  `flatpak-spawn` (a host maild, a test) the helper runs `frostmail` in the
  same sandbox.
- **Without a session bus** (behind lodge, or a session with none), maild
  sends the same notes to every connected client instead, as the
  transient event `message.announced {accountId, notes: [{title, body,
  messageId?}]}`, and each client shows them itself: the web build with
  the Notification API ([lodge-app.md](../specs/lodge-app.md#the-web-build)).
  Nothing is replayed to a client that connects later.
- Per account: notifications on or off (`account.update {notify}`); off
  for read-only accounts.
- Which new mail notifies is the `notifyScope` setting: Inbox only (the
  default), VIPs, Contacts, All Mailboxes or a smart mailbox; a rule can
  ask for a notification whatever the scope ([organize.md](organize.md#notifications)).
- A Remind Me reminder notifies when it fires, with "Reminder" before the
  subject ([organize.md](organize.md#remind-me)).

## Launcher count

On Linux, the desktop app shows the All Inboxes unread count on its
launcher icon (parity P-113), in the docks that read Unity's LauncherEntry
API: KDE Plasma's task manager, Ubuntu's dock, Dash to Dock and Plank.
GNOME's own dash shows no count.

- The count is the sidebar's All Inboxes count: the unread messages of
  every inbox (`mail.InboxesUnread`). It is the count lodge's rail shows
  from `/health`'s `badge`.
- `internal/desktop/launcher` sends it as the signal
  `com.canonical.Unity.LauncherEntry.Update` on the session bus (godbus):
  the app URI `application://org.frostyard.Frostmail.desktop` and the
  properties `count` (int64) and `count-visible` (false for 0, which hides
  the badge). The object path is libunity's,
  `/com/canonical/unity/launcherentry/<g_str_hash of the URI>`.
- The client calls `Changed` after each change of the count the page
  gives it (`setUnread` in `cmd/frostmail-wails/host.go`), so the count
  follows the same `mailbox.changed` and `account.changed` events as the
  sidebar. One goroutine reads the count
  and sends only a count that differs from the last one sent. A move to
  another maild empties the store, so the badge shows 0 until the new
  maild's mailboxes load.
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
- On Windows the count lies over the app's taskbar button, where the
  client draws it ([On Windows' desktop](#on-windows-desktop)).

## Tray icon

While the app runs, it shows an icon in the panel's tray (the notification
area on Windows), on Wails' tray (`startTray` in
`cmd/frostmail-wails/host.go`;
[ADR-0060](../adr/0060-close-to-the-tray-is-an-opt-in-setting.md)).

- **The menu:** Open Frostmail, New Message, Get Mail and Quit Frostmail;
  a press of the icon opens the window. The tooltip is
  "Frostmail · N unread", the All Inboxes count, the same
  `mail.InboxesUnread` as the launcher count, and it follows the count as
  the launcher count does.
- **The icon** is `packaging/icons/128x128.png` in color
  (`internal/desktop/icons/tray.png`, a copy that a test keeps equal).
  GNOME's top bar is dark in both modes, so it is never a template icon.
  On Linux Wails gives the panel its pixels over D-Bus, as a
  StatusNotifierItem.
- **Close to tray** is a switch in Settings, off by default, kept as the
  file `close-to-tray` beside `app.json` (`internal/desktop/settings`).
  With it on, a close of the window hides it, and the app runs on, when a
  panel hosts the icon: on Linux, when `org.kde.StatusNotifierWatcher`
  has an owner on the session bus (`internal/desktop/trayhost`, which waits
  half a second at most); elsewhere always. A second launch, a
  notification's click and its Reply show a hidden window.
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
`mail.TextScale` turns it into 0.9, 1, 1.15 or 1.3.

- **Where it applies:** the page reads maild's settings into its text
  scale (`useTextScale`, `lib/textSize.ts`), and the list's summary rows
  take it.
- **The reader:** the page's style carries `mail.ZoomStyle(scale)`:
  `@layer text-size{@media screen{:root{zoom:X!important}}}`, and nothing at
  Default, so the Default document is as it always was. The rule is
  `!important` in a layer of its own, which comes before any layer the
  message has (the sanitizer renames those): a layered important
  declaration beats an unlayered one, so a message's own
  `:root{zoom:1 !important}` cannot undo it. Print keeps its size (the rule
  is for the screen). The page is built again when the scale changes.
- **The reader's page height:** `mail.ScrollingDocument` puts
  `@layer page-height{html,body{height:auto!important}}` in the page's
  style, after the text size and before any layer of the message's, so no
  important rule of the message undoes it: a message that sizes its root
  to the viewport (`html,body{height:100%}`) shows all of its content. A box
  below the root sized in `vh`, or positioned against the viewport, still
  takes the viewport's height.

## Windows

ADR-0038; plan 0010's Phase 4 builds maild's side, and Phase 5 the app,
the notifier and the installer.

- **Builds:** `make build-windows` cross-compiles `maild.exe`, a GUI
  program (`-H windowsgui`) so that no console window opens at sign-in,
  and `mailctl.exe`, a console program, into `build/windows/`.
- **Starting at sign-in:** `maild -autostart on` names the running
  executable in the per-user Run key
  (`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, value
  `Frostmail`), and `-autostart off` removes it. The installer calls it;
  the app starts maild when it is not running. maild is not a service: it
  is per user, like its secrets and its pipe.
- **One maild:** a second maild finds the user's pipe taken and exits.
- **Where things are:** the installer puts the app and its sidecars in
  `%LOCALAPPDATA%\Programs\Frostmail`; maild keeps its database, blobs,
  sealed secrets and logs in `%LOCALAPPDATA%\Frostmail\Data` and decoded
  parts in `Cache` beside it, so an install never touches them. The
  Wails client's web views keep their data in `WebView2`, in that folder
  too.
- **Logs:** `%LOCALAPPDATA%\Frostmail\Data\logs\maild.log`, rotated at
  start past 10 MB (one old file kept), and stderr too when maild has a
  console.
- **Notifications:** maild runs `frostmail-notify.exe`, from beside
  `maild.exe` or `FROSTMAIL_NOTIFIER`, once per change, with one JSON
  object on stdin:
  - `{"op":"show","tag":…,"group":…,"title":…,"body":…}`, with `"open":
    <message id>` for mail and `"reminder": <calendar.reminders id>` for a
    reminder, shows a toast, replacing one with the same tag and group;
  - `{"op":"remove","tag":…,"group":…}` removes one.

  Mail goes in group `mail`, with tag `m<message id>`, or `a<account id>`
  for a group note, which the next replaces. Reminders go in group
  `reminders` with tag `r` and a hash of the reminder's id, since a tag
  holds at most 64 characters. maild without the notifier sends no
  notifications.

  The notifier (`app/notify`, Rust with WinRT) posts toasts under the
  AppUserModelID `org.frostyard.Frostmail`, which Windows knows from the
  Start Menu shortcut and the installer's
  `HKCU\Software\Classes\AppUserModelId` key. Every activation is a
  `frostmail-toast:` URI, which the installer registers for the user as
  `frostmail-notify.exe --activate "%1"`, so a click works whether or not
  anything of Frostmail's is running:
  - a mail toast is `frostmail-toast:open?message=<id>`, and a group note
    `frostmail-toast:open`, which run `frostmail.exe --open-message <id>`
    (or `frostmail.exe`) from beside the notifier, or `FROSTMAIL_APP`;
  - a reminder (`scenario="reminder"`, on screen until acted on) opens the
    app on a click, and its Snooze and Dismiss are
    `frostmail-toast:snooze?reminder=<id>` and `…dismiss?…`, which call
    `calendar.snooze` (ten minutes, at the minute, as maild's own Snooze)
    and `calendar.dismiss` over the pipe, starting maild first if it is
    not running.

  Any program the user runs can send such a URI; each does only what the
  user could with a click, and a reminder's id is opaque. Without a
  console the notifier's errors reach only maild's log (when maild ran it).
- **The app on WebView2:** the installer's app is the Wails client
  ([The Wails client](#the-wails-client),
  [ADR-0069](../adr/0069-make-the-wails-client-the-windows-desktop-app.md)),
  a GUI program built with no cgo, whose windows are WebView2's. It
  needs the WebView2 runtime, which Windows 11 has. The NSGo client,
  Windows' app before it, is gone from the repository
  ([plan 0022](../plans/0022-the-wails-client-on-windows.md), Phase 6).
  The app dials the pipe at the identification level and starts `maild.exe`
  from beside it when no pipe is there (`internal/desktop/conn`). The
  attachment types that never open include Windows' own (`.lnk`, `.url`,
  `.hta`, `.reg` and the like; `internal/desktop/opener`).
- **The installer** ([plan 0022](../plans/0022-the-wails-client-on-windows.md),
  Phase 4) is Frostmail's own NSIS installer, per user, with no
  administrator rights. It installs 5 files: the Wails client as
  `Frostmail.exe`, `maild.exe`, `mailctl.exe`, `frostmail-notify.exe` and
  the toast's icon, `frostmail.png`. It is built by hand (`make
  windows-installer`): Brian decided on 2026-12-01 that no CI job builds,
  uploads or checks an installer until plan 0018 is built. Until
  `v0.10.0` the installer was MyGo's, with the MyGo client; then NSGo's,
  with the NSGo client, which `tools/nsgoinstaller` wrote Frostmail's
  steps into until NSGo v0.4.0 wrote no NSIS script.
  - **How it is built.** `scripts/windows-installer.sh NOTIFIER` builds
    `maild.exe`, `mailctl.exe` and the client for Windows from the
    checkout, puts them with the notifier (which cargo builds in
    `app/notify`) and the icon in `build/windows-installer/pkg`, and
    compiles `packaging/windows/frostmail.nsi` on them with makensis,
    into `frostmail-<version>-windows-x64-setup.exe`. The version is
    `FROSTMAIL_VERSION`, or 0.0.0 without one. maild and mailctl print
    the version and the commit that git gives where make runs, which
    make passes to the script: the build machine's git may not read
    the checkout. The client embeds its UI,
    so `make windows-installer` builds the UI first, and the script
    stops with no UI build, and when the package lacks one of the 5
    files or makensis wrote no installer (`internal/workflowcheck` holds
    these, and that the client is built with the production tag).
    makensis is the one on `PATH`, as in the nsl machine; on Windows
    without one the script downloads NSIS 3.13, checked against its
    SHA-256.
  - **The frame** (`packaging/windows/frostmail.nsi`): a per-user install
    in `%LOCALAPPDATA%\Programs\Frostmail`, or where the uninstall entry
    `org.frostyard.Frostmail` says the app is. It stops whatever runs
    from that folder (it asks first unless the install is silent),
    copies the 5 files, writes the uninstaller, the entry in Settings >
    Apps and the Start Menu shortcut, and offers a desktop shortcut on
    its last page. Its uninstaller deletes the files it installed, by
    name, and their folder once empty, never the folder's other files.
  - **No WebView2 runtime.** The client's windows are WebView2's, so
    the installer first looks for the runtime where Microsoft's updater
    records it (`HKLM\SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-…}`,
    `pv`, in the 32-bit view the installer reads as a 32-bit program,
    then the user's key). With none it says so and stops, with exit
    code 3. It downloads nothing (the owner's choice, plan 0022).
  - **Over an install of `v0.10.0` or before.** The uninstall entry is
    the MyGo installer's, and Windows' file names ignore case, so this
    installer installs into that folder, over `Frostmail.exe`, the
    sidecars, the shortcut and the entry. What the MyGo and NSGo
    installers left that this one does not install is deleted:
    `frostmail-nsgo.exe`, `.mygo-files`, `THIRD_PARTY_NOTICES.txt`, and
    the NSGo client's toast activator, a `CLSID` key whose program ends
    in `--nsgo-toast-activation`.
  - **Frostmail's steps** (`packaging/windows/installer.nsh`, the steps the
    MyGo installer took): the refused folder (the mail's, or a Tauri
    install's); at the start, stop what runs from a Tauri install's folder;
    after copying, register the AppUserModelID and `frostmail-toast:`,
    remove the Tauri install's own files and entries (its folder keeps
    `Data` and `Cache`, where maild looks for the mail), run `maild
    -autostart on`, and start maild; on uninstall, remove both
    registrations and the Run value, and ask whether to delete `Data`,
    `Cache` and `WebView2`, which a silent uninstall keeps.
  - **Wails' keys.** The client's notifications when maild is behind
    lodge are Wails' service's, which writes its own registration at
    every start: `HKCU\Software\Classes\AppUserModelId\Frostmail`, an
    activator under `CLSID` that names the program, and
    `HKCU\Software\Frostmail`. The uninstaller removes them when the
    activator's program is the one it installed (the owner's choice for
    row 8b: each id stays, and the uninstaller cleans both). A 32-bit
    program is shown another `CLSID` key than the 64-bit client wrote
    to, so the installer reads and removes these in the 64-bit view.
  - **A check of it** is built with `FROSTMAIL_INSTALLER_CHECK=1 make
    windows-installer`, into `build/windows-installer-check`, and installs
    beside a real install: it is `Frostmail Check`
    (`%LOCALAPPDATA%\Programs\Frostmail Check`, `Frostmail Check.exe`, the
    uninstall entry and AppUserModelID `org.frostyard.Frostmail.Check`),
    with the names of `packaging/windows/installer-check.nsh`: the scheme
    `frostmail-toast-check`, a Tauri key, a data folder
    (`%LOCALAPPDATA%\Frostmail Check`), Wails' id (`Frostmail-test`, a
    test instance's) and NSGo's activator of its own. It leaves out `maild
    -autostart on` and the Run value's removal, and starts its maild only
    when the installer's environment sets `FROSTMAIL_SOCKET` and
    `FROSTMAIL_DATA_DIR`. With `FROSTMAIL_CHECK_NO_WEBVIEW2` in its
    environment a check acts as on a computer with no runtime.
    `FROSTMAIL_INSTALLER_CHECK=delete` builds the check whose silent
    uninstall deletes the check's mail.
    - `scripts/windows-installer-check.ps1` runs a check's steps on a
      Windows desktop and prints what each left
      ([testing.md](testing.md#windows)). It refuses an installer that
      is not a check's.
    - What a check does not change: maild, mailctl and the client take
      their pipe and folders from `FROSTMAIL_SOCKET`, `FROSTMAIL_DATA_DIR`
      and `FROSTMAIL_CACHE_DIR`, and without them use the user's. The
      notifier posts under `org.frostyard.Frostmail` and `frostmail-toast:`
      whatever the build, so a check's toast shows as the real install's,
      and a click on it goes to the real install's notifier. A check's
      `frostmail-notify.exe --activate`, run by hand, looks for
      `frostmail.exe` beside it, which a check does not have:
      `FROSTMAIL_APP` names `Frostmail Check.exe` for it.
  - **The program's icon.** A Go program for Windows has no icon of its
    own. `cmd/frostmail-wails/frostmail_windows_amd64.syso` holds
    `packaging/icons/icon.ico` as compiled resources, which the Go
    linker puts in every Windows build of the client, so the taskbar,
    the Start Menu and Settings > Apps show Frostmail's icon. `make
    wails-syso` (nsl, MinGW's windres) compiles it from
    `packaging/windows/frostmail.rc`, and the file is committed, so a
    build needs no resource compiler. `internal/workflowcheck` holds
    that it has every image of `icon.ico` and is resources alone, with
    no code. It has no manifest: Wails sets the program's DPI awareness
    when it starts.

  Releases are unsigned (ADR-0038): SmartScreen asks once per release
  ("More info", "Run anyway").
  No release carries the installer yet: [plan
  0018](../plans/0018-the-windows-installer-on-each-release.md) and
  [ADR-0064](../adr/0064-attach-the-candidates-windows-installer-to-each-release.md)
  (Accepted, Brian, 2026-12-04; no phase built) attach it to each
  release. The trial builds stopped on 2026-12-01 and return with that
  plan's phases, whose checks are described in
  [testing.md](testing.md#windows).

## On a maild behind lodge

[ADR-0041](../adr/0041-maild-runs-as-a-lodge-app.md) makes the desktop app a
lodge client: one maild on lodge's host serves the phone, browsers and the
desktop. [Plan 0011](../plans/0011-m8-mail-in-lodge.md)'s Phase 6 builds it.
A local maild, as above, stays the mode for installs outside the owner's
tailnet, such as the friend's Windows install.

- **Which maild.** The app reads `$XDG_CONFIG_HOME/frostmail/app.json`
  (the Flatpak's own, `~/.var/app/org.frostyard.Frostmail/config`;
  `%APPDATA%\Frostmail\app.json` on Windows): `{"lodge":
  "https://lodge.<tailnet>.ts.net"}` reaches maild through lodge, and no
  file, or no `lodge`, means the local socket. It is the app's own, never
  maild's, since it names which maild to ask (`internal/desktop/conn`).
  lodge's address is https, or http on loopback for lodge's development
  build. Settings' Server pane shows the choice
  ([settings-ui.md](../specs/settings-ui.md#server-pane)), and changing it
  ends every window's connection, which each then reconnects.
- **The remote connection.** `internal/desktop/conn` opens
  `wss://LODGE/app/mail/api` in place of the socket and moves the same
  JSON-RPC messages, one per text frame.
  - It connects from the desktop's own tailnet node, which lodge's
    allow-list must name. lodge checks it by WhoIs, as it does a browser.
  - It sends `Origin: https://LODGE` and no fetch metadata. lodge requires
    an Origin on an upgrade, and the origin check guards browsers, which
    the app is not: identity still comes from WhoIs alone, with the
    desktop's node and login on lodge's allow-lists. lodge-http admits
    native clients this way (the lodge program's decision D7).
  - TLS is lodge's Tailscale certificate: rustls with ring and the web's
    roots on Linux, the system's TLS (SChannel) on Windows, which builds
    with no C toolchain for the target.
  - The webview's transport sends `rpc.ping` every 30 s, visible or not,
    since lodge closes a session after 90 s without a frame.
  - Each window has its own connection, as on the socket, so each is a
    lodge session. lodge keeps at most 8 per node and app, and past that
    closes the least recently active, which reconnects.
- **Parts.** The reader's images are already `data:` URLs (ADR-0014), so
  the reader frame is unchanged. A picture attachment's thumbnail
  (`mail.Thumbnail`, [specs/ui.md](../specs/ui.md), Picture attachments)
  is made in Go from the part's bytes, never in the frame: the header's
  pixel count is checked before anything is decoded, and only the small
  picture is kept. `open_part` downloads an attachment from
  `<contentOrigin>/mail/<contentPath>` into the app's cache, and opens that
  file as today. The webview still fetches nothing: only the Rust layer
  reaches the network.
  - The content origin is `contentOrigin` from `GET https://LODGE/lodge/apps`,
    the JSON lodge's shell reads, asked with the same Origin. lodge can
    rename its content node, so the app derives the name (lodge's, with
    `lodge-content` for its first label) only when that request fails.
- **What a remote maild cannot do for the desktop.** maild's session
  caller cannot read or write the desktop's files, so attaching sends the
  file's bytes (`draft.attachData`), and Save As asks where with the
  native dialog as before, then `save_content` downloads the message
  `message.source {content: true}` names (`m/…`) from the content node
  into that file, in the Rust layer as `open_part` downloads parts. In the
  Flatpak, the file chooser portal's dialog takes the dialog's place
  ([The Flatpak's own maild](#the-flatpaks-own-maild), Files).
- **Notifications.** A remote maild has no session bus, so it sends each
  connected client `message.announced` (above), and the app shows the notes
  as maild would on this machine:
  - on Linux, through Wails' notification service
    (`cmd/frostmail-wails/shell.go`); a click brings the window forward
    at the message;
  - on Windows, through `frostmail-notify.exe` beside the app, with the
    operation maild writes it (`mail` group, `m<id>` or `a<account>`
    tags), whose click runs `frostmail.exe --open-message`, which the
    single instance hands to the running app.

  A calendar reminder raises the reminder window, as with a local maild.
- **What does not change:** with no `lodge` in `app.json`, the connection,
  the parts and every window are as above, on maild's own socket or pipe.
- **Tests:** `internal/desktop/conn`'s tests (addresses, the configuration,
  downloads through the content origin `/lodge/apps` names).
- **The Flatpak** gains `--share=network` for the app, and
  `--talk-name=org.freedesktop.Notifications` for its notifications. The
  reader's CSP still forbids every fetch, so ADR-0005's third layer
  holds, though the sandbox no longer cuts the network on its own.

## One app instance

The app is single-instance (Wails', under `FROSTMAIL_INSTANCE` when it is
set; in the Flatpak a click in another sandbox reaches it): a second launch
passes its arguments to the running app, which shows and focuses its
window, and exits. The client reads `--open-message` and `--reply-message`
from them (`cmd/frostmail-wails/host.go`). `--open-message
<id>` shows the window, selects the message's inbox (or All Inboxes)
and the message, and focuses the window; with no running app it starts on
that message. `--reply-message <id>`, a notification's Reply, starts a
reply to the message in the compose dialog instead. It waits for a
connection too, but only until its `draft.create` is sent: that call makes
a draft each time, and one that ends with the connection may have made it,
so the app never sends it again. A Reply lost that way starts nothing; the
user replies from the app.

A request waits for the connection to maild. The window drops its
client while maild is away, but its `open-message` listener stays, so the
window keeps the latest request until it is connected again. A request
that fails because the connection broke is kept too; one that maild
refuses is dropped. This matters after an update: a click on a
notification of the old maild runs the new launcher, which replaces maild
and runs the app while the window reconnects (issue #149). The message
opens once the window has its new connection.

## The Wails client

`cmd/frostmail-wails` is the desktop app on Wails v3
([ADR-0066](../adr/0066-draw-the-desktop-app-in-a-wails-window.md),
accepted 2026-12-02; [plan 0020](../plans/0020-the-wails-client.md)). The
Flatpak's build holds it as the app since plan 0020's Phase 4
([ADR-0067](../adr/0067-the-flatpak-takes-the-ui-as-built-files.md)),
and `v0.13.0` is the first release whose Flatpak holds it. Lodge's mail
app is its UI ([ADR-0068](../adr/0068-serve-the-react-ui-as-lodges-mail-app.md)),
and the Windows installer's app is this client
([Windows](#windows)), which no release carries yet. This section says
how it works; the sections above describe what a desktop client does, and
hold for it unless this section says otherwise.

It has 2 halves. The UI is a React app (`frontend/`), which Vite builds
into `frontend/dist` and the Go program embeds. The shell is a Go program
on Wails, GTK 4 and WebKitGTK 6.0, which serves the UI at
`wails://localhost/`. A page reaches the shell in 2 ways only:

- **The stream `maild`** (`bridge.go`, `frontend/src/rpc/transport/wails.ts`).
  A window opens it for its connection to maild. The shell dials the maild
  that `app.json` names (`conn.DialLines`): the local socket, or lodge's
  `/app/mail/api`. The stream's first frame is the shell's greeting, which
  says whether maild is behind lodge and whether the app is in its
  Flatpak, or why no maild answered. Every later frame is one line of
  maild's, and every frame the page sends is one line for maild. The shell
  parses none of them. Each window has a stream of its own, so each has
  its own connection and its own views. The stream's end is the
  connection's; the page's session then connects again. A local socket
  that ends under a window, by maild's close or a failed read, is the
  problem record `bridge.socket_lost`.
- **The service `Shell`** (`shell.go`, `frontend/src/shell/core.ts`): the
  methods the page calls by name, which open windows, open a link or an
  attachment after `opener`'s check, save an attachment and make its
  thumbnail, show notifications, read and change
  the choice of maild and the close-to-tray choice, write the activity
  entries' lines, and ask GTK for a menu or the window menu.
  `TestShellMethods` holds the page's list and the service's together.
  Every method is any page's to call, so each checks what it is given.

### Windows

The main window, each compose window (`compose-<draft>`), each event
editor (`event-<id>`), Settings, the reminders and Activity are GTK
windows that load the same page. The shell says in the page's query which window it
is, as 1 JSON value (`windows.go`, `role`; `frontend/src/shell/role.ts`):
the draft, the event, the pane, and the key of the maild that owns it.
The first module the page loads reads it. A window starts hidden and
shows when its page has rendered, or after 1.5 s. Settings closes with
the main window; the others outlive it, and the app ends with its last
window. With the tray chosen and hosted (ADR-0060), closing the main
window hides it.

Quit, from the tray or Ctrl+Q, first asks each compose window whether
maild holds what it shows (`quit.go`). A window answers when its saves
are done, the one in flight and any edit queued behind it, and the app
quits when every window answered that its draft is saved. A window whose
save failed, or that says nothing for 30 s, keeps the app open and comes
forward with its edits and the error. Send, Send Later and Close wait for
the same answer: nothing is sent from a draft maild did not take, and
Close asks before it loses one.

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
([No route to the network](#no-route-to-the-network)):

1. maild's sanitizer, unchanged.
2. The frame: `MessageFrame` shows the message in a `srcdoc` frame whose
   sandbox allows no script. The frame inherits the app's content
   security policy, which the shell sends with every page (`assets.go`,
   `appCSP`): scripts, styles and fonts from the app alone, images from
   the app and `data:` URLs, and no other source for anything.
3. The web view's navigation policy (`native_linux.go`, and
   `native_windows.go` on WebView2, below; `allowNavigation`): only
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
user chose, from maild's parts cache or, behind lodge, from lodge's
content route. The page never names a destination, so no page can write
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
and an HTML message's frame carries the rule `mail.ZoomStyle` writes
(`frontend/src/lib/textSize.ts`, `zoomStyle`), in a layer of its own
before the message's. Settings, General shows the Text size row in the
desktop app only.

The main window opens as it was left: its size, and maximized if it was
(`windowstate.go`). The shell reads the size GTK would open the window at
again (`gtk_window_get_default_size`, which follows the user's resizing
and stays the size before a maximize), writes it to `window.json` beside
`app.json` once the window rests and when it closes, and opens the next
main window at it. A kept size under the window's least is not used. The
window's place on the screen is not kept: a Wayland compositor tells no
window where it is.

A launch can ask the main window for a message: `--open-message <id>`
shows it, and `--reply-message <id>`, which the Reply of maild's own
notification runs, shows it and starts a reply. The first launch's
request waits for the main window, which takes it once
(`Shell.StartupMessage`); a later launch's reaches the running app
through the single instance and arrives as the `open-message` event
(`host.go`, `openLaunch`; `frontend/src/app/openMessage.ts`).

### No route to the network

A web view of the app has no route to the network
([ADR-0071](../adr/0071-give-every-web-view-a-proxy-that-sends-nothing-on.md)).
Nothing a web view shows needs one: the app's pages come from the app,
mail parts from the shell's parts cache, and maild is reached by the
shell.

**Why the 3 layers are not enough.** A web view opens a connection in
places where no policy of the page's and no handler of the shell's is
asked first. A press on a link connects to the link's host while the
navigation policy refuses the navigation and hands the link to the
opener; on WebView2 the button's going down is enough. A hint of the
page's (`<link rel="preconnect">`, and `prerender` on WebView2) connects
with no press, under the app's content security policy. The connection
carries no request, and tells its host the machine's address, the time,
and for `https` the host's name. ADR-0071 holds the runs.

**The sink** (`sink.go`). When the app is made (`newApp`), the shell
listens at a loopback port the system picks. The listener closes each
connection and sends nothing on. The app does not start when the port
does not open. A developer's run (`FROSTMAIL_DEV_URL`) has no sink,
since its pages come from a server on that machine.

**How a web view is given it.** Every address goes to the sink, loopback
addresses too:

- On Linux `fm_prepare` sets it on the web view's network session
  (`webkit_network_session_set_proxy_settings`: a custom proxy, with no
  host left out), when the shell prepares the window, before its first
  page commits. Wails gives every window WebKit's default network
  session, so the first window's preparing sets it for all.
- On Windows `webViewOptions` adds 2 browser arguments to Wails' options
  (`sinkArguments`): `--proxy-server` with the sink's address, and
  `--proxy-bypass-list=<-loopback>`, which takes away Chromium's rule
  that loopback addresses go past a proxy. Wails passes them to the
  environment every window's web view is made in, the one it makes after
  a failure too.

WebView2's runtime asks for a name of its own through the same proxy
(`config.edge.skype.com`, once for each browser process in the runs), and
that ends at the sink as well.

**What the tests observe** (`live_test.go`,
`TestAWebViewHasNoRouteOut`; [design/testing.md](testing.md#the-observer-at-the-sink)).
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

No run shows a name's lookup with no connection, anything that is not
TCP, the app in its Flatpak, or a machine whose administrator sets the
engine's proxy (ADR-0071).

### The page policy on WebView2

On Windows the shell is the same program on WebView2, built without cgo,
and serves the UI at `http://wails.localhost/`
([ADR-0069](../adr/0069-make-the-wails-client-the-windows-desktop-app.md);
[plan 0022](../plans/0022-the-wails-client-on-windows.md), whose Phase 1
record holds the runs this section rests on). Layers 1 and 2 above are
the page's and hold as they are. Layer 3 is set by
`native_windows.go`, which exports nothing, and so are the browser
arguments that give a web view the sink (above).

**How the shell reaches the web view**
([ADR-0070](../adr/0070-read-the-web-view-out-of-wails-window-on-windows.md)).
Wails v3.0.0 gives an app no place to refuse a navigation or a new
window on WebView2, and a window gives its window handle alone. So
`webViewOf` reads the window's `ICoreWebView2` out of Wails'
`WebviewWindow` by reflection, through 3 fields Wails does not export
(`impl`, `chromium`, `webview`), and writes nothing. WebView2's methods
are then called by their place in the interface (`comCall`), and its
events arrive at 1 handler shape made in Go (`comHandler`). The ways not
taken: an API of Wails' own, which does not exist; a patched copy of
Wails behind a `replace`, which the suite kit could not carry; and a
navigation handler alone, which lets a request out (below).

**What is on each web view** (`attachPolicy`), 5 registrations:

| WebView2's event | What the shell does |
|---|---|
| navigation starting, and frame navigation starting | cancels a navigation that `allowNavigation` refuses: the window and its frames stay on the app |
| new window requested | marks it handled, so no window is made; on the user's own press, and after `opener`'s check, the target opens in the system's handler |
| web resource requested, with a filter for every address | answers a request that `allowRequest` refuses with a 403 made in the app, so it is never sent |
| process failed | when the browser process has exited, puts the policy on the web view Wails makes next (`onFailed`) |

**Why every request is answered.** Cancelling a navigation keeps its
page out of the window, and WebView2 sends its request all the same: the
tests' server was asked for the page 9 ms after the handler had refused
(WebView2 158.0.4370.45). So the refusal of the request is the shell's
too. `allowRequest` lets through the app's own origin, the empty pages a
frame starts as, and `data:` and `blob:` addresses, which never leave
the program; what the app's content security policy refuses is refused
here a second time. No run has shown whether a WebSocket reaches this
handler; the content security policy refuses one.

**When the policy is put on** (`watchWindow`). Wails makes a window's
web view when the window runs, which for a window opened before the app
runs is at the app's start. The shell asks every 20 ms from the app's
start until the window has a web view, for 10 s, and puts the policy on
it then; in the 1 run that traced it, the handler was asked about the
first page's own navigation. It asks again after each navigation of the window, and after a web
view's failure. Wails makes a window a new web view when the browser
process of the old one has exited; between that web view's making and
the policy, Wails loads the app's own address in it, and nothing else.

**What each property's test observes** (plan 0022, Phase 1; the tests
are `live_test.go` and `live_windows_test.go`, in a real WebView2
window, `scripts/wails-live.ps1`):

1. *Each navigation is seen and refused before a request leaves:*
   `TestZTheWindowLoadsOnlyTheApp` has the page ask its window for a
   canary server's page, and observes the canary's requests (none) and
   the window's address (the app's). With the request handler off, the
   canary is asked for `/top`; with the navigation handler off, the
   window's address is the error page's.
2. *Each request for a new window is seen and refused:*
   `TestALinkOpensOutsideOnThePress` presses 5 links in the reader's
   frame through WebView2's own input (the DevTools protocol's
   `Input.dispatchMouseEvent`), and observes what the handlers received
   for each (the shell's debug lines, [design/testing.md](testing.md#the-observer-at-the-sink)),
   what the opener was given (the `https` link alone), the canary's
   requests (none), the number of Wails' windows (unchanged) and the
   window's address. An `ftp:` link and one of a scheme nobody has
   reach the handler as written, and the opener refuses them. A `file:`
   link reaches no handler: WebView2 refuses it by itself, as WebKitGTK
   does. The frame's own link reaches the frame's navigation handler,
   which refuses it; on WebKitGTK the content security policy refuses
   it first and no handler hears of it. With the handler off, the opener
   is given nothing.
   `TestALinkOfARegisteredSchemeStartsNothing` presses links of a scheme
   that Windows has a program for: one the test registers for the user,
   whose program writes the address it is started with to a file, and
   `ms-settings:` and `tel:`. It observes what the handlers received (a
   link that asks for a window as written, refused by the opener; a link
   of the frame's own as written, refused by the navigation handler),
   and the program's file, which holds the test's 2 controls alone:
   Windows starting the program when it is asked to, before the presses
   and after them. With either handler off, no handler receives its
   link.
3. *It is on the web view Wails makes after a failure:*
   `TestTheNextWebViewRefusesToo` ends the web view's browser process,
   which is the test's own, waits for a web view in another browser
   process, and runs the 2 tests above on it. With later web views left
   without the policy, the canary is asked for `/top`.
4. *A Wails that breaks the read fails a test:* `TestTheWebViewIsFound`
   observes that the main window's web view is found and that the policy
   is on that one, and that a field Wails does not have gives an error
   that names it. With the read given a wrong name, the test fails on
   the missing web view, and the app logs the error at each window.

The hostile corpus runs in the frame as on Linux
(`TestHostileMailInTheFrame`), and so does the sink's test
(`TestAWebViewHasNoRouteOut`, above). In these tests a request "the
canary got" is one that reached the canary or was asked of the sink for
it: with the sink in place, a request the policy let out arrives at the
sink. The count of windows is Wails' own: a
window WebView2 made by itself would not be in it, and the opener's log
and the canary are what would show one.

A window whose web view the read does not find has no navigation
policy, and the app logs it and runs on, as the Linux client does when
it finds no web view. The tests above are the guard, so a bump of Wails
runs them in a WebView2 window before it merges (ADR-0070).

The shell's menu at a point is not built on Windows: it answers an
error, and the page draws its own (plan 0022, row 3a: Brian chose to
keep the page's menus, 2026-12-04). What Windows' desktop gives the client is
[below](#on-windows-desktop), and the installer is in
[Windows](#windows).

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
gives for the accounts and mailboxes. A maild older than the activity
domain shows a line that says so.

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
  a panel hosts the tray icon. A
  local maild notifies by itself; the app notifies for a maild behind
  lodge.

### On Windows' desktop

What Windows' desktop gives the Wails client beside the page's policy is
in `desktop_windows.go`, which exports nothing
([plan 0022](../plans/0022-the-wails-client-on-windows.md), Phase 3);
`desktop_other.go` is its stand-in elsewhere.

- **The app's end.** Wails ends an app with its last window unless told
  not to. The shell tells it not to on Windows as on Linux
  (`DisableQuitOnLastWindowClosed`), so the app's own rule decides
  (`host.closed`).
- **WebView2's data** is under `%LOCALAPPDATA%\Frostmail\WebView2`,
  beside maild's data. Wails' default is `%APPDATA%\<the program
  file's name>`, in the roaming folder.
- **A test's instance has another name.** Wails' notification service
  writes the app's name to the user's registry at every start
  (`HKCU\Software\Classes\AppUserModelId\<name>`, with an activator
  under `CLSID` that names the running program). With
  `FROSTMAIL_INSTANCE` set, which the live tests and a fixture set, the
  name is `Frostmail-test` and WebView2's data is under
  `Frostmail.<instance>`, so a test's run never re-points the app's own
  registration.
- **The accent** is Windows' (`HKCU\Software\Microsoft\Windows\DWM`,
  `AccentColor`, read by Wails' `w32`), given to the page as the portal's
  is on Linux (`Shell.Chrome`).
- **The count on the taskbar.** The All Inboxes count lies over the main
  window's taskbar button (`ITaskbarList3`, `SetOverlayIcon`). The icon
  is a picture the shell draws (`badge.go`): a red disc with the count
  in white, "99+" above 99, at the size of Windows' small icon. No count
  takes it off. It is set when the count changes and each time the main
  window shows, since a new taskbar button has none. Wails' own badge
  service goes to the window that has the focus, and to none while the
  app is behind another.
- **A window's first size** is no larger than the main screen's work
  area (`fitScreen`): Wails centers a window, so one taller than the
  work area would start with its title bar above the screen.
- **The main window's least width** is 840 (`mainLeastWidth`), 40 over
  the least elsewhere: Windows' caption buttons are wider than the
  desktop's on Linux, and at 800 the toolbar's search field would have
  no width left ([specs/ui.md](../specs/ui.md), Toolbar).
- **Every window draws Windows' buttons.** The page draws the title bar
  in every window, so the compose window has the 3 caption buttons and a
  window with Close alone the caption's Close
  (`frontend/src/shell/WindowButtons.tsx`).
- **AltGr is not Ctrl+Alt.** Windows sends a press with AltGr as
  Ctrl+Alt. The page's keymap reads the event's `AltGraph` state, so a
  character written with AltGr runs no Ctrl+Alt command
  (`frontend/src/lib/keymap.ts`).
- **The system menu on the title bar.** The page draws the title bar, so
  a right click there reaches the page, which asks the shell
  (`Shell.ShowWindowMenu`). The shell shows the window's own system menu
  at the pointer (`GetSystemMenu`, `TrackPopupMenu`) and sends the
  window the command chosen (`WM_SYSCOMMAND`), as Windows does for a
  title bar it draws. Windows sets the menu's items by the window's
  state only when it opens the menu itself, so the shell grays what a
  maximized window cannot take (Move, Size, Maximize) and Restore on one
  that is not (`windowMenu`, `desktop_windows.go`).
- **A text field's menu.** A web view shows its own menu in a text
  field. WebView2 fills it as a browser's: in the search field it had 3
  spelling suggestions, "Import passwords", Cut, Copy, Paste, "Paste as
  plain text" and "More tools". The shell hears of the menu before it
  shows (`ContextMenuRequested`, on `ICoreWebView2_11`) and takes out
  every item that is not editing or spelling, by the name WebView2 gives
  each kind of command (`menuKept`, `chrome.go`): a command WebView2
  adds later has a name the list does not hold, and is left out. A
  separator stays only between 2 kept items, and a menu with nothing
  left is not shown. The handler is no part of the page's policy: a
  runtime too old to tell of its menus keeps them, and the window keeps
  its policy (`onContextMenu`, `native_windows.go`).
- **Print by Windows' dialog.** The page's own way, `window.print`,
  shows WebView2's print dialog, which prints a browser's header and
  footer on every sheet: the date, the page's title, the app's address
  (`wails.localhost`) and a page number. No style sheet takes them off
  without taking the sheet's top and bottom margins too. So the page
  asks the shell (`Shell.Print`), which asks the web view for Windows'
  print dialog (`ShowPrintUI` with the system kind, on
  `ICoreWebView2_16`): it prints the page with its margins and nothing
  of a browser's. That dialog is Windows' own and has no preview of the
  page, and its title names "Microsoft Edge WebView2". Where the shell
  shows no dialog (Linux, whose engine shows GTK's) or fails, the page
  prints its own way (`frontend/src/shell/print.ts`).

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
- `make wails-build-windows` vets the shell for Windows and builds
  `build/windows/frostmail.exe`, a GUI program, with `CGO_ENABLED=0`.
  CI's job "Windows app (native window)" builds the same program,
  starts it beside the maild it built and reads its window's title.
- `make windows-installer NOTIFIER=FILE` builds the Windows installer,
  and `make wails-syso` compiles the program's icon again after a change
  of `packaging/icons/icon.ico` ([Windows](#windows)).
- `scripts\wails-live.ps1`, on a Windows desktop, runs the shell's tests
  with the live ones in a real WebView2 window, in folders of its own
  under `build\wails-live`. With `-Exe` it runs a test program built on
  another machine (`GOOS=windows CGO_ENABLED=0 go test -c -tags
  integration,production`), with `-Skip` it leaves a part of the policy
  off, to see that part's test fail, and with `-Tags integration` it
  builds without the production tag (below). CI's job "Windows app (native window)"
  builds the UI and runs it on its runner (plan 0022, Phase 1).
- `make ci` runs all of these but the Windows desktop's, which CI's
  Windows job runs.
- `make wails-shot` takes pictures of the client on made-up mail, and
  `make readme-pictures` the README's
  ([testing](testing.md#readme-screenshots)).

**The production tag.** Every program a person runs is built with
`-tags production`, which is Wails' own tag: `scripts/build-wails-native.sh`
(the Flatpak's build), `make wails-build` and `make wails-build-windows`.
Without it Wails runs in its debug mode, where:

- every web view has the engine's developer tools (WebKit's
  `enable-developer-extras`, WebView2's `AreDevToolsEnabled`), so the
  engine's own menus have "Inspect Element" or "Inspect";
- Wails tells the page that it is a debug build, and its runtime then
  lets the engine's own menu show on every element, where a production
  build shows it in a text field and on selected text alone;
- the app's pages come from the server that the environment's
  `FRONTEND_DEVSERVER_URL` names, when it is set, fetched by the Go
  program, which the web views' sink does not stand before.

The live tests are built with the tag too (`scripts/wails-live.sh`,
`scripts\wails-live.ps1`), so they run what a person runs, and
`TestNoDeveloperTools` reads the engine's setting from the main window's
web view and Wails' mode from the page. `WAILS_LIVE_TAGS=integration`
(Linux) and `-Tags integration` (Windows) build without the tag: the run
in which that test fails. `internal/workflowcheck` holds the tag on the
build commands and in the live scripts' defaults
(`TestTheWailsClientIsBuiltForProduction`). `go run` and `go test`, and
`make wails-test`, build without the tag.

`FROSTMAIL_DEVTOOLS=1` enables the engine's inspector (Ctrl+Shift+I) in a
build without the production tag. In a production build Wails' calls
for the developer tools are empty, so it does nothing. `FROSTMAIL_WEBKIT_SAFE=1` selects WebKitGTK's CPU paths.
