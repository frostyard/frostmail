# 0082 — Keep evidence of a removed meeting version

- **Status:** Proposed
- **Date:** 2026-12-27

## Context

Once a newer calendar copy disappears, answering an older invitation can put
back an obsolete meeting and mail the organizer an obsolete reply. The copy's
`SEQUENCE` alone is not the organizer's revision: an attendee edit, Undo, or
the server may raise it. A user who deletes a copy must still be able to accept
its invitation again.

## Decision

When calendar reconciliation removes a server copy with a known `SEQUENCE`
and no queued or running edit, keep its `SEQUENCE` and times, even if the
whole calendar disappears. Keep one version per account, UID, occurrence,
and organizer, and retain the highest sequence. Do not record a waiting edit,
local deletion, or write rollback as server evidence. An explicit local deletion
clears any prior evidence for the copy's events.

With no live copy, refuse an invitation only when this evidence gives both a
higher sequence and a different scheduled time. An equal sequence or a
sequence bump alone does not establish a later invitation. This decision does
not change how Frostmail compares an invitation with a live copy.

## Consequences

The card and daemon agree on the refusal, and the daemon verifies it before
committing a calendar or outbox change. The store cannot identify the actor
behind a remote removal and cannot recover pre-migration removals. A provider
that supplies no comparable sequence, or an update that leaves the time
unchanged, does not give enough evidence for this guard.

## Alternatives considered

- **Remember every deleted copy's sequence:** this treats local deletes and
  server-only sequence bumps as organizer changes and refuses current mail.
- **Keep the full removed calendar source:** the version comparison does not
  need to retain the event's content, attendees, or alerts.

## References

- Shapes: [design/pim.md](../design/pim.md#invitations),
  [specs/rpc-api.md](../specs/rpc-api.md#type-invitation)
- Builds on: [ADR-0078](0078-follow-the-organizers-changes-to-a-meeting.md)
