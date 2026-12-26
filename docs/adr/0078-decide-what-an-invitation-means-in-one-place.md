# 0078 — Decide what an invitation means in one place

- **Status:** Proposed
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

### Which mail counts

Mail about a meeting counts when all of these hold:

- the sender check ([ADR-0050](0050-warn-when-the-providers-sender-checks-fail.md))
  did not fail;
- its `From` is its organizer;
- its organizer is the meeting's: the calendar copy's, else the recorded
  one, when there is either.

**Only mail that counts is recorded.** Other mail raises no version, changes
no calendar and never makes another message outdated or cancelled. Its own
card says why, and has no buttons. One exception: a request that fails only
the `From` rule (a forwarded invitation) can be answered when maild knows no
version of the meeting, or knows one with the same time, recurrence and
occurrence. That answer raises no version either.

### Versions

A meeting is an account, a `UID` and a `RECURRENCE-ID`. Its version is
`SEQUENCE`, then `DTSTAMP`; a missing `DTSTAMP` counts as equal.

`Decide` first asks whether a message is outdated:

- A request is outdated when a newer request is recorded.
- A cancel takes effect when its `SEQUENCE` is the same as or higher than
  the newest request's, whatever its `DTSTAMP`. Only a request with a higher
  `SEQUENCE` than the cancel revives the meeting.
- A newer update of a series outdates older messages about one occurrence.
  The cancel rule holds there too.

It then compares a request with **the user's last answer**, not with the
newest version seen. Having seen a version, or stored it on arrival, never
means it was answered. What the calendar needs is a separate question: maild
writes whatever a copy it keeps still lacks.

| Message | Calendar copy, if maild keeps it | Card and answer |
| --- | --- | --- |
| Request, never answered | None until answered; Accept or Maybe stores it | Ask |
| Request, the version answered | Write what is missing | Show the answer; repeating it sends nothing |
| Request newer than the answer, also with a higher `SEQUENCE`; only other details changed (room, text, guests) | Update the details | Keep the answer; the buttons stay |
| Request newer than the answer; the time, the recurrence or the occurrence itself changed | Update; keep the user's alarms | Ask again: "You accepted an earlier version" and "moved from 10:00 to 11:00"; the same answer is sent again |
| Cancel that takes effect, and the requests it covers | Mark cancelled; do not remove | Show as cancelled; no buttons, no reply |
| Outdated | No change | "Outdated"; no buttons |

- The first message about one occurrence of a known series is a change of
  that occurrence: it asks. After that the occurrence has its own version
  and answer.
- An update does not bring back a copy the user deleted.
- A changed occurrence is merged into its series' object, so a calendar
  holds one object per `UID`. A cancelled one becomes a cancelled override.
  Without a stored series it is stored alone, and a later series merges
  into it.

### Changes without a click

`Decide` runs when a message's body is stored and again when the user
answers. Mail that counts changes a copy maild keeps without a click. The
change is visible: the card shows the old and the new time, and a cancelled
meeting stays in the calendar, shown as cancelled.

Where the server keeps the copy, it may remove a cancelled meeting. maild
does not put it back. The meeting's cards in Mail then still show it as
cancelled, with its time, from maild's record.

### The record

Two tables hold the only state `Decide` ranks:

- **Versions:** the newest version of each meeting, with its organizer and
  details.
- **Answers:** each answer with the version, time and recurrence it was
  for, its route (mail or server), the copy maild created for it, and its
  outbox row. It is written in the transaction that writes the calendar and
  queues the reply.

**An answer counts until it is certain that nobody was told:**

- By mail: the reply was undone, or failed before the mail server took it.
  Answering again replaces a failed mail; it never adds a second.
- By the server: it refused the write.

A mailed answer still counts when the calendar write is refused. Repeating
it repairs a copy maild keeps and mails nothing.

Sync feeds both tables and is never a second authority. A higher `SEQUENCE`
that maild did not write raises the version. A changed `PARTSTAT` is an
answer given elsewhere, **to the version that copy holds**, not to the newest
one: a late copy with the old time leaves the move unanswered. It never
replaces an answer to a newer version, and on first sight of a copy it only
fills a gap. `NEEDS-ACTION` never erases an answer.

### Who replies

The route is chosen before the answer is written, and one answer never uses
both.

- **Where the server schedules, the server replies.** This covers every
  copy on Google and Outlook, and the copies iCloud delivered. The server
  applies updates and cancellations; maild writes only the answer. If the
  server then removes the copy, as Outlook does after a decline, it has
  still replied, and maild mails nothing.
- **Otherwise maild mails the reply** and keeps the copy: providers that do
  not schedule, and copies the record says maild created on iCloud. A
  mailed answer is never also written to a copy the server keeps.
- **A decline without a copy is mailed** on every provider, as in ADR-0022,
  unless the server had a copy that is now gone: its removal may have told
  the organizer, so maild mails nothing. Where the server schedules, maild
  syncs once before it takes any copy to be absent.
- **maild never reads `SCHEDULE-AGENT=CLIENT`,** since any client can set
  it. maild still writes it as ADR-0022 says. An iCloud copy without a
  record counts as delivered by iCloud.
- **When the server's copy lags, maild waits.** This also holds for an
  answer given in the calendar. A copy has caught up with the newest version
  only when both hold:
  - its time, recurrence and occurrence are the same;
  - its `SEQUENCE`, not counting maild's own raises, is not lower. A copy
    without one (Outlook's) must show every detail the update changed. A
    first invitation (`SEQUENCE` 0) changed none.

  What maild cannot tell counts as lagging. maild syncs once. If the copy
  still lags, the card says the calendar does not have this change yet, and
  maild takes no answer and mails nothing until a sync brings the change.

## Consequences

- Each message order ends in the same state, and an answer has one route.
- Mail can move or cancel a meeting in the calendar unasked. On a server
  that adds no `Authentication-Results`, a forger who knows the `UID` and
  the organizer could do it, and could make the real messages outdated. The
  copy stays, and the card shows the change.
- The sender check now does more than show a banner, which ADR-0050 ruled
  out: an invitation that fails it cannot be answered in Frostmail.
- An organizer who changes only the room gets no new answer.
- An organizer who cancels and invites again without raising `SEQUENCE`
  stays cancelled in Frostmail.
- A meeting its server removes on cancellation is gone from the calendar;
  only its mail shows that it was cancelled.
- **Some answers reach nobody.** maild accepts this rather than risk two
  replies:
  - The server's copy never catches up, or maild cannot tell that it did,
    such as when Outlook rewrites the text of an update. The user cannot
    answer the new version in Frostmail. They can answer in the provider's
    own calendar or write to the organizer.
  - The server's copy has the new time but still says "accepted".
    Accepting again changes nothing there, so the server may send nothing.
    Whether Google, iCloud and Outlook reset the answer is not checked.
  - maild created an iCloud copy before it kept a record. A new answer is
    written there, and iCloud tells nobody. ADR-0022 mailed here.
  - Another client put `SCHEDULE-AGENT=CLIENT` on a copy the server keeps.
    If the server honors it, it stays silent. ADR-0022 mailed here too.
  - The user declines a meeting whose server copy is already gone, and its
    removal told nobody.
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
- **Trust `SCHEDULE-AGENT=CLIENT` on old iCloud copies:** keeps their
  replies, but another client may have set it on a copy iCloud delivered,
  and iCloud may reply as well.

## References

- Supersedes in part, once accepted:
  [ADR-0022](0022-mail-the-reply-the-server-will-not-send.md) (updates and
  cancellations, and `SCHEDULE-AGENT=CLIENT` as the route)
- Amends, once accepted: [ADR-0050](0050-warn-when-the-providers-sender-checks-fail.md)
  (the sender check as advisory only)
- Shapes: [design/pim.md](../design/pim.md#invitations). The
  [card's spec](../specs/pim-ui.md#invitation-card) and the RPC contract
  change with the code.
- Builds on: [ADR-0018](0018-keep-contacts-events-and-tasks-as-sent.md),
  [ADR-0035](0035-invite-through-the-providers-scheduling.md)
- RFC 5546 (iTIP), RFC 4791 §5.3.2.1 (`no-uid-conflict`), RFC 6638 §7.1
  (`SCHEDULE-AGENT`)
