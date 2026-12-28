# 0076 — Remove the server build

- **Status:** Accepted; superseded in part by
  [0085](0085-leave-a-retired-server-from-the-window.md) for how the user leaves the old server selection
- **Date:** 2026-12-24

## Context

The supported app is the local Linux desktop. There is no remaining user
of the server build. Its package must stay available until the downstream
image stops depending on it.

## Decision

After that dependency is gone, remove the server listener, browser app,
remote attachment routes, agent endpoint and server package. Keep the
local Unix RPC, reader restrictions, and Flatpak release process. An old
server selection blocks desktop startup before it opens any mailbox. The
window tells the user how to opt into local mail without changing their
configuration. A daemon started by the Flatpak checks the same setting.

A release tag must still identify the candidate's commit. The release
workflow publishes the release notes; the Flatpak candidate is built and attested at its
candidate tag and promotion copies the verified digest without rebuilding.

## Consequences

Local mail, calendar, contacts and tasks continue to use the same local
store. This does not move old mail or settings. There is no new server
package and no network listener for the app.

## Alternatives considered

- Keep a second package and deployment: it no longer has a supported use.
- Ignore the legacy setting: that can open a different mailbox silently.

## References

- [ADR-0075](0075-use-only-the-local-mail-daemon.md)
- [Desktop](../design/desktop.md), [RPC](../specs/rpc-protocol.md)
