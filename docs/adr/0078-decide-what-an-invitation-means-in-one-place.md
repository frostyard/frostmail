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

**One pure function, `Decide`, takes the message, maild's record and the
calendar copy.** It returns what the card shows, what to write to the
calendar and who tells the organizer. The card, `calendar.respond`, the
arrival of mail and the retry after a 412 all call it.

### Which mail counts

Mail about a meeting counts when all of these hold:

- the sender check ([ADR-0050](0050-warn-when-the-providers-sender-checks-fail.md))
  did not fail;
- its `From` is its organizer;
- a calendar copy with its `UID`, when there is one, has the same organizer.

**Only mail that counts is recorded and changes the calendar without a
click.** Other mail raises no version and never makes another message
outdated or cancelled. Its own card says why:

- **The sender check failed:** a clear warning. Mailing lists and forwarding
  break the check for honest invitations, so the buttons stay.
- **`From` is not the organizer:** the card shows the organizer's address,
  where the reply goes, before the user answers. The buttons stay.
- **The calendar copy has another organizer:** no buttons.

Answering a request despite the first two makes it count from then on, also
after Undo Send: the click is the user's consent. A cancel has nothing to
answer, so one that does not count changes nothing.

**Buttons need an invited user.** One of the user's addresses must be an
`ATTENDEE` of the request, somebody else must organize it, and the account
and calendar must be writable. Otherwise the card shows the event without
buttons and says why. This holds for every row of the table below, and
`calendar.respond` refuses the same cases.

### Versions

A meeting is an account, an organizer, a `UID` and a `RECURRENCE-ID`. Its
version is `SEQUENCE` (0 when missing), then `DTSTAMP`. A request without a
`DTSTAMP` is older than any with one. When two different requests for a
meeting still tie, the one whose time, recurrence and details sort last as
text is the newer. "Newer" always means this order, never the order of
arrival.

`Decide` first asks whether a message is outdated:

- A request is outdated when a newer request is recorded.
- A cancel takes effect when its `SEQUENCE` is the same as or higher than
  the newest request's, whatever its `DTSTAMP`, or when no request is
  recorded. It covers every request up to its `SEQUENCE`; only one with a
  higher `SEQUENCE` revives the meeting. A cancel that does not take effect
  is outdated.
- A series request that is newer by `SEQUENCE` or `DTSTAMP` outdates older
  requests about one occurrence. In a tie neither outdates the other. The
  cancel rule holds between them too: a cancelled series covers the requests
  about its occurrences, and only a higher `SEQUENCE` revives a cancelled
  occurrence.

**One rule for the calendar: a copy maild keeps shows what the record says.**
After each message that counts, and each answer, maild writes what the copy
still lacks:

- the details of the newest request, also when a cancel covers it. The
  cancel only marks the copy cancelled; it never removes it or adds details
  of its own. With no request recorded, the copy keeps its details;
- in a series, the changed and cancelled occurrences that are not outdated;
- as the user's `PARTSTAT`, where the copy lists them, their last answer
  while it still applies, else `NEEDS-ACTION`;
- the user's own alarms, unchanged.

The rule does not ask which message came last, so the order of arrival cannot
matter. A message that does not count is not recorded, and so changes
nothing until the user answers it.

**An answer still applies** while the newest request has the time and the
recurrence it was given for. It no longer applies once the meeting was
cancelled and called again: a recorded cancel, of the meeting or its series,
has a lower `SEQUENCE` than the newest request, but not a lower one than the
version answered. An answer given elsewhere has no version, so only its time
and recurrence are compared. Having seen a version, or stored it on arrival,
never means it was answered.

The card takes the first row that fits. For a request that does not count,
its own version stands in for the newest request's:

| Message | Card and answer |
| --- | --- |
| Cancel that does not count | Say why; no buttons, no change |
| Cancel that takes effect, and every request it covers | Show as cancelled; no buttons, no reply |
| Any other outdated message | "Outdated"; no buttons |
| Request to which the last answer still applies, whatever else changed (room, text, guests), also when it is newer only by the text order | Show the answer and keep the buttons. Repeating it without a note mails nothing. With a note, or with another answer, it is sent ("Who replies") |
| Request with no answer that counts | Ask |
| Any other request: its time or recurrence changed, or it was cancelled and called again | Ask again: "You accepted an earlier version" and "moved from 10:00 to 11:00"; the same answer is sent again |

- The first message about one occurrence of a known series is a change of
  that occurrence: it asks. After that the occurrence has its own version
  and answer.
- Accept and Maybe store a copy when there is none, also when repeated. An
  update alone does not bring back a copy the user deleted.
- A changed occurrence is merged into its series' object, so a calendar
  holds one object per `UID`. A cancelled one becomes a cancelled override.
  Without a stored series it is stored alone, and a later series merges
  into it.
- **A repeat keeps the route of the answer it repeats.** Without a note it
  only writes the answer to a copy that lacks it, and never a mailed answer
  to a copy the server keeps. With a note, a mailed answer is mailed again
  with the note. An answer given elsewhere has the route its copy would take.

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

- **Versions:** the newest request and the newest cancel of each meeting,
  with their details. Only mail raises them.
- **Answers:** each answer with the version (none for one given elsewhere),
  time and recurrence it was for, its route (mail or server), the copy maild
  created for it, and its outbox row. It is written in the transaction that
  writes the calendar and queues the reply.

**An answer counts until it is certain that nobody was told:**

- By mail: the reply was undone, or failed before the mail server took it.
  Answering again replaces a failed mail; it never adds a second.
- By the server: it refused the write.

An Accept or Maybe given through the server, in Frostmail or elsewhere, also
stops counting when the server's copy is gone: removing it may have told the
organizer of a decline.

The last answer is the last one that counts. If none does, the card asks
again. A copy maild stored for an answer that no longer counts stays, and
updates and cancellations still reach it. Its `PARTSTAT` is not an answer.

A mailed answer still counts when the calendar write is refused. Repeating
it without a note repairs a copy maild keeps and mails nothing.

Sync feeds only the answers, and is never a second authority. A copy's
`SEQUENCE` never raises the version, since iCloud and other clients raise it
too. A changed `PARTSTAT` that maild did not write is an answer given
elsewhere, **to the time and recurrence that copy shows**, not to the newest
version: a late copy with the old time leaves the move unanswered. It never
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
- **Without a copy, on a server that schedules,** maild syncs once first. If
  there still is none, Accept and Maybe go as in ADR-0022. For Outlook that
  is a last lookup by `UID` when the answer is written. A copy it finds then
  must pass the check for a lagging copy below before it is answered. If it
  fails, or there is no copy, the write is refused, nobody is told and the
  answer does not count. **Decline is not offered:** the server may never
  have had the meeting, or may have removed it after a decline given
  elsewhere, and maild cannot tell which. The card says so. Where the server
  does not schedule, a decline is mailed.
- **maild never reads `SCHEDULE-AGENT=CLIENT`,** since any client can set
  it. maild still writes it as ADR-0022 says. An iCloud copy without a
  record counts as delivered by iCloud.
- **When the server's copy lags, maild waits.** A copy may be answered, from
  the card or in the calendar, only when it shows the version being answered:
  - it lists one of the user's addresses as an `ATTENDEE`: without one, as
    when an update added the user, there is no `PARTSTAT` to change;
  - its time, recurrence, occurrence, title and room are the same;
  - its `SEQUENCE`, if it has one, is not lower. An equal or higher one
    proves nothing.

  The text and the other guests are not compared, since servers rewrite them.
  Otherwise maild syncs once. If the copy still differs, the card says the
  calendar and the mail do not match, and maild takes no answer and mails
  nothing until a sync brings the change. In the calendar the version being
  answered is the newest recorded one; a meeting known only from its copy is
  answered as the copy has it.
- **A note travels only in a reply maild mails.** Where the server replies,
  maild does not pass the note on, as today, and does not mail it either:
  that would be a second reply.

## Consequences

- With the same answers, the same messages leave the same record, cards and
  kept copy in any order of arrival. An answer has one route.
- Mail can move or cancel a meeting in the calendar unasked. On a server
  that adds no `Authentication-Results`, a forger who knows the `UID` and
  the organizer could do it, and could make the real messages outdated. The
  copy stays, and the card shows the change.
- The sender check now does more than show a banner, which ADR-0050 ruled
  out: mail that fails it changes the calendar only when the user answers it.
  An honest cancel that fails it has nothing to answer, so the user removes
  the meeting by hand.
- A user who answers a forged request despite the warning tells the organizer
  it names, and the forgery can then make the real messages outdated.
- When two requests tie in `SEQUENCE` and `DTSTAMP`, the one maild takes as
  newer is a fixed choice, not a known fact.
- An update of only the text or the other guests can be answered while the
  server's copy has the old one. The server still replies once.
- An organizer who changes only the room gets no new answer, unless the user
  adds a note or answers differently.
- A user who removes an accepted meeting from a server's calendar and accepts
  it again may tell the organizer twice.
- A note to the organizer is lost where the server replies. The RPC contract
  must say so when the code changes.
- An organizer who cancels and invites again without raising `SEQUENCE`
  stays cancelled in Frostmail.
- A meeting its server removes on cancellation is gone from the calendar;
  only its mail shows that it was cancelled.
- **Some answers reach nobody.** maild accepts this rather than risk two
  replies:
  - The server's copy never matches the newest mail: it lags, it never lists
    the user, the server rewrites the title or the room, or the organizer
    changed the meeting without mailing it. The user can answer in the
    provider's own calendar or write to the organizer.
  - The server's copy has the new time but still says "accepted".
    Accepting again changes nothing there, so the server may send nothing.
    Whether Google, iCloud and Outlook reset the answer is not checked.
  - maild created an iCloud copy before it kept a record. A new answer is
    written there, and iCloud tells nobody. ADR-0022 mailed here.
  - Another client put `SCHEDULE-AGENT=CLIENT` on a copy the server keeps.
    If the server honors it, it stays silent. ADR-0022 mailed here too.
  - The meeting is not in the calendar of a server that schedules. It cannot
    be declined in Frostmail. ADR-0022 mailed here.
  - Outlook has no copy of the invitation. Accept and Maybe have nothing
    to change there, and the write is refused, as today. A copy found only by
    the last lookup is refused too when it does not match.
- It is built in steps. The step that gives the card and
  `calendar.respond` this function also makes accepting a moved meeting
  store the new time. Only changes the user has not answered may reach
  the calendar in a later step. The step that adds the record first fills it
  from the invitations maild already has, so an old message that arrives
  late cannot undo a newer one.

## Alternatives considered

- **Repair each comparison where it is:** the card, the answer and the
  calendar would still disagree in the next case.
- **Rank mailed replies against the calendar's `PARTSTAT`:** tried twice;
  each review found another route where they disagreed.
- **Keep the version in the calendar copy:** maild's edits and the
  providers change or drop it.
- **A calendar change of its own for each kind of message:** a cancel that
  arrives before the move it covers leaves the copy at the old time.
- **Ask before every change to the calendar:** safest against forged
  mail, but the calendar shows a wrong time until the user opens the mail.
- **Ask again at every higher `SEQUENCE`:** one simpler rule, but it asks
  about a new room or guest.
- **No buttons when the sender check fails:** safest, but it refuses honest
  invitations that came through a mailing list or were forwarded.
- **Mail the reply when the server's copy lags:** always answers, but the
  server may send a second reply when its copy changes.
- **Trust `SCHEDULE-AGENT=CLIENT` on old iCloud copies:** keeps their
  replies, but another client may have set it on a copy iCloud delivered,
  and iCloud may reply as well.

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
