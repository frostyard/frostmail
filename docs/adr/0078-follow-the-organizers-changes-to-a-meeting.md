# 0078 — Follow the organizer's changes to a meeting

- **Status:** Proposed
- **Date:** 2026-12-26

## Context

An organizer can move, change or cancel a meeting after the user answered.
[ADR-0022](0022-mail-the-reply-the-server-will-not-send.md) keeps
[ADR-0019](0019-answer-invitations-through-the-server.md)'s promise that such
mail updates the calendar copy where the server does not schedule. The code
does not do it: a moved meeting keeps its old time, a cancelled one stays
confirmed, and accepting the moved meeting again tells nobody.

A sender can be forged. maild has a sender check, but
[ADR-0050](0050-warn-when-the-providers-sender-checks-fail.md) made it
advisory only: a failure shows a warning and stops automatic loading of remote
images.

## Decision

### Decided by the maintainer (2026-12-26)

1. **The calendar follows the organizer,** as long as the mail really seems to
   come from the organizer. When a meeting the user accepted moves, the
   calendar moves with it, and the mail shows the old and the new time ("moved
   from 10:00 to 11:00"). A cancelled meeting stays visible, marked cancelled.
2. **Frostmail asks again only if the time or the repeat pattern changes.**

### When the sender check fails

The mail shows a warning, its buttons stay, and it changes nothing in the
calendar by itself.

### Chosen here, not by the maintainer

He can overturn each of these.

1. **A cancelled meeting the provider removes is not put back.** The mail shows
   it as cancelled. This limits "stays visible" above: where the provider
   leaves the calendar copy to Frostmail, the meeting stays there, marked
   cancelled, as he decided.
2. **A note is new content,** so the same answer may be sent again with one.
3. **A meeting cancelled and then called again asks again,** also at the same
   time. This adds a case to the maintainer's second decision.
4. **An accepted meeting the user deleted stays deleted.** An update that keeps
   its time and repeat pattern neither brings it back nor asks. If either
   changes, Frostmail asks, and puts the meeting back only when the user
   accepts.

### Invariants

- Never apply an older update over a newer one.
- Never change a meeting that is not the same one from the same organizer.
- Never lose the user's own answer or edits silently.
- Never send the same answer twice without new content.

The cases these must hold in are tests, not decisions; they are listed in
[design/pim.md](../design/pim.md#planned-invitation-cases).

## Consequences

- The calendar is right without a click, and a new room or guest list does not
  ask the user anything.
- Mail can now move or cancel a meeting. The check reads the first
  `Authentication-Results` header, whoever added it. If that shows no failure,
  a forger who knows the meeting's `UID` and organizer could do it too.
- An honest update or cancellation that fails the check, as mail through a
  mailing list can, leaves the calendar for the user to correct.
- maild must keep the time the user answered: once the calendar has moved, the
  old time is nowhere else.
- Where the provider removes a cancelled meeting, only its mail still shows it.

## Alternatives considered

- **Ask before every change to the calendar:** safest against forged mail, but
  the calendar shows a wrong time until the user opens the mail.
- **Ask again at every update:** one simpler rule, but it asks about a new room
  or guest.
- **No buttons when the sender check fails:** refuses honest invitations that
  were forwarded or came through a mailing list.
- **Put back a cancelled meeting the provider removed:** it would stay visible
  in every calendar, but Frostmail would undo what the provider did.
- **Settle every message order here:** prose kept missing cases; tests state
  them exactly.

## References

- Shapes: [design/pim.md](../design/pim.md#invitations). The
  [card's spec](../specs/pim-ui.md#invitation-card) changes with the code.
- Amends, once accepted:
  [ADR-0050](0050-warn-when-the-providers-sender-checks-fail.md) (the check as
  advisory only)
- Builds on: [ADR-0022](0022-mail-the-reply-the-server-will-not-send.md), whose
  reply routes stay
- RFC 5546 (iTIP)
