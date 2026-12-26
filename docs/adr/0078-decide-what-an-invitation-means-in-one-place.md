# 0078 — Decide what an invitation means in one place

- **Status:** Accepted
- **Date:** 2026-12-26

## Context

An organizer can move, change or cancel a meeting after inviting the user.
Each message about it carries a `UID`, a `RECURRENCE-ID` when it is about
one occurrence, a `SEQUENCE` and a `DTSTAMP`. The card, `calendar.respond`
and the calendar each compare these their own way, and maild does not
parse `DTSTAMP`. [ADR-0019](0019-answer-invitations-through-the-server.md)
promises that updates and cancellations reach the calendar copy, and
[ADR-0022](0022-mail-the-reply-the-server-will-not-send.md) keeps that
promise, but the code does not:

- Accepting a moved meeting keeps the old time and tells nobody.
- Maybe to a moved meeting replies to the old version.
- A cancelled meeting stays confirmed in the calendar.
- A changed occurrence becomes a second object with the same `UID`.

Two attempts to remember answers ranked a history of mailed replies
against the calendar's `PARTSTAT`. Their correction notes each name a
case where the two disagreed: a late, older or deleted copy, an occurrence
that shared its series' answer, an answer the provider sent.

A calendar copy cannot hold the organizer's version. maild's own edits
raise its `SEQUENCE`, and a provider's copy may have none (Outlook's).
Google and iCloud ignore `SCHEDULE-AGENT=CLIENT` on an organizer's copy
([ADR-0035](0035-invite-through-the-providers-scheduling.md)); whether
they honor it on an attendee's copy is not known.

## Decision

**One pure function, `Decide`, takes the message, maild's record and the
calendar copy.** It returns what the card shows, what to write to the
calendar and who tells the organizer. The card, `calendar.respond`, the
arrival of mail and the retry after a 412 all call it.

### Versions

A meeting is an account, a `UID` and a `RECURRENCE-ID`. Its version is
`SEQUENCE`, then `DTSTAMP`; a missing `DTSTAMP` counts as equal.

| Message, against the recorded version | Calendar copy, if maild keeps it | Card and answer |
| --- | --- | --- |
| Request, nothing known | None until answered; Accept or Maybe stores it | Ask |
| Request, same version | No change | Show the recorded answer; repeating it sends nothing |
| Request, same `SEQUENCE`, later `DTSTAMP`, only other details changed | Update the details | Keep the answer |
| Request, higher `SEQUENCE`, only other details changed (room, text, guests) | Update the details | Keep the answer; the buttons stay |
| Newer request; the time, the recurrence or the occurrence itself changed | Update; keep the user's alarms | Ask again: "You accepted an earlier version" and "moved from 10:00 to 11:00"; the same answer is sent again |
| Cancel, same version or newer | Mark cancelled; do not remove | Show it as cancelled; no buttons, no reply |
| Anything older | No change | "Outdated"; no buttons |

- "Changed" compares with the version the user last answered, so a missed
  or late message in between does not matter.
- The first message about one occurrence of a known series is a change of
  that occurrence: it asks. After that the occurrence has its own version
  and answer. A newer update of the series outdates older ones.
- A request newer than a cancel revives the meeting. An update does not
  bring back a copy the user deleted.
- A changed occurrence is merged into its series' object, so a calendar
  holds one object per `UID`. A cancelled one becomes a cancelled override.
  Without a stored series it is stored alone, and a later series merges
  into it.

### Changes without a click

`Decide` runs when a message's body is stored and again when the user
answers. Mail changes the calendar without a click only when all of these
hold; otherwise only the card changes:

- its organizer is the copy's organizer;
- its `From` is that organizer;
- the sender check ([ADR-0050](0050-warn-when-the-providers-sender-checks-fail.md))
  did not fail.

Such a change is visible. The card shows the old and the new time, and a
cancelled meeting stays in the calendar, shown as cancelled.

### The record

Two tables hold the only state `Decide` ranks:

- **Versions:** the newest organizer version of each meeting.
- **Answers:** each answer with its version, the time and recurrence it
  was for, its route (mail or server) and its outbox row, written in the
  transaction that writes the calendar and queues the reply. An answer
  whose reply was undone or failed, or whose write the server refused,
  does not count.

Sync feeds both and is never a second authority. A higher `SEQUENCE` that
maild did not write raises the version. A changed `PARTSTAT` is an answer
given elsewhere; on first sight of a copy it only fills a gap.
`NEEDS-ACTION` never erases an answer.

### Who replies

- **Where the server schedules, the server replies.** This covers every
  copy on Google and Outlook, and the copies iCloud delivered. The server
  applies updates and cancellations; maild writes only the answer.
- **Otherwise maild mails the reply** and keeps the copy: providers that
  do not schedule, and the copies maild created on iCloud. An answer that
  leaves no copy, such as declining an invitation no calendar holds, is
  mailed on every provider, as in ADR-0022.
- **The route never depends on a server honoring
  `SCHEDULE-AGENT=CLIENT`.** maild still writes it as ADR-0022 says. It
  reads it only on iCloud, to recognize a copy it created before it kept
  a record.
- **When the server's copy lags, maild waits.** A copy lags when its
  time, recurrence or occurrence is not the message's. maild syncs once.
  If the copy still lags, the card says the calendar does not have this
  change yet. maild then takes no answer and mails nothing, until a sync
  brings the change.

## Consequences

- Each message order ends in the same state, and an answer has one route.
- Mail can move or cancel a meeting in the calendar unasked. On a server
  that adds no `Authentication-Results`, a forger who knows the `UID` and
  the organizer could do it. The copy stays, and the card shows the change.
- The sender check now does more than show a banner, which ADR-0050 ruled
  out: a fail also stops mail from changing the calendar.
- An organizer who changes only the room gets no new answer.
- A server may itself remove a cancelled meeting from its calendar.
- **Some answers reach nobody.** maild accepts this rather than risk two
  replies:
  - The server's copy never catches up. The user cannot answer the new
    version in Frostmail, and the calendar keeps the old time. They can
    answer in the provider's own calendar or write to the organizer.
  - The server's copy has the new time but still says "accepted".
    Accepting again changes nothing there, so the server may send nothing.
    Whether Google, iCloud and Outlook reset the answer is not checked.
  - Another client put `SCHEDULE-AGENT=CLIENT` on a Google or Outlook
    copy. If the server honors it, it stays silent, and maild does not
    mail. ADR-0022 mailed here.
  - Outlook has no copy of the invitation. Accept and Maybe have nothing
    to change there, and the write is refused, as today.
- It is built in steps. The step that gives the card and
  `calendar.respond` this function also makes accepting a moved meeting
  store the new time. Only changes the user has not answered may reach
  the calendar in a later step.

## Alternatives considered

- **Repair each comparison where it is:** the card, the answer and the
  calendar would still disagree in the next case.
- **Rank mailed replies against the calendar's `PARTSTAT`:** tried twice;
  each review found another route where they disagreed.
- **Keep the version in the calendar copy:** maild's edits and the
  providers change or drop it.
- **Ask before every change to the calendar:** safest against forged
  mail, but the calendar shows a wrong time until the user opens the mail.
- **Ask again at every higher `SEQUENCE`:** one simpler rule, but it asks
  about a new room or guest.
- **Mail the reply when the server's copy lags:** always answers, but the
  server may send a second reply when its copy changes.

## References

- Supersedes in part:
  [ADR-0022](0022-mail-the-reply-the-server-will-not-send.md) (updates and
  cancellations, and `SCHEDULE-AGENT=CLIENT` as the route)
- Amends: [ADR-0050](0050-warn-when-the-providers-sender-checks-fail.md)
  (the sender check as advisory only)
- Shapes: [design/pim.md](../design/pim.md#invitations). The
  [card's spec](../specs/pim-ui.md#invitation-card) and the RPC contract
  change with the code.
- Builds on: [ADR-0018](0018-keep-contacts-events-and-tasks-as-sent.md),
  [ADR-0035](0035-invite-through-the-providers-scheduling.md)
- RFC 5546 (iTIP), RFC 4791 §5.3.2.1 (`no-uid-conflict`), RFC 6638 §7.1
  (`SCHEDULE-AGENT`)
