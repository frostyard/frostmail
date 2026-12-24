# 0074 — Own the local mail runtime

- **Status:** Accepted
- **Date:** 2026-12-24

## Context

The local daemon and desktop use line-delimited JSON-RPC over a private
Unix socket. The one-click unsubscribe client guards its outbound dials
against non-public addresses. These do not need a separate service.

## Decision

Keep the existing JSON-RPC runtime, Unix peer checks and network guard
inside Frostmail, under `internal/`, with their upstream MIT notices and
tests. Do not change the protocol, socket permissions, or address policy.

## Consequences

Frostmail owns fixes and tests for these boundaries. This move does not
change how existing clients speak to maild.

## Alternatives considered

- Keep the shared dependency: its service integration is not needed by
  a standalone desktop app.

## References

- Shapes: [overview](../design/overview.md), [send](../design/send.md),
  [RPC protocol](../specs/rpc-protocol.md).
