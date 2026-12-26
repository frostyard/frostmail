# 0079 — Scope mail actions to the conversation in its mailbox

- **Status:** Proposed
- **Date:** 2026-12-26

## Context

A threaded list represents a conversation with its newest matching message.
Moving only that message can leave the rest of the conversation behind, even
in the same mailbox. The reader may also show copies from other mailboxes.
Delete can either move mail to Trash or erase it; mail can change folders
between the app's confirmation and the daemon's write.

## Decision

In the app, Archive, Delete and Move of a conversation row act on its
messages in the row's account and source mailbox. A command explicitly on
one message does not expand the thread. The app reports the number changed
locally and groups the reversible changes into one Undo. Only erasure needs
confirmation. A guarded Delete verifies the source and Trash in the same
transaction that queues the operation.

## Consequences

The app needs to resolve a source for each row of a virtual view. Expansion
is independent of filters and never extends to other mailboxes just because
they contain replies. The daemon still owns replay and reports refusals;
local changes are not a confirmation from the mail server. Permanent deletion
has no inverse.

## Alternatives considered

- **Use every message in the thread:** would move mail in unrelated folders,
  including separate Sent copies.
- **Check Delete only in the app:** cannot stop a stale request from erasing
  a message already moved to Trash.

## References

- Shapes: [Desktop behavior](../specs/ui.md#behavior)
- Builds on: [Undo in the app](0028-mute-and-block-in-maild-undo-in-the-app.md)
