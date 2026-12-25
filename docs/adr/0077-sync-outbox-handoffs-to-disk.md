# 0077 — Sync outbox handoffs to disk

- **Status:** Proposed
- **Date:** 2026-12-25

## Context

An SMTP server can accept a message while maild's WAL commits are still
only in the OS cache. In a recovery model that drops unsynced WAL frames,
maild lost both the sending claim and the acceptance commit and sent a
second copy of the same message. A newly acknowledged queue entry also
vanished under this model. An application exit does not model this loss.

## Decision

Keep WAL `synchronous=NORMAL` for ordinary work. Commit changes that queue,
cancel, reschedule, claim, or record acceptance on a `synchronous=FULL`
connection under the same writer lock and event ordering. Sync the built
message's directory entries before committing a new blob reference in the
outbox. As soon as SMTP confirms DATA, save acceptance before waiting for
QUIT or updating the cached SMTP SIZE. Keep the existing states and
recovery rules. Finishing a Sent copy does not need a second durability
barrier; if its commit is lost, the acceptance and replay op survive.

## Consequences

On storage that honors flushes, loss of unsynced writes cannot roll a
committed acceptance back to a state eligible for SMTP. Each protected
write costs an extra WAL sync, which other writers may briefly wait for;
ordinary sync does not issue an extra flush per commit. This does not
promise exactly-once delivery: the server can accept DATA before maild has
saved that fact. Restoring an older VM snapshot can also discard even
synced writes.

## Alternatives considered

- **Use FULL for every write:** incurs a sync on ordinary mailbox commits.
- **Checkpoint around submission:** not atomic with the outbox commit
  and may copy unrelated pages or wait for active readers.

## References

- Shapes: [storage](../design/storage.md), [sending](../design/send.md#outbox)
- Builds on: [ADR-0003](0003-sqlite-store.md), [ADR-0010](0010-compose-and-send.md)
