# Design: overview

## Purpose

Frostmail is a Linux mail client with the feature set and feel of Apple
Mail.app and no GNOME or KDE look. This document is the entry point to the
architecture; the reasons are in the [ADRs](../README.md#decisions-adrs).

## Architecture

```
 Desktop app (Wails, React UI)    mailctl (Go CLI)
 Client (api)                     Client (api)
     │                                 │
 internal/desktop/conn ────────┐       │
 reader frame (MessageFrame)   │       │
     ▲ files                   ▼       ▼
     │               $XDG_RUNTIME_DIR/frostmail/maild.sock
     │                 JSON-RPC 2.0, one message per line
     │                               │
     │   maild ─ rpcserver ─ api.Router ─ engine ─ store (SQLite, WAL)
     │             │ api.Conn           │  │       ├─ changes log ─▶ events.Broker
     │             └── view.delta ◀─ view.Manager ◀─┘ (OnCommit)
     └── parts cache                    └─ mailsync ─ imapx ─ go-imap fork ─ IMAP
                                           │  └─ blob store (raw messages)
                                           └─ smtpx (M3) ─ SMTP
```

- **maild** (`cmd/maild`) wires the store, the broker, the engine and the
  socket server, and stops cleanly on SIGINT or SIGTERM. Frostmail targets
  Linux ([ADR-0072](../adr/0072-build-the-desktop-app-only-for-linux.md)).
  The local integration uses a Unix socket (`rpcserver`, `api.Dial`), XDG
  paths (`config`), the configured secret store (`secrets.Open`), D-Bus
  notifications (`notify`), and the system zone (`calendar.LocalZone`).
- **api** is the contract ([ADR-0007](../adr/0007-rpc-contract.md)): generated
  types, services, router and client over the JSON-RPC
  runtime in `internal/jsonrpc` ([ADR-0074](../adr/0074-own-the-local-mail-runtime.md)).
- **rpcserver** serves `rpc.hello` and events on
  the local runtime, which frames messages, rejects calls before
  `rpc.hello`, runs requests concurrently (up to 32 per connection), answers
  `internal` to a panic or an oversized reply, and delivers events after the
  `events.subscribe` reply. The local runtime's `jsonrpc.Listen` checks the peer UID on the private Unix socket.
- **engine** implements the domains over the store and validates input.
- **store** is SQLite with a single writer; durable events are written in
  the same transaction as the change ([storage.md](storage.md)).
- **events.Broker** fans committed events out, replays the log for resuming
  subscribers, and drops subscribers more than 1024 events behind (they
  reconnect and resume).
- **mailsync** runs one actor per account: the reconcile pass, an IDLE
  connection on INBOX, STATUS polling, body fetches into the blob store, and
  replay of offline actions ([sync.md](sync.md)). The engine reaches it
  through the `engine.Syncer` interface.
- **view.Manager** keeps each open view's ordered ID snapshot, recomputes it
  (debounced 50 ms) after commits that touch its account, and sends the owning
  connection a `view.delta` computed by `view.Diff`. A view filtered by
  unread keeps rows that are read while it is open (`ViewFilter.Keep`), so
  a message read in an Unread list stays until the view is reopened.
  Request handlers reach their connection through `api.ConnFrom(ctx)`.
- **The app** keeps mailbox state and sync in maild: `internal/desktop/conn` and
  `api.Client` carry the calls, and the reader uses the parts cache rather
  than passing attachment files through JSON. The shell reads attached
  messages locally with the same renderer but without a remote fetcher
  ([ADR-0090](../adr/0090-read-attached-mail-in-the-desktop-reader.md)).
  The UI lists messages only through views and shows sanitized mail in a
  frame sandboxed without scripts (`MessageFrame.tsx`) under the app's CSP (`assets.go`)
  ([desktop design](desktop.md#the-wails-client), [design/rendering.md](rendering.md)).

## Key patterns

- **Contract first.** Change `schema/rpc/*.yaml`, run `make gen`, implement
  the new interface method, and the Go and TS clients follow.
- **Write, emit, commit.** Every write is a `store.Tx`; a durable event is
  emitted in the same transaction and delivered after commit, in order.
- **Optimistic local state:** `message.setFlags`, `move` and `delete` change
  the store and queue a `pending_ops` row in one transaction; the account's
  actor replays them before its next pass ([sync.md](sync.md)).
- **Views, not pages** (M2): the UI opens a view and asks for row ranges;
  maild keeps the ordered ID snapshot and sends deltas, so the virtualized
  list never pages through SQL.
- **One IMAP door.** Only `internal/imapx` imports go-imap.
- **Problems go to the journal** ([ADR-0049](../adr/0049-record-problems-in-the-local-journal.md)):
  maild, mailctl and the shell record panics and a few coded errors with
  frostyard/std, under `org.frostyard.Frostmail`. maild's recorder comes from
  `internal/problemrec` and reaches mailsync (`Config.Problems`) and the
  renderer (`Renderer.Problems`); the app's is in `cmd/frostmail-wails`. A code
  names the failure; the error text stays in the record's local `MESSAGE`.

## Configuration

| Variable | Default | Used by |
| --- | --- | --- |
| `FROSTMAIL_DATA_DIR` | `$XDG_DATA_HOME/frostmail` (`~/.local/share/frostmail`) | maild: `frostmail.db`, `blobs/` |
| `FROSTMAIL_CACHE_DIR` | `$XDG_CACHE_HOME/frostmail` | maild writes `parts/`; the app serves it as `mailpart://` |
| `FROSTMAIL_SOCKET` | `$XDG_RUNTIME_DIR/frostmail/maild.sock` | maild, mailctl, the app |
| `FROSTMAIL_SECRETS=file` | unset | maild: keep secrets in a plain file, not the Secret Service (development, CI), with a warning |
| `FROSTMAIL_SECRETS=sealed` | unset | maild on a server: seal the secrets in `secrets.sealed` with the key of the systemd credential `frostmail-secrets-key`, never a fallback (Linux only; [ADR-0044](../adr/0044-seal-the-servers-secrets-with-a-systemd-credential.md)) |
| `FROSTMAIL_INSTANCE=dev` | unset | the desktop app: a single-instance identity of its own, so a development run (`scripts/dev-app.sh`) never hands its arguments to the installed app |
| `FROSTMAIL_APP` | `frostmail` on `PATH` | maild: the app a notification's Open or Reply runs; `off` omits those actions and the `desktop-entry` hint |
| `FROSTMAIL_NOTIFICATION_APP_ID` | `org.frostyard.Frostmail` | maild: `org.frostyard.FrostmailDev` selects Frostmail Dev’s notification name and icon, and its `desktop-entry` hint when a launcher is configured; other values use the release identity |
| `FROSTMAIL_WEBKIT_SAFE=1` | unset | the app: WebKitGTK CPU-rendering workarounds |
| `FROSTMAIL_OPEN_LOG` | unset | the app: append what it would open to this file instead (the live window tests) |
| `FROSTMAIL_INSECURE_TLS=1` | unset | maild: accept any IMAP certificate (test servers only) |
| `FROSTMAIL_IT_HOST` | set by `make engine-it` | integration tests |
| `FROSTMAIL_EXECUTOR_MODEL` | `EXECUTOR_MODEL` in the Makefile | `taskrun` |

`internal/config` resolves the paths for maild, mailctl and the app. The
socket directory must be private (0700, owned by the user); the socket is
0600
([rpc-protocol.md](../specs/rpc-protocol.md#transport)).

The [Frostmail Dev bundle](desktop.md#installing-frostmail-dev) uses its own
Flatpak state and a separate host maild with development paths.

## Status

M0 (foundations) is done; see
[plans/0001](../plans/0001-m0-foundations.md). The roadmap is
[plans/0002](../plans/0002-roadmap.md).
