<!-- readme-kind: app -->
<img src="packaging/icons/icon.svg" alt="Frostmail icon" width="112" align="right">

# Frostmail

[![CI](https://github.com/frostyard/frostmail/actions/workflows/ci.yml/badge.svg)](https://github.com/frostyard/frostmail/actions/workflows/ci.yml)

**A mail client that works like Apple Mail.app.**

Frostmail is a desktop mail client for Linux and Windows, for people who
want Mail.app's way of working without a GNOME or KDE look. It keeps your
mail, contacts, calendars and tasks in a daemon on your machine, which can
also serve a phone or a browser on your tailnet through
[lodge](https://github.com/frostyard/lodge).

**Status:** pre-release. The [roadmap](docs/plans/0002-roadmap.md) says what works and what comes next.

**Documentation:** [frostyard.org/docs/apps/frostmail](https://frostyard.org/docs/apps/frostmail/)

## What it does

- **Mail.** It syncs, reads, searches and sends generic IMAP, Gmail,
  iCloud and Outlook.com accounts, and it is the owner's daily mail client.
  [M4](docs/plans/0006-m4-daily-driver.md)
- **Contacts, calendars and tasks** over CardDAV, CalDAV, Google Tasks and
  Microsoft Graph: invitations answered from the reader, events and
  contacts edited in place, and a To-Do bar beside the inbox.
  [M4.5](docs/plans/0007-m4.5-people-calendar-tasks.md),
  [M5.5](docs/plans/0009-m5.5-edit-events-and-contacts.md)
- **Mail.app's tools:** rules, smart mailboxes, VIPs, Send Later and Remind
  Me. [M5](docs/plans/0008-m5-mail-app-parity.md)
- **maild** is a per-user Go daemon that owns sync, a SQLite cache with
  full-text search, and a JSON-RPC socket. [Overview](docs/design/overview.md)
- **The app** is the Wails client: a React UI in the system's web view,
  with a Go shell on Wails v3, on Linux
  ([ADR-0066](docs/adr/0066-draw-the-desktop-app-in-a-wails-window.md))
  and Windows
  ([ADR-0069](docs/adr/0069-make-the-wails-client-the-windows-desktop-app.md)).
  The Linux Flatpak starts it since `v0.13.0`, which also holds the NSGo
  client, the app before it, behind `FROSTMAIL_UI=nsgo`. That client is
  gone from the repository, and a Flatpak built from `main` holds the
  Wails client alone.
  The earlier client, on MyGo and frostui, shipped up to `v0.10.0`.
  [Desktop design](docs/design/desktop.md)
- **mailctl** is a command-line client of the same socket.
- **Mail in lodge:** lodge serves the same client's web build, which the
  `.deb` installs. [The app in Lodge](docs/design/app.md),
  [M8](docs/plans/0011-m8-mail-in-lodge.md)

![The main window in the dark theme: unified inboxes for two accounts,
flags, threads and an HTML itinerary in the reader](docs/images/main.png)

| | |
| --- | --- |
| ![The light theme, reading a message with an attachment](docs/images/main-light.png) | ![Several messages chosen, for the toolbar to act on](docs/images/selected.png) |
| ![Writing a message, in a window of its own](docs/images/compose.png) | ![Settings, in a window of its own](docs/images/settings.png) |
| ![People](docs/images/people.png) | ![The Calendar's week, laid out by time](docs/images/calendar.png) |
| ![Tasks](docs/images/tasks.png) | ![Mail with the To-Do Bar](docs/images/todo-bar.png) |
| ![An invitation in the reader](docs/images/invitation.png) | ![The Calendar's month](docs/images/calendar-month.png) |

<sub>The screenshots show the desktop app on Linux, in the light theme
and once in the dark one, on made-up mail (`tools/uifixture/showcase`).
`make readme-pictures` takes them
([testing](docs/design/testing.md#readme-screenshots)).</sub>

## Install

Frostmail is on the [Frostyard Flatpak remote](https://github.com/frostyard/flatpak-index),
with its own maild and mailctl inside; it needs no lodge. Add the remote and
Flathub (for the runtime) once, for your user, then install Frostmail and
update it with `flatpak update`:

```sh
flatpak remote-add --user --if-not-exists frostyard https://frostyard.github.io/flatpak-index/frostyard.flatpakrepo
flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
flatpak install --user frostyard org.frostyard.Frostmail
```

Other ways: each [release](https://github.com/frostyard/frostmail/releases)
has `frostyard-maild`'s .deb for lodge's host, and the
[guide](https://frostyard.org/docs/apps/frostmail/) covers the build from
source and Windows.

## Remove

```sh
flatpak uninstall --user org.frostyard.Frostmail
```

Your mail cache, settings and accounts stay in
`~/.var/app/org.frostyard.Frostmail/` unless you add `--delete-data`. The
accounts' passwords and tokens stay in the Secret Service, under the
application `org.frostyard.Frostmail`.

## Problem records

maild, mailctl and the app write their panics and a few coded errors (a
database that does not migrate, secrets that do not unseal, a sync that cannot
store what the server says, a message that cannot be parsed, the app losing
maild) to the local systemd journal. They send nothing and open no network
connection for it. On snosi images, chairlift can show these records, and it
sends nothing without the user's consent. Only release builds record; see
[ADR-0049](docs/adr/0049-record-problems-in-the-local-journal.md).

## Develop

Requirements: Go 1.27 and `mise install` (golangci-lint) on the host;
[nsl](https://github.com/frostyard/nsl) for the app toolchain; incus for the
test mail server.

```sh
nsl create frostmail --distro debian:13
nsl run -m frostmail --root bash dev/nsl/provision.sh "$(id -un)"
dev/incus/mailtest.sh up
make check          # host: generated files, vet, lint, unit tests
make engine-it      # integration tests against the test mail server
make wails-ui-check # nsl: lint, typecheck and UI tests
make app-run        # nsl: maild plus the built app
```

`make help` lists every target. Architecture starts at
[docs/design/overview.md](docs/design/overview.md).

### Try the Wails client

The Wails client ([ADR-0066](docs/adr/0066-draw-the-desktop-app-in-a-wails-window.md), [plan 0020](docs/plans/0020-the-wails-client.md)) is the desktop app: a React UI in the system's web view (WebKitGTK on Linux, WebView2 on Windows), with a Go shell on Wails v3, in `cmd/frostmail-wails`. The Flatpak holds it as its app since `v0.13.0`, which also holds the NSGo client behind `FROSTMAIL_UI=nsgo`; a Flatpak built from `main` holds this client alone (plan 0020, After the phases). Lodge's mail app is this UI too, built in its Lodge mode ([ADR-0068](docs/adr/0068-serve-the-react-ui-as-lodges-mail-app.md), [plan 0021](docs/plans/0021-the-react-ui-in-lodge.md); built and not released): `make web-build`, then `make deb`, builds `frostyard-maild`'s `.deb` with it, and `make lodge-ui-app` stages it as `build/lodge-ui/apps/mail`, the Mail app directory of a test Lodge, where it uses the signed-in Lodge session. On Windows it is the installer's app ([plan 0022](docs/plans/0022-the-wails-client-on-windows.md)): `make windows-installer` builds the installer by hand, and no CI job builds or uploads it until plan 0018. On Linux it needs GTK 4 and WebKitGTK 6.0 with their headers, which the nsl machine has: `make wails-build` builds `build/frostmail-wails`; start maild, then run it. `make wails-shot` runs it on made-up mail under Xvfb and takes pictures into `build/wails-shots`. [The Wails client](docs/design/desktop.md#the-wails-client) says how it works.

The authenticated Firefox test of Lodge's mail app (`dev/lodge/ui-smoke.py`) is described in [the app in Lodge](docs/design/app.md#dev-and-test).

## Where to go next

- [docs/design/vision.md](docs/design/vision.md): who Frostmail is for and
  the experience it should deliver.
- [AGENTS.md](AGENTS.md): the rules for agents and contributors.
- [docs/README.md](docs/README.md): the decisions, designs, specs and plans.
- [SECURITY.md](SECURITY.md): report a vulnerability privately.
- [LICENSE](LICENSE): MIT. `third_party/go-imap` is MIT, from
  emersion/go-imap, with the patches in its `FROSTMAIL-PATCHES.md`.
