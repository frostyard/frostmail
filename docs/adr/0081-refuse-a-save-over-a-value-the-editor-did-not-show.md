# 0081 — Refuse a save over a value the editor did not show

- **Status:** Proposed
- **Date:** 2026-12-27

## Context

[ADR-0030](0030-edit-contacts-and-events-as-patches.md) sends an edit as the
fields that changed, and compares them with the server's object when the
server refuses the write. Its base is the source as it is when the user
saves. An editor can be open for minutes. When a sync pass brings another
device's change to a field meanwhile, that change is in the base, so the save
writes over it and no server refuses it. Neither user is told.

The contact editor compared its draft with the contact as last loaded, not as
opened, so it also sent old values for fields the user had not touched. The
task pane replaced what the user was typing when the task changed.

## Decision

- An update can say what the editor showed for the fields it sets: `shown`,
  on `calendar.update`, `people.update`, `people.setPhoto` and
  `tasks.update`. maild compares each of these fields with what it has. When
  one differs it saves nothing and answers `conflict`, naming the fields.
- `shown` is optional and additive, and only the fields that are set are
  compared. A caller that leaves it out writes as before. One that sends it
  must cover every field it sets.
- maild makes the comparison, from what it reads no earlier than the object
  it patches, and makes it again when a pass replaces that object before the
  write commits.
- An editor keeps the values it showed when the user began, and keeps the
  draft after a refusal. After a save of its own, it goes on from what it
  sent. What a later read or the answer to a save brings is not a value it
  showed, until the user can see it.
- A photo is compared with that of the contact being saved. A person's photo
  can be another contact's, so `people.contactPhoto` gives the contact's own.
- What a contact's save replaces is more than an editor can show: a second
  note or photo, a birthday that is no date. The API names it in `unshown`,
  an opaque value that the editor sends back, and a change there refuses the
  save too.
- A refused draft stays until the user discards it.
- Desktop Close and Quit distinguish unsent task text from a write already
  handed to maild. Once admitted, a task create or update runs under maild’s
  lifetime, not the editor connection’s. The page can confirm handoff with
  a later `rpc.ping` on the same ordered stream, without waiting for the
  write or sending it again.

## Consequences

- A change from another device to the field being edited is not lost without
  a word, whether or not the app had loaded it.
- The user has to look at the new value and enter the change again. There is
  no button that replaces the other value.
- The check covers what is here when the user saves. A change that maild has
  not fetched yet is still found only by the server's guard, where it has
  one.
- An occurrence is compared as the editor showed it. When an occurrence with
  values of its own is saved for all events, a change to the series' own
  value, which the editor did not show, is not found.
- The task pane saves field by field, so it sends one save of a field at a
  time, each made over the one before.
- For an event or a task only the values the API gives are compared. The time
  of day of a CalDAV task's due date is not shown; rescheduling keeps the
  existing time when it is compatible with the task's start. An alert's
  sound or text is not shown, and a save of the alerts still replaces it unseen.
- No photo can be picked until the contact editor shows the one there is.

## Alternatives considered

- **Compare in the app before saving:** a pass can bring a change between the
  comparison and the write.
- **Send a version of the item:** a change to any other field, or an answer
  by an invitee, would refuse the save, which ADR-0030 merges today.
- **Refuse any update without `shown`:** breaks `mailctl` and other clients
  within protocol 1.

## References

- Shapes: [design/calendar-write-states.md](../design/calendar-write-states.md),
  [design/pim.md](../design/pim.md), [specs/pim-ui.md](../specs/pim-ui.md)
- Builds on: [ADR-0030](0030-edit-contacts-and-events-as-patches.md),
  [ADR-0031](0031-edit-a-recurring-event-in-three-scopes.md)
