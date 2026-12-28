# 0080 — Keep a copy of an item that was not saved

- **Status:** Proposed
- **Date:** 2026-12-27

## Context

A new event, contact or task is stored here first and then sent to its
server. When the server refuses it, or five tries fail, maild removes it
here. The user's text is gone, and at most a notice of a few seconds said
so. maild often cannot tell whether the server saved the item: an answer
that is lost looks the same as a request that never arrived. Sending it
again on its own could make the item twice.

## Decision

- **maild keeps a copy.** The transaction that gives up a creation first
  stores the item in `kept_copies`: the account, the collection's name,
  the kind, title, date, the last error and the source as it is here at
  that moment. The source is the iCalendar or vCard text; a Google task,
  which has neither, becomes a VTODO with its title, notes, due date and
  whether it is completed.
- **An item the server took and does not have when it is read back** is
  kept the same way. An invitation the user declined in Outlook is not:
  Outlook takes it off the calendar itself.
- **A copy that cannot be stored does not stop the change.** The
  transaction runs again without it, and a warning is logged.
- **The copy is outside sync.** It is not in `objects` or `pim_ops`.
  Nothing sends, syncs, lists or edits it, and the queue, its tries and
  its requests stay as they were.
- **The user decides.** The app shows a notice for each copy until the
  user dismisses it, also after a restart. The notice says that Frostmail
  could not confirm the save, and to check before adding the item again.
  It offers a file and a dismissal, which deletes that one copy.
- **Failed edits and deletes get the same notice.** An edit's copy is the
  item with the edit in it; a delete has no copy, so its notice offers no
  file.
- **A change that has waited 15 minutes gets a notice too.** maild looks
  once a minute, apart from the accounts' passes, and sends nothing when it
  looks. The notice goes when the change is saved, fails or is dropped with
  its item; a failure then has its own. One the user dismissed does not
  come back while the change waits.
- **IDs are never reused** (`AUTOINCREMENT`), so a late dismissal cannot
  delete another copy.

## Consequences

- What the user typed is not lost when a creation fails for good.
- A notice can be about an item that the server did save. Its words allow
  for that, and the user has to look.
- An event whose move to another calendar was refused returns to its old
  calendar and also leaves a copy, as the move creates it there.
- A copy stays in the store until it is dismissed or its account is
  removed. The question before an account is removed says so when it has
  copies.
- With no room on the disk for a copy, the item is removed without one.
- The notice of an edit names the item, not what was changed.
- After the computer slept or maild was off, a notice can show for a
  change that is about to be saved, and go again.

## Alternatives considered

- **Keep trying until the server has it:** changes how the queue behaves,
  and a creation whose answer was lost could be made twice.
- **A Try Again button, or importing the copy:** the same risk of a second
  item, one click away.
- **A longer notice without a copy:** says what was lost, but does not
  give it back.

## References

- Shapes: [design/pim.md](../design/pim.md#kept-copies),
  [design/storage.md](../design/storage.md),
  [specs/pim-ui.md](../specs/pim-ui.md#items-that-may-not-be-saved)
- Builds on: [ADR-0030](0030-edit-contacts-and-events-as-patches.md),
  [ADR-0032](0032-undo-restores-what-a-change-replaced.md)
