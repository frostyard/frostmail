# 0082 — Keep evidence of a removed meeting version

- **Status:** Proposed
- **Date:** 2026-12-27

## Context

Once a newer calendar copy disappears, answering an older invitation can
put back the meeting at its old time. Undo can raise a copy's `SEQUENCE`
without a new invitation from the organizer.

## Decision

When CalDAV sync removes an event with an ETag, a positive `SEQUENCE` and an
organizer, keep the highest removed sequence and its times per account,
UID, occurrence and organizer. This also applies when sync removes the
calendar. Skip copies with pending writes and versions Frostmail marked
when it raised their sequence. A local deletion clears the event's removal
history.

Without a live copy, mark a request outdated if its `SEQUENCE` is lower
and its time differs. Check again in the transaction that queues the answer.

## Consequences

The guard has no history of removals or local sequence raises from before
this migration. It does not change how invitations are compared to live
copies.

## Alternatives considered

- **Remember every deleted copy's sequence:** a local delete is not
  evidence that the organizer changed the meeting.
- **Keep the full removed calendar source:** the version comparison does not
  need to retain the event's content, attendees, or alerts.

## References

- Shapes: [design/pim.md](../design/pim.md#invitations),
  [specs/rpc-api.md](../specs/rpc-api.md#type-invitation)
- Builds on: [ADR-0078](0078-follow-the-organizers-changes-to-a-meeting.md)
