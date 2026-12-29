# 0075 — Use only the local mail daemon

- **Status:** Accepted; superseded in part by
  [0085](0085-leave-a-retired-server-from-the-window.md) for how the user leaves the old server selection
- **Date:** 2026-12-24

## Context

The Linux desktop already ships with a local daemon. Remote deployment is
no longer needed. A previously saved server address does not imply that
this computer holds the same mail or has the same scheduled actions.

## Decision

The desktop connects only to a local Unix socket. A nonempty server setting
in `app.json` blocks the connection with instructions for opting into local
use. Frostmail does not rewrite the file or move, fetch, or import any mail
from the old server. Keep the server package working until its downstream
image has removed the dependency; then remove the server build and release
jobs. Keep the Flatpak candidate and promotion gates.

## Consequences

A user with a legacy setting must make an explicit choice rather than see
an unrelated or new mailbox. Mail accounts and local settings stay where
they are. The attachment, reader, and WebKit network policies stay in force.

## Alternatives considered

- Ignore the setting: that can present a different mailbox without warning.

## References

- Shapes: [desktop](../design/desktop.md), [settings](../specs/settings-ui.md),
  [first run](../specs/ui.md#first-run-m6).
- Builds on: [ADR-0074](0074-own-the-local-mail-runtime.md).
