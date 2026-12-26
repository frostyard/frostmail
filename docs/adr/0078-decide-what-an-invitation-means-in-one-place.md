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
raise its `SEQUENCE`, iCloud raises it on changes of its own
([ADR-0035](0035-invite-through-the-providers-scheduling.md)), and
Outlook's copy has none. Google and iCloud ignore `SCHEDULE-AGENT=CLIENT`
on an organizer's copy (ADR-0035); whether they honor it on an attendee's
copy is not known.

## Decision

### Decided by the maintainer (2026-12-26)

1. **The organizer's changes reach the calendar by themselves,** as long as
   the mail really seems to come from the organizer. When a meeting the user
   accepted moves, the calendar moves with it, and the mail shows "moved from
   10:00 to 11:00". A cancelled meeting stays visible, marked cancelled.
2. **Frostmail asks again only when the time or the repeat pattern changes.**
   A new room, new notes or a new guest list updates the calendar and keeps
   the answer.

### One function

**One pure function, `Decide`, takes the message, maild's record and the
calendar copy.** It returns what the card shows, what to write to the
calendar and who tells the organizer. The card, `calendar.respond`, the
arrival of mail and the retry after a 412 all call it.

These invariants hold:

- **Order never matters.** The same messages and answers leave the same
  record, cards and kept copy, in whatever order the messages arrive.
- **One answer, one route.** The server or maild tells the organizer, never
  both.
- **A repeat tells nobody.** Giving an answer that still applies again,
  without a note, mails nothing and writes nothing to a copy the server
  keeps.
- **Only mail that counts acts without a click.**

This ADR fixes the decisions and these invariants. The detailed message-order
cases (ties, late copies, a series against its occurrences) are fixed by the
tests of the follow-up change that builds `Decide`.

### Which mail counts

Mail really seems to come from the organizer, and so counts, when the sender
check ([ADR-0050](0050-warn-when-the-providers-sender-checks-fail.md)) did not
fail and its `From` is its organizer. Neither depends on the calendar. **Only
mail that counts is recorded.** Other mail affects only its own card:

- **The sender check failed:** a clear warning. Mailing lists and forwarding
  break the check for honest invitations, so the buttons stay.
- **`From` is not the organizer:** the card shows the organizer's address,
  where the reply goes, before the user answers. The buttons stay.

Answering such a request makes it count from then on, also after Undo Send:
the click is the user's consent. A cancel has nothing to answer, so one that
does not count changes nothing.

**A message never touches another organizer's meeting.** Records are kept per
organizer. When the calendar copy with the same `UID` has another organizer, a
message that counts is still recorded, but no message changes the copy, and
its card has no buttons.

**Buttons need an invited user.** The request must list one of the user's
addresses as an `ATTENDEE`, somebody else must organize it, and the account
and calendar must be writable. Otherwise the card says why there are none, and
`calendar.respond` refuses.

### Versions and answers

A meeting is an account, an organizer, a `UID` and a `RECURRENCE-ID`. The
record holds its newest request, its newest cancel and the user's answers.

- **Newer** means a higher `SEQUENCE`, then a later `DTSTAMP`; a missing one
  is the lowest. Requests that still tie are ordered by their content. Only
  mail raises a version, never a calendar copy.
- **A cancel** covers every request up to its own `SEQUENCE`, whatever the
  `DTSTAMP`. Only a request with a higher `SEQUENCE` revives the meeting.
- **A series and its occurrences** follow the same two rules: a newer series
  request replaces older requests about one occurrence, and a series cancel
  covers them.
- **An answer still applies** while the newest request has the time (start and
  end) and the recurrence it was given for, and no cancel is recorded with the
  answered `SEQUENCE` or a higher one. So a meeting cancelled and called again
  asks again, also at the same time.
- **An occurrence without an answer of its own has the series' answer,** for
  the time the series gives it. A new room for one occurrence does not ask; a
  new time does.
- **An answer given in another client** is a changed `PARTSTAT` that maild did
  not write. It is for the time and recurrence its copy shows. On a copy maild
  keeps it is for the version maild last wrote there. On any other copy its
  version is unknown, so any recorded cancel ends it. It replaces an answer to
  the newest request only when its copy shows that request's time and
  recurrence. An answer already there when maild first sees a copy ranks
  before the recorded ones. `NEEDS-ACTION` never erases an answer.

The card takes the first row that fits. For a request that does not count, its
own version stands in for the newest request's:

| Message | Card and answer |
| --- | --- |
| Cancel that does not count | Say why; no buttons, no change |
| Cancel in effect, and every request it covers | Show as cancelled; no buttons, no reply |
| Any other message that is not the newest | "Outdated"; no buttons |
| Request to which the last answer still applies | Show the answer and keep the buttons |
| Request without an answer | Ask |
| Any other request | Ask again: "You accepted an earlier version" |

When the time differs from the one the user answered before, the card shows
both ("moved from 10:00 to 11:00").

**An answer counts until it is certain that nobody was told:** its reply was
undone or failed before the mail server took it, or the server that replies
refused the write. An Accept or Maybe given through the server also stops
counting when the server's copy is gone, since removing it may have told the
organizer of a decline. The last answer is the last one that counts.

### The calendar copy

**A copy maild keeps shows what the record says.** After each message that
counts, and each answer, maild makes it show the newest request, the occurrences
that are changed or cancelled, `STATUS:CANCELLED` when a cancel is in effect,
and the last answer while it applies, else `NEEDS-ACTION`. The user's alarms
stay. A cancel never removes the copy. A calendar holds one object per `UID`.

An update does not bring back a copy the user deleted; Accept and Maybe do.

**A server that schedules applies updates and cancellations itself,** and
maild writes only answers there. It may remove a cancelled meeting, which is the
one limit on "stays visible": maild does not put it back, and only the
meeting's mail still shows it, marked cancelled, from the record.

### Who replies

- **Where the server schedules, the server replies:** every copy on Google and
  Outlook, and the copies iCloud delivered. An iCloud copy without a record
  counts as delivered.
- **Otherwise maild mails the reply:** providers that do not schedule, and
  copies the record says maild created on iCloud. A mailed answer is never
  also written to a copy the server keeps.
- **maild never reads `SCHEDULE-AGENT=CLIENT`,** since any client can set it.
  It still writes it as ADR-0022 says.
- **A server's copy is answered only when it shows the version being
  answered.** It lists as an `ATTENDEE` the same address of the user that the
  request invites, and only that attendee's answer is written. Its time,
  recurrence, occurrence, title and room are the same, and its `SEQUENCE`, if
  it has one, is not lower. The text and the other guests are not compared,
  since servers rewrite them. Otherwise maild syncs once. If the copy still
  differs, the card says the calendar and the mail do not match, and maild
  takes no answer until a sync brings the change. A meeting known only from
  its copy is answered as the copy has it.
- **Without a copy, on a server that schedules,** maild syncs once. If there
  still is none, Accept and Maybe go as in ADR-0022; a copy Outlook's last
  lookup finds must pass the check above. **Decline is not offered:** the
  server may never have had the meeting, or may have removed it after a
  decline given elsewhere, and maild cannot tell which. The card says so.
  Where the server does not schedule, a decline is mailed.
- **A note travels only in a reply maild mails.** Repeating a mailed answer
  with a note mails it again. Where the server replies the note is not passed
  on, as today, and not mailed either: that would be a second reply.

## Consequences

- Mail can move or cancel a meeting in the calendar unasked. On a server that
  adds no `Authentication-Results`, a forger who knows the `UID` and the
  organizer could do it, and could make the real messages outdated.
- The sender check now does more than show a banner, which ADR-0050 ruled out:
  mail that fails it changes the calendar only when the user answers it. An
  honest cancel that fails it leaves the meeting for the user to remove.
- A user who answers a forged request despite the warning tells the organizer
  it names, and the forgery can then make the real messages outdated.
- An organizer who cancels and invites again without raising `SEQUENCE` stays
  cancelled in Frostmail.
- After a cancelled meeting is called again, an answer given in another client
  on a server's copy is not recognized. The card asks although the user
  answered; that is safer than keeping an answer from before the cancel.
- A server may reset the user's answer after an update of only the room. The
  card still shows the answer, and repeating it changes nothing at the server.
  The provider's own calendar, or another answer, does.
- An update that invites the user's other address keeps the answer, and the
  organizer hears nothing for the new address.
- A user who removes an accepted meeting from a server's calendar and accepts
  it again may tell the organizer twice.
- A note to the organizer is lost where the server replies. The RPC contract
  must say so when the code changes.
- A meeting its server removes on cancellation is visible only in its mail.
- **Some answers reach nobody.** maild accepts this rather than risk two
  replies:
  - The server's copy never matches the newest mail: it lags, it does not list
    the invited address, the server rewrites the title or the room, or the
    organizer changed the meeting without mailing it.
  - The server's copy has the new time but still says "accepted". Accepting
    again changes nothing there. Whether Google, iCloud and Outlook reset the
    answer is not checked.
  - maild created an iCloud copy before it kept a record, or another client
    put `SCHEDULE-AGENT=CLIENT` on a copy the server keeps. ADR-0022 mailed in
    both cases.
  - The meeting is not in the calendar of a server that schedules. It cannot
    be declined in Frostmail; ADR-0022 mailed the decline. On Outlook it cannot
    be accepted either, as today.
- It is built in steps. The step that adds the record first fills it from the
  invitations maild already has, so an old message that arrives late cannot
  undo a newer one. Changes without a click come last.

## Alternatives considered

- **Repair each comparison where it is:** the card, the answer and the
  calendar would still disagree in the next case.
- **Rank mailed replies against the calendar's `PARTSTAT`:** tried twice;
  each review found another route where they disagreed.
- **Keep the version in the calendar copy:** maild's edits and the providers
  change or drop it.
- **Ask before every change to the calendar:** safest against forged mail, but
  the calendar shows a wrong time until the user opens the mail.
- **Ask again at every higher `SEQUENCE`:** one simpler rule, but it asks
  about a new room or guest.
- **No buttons when the sender check fails:** safest, but it refuses honest
  invitations that came through a mailing list or were forwarded.
- **Mail the reply when the server's copy lags:** always answers, but the
  server may send a second reply when its copy changes.
- **Specify every message order here:** each review of this ADR found another
  case in the prose. Tests state such cases exactly.

## References

- Supersedes in part, once accepted:
  [ADR-0022](0022-mail-the-reply-the-server-will-not-send.md) (updates and
  cancellations, `SCHEDULE-AGENT=CLIENT` as the route, and mailing a decline
  without a copy where the server schedules)
- Amends, once accepted: [ADR-0050](0050-warn-when-the-providers-sender-checks-fail.md)
  (the sender check as advisory only)
- Shapes: [design/pim.md](../design/pim.md#invitations). The
  [card's spec](../specs/pim-ui.md#invitation-card) and the RPC contract
  change with the code.
- Builds on: [ADR-0018](0018-keep-contacts-events-and-tasks-as-sent.md),
  [ADR-0035](0035-invite-through-the-providers-scheduling.md)
- RFC 5546 (iTIP), RFC 4791 §5.3.2.1 (`no-uid-conflict`), RFC 6638 §7.1
  (`SCHEDULE-AGENT`)
