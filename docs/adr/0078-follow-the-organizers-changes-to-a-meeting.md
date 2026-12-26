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
advisory only: it changes no other behavior.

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

### Invariants

- Never apply an older update over a newer one.
- Never change a meeting that is not the same one from the same organizer.
- Never lose the user's own answer or edits silently.
- Never send two replies.

The cases these must hold in are tests, not decisions; they are listed in
[design/pim.md](../design/pim.md#planned-invitation-cases).

## Consequences

- The calendar is right without a click, and a new room or guest list does not
  ask the user anything.
- Mail can now move or cancel a meeting. On a server that adds no
  `Authentication-Results`, no check can fail, so a forger who knows the
  meeting's `UID` and organizer could do it too.
- An honest update or cancellation that fails the check, as mail through a
  mailing list can, leaves the calendar for the user to correct.
- maild must keep the time the user answered: once the calendar has moved, the
  old time is nowhere else.
- Some listed cases are open, because the decisions and invariants do not
  settle them. The maintainer answers those before their tests are written.

## Alternatives considered

- **Ask before every change to the calendar:** safest against forged mail, but
  the calendar shows a wrong time until the user opens the mail.
- **Ask again at every update:** one simpler rule, but it asks about a new room
  or guest.
- **No buttons when the sender check fails:** refuses honest invitations that
  were forwarded or came through a mailing list.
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
