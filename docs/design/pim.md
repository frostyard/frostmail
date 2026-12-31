# Design: contacts, calendars and tasks

Status: built in [M4.5](../plans/0007-m4.5-people-calendar-tasks.md);
editing events and contacts comes in
[M5.5](../plans/0009-m5.5-edit-events-and-contacts.md). Rationale:
[ADR-0017](../adr/0017-sync-contacts-calendars-and-tasks.md) (protocols),
[ADR-0018](../adr/0018-keep-contacts-events-and-tasks-as-sent.md) (storage),
[ADR-0022](../adr/0022-mail-the-reply-the-server-will-not-send.md)
(invitations; [ADR-0078](../adr/0078-follow-the-organizers-changes-to-a-meeting.md),
Proposed, for the organizer's later changes), [ADR-0020](../adr/0020-one-window-for-mail-calendar-people-and-tasks.md)
(one window), and for editing
[ADR-0030](../adr/0030-edit-contacts-and-events-as-patches.md) (patches
and refusals), [ADR-0031](../adr/0031-edit-a-recurring-event-in-three-scopes.md)
(recurring scopes), [ADR-0032](../adr/0032-undo-restores-what-a-change-replaced.md)
(undo), [ADR-0033](../adr/0033-write-new-events-with-their-zones-vtimezone.md)
(time zones),
[ADR-0035](../adr/0035-invite-through-the-providers-scheduling.md)
(invitations as organizer) and
[ADR-0081](../adr/0081-refuse-a-save-over-a-value-the-editor-did-not-show.md)
(stale saves). [calendar-write-states.md](calendar-write-states.md) is the
design that the writes below are moving to. Contracts: `schema/rpc/{people,calendar,tasks}.yaml` and
`specs/pim-ui.md`, written in Phase 1.

## Overview

maild syncs an account's address books, calendars and task lists into the
same store as its mail, and the app shows them as four modules of one
window. The integration lives in maild's store: invitations, contact cards,
the To-Do bar and reminders are queries across mail, people, events and
tasks.

```
CardDAV ─┐                                  ┌─ Mail ─┬─ invitation cards
CalDAV  ─┼─► davx ─┐                        │        └─ To-Do bar
Tasks   ─┴─► gtasks┴─► actor ─► store ─► RPC┼─ Calendar
IMAP    ──► imapx ───► actor ─┘   │          ├─ People ─ contact cards
                                  └─ reminders (notify)  └─ Tasks ─ flagged mail
```

## Design

### Services and sync

- **Services.** `account_services` holds an account's contacts, calendar
  and tasks services: whether each is on, where its discovery starts (the
  provider profile's URL, one the user gave, or for other accounts the
  server of the domain's `_carddavs._tcp` or `_caldavs._tcp` SRV record,
  then the domain), and the home set discovery found. New services start
  off, except those the user checks when adding the account; turning one
  on discovers it at once with the account's credentials, or, for a
  Google account whose grant lacks the scope, at the first pass after the
  user signs in. Discovery sends
  credentials only to the start's origin, the provider's domains, or the
  start's registrable domain (`davx`'s trust rule).
- **Credentials.** iCloud and generic servers use the account's password
  (iCloud's app-specific one). Google uses the account's OAuth token: the
  authorization URL asks for `mail.google.com` plus the scopes of the
  services turned on (calendar, CardDAV, Tasks). Adding an account turns
  the chosen services on before its first sign-in, so one consent covers
  mail and all of them; turning one on later asks the user to sign in
  again, and Settings offers one sign-in for every service waiting.
- **The DAV loop.** `internal/pimsync` runs one loop per account with a
  service on, beside mail's actor and independent of its connections, with
  its own HTTP client (`internal/davx`): list the collections under each home set
  (display name, color, supported components, `getctag`, `sync-token`), then
  per collection a `sync-collection` REPORT from the stored token (all
  objects on the first run), then a `multiget` for the changed hrefs in
  batches of 100. A server without sync-collection is compared by ETag
  (`PROPFIND` depth 1). An invalid token (`valid-sync-token` error) resyncs
  the collection. Each batch is one transaction with events. A batch
  that changes contacts marks the people index stale (`store_info`
  `people_stale`) in its transaction, and the address books' pass relinks
  people once at its end, in its own transaction with its own
  `people.changed`, also after a failure; a
  mark that a failed or cut-off pass leaves is relinked by the next pass.
  On a server
  whose sync calls objects deleted that it still serves (Google's; the
  profile's `ServesDeleted`), the multiget also asks for every href the
  sync calls deleted: what comes back is stored, the rest removed.
- **The Tasks loop.** For Google accounts with tasks on: `tasklists.list`,
  then per list `tasks.list` with `updatedMin` (the stored high-water mark),
  `showDeleted` and `showHidden`. The list's stored tasks are read in 1
  query, to leave unchanged ones alone.
- **When.** Every 5 minutes; at once on `sync.now`, on window focus (the app
  calls `sync.now` with a `pim` hint), and after a write. Read-only accounts
  sync and never write.
- **Writes.** Every change is a `pim_ops` row (`put`, `delete`,
  `tasks.insert`, `tasks.patch`, `tasks.delete`) naming the object, whose
  source is already patched locally, and the ETag the change was made on
  (`If-None-Match: *` for a creation). Each pass replays the due changes
  before it reads, and leaves objects with waiting changes alone. A server
  that refuses a task change or an answer (412, or another 4xx) fails it, and
  the server's version stands (a refused creation is removed locally).
  An edit of a contact or event is re-applied after a 412 when it still
  fits (Editing, below). A server may store a new object under a name of its
  own and answer 201 with a `Location` (Google's CalDAV names it from its
  UID, which for an accepted invitation is the organizer's): the local
  object moves there, or gives way to the copy a pass already brought,
  and without an ETag in the answer it is read back from there.
  A write reads its object again in its transaction, and keeps the ETag
  and href a pass wrote since it was first read. A source a pass changed
  makes the write start again, up to 3 times; then it fails with `conflict`.

### Microsoft Graph

Microsoft accounts (Outlook.com, Hotmail) have no CardDAV or CalDAV:
their contacts and calendars sync over Microsoft Graph
([ADR-0039](../adr/0039-microsoft-accounts-over-imap-smtp-and-graph.md)),
stored as iCalendar and vCard that maild derives from Graph's JSON
([ADR-0040](../adr/0040-graph-events-and-contacts-as-derived-sources.md)).
Everything after the store reads them as it reads a DAV source. Plan
0010's Phase 3 builds it, reading first (3a), then writing (3b).

- **Services and sign-in.** The profile's `DAV.Graph` offers contacts and
  calendar (no tasks; Microsoft To Do is Later) at
  `https://graph.microsoft.com/v1.0/`, with no discovery. Turning one on
  adds `https://graph.microsoft.com/Contacts.ReadWrite` or
  `.../Calendars.ReadWrite` to the account's sign-in, as Google's scopes
  are; the account signs in again once. Graph's access token comes from
  the same refresh token as Outlook's IMAP and SMTP token, for Graph's
  audience (`oauth.Manager.AccessTokenFor`, `oauth.AudienceGraph`), cached
  apart from it. Every request asks for immutable IDs
  (`Prefer: IdType="ImmutableId"`) and UTC times
  (`Prefer: outlook.timezone="UTC"`).
- **Collections.** Every calendar in `/me/calendars`: the name, `hexColor`
  (else the named color's hex), read-only from `canEdit`, and the default
  from `isDefaultCalendar`. Birthdays, holidays and group calendars
  included. The address book is the default contact folder (href
  `contacts`), with any `/me/contactFolders` beside it. Until Phase 3b's
  writes, every Graph collection is stored read-only.
- **Objects.** An event that does not recur, or a series (its master with
  its exceptions), is one object, and so is a contact. The href is the
  Graph ID (the master's for a series), the ETag Graph's `@odata.etag`,
  and the UID the event's `iCalUId` or the contact's ID. `objects.raw` is
  the derived source, which local edits patch as they patch a DAV source.
  `objects.remote` (migration 0018) is Graph's JSON as last read: the
  event, a series' master with its exceptions in it
  (`$expand=exceptionOccurrences`), or the contact.
- **Reading a calendar.** `/me/calendars/{id}/calendarView/delta` over a
  window: from the instance window's first day less a month to its last
  day plus a month. Its delta link and window are the collection's sync
  token. A round returns masters, single events, exceptions and bare
  occurrences, and `@removed` entries with only an ID:
  - a single event is stored, or removed when it is `@removed`;
  - anything else that names a series (a master, an exception, an
    occurrence through its `seriesMasterId`, or an `@removed` ID that is
    a stored series' master or exception) marks the series. Each marked
    series is read again whole, its master with
    `$expand=exceptionOccurrences` and its `cancelledOccurrences`, and
    replaced. A 404 removes it.
  - When the instance window has left the delta's window, or Graph refuses
    the link (410, `syncStateNotFound`), the collection is listed again
    with a new window, and what the listing lacks is removed.
- **Reading contacts.** `/me/contacts/delta`, or
  `/me/contactFolders/{id}/contacts/delta`, with the delta link as the
  sync token. A contact that a round names at the ETag the store holds is
  unchanged and left alone (a new photo changes the change key). A new or
  changed contact's photo is read from `photo/$value` (404: none), 4 at a
  time, and kept as the vCard's `PHOTO`. People are relinked as for DAV
  address books.
- **Events into iCalendar.** One `VEVENT` per master, single event or
  exception, the exceptions with `RECURRENCE-ID`:
  - `UID` from `iCalUId`; `SUMMARY` from `subject`; `LOCATION` from
    `location.displayName`; `DESCRIPTION` from `body` (HTML turned to
    text); `CATEGORIES`, `CLASS` (`sensitivity`), `STATUS:CANCELLED`
    (`isCancelled`), `TRANSP` (`showAs` free is `TRANSPARENT`), `URL`
    (`onlineMeeting.joinUrl`), `LAST-MODIFIED` and `DTSTAMP`;
  - `DTSTART` and `DTEND` in the IANA zone `originalStartTimeZone`
    names, a Windows name mapped through the zone table; all-day events
    as dates;
  - `RRULE` from the pattern and range (`daily`, `weekly` with its days and
    `WKST`, `absoluteMonthly`, `relativeMonthly`, `absoluteYearly` and
    `relativeYearly` with their index, day and month; `COUNT`, `UNTIL` or
    neither), in `recurrenceTimeZone`; `EXDATE` from
    `cancelledOccurrences`;
  - `ORGANIZER` and an `ATTENDEE` per attendee, with `ROLE` from `type`
    and `PARTSTAT` from `status.response`; the user's own answer is the
    event's `responseStatus`, on an `ATTENDEE` added for the account's
    address when the event has attendees, another organizer and not that
    address;
  - a `VALARM` (`DISPLAY`, `TRIGGER:-PT<n>M`) when `isReminderOn`.
- **Contacts into vCard 4.0.**
  - **Names:** `FN` from `displayName` (else the parts); `N` from
    `surname`, `givenName`, `middleName`, `title` and `generation`;
    `NICKNAME`.
  - **Work:** `ORG` from `companyName` and `department`; `TITLE` from
    `jobTitle`.
  - **Addresses:** `EMAIL` per `emailAddresses`; `TEL` with `TYPE=work`,
    `home` and `cell` from `businessPhones`, `homePhones` and
    `mobilePhone`; `ADR` from `homeAddress`, `businessAddress` and
    `otherAddress`; `IMPP`; `URL` from `businessHomePage`.
  - **Other:** `BDAY`; `NOTE` from `personalNotes`; `CATEGORIES`; `PHOTO`
    as a JPEG data URI.
- **Writes.** Graph objects replay through the same `put` and `delete`
  as DAV objects, against a Graph object server (`graphObjects`) with
  DAV's `Get`, `Put` and `Delete`. `Put` projects the edited source into
  Graph's fields (`graph.ProjectEvent`, `graph.ProjectContact`), projects
  the source derived from the JSON of the version the edit was made on
  (the one whose ETag is the op's `If-Match`), and sends only the fields
  that differ, so an HTML body, categories or a tentative `showAs` stay
  as Outlook has them:
  - a new event or series is a `POST` to its calendar with a
    `transactionId` (the source's UID and the op's ID), so a create sent
    again makes no second event; the object moves to Graph's ID;
  - a new copy of an invitation the user does not organize (an answer to
    an emailed invitation) is not created: Outlook put the invitation in
    the calendar when it came, so the answer goes to the event with that
    UID (as Outlook wraps it), and the copy moves there;
  - changed master or contact fields are a `PATCH` with `If-Match`; a
    write that cannot carry the change key (an answer, an occurrence)
    reads it first;
  - a new or changed override is a `PATCH` of its exception, or of the
    occurrence the master's `instances` list for its start; a new
    `EXDATE` is a `DELETE` of that occurrence. A new override is
    compared with the occurrence the series makes. A master whose
    pattern or times changed is read again before its occurrences, as
    Outlook drops a series' exceptions and cancellations then, and they
    are written again. An override undone here (This Event's undo) is
    written back to the occurrence the series makes, since Graph cannot
    undo an exception; a cancellation undone is refused, as Graph cannot
    bring the occurrence back. Overrides and cancellations the series no
    longer makes (past a split's end) are left to Outlook;
  - the user's new `PARTSTAT` on an invitation, or on one occurrence, is
    `accept`, `tentativelyAccept` or `decline` with `sendResponse`, so
    Outlook tells the organizer and maild mails no reply
    (`Schedules`); invitees on the user's own events are written as
    `attendees`, which Outlook invites, updates and cancels
    (`SchedulesOrganizer`);
  - a contact's new `PHOTO`, compared with Graph's photo, is a `PUT` of
    `photo/$value`; a removed one is refused, after the rest of the
    change, as Graph cannot delete a photo.

  Times are written in the event's zone under its Windows name (its IANA
  name when it has none, UTC for a fixed offset); all-day events at
  midnight in maild's zone, which maild finds by name (`$TZ`, else
  `/etc/localtime`). Graph's end date is a day: an `UNTIL` before the
  series' time of day ends on the day before. A source Outlook cannot
  store (an `RRULE` outside Graph's patterns, `RDATE`, a birthday
  without its year) is refused, as a 4xx is, and never sent.

  `Put` returns no ETag, so `put` reads the object back and stores
  Graph's version and JSON; an object gone by then (a declined
  invitation) is removed here. A 412 is `davx.ErrPrecondition`, which
  re-applies an edit that still fits (Editing, below). `Delete` deletes
  the event or contact with `If-Match`; Outlook moves it to Deleted
  Items, where Exchange's IMAP shows it as a "Retrieval using the IMAP4
  protocol failed" message (the user empties Deleted Items). A deleted
  object's restore is a creation from its source, under a new ID.
  Calendars take writes as Graph's `canEdit` says (not Birthdays or
  subscribed holidays); contact folders do.
- **Verify** lists each calendar's events through `calendarView` over its
  delta's window (single events with their ETags, series by their
  masters' IDs without ETags) and each contact folder's contacts with
  their ETags, and compares them with the store as DAV's verify does.
- **What Graph does** (the user's Outlook.com account, 2026-10-16):
  - a delta's next and delta links name the calendar in OData's key form,
    `calendars('<id>')`, and are followed as Graph gives them;
  - `$expand=exceptionOccurrences` works on a master;
  - the Birthday calendar's events and US Holidays' recurring days are
    yearly series, and the rest of US Holidays are single all-day events;
  - a contact without a photo answers `photo/$value` with 404.

  And its writes (the 3b write session, 2026-10-16):
  - Windows zone names are taken, and Outlook.com keeps an all-day event
    at midnight UTC with its zone `UTC`, whatever zone it was written in;
  - a stale `If-Match` on `PATCH` is 412, and `DELETE` takes `If-Match`
    too;
  - a series keeps its exceptions and cancellations when only its end
    changes, and loses them when its time or pattern changes;
  - an exception has an `iCalUId` of its own (its master's with the day
    in it): the source gives an override its series' UID;
  - an invitation from outside has an `iCalUId` that wraps the UID it
    came with (Exchange's GlobalObjectId, the UID after `vCal-Uid`): the
    source has that UID, so the invitation mail and the calendar's copy
    match, and a copy is looked up in Outlook by the wrapped form;
  - an answer is mailed by Outlook (`sendResponse`), and a declined
    invitation leaves the calendar;
  - an invitee whose address is an alias of the account (bketelsen@gmail.com
    on the user's) is the organizer, and gets nothing;
  - a contact's photo can be replaced (Outlook stores its own JPEG) but
    not deleted (405), so removing one is refused while the rest of the
    change is written; undoing an occurrence's delete is refused, as
    Graph cannot bring a cancelled occurrence back, and undoing This
    Event writes the exception back to the occurrence the series makes.

### Storage

- `collections`: account, service, href, name, color, kind (address book,
  calendar, task list), supported components, sync token, ctag, read-only,
  enabled, default for new objects.
- `objects`: collection, href, ETag, UID, kind, `raw` (the source bytes),
  `parse_error`. The source of truth for everything below.
- `contacts`: object, display name, sorting name, organization, photo blob,
  `people_id`; `contact_emails`, `contact_phones`; indexed for search.
- `people`: a person seen across address books, linked by normalized email,
  with the best display name and photo; contact cards and autocomplete read
  it. `addresses` (seen in mail, M3) joins on email.
- `events`: object, UID, `RECURRENCE-ID`, summary, location, start and end
  (UTC with their IANA zone, or dates for all-day), recurrence text, status,
  transparency, organizer, the user's `PARTSTAT`, sequence.
  An event keeps its ID while its object keeps its recurrence ID, across
  syncs, since the app's selection holds it.
- `event_attendees`: event, email, name, role, `PARTSTAT`.
- `instances`: event, start and end in UTC (dates for all-day), recurrence
  ID; under the override's event when one replaces the occurrence.
  Materialized for a window (a year back, two ahead: `instance_window`) by
  `internal/calendar` (rrule-go for RRULE, RDATE and EXDATE). The first
  pass of a new UTC day moves the window, re-expanding the stored events
  without fetching them. Ranges beyond it (`calendar.range` far ahead) are
  expanded on demand from the stored events, not stored.
- `alarms`: instance, trigger time, action; `reminders`: snoozed until,
  dismissed.
- `tasks`: object (CalDAV) or Google id, list, title, notes, due date,
  status, completed time, parent, position.

Flagged mail is not copied into `tasks`: the Tasks module and the To-Do bar
query flagged messages alongside tasks, and completing one clears the flag.

### Calendars

- **Time.** Stored in UTC with the IANA zone; Windows zone names map through
  the CLDR table (`internal/calendar/zones_gen.go`, generated by
  `tools/zonesgen` from a pinned `windowsZones.xml`); otherwise the object's
  `VTIMEZONE` is evaluated. Floating times use the local zone. tzdata is
  built in (`time/tzdata`).
- **Views** ask maild for instances in a range (`calendar.range`), joined
  with their events and calendars; `calendar.changed` events name the
  ranges that moved.
- **Search** (`calendar.search`) matches words in memory, not in SQL:
  SQLite's `LIKE` folds only ASCII letters. maild reads each visible
  event's text (title, location, notes, organizer, invitees) in one
  query, keeps the events that hold every word, and expands only their
  objects over a fixed range, 5 years back and 2 ahead, since a series
  has no last occurrence to list. An occurrence is kept by its own event,
  so a renamed override is found by its new title and not by the
  series'. Of more than the limit, the nearest to now stay.
- **Bounds.** A rule generates at most 200,000 starts, counted from
  `DTSTART`, and rules repeating more than hourly read as single events, so
  a hostile invitation cannot stall indexing. RDATE and EXDATE values with
  a `TZID` that only the object's `VTIMEZONE` names are read in the event's
  zone.
- **Reminders.** Only `DISPLAY` and `AUDIO` alarms; `EMAIL` alarms are the
  server's.
  - *Triggers.* An occurrence's alarm triggers at its start plus the
    offset (its end with `RELATED=END`); an all-day occurrence's at its
    date's midnight in maild's zone. Offsets more than 30 days before or a
    day after are ignored. An absolute trigger counts for a single event or
    an override, not a series. A reminder is keyed by the collection, the
    UID, the occurrence's recurrence ID and the trigger, so it survives
    resyncs and an event moved to a new time reminds again.
  - *Firing.* maild's scheduler (`internal/reminders`) checks once a
    minute, at the minute: the alarms of shown calendars due since its
    last check are recorded as fired (`reminders.fired_at`) and announced,
    and so are snoozes that ended. Each check is recorded
    (`reminders_checked`), so after a start the first check looks back to
    the last one before maild stopped, at most a day; a database that
    never checked looks back nowhere. An alarm that was due before its
    event was synced, or before Frostmail first checked, never reminds.
  - *Announcing.* With the app connected (a client that said
    `frostmail-app` in `rpc.hello` and subscribed to events), maild sends
    `calendar.reminders {count}` and the app raises its reminder window.
    Otherwise each reminder is a desktop notification (`internal/notify`):
    the title as the summary, the time and place as the body, the actions
    Snooze (10 minutes) and Dismiss. When maild has an app launcher,
    clicking Open raises the app’s reminder window (see
    [Notifications](desktop.md#notifications)). Dismissing or snoozing
    in either place closes the notification.
  - *State.* `calendar.reminders` lists the fired reminders neither
    dismissed nor snoozed past now, oldest due first; `calendar.snooze`
    and `calendar.dismiss` change them.

### Invitations

- `internal/itip` finds a message's iCalendar part (the first
  `text/calendar`, else an `.ics` attachment), reads its `METHOD` and
  events, and writes answers: the iTIP `REPLY` (RFC 5546) and the patch of
  the user's `ATTENDEE` lines in a stored copy (ADR-0018).
- For an invitation request, the card and `calendar.respond {messageId, …}`
  look for the same copy: the first stored event in the message's account
  with its `UID` and exact `RECURRENCE-ID` (empty for the master or a
  nonrecurring event). A live match sets freshness by `SEQUENCE`; without
  one, the lookup checks for a later version removed by sync.
- `calendar.invitation {messageId}` returns the card: the event as the
  message has it, the stored copy's ID, the user's answer (the stored
  copy's when there is one), whether the user can answer (a request to
  them, not older than the stored copy or a known later version removed by
  sync, with neither the account nor the stored copy's calendar read-only),
  the busy occurrences it overlaps and the ones just before and after it
  that day; and the answer the user gave from this mail, when they did.
- `calendar.respond {messageId | eventId, answer, recurrenceId?,
  comment?}`:
  - **A stored copy** (the event, or the message's `UID` in a calendar)
    gets the user's `PARTSTAT` set and the `RSVP` parameter removed on their
    `ATTENDEE` lines, and its `put` queued on the ETag the copy has then,
    unless one is waiting. A message older than the copy (`SEQUENCE`) is
    refused. An answer the copy already has, without a `comment`, changes
    nothing in the calendar and sends nothing unless Undo Send cancelled
    the reply for that answer.
  - **Only the message:** an accepted or tentative invitation goes into the
    account's default calendar (the invitation without `METHOD`, a `put`
    that creates it); a declined one is not stored. With no live copy,
    the card and daemon use [removed meeting versions](../adr/0082-keep-evidence-of-a-removed-meeting-version.md):
    an earlier `SEQUENCE` at a different time is outdated. Outlook does
    not supply an organizer `SEQUENCE`. A default the user did not choose
    (Calendar's "Use as Default Calendar", `default_chosen`)
    first follows the one the server names (RFC 6638's
    `schedule-default-calendar-URL` on the scheduling inbox), asked for
    then, with a 10 s limit; before, the first calendar listed was the
    default, which on iCloud can be a shared one.
  - **The reply** (ADR-0022): a stored copy on a provider that schedules
    (`providers.DAV.Schedules`: Google, Outlook, iCloud) is answered by its
    `put` alone, unless the copy carries `SCHEDULE-AGENT=CLIENT` on
    `ORGANIZER`; a new copy is answered by its `put` alone only with
    `SchedulesCopies`: Google, which also schedules for copies a client
    creates, and Outlook, where the `put` answers the copy Outlook already
    has and is refused if there is none. In every other case maild mails
    the organizer the `REPLY` (`text/calendar; method=REPLY`, "Accepted:
    <summary>") through the outbox with the undo delay, and the copy
    it writes gets `SCHEDULE-AGENT=CLIENT` on `ORGANIZER` so the server
    sends no second one. Without a stored copy, a decline, or an
    answer no writable calendar can take, is always mailed. The `REPLY`
    carries no `SCHEDULE-*` parameters. Undo cancels the mail, not the
    calendar answer. Giving that answer again queues a fresh reply if its
    mail was undone. It replies to the invitation being answered, or to the
    stored event when answering from the calendar. A different mailed answer
    removes older conflicting replies waiting to send or retry, including
    unconfirmed ones, for the same account, meeting, occurrence, organizer
    and attendee. A submission already in progress can finish, but if its
    result would put it back in the Outbox, it is removed instead.
  - **The mail tells of its answer:** the last answer given by `messageId`
    is kept with its time in `mail_answers`, in the transaction that stores
    or queues it, and `calendar.invitation` returns it as `answered`. It is
    history, not the current state, which is `answer`. It belongs to the
    message's row, so no other copy or mail of the meeting shows it. It goes
    with a reply that is removed from the Outbox without being marked sent,
    as by Undo Send. A click that neither changes the calendar nor queues a
    reply is not kept.
  - One occurrence of a series is answered only when the series has a
    VEVENT for it (an override); otherwise `invalidParams`.
  - Read-only accounts and calendars, cancellations and replies are
    refused with `conflict`.
- **The organizer's later changes** do not reach the calendar from mail
  yet; ADR-0078 decides how they will, and the
  [planned cases](#planned-invitation-cases) list what its tests cover.
  - A message about a move or a cancellation changes no stored copy.
  - While the copy still has the old version, a different answer to the new
    one patches that copy, whose time stays, and a reply maild mails is to
    the old version. The same answer sends nothing unless the earlier reply
    was undone. In that case it replies to the new invitation without moving
    the stored copy.
  - An occurrence the stored series has no `VEVENT` for is stored as a second
    object with the same `UID` when it is accepted or answered Maybe.
  - The sender check does not affect the card or the answer.
- `calendar.addFromMessage {messageId, calendarId?}`
  ([ADR-0059](../adr/0059-add-a-published-event-from-mail-as-the-users-own.md))
  keeps a published event (`METHOD:PUBLISH`, or none: a ticket, a
  booking): the message's source without `METHOD` and, in every `VEVENT`,
  without `ORGANIZER`, `ATTENDEE` and `VALARM` (`itip.Published`), holding
  only the event the card shows (its `UID`'s `VEVENT`s and the time zones:
  a calendar resource holds one `UID`), stored
  under a new href in the calendar named, else the account's default, with
  a `put` that creates it. The copy is the user's own event: no server
  schedules it and no alarm of the sender's comes along. It keeps the
  sender's `UID`, by which the card finds it in the calendars of every
  account; an event some calendar holds gets no second copy, which maild
  checks in the transaction that stores it. Every other method is refused with `conflict`.
  The card's `canAdd` says when the method would succeed.
- Whether a provider schedules is in its profile, else not.
- An organizer's or attendee's address is its `mailto:` value, else its
  `EMAIL` parameter: iCloud writes the account's own addresses as its
  principal URL with the address there (ADR-0035).

### People in mail

- Contact cards: `people.card {email}` returns the person, their addresses
  and phones, the last messages with them (a search), and their upcoming
  events (instances with them as attendee).
- Autocomplete ranks contacts first, then seen addresses, by how recently
  and often the user wrote to them.
- "Add to Contacts" creates a vCard 3.0 (Google and iCloud both accept it)
  in the account's default address book with `dav.put` and
  `If-None-Match: *`.

### Editing

M5.5 ([plan 0009](../plans/0009-m5.5-edit-events-and-contacts.md)) makes
contacts and events writable through `people.create`, `update`, `delete`,
`setPhoto` and `restore`, and `calendar.create`, `update`, `delete` and
`restore`.

- **Patches.** A method checks the object is writable (`conflict` for a
  read-only account, address book or calendar), applies the fields to
  the stored source (`vcardx.Patch` and `NewCard`; `calendar.PatchEvent`
  and `NewEvent`), stores the result and its index, records the restore,
  and queues the op, all in one transaction with `people.changed` or
  `calendar.changed`. Then it kicks the account's pass. An event's
  instances are expanded again in that transaction, so the views move at
  once.
- **Stale saves** (ADR-0081). An update can carry `shown`, what the editor
  showed for the fields it sets. The method compares it with the event,
  contact or task here (`internal/engine/shown.go`), and refuses the save
  with `conflict` when one of those fields differs: nothing is stored or
  queued. Without `shown` nothing is compared. A photo is compared with the
  contact's own, from `people.contactPhoto`; `people.photo` gives the
  person's, which can be another contact's. `unshown` guards what a contact's
  save replaces and its fields do not show, such as a second note.
- **The op's payload.** An edit's `put` holds `{"changes": [fields…],
  "base": {"<component>/<PROPERTY>": [lines…]}}`. A component is `VCARD`,
  or `VEVENT` with the occurrence's `RECURRENCE-ID` (`VEVENT` alone for
  the master). The base holds each touched property's unfolded lines as
  the source had them before the first change; a list change also counts
  the card's `X-ABLabel` lines. A second edit while the op waits appends
  its fields, and its base for properties not yet in it. A restore's put
  is `{"whole": true}`, which is never applied again. A contact's delete
  carries `{"name": …}` for the app should the server refuse it.
- **During a write.** An edit made while its object's put is in flight
  is not added to that put, which sends the source as it was when it
  began. When the put is answered and the local source has changed since,
  the change is not done: it and the waiting changes made on the same
  version move to the version the put left (its href and ETag), the local
  source stays, and the next pass writes what is left (found by the 3b
  write session, 2026-10-16).
- **After a 412**, the pass fetches the object (`GET`). When every base
  entry matches the server's lines, it applies the changes in order to
  the server's source, stores that with the server's ETag, and puts it
  again: three attempts, then as below. Otherwise it stores the server's
  version, drops the op, and emits `people.refused` or `calendar.refused`
  with reason `changed`. A 404 emits reason `deleted` and removes the
  local object; other 4xx answers emit `refused`. A contact delete
  refused with 412 lists the address book again, which brings the
  server's version back, and emits `changed`.
- **Restores** (`pim_restores`, a row per write with an opaque ID, the
  account and when; `pim_restore_objects`, a row per object it touched,
  with the collection, href, UID and the source before, or NULL when the
  write created the object). `restore` queues a `put` of each kept
  source on the object's current ETag, deletes the created ones, and
  drops the row. A deleted object whose delete still waits gets that
  delete cancelled and its source put back on the server's ETag; one
  whose delete was written is created again under a new name with
  `If-None-Match: *`, keeping its UID, since Google refuses the deleted
  name (found by Phase 2's check, 2026-10-14). An event's kept source
  goes back with every VEVENT's `SEQUENCE` one past the highest on the
  version it replaces, since Google refuses a `SEQUENCE` that goes back
  (409; found by Phase 4's check, 2026-10-14). On a Gmail account it also
  keeps, as a plain occurrence (`calendar.KeepOverrides`), each exception
  the server has and the kept source does not: Google keeps an exception
  a PUT leaves out, so undoing This Event resets the exception instead.
  Rows older than a day are dropped by the pass. The tables come with Phase
  2's migration.
- **Contacts.** `vcardx.Patch` writes in the source card's version (3.0 or
  4.0). Lists that stay the same length or grow still map onto source
  lines by position (ADR-0030). For email, duplicates count as one after
  trimming whitespace and folding case. When a list shrinks
  ([ADR-0088](../adr/0088-match-vcard-rows-when-a-contact-list-shrinks.md)),
  the patcher matches by value and label, then by value alone, then by
  label and position within unmatched gaps. This keeps metadata such as
  `PREF` with distinguishable surviving rows. On this path, deleting a
  row leaves its group's `X-AB*` lines if another non-`X-AB*` property
  still uses the group. Lists have no row IDs, so an edit can still look
  like a replacement; when the matches would leave rows out of order,
  the patcher uses position instead.
  A new contact is a vCard 3.0, `<uid>.vcf` in the address book. `setPhoto`
  writes `PHOTO` in the card's version: a JPEG or PNG of at most 256 KB,
  which the app has scaled to at most 512 × 512.
- **Events.** `calendar.PatchEvent` changes a single event or a series'
  master; `calendar.PatchOccurrence` and `DeleteOccurrence` change one
  occurrence of a series in its scope (ADR-0031):
  - **This Event** patches the occurrence's override, made from the
    master when it has none; a delete adds an `EXDATE` and drops the
    override.
  - **All Events** patches the master from the occurrence edited. The
    editor sends only the fields that changed, and new times are the
    occurrence's: the series moves as that occurrence does, each time
    keeping its days and clock from the occurrence's original start in the
    series' zone, so a 09:00 series moved to 10:00 is at 10:00 on both
    sides of a DST change. Its `EXDATE`s, `RDATE`s, overrides and an
    `UNTIL` move with it. An override takes each changed value it still
    shared with the old master, and the new times when its own were its
    occurrence's; what was changed for it alone stays. A new rule drops
    the overrides and `EXDATE`s that no longer name an occurrence.
  - **All Future Events** splits the series: the old object ends a second
    (or a day) before the occurrence, and a new object under a new UID
    starts there with the change, the rule's remaining `COUNT` or its
    `UNTIL`, and the later `RDATE`s, `EXDATE`s and overrides. Its creation
    is a put of its own. From the first occurrence it is All Events, and
    a delete deletes the object (`calendar.ErrWholeSeries`);
    `CalendarEvent.first` tells the app which occurrence that is.

  A new event is `<uid>.ics` in its calendar, with the generated
  `VTIMEZONE` of its zone (`calendar.VTimezone`, ADR-0033), `DTSTAMP`,
  `CREATED`, `LAST-MODIFIED` and `SEQUENCE:0`. Alerts are `VALARM`s with
  `ACTION:DISPLAY` and a relative `TRIGGER`: the fields replace the
  event's `DISPLAY` and `AUDIO` alarms (the ones Calendar shows) and keep
  its `EMAIL` alarms, which are the server's. An event put's payload is
  `{"event": [edits…], "base": {…}}`, each edit the occurrence, scope and
  fields (or a delete of occurrences). For a single event the base keys
  are `VEVENT/<PROPERTY>` for the properties the edits touch; for a series
  they are every VEVENT's (`VEVENT;RECURRENCE-ID=<key>/<PROPERTY>`)
  touched properties and its shape (`DTSTART`, `DTEND`, `DURATION`,
  `RRULE`, `RDATE`, `EXDATE`, `RECURRENCE-ID`), and `VEVENTS`, the list of
  its VEVENTs. A 412 applies the edits again with the calendar package
  when the base fits. A move to another calendar is a `put` there and a
  `delete` here, whose payload names the put (`{"after": <op id>}`): the
  delete waits while the put is queued; when the server refuses the put,
  the delete is dropped, the old calendar is listed in full again, which
  brings the event back, and `calendar.refused` says so.
- **The app** (docs/specs/pim-ui.md): the event pane's Edit opens the
  event editor window (`open_event`), and its Delete deletes through the scope sheet for an occurrence of a
  series. The editor edits a draft (`lib/eventDraft.ts`), sends
  `calendar.create`, or `calendar.update` with the changed fields after
  the scope sheet, and turns repeat presets and the Custom Repeat sheet
  into `RRULE`s (`lib/repeat.ts`). Dragging in the views (Phase 4) moves
  and resizes occurrences in 15-minute steps of the app's wall time and
  by days (`lib/eventDrag.ts`); a drop is one `calendar.update` in the
  event's zone, after the scope sheet for a series, and a range drawn
  across empty time opens the editor. Every write's restore goes on its
  module's undo list (`app/pimUndo.ts`), which Ctrl+Z pops into
  `calendar.restore` or `people.restore`; the editor window announces its
  writes to the main window's list.
- **Invitations as organizer** (ADR-0035, Phase 5 of the plan): only in
  a calendar whose provider schedules organizer copies
  (`providers.DAV.SchedulesOrganizer`: Google and iCloud), which
  `Collection.invites` reports; elsewhere invitees are `invalidParams`.
  `EventFields.attendees` replaces the invitees. maild writes
  `ORGANIZER` (the account's default identity) and the `ATTENDEE` lines
  without `SCHEDULE-AGENT`, through the calendar package as one more
  property of the scopes, and sends no mail: the server tells the
  invitees. Before each write (create, update, delete, restore) maild
  compares the events of the objects before and after it, and works out
  what the server will send: invitations to invitees added (or to all,
  for a new event or a restored delete), updates to all when something
  they see changed (title, location, notes, times, recurrence, status,
  or an occurrence added or removed), cancellations to invitees removed
  (or to all, for a delete). Without `notify: true` such a write fails
  with `notifyRequired`, whose data is that `InviteNotice`, and the app
  asks and repeats it; nothing is written until then. `notify: false` is
  `invalidParams`, since neither server can be kept quiet. An event with
  invitees in such a calendar does not move to another. Invitees' answers reach the
  organizer's copy through the server. maild mailing iTIP itself, for
  servers that do not schedule, is Later.

### Kept copies

A new item whose creation fails for good (refused, or the fifth try
failed), or which the server took and then answers 404 for, has a
copy stored first in `kept_copies` ([ADR-0080](../adr/0080-keep-a-copy-of-an-item-that-was-not-saved.md)),
in `failed`, `giveWay` and `keep` (`internal/pimsync`): the
account, the collection's name, the kind, title, date, last error and the
item's source as it is here then, with the edits made while it waited. A
Google task's source is a VTODO of its title, notes, due date and whether
it is completed. A series has the title and date of the series, not of a
changed occurrence.
An item the user deleted meanwhile has no copy, nor has an invitation the
user declined in Outlook, which takes it off the calendar itself.

An edit or a delete that fails for good leaves a row too (`change`): an
edit's source is the item with the edit in it, a delete's is empty. When
the server no longer lists a calendar, address book or task list,
`replaceCollections` keeps a copy of each item with a creation or an edit
waiting in it.

A change that has waited 15 minutes (`Config.Late`) gets a row with its
`op_id` and no source. `watchLate`, one loop for all accounts, looks every
minute and sends nothing, so it also tells of an account that cannot sign
in or has the service off. Of an item with several
waiting changes only the oldest is told. The row goes when the change ends
or its item is deleted here (`dropLateNotices`). Dismissing it only hides
it (`dismissed`), so that the change is not told again while it waits.

- The copy is apart from `objects` and `pim_ops`: nothing sends, syncs or
  edits it, and the queue and its requests are the same with it.
- `kept.list` returns the copies without their sources, `kept.save` writes
  one's source to a file, and `kept.dismiss` dismisses one. An ID is never
  used again. `kept.changed` (durable) follows a new row, a dismissal and the
  end of a late change.
  The title, collection's name and error are stored as valid UTF-8 of
  about 500 bytes at most, so that `kept.list` can always send them; the
  source is stored whole.
- A copy never keeps a change from finishing. When the transaction with
  the copy fails (a full disk), it runs again without it (`finishing`) and
  a warning is logged: the item is then removed without a copy, and a
  creation the server took is not sent again.
- A creation is also how an undone delete, a split series' second part and
  a move to another calendar reach the server, so those leave copies too.

### Tasks

- Google Tasks: lists, tasks with notes, a due date (Google keeps the date
  only), completion, and subtasks (`parent`); a task created from a message
  in Gmail carries a link to its thread, which Frostmail opens by
  `X-GM-THRID`.
- CalDAV tasks (VTODO) on servers that have them, in the same table.
- iCloud has none Frostmail can reach (ADR-0017): since iOS 13 Reminders
  keeps its lists where only Apple's apps reach them. iCloud's CalDAV
  still lists the lists left from before the upgrade, frozen and named
  with "⚠️"; a reminder made today never appears in them (probed
  read-only on the user's account, 2026-10-10: the lists' `getctag`
  stayed the same across a new reminder). The provider profile says so
  (`DAV.NoTasks`), `account.services` returns it as the tasks service's
  `reason`, and Settings shows it under the account's services.
- Create, edit, complete and delete are in scope from the start: a task
  list that cannot be ticked is not one.
- **Google lists and tasks.** A task list is a `tasklist` collection (its
  href the list's ID); a task is an `objects` row of kind `gtask` (its href
  the task's ID, `raw` the task's JSON as sent, the ETag its `etag`),
  through `internal/gtasks`. A list's sync token is the `updated` of the
  newest task seen; `updatedMin` is inclusive, so that task comes again and
  is stored again unchanged. A deleted task removes its object; a list gone
  from `tasklists.list` removes its collection.
- **CalDAV lists.** With tasks on, a DAV account's calendar collections
  that support VTODO are also `tasklist` collections (the same href). A
  task list stores every object of the collection, so ETags stay
  comparable, and indexes only its VTODOs; the calendar of the same href
  indexes only events. Tasks has its own `account_services` row and home.
- **The index.** One `tasks` row per task object: Google's ID or the
  VTODO's `UID`, the parent (`parent`, or `RELATED-TO` with `RELTYPE=PARENT`
  or none), title, notes, the due date (a VTODO's `DUE` date-time is read
  as its date in maild's zone; its time stays in the source), completion
  (`status: completed`, or `STATUS:COMPLETED` or a `COMPLETED` time) and
  when, the position (Google's `position`; Apple's `X-APPLE-SORT-ORDER`),
  and for a task made from Gmail the thread its `email` link names. A
  task's ID in the API is its object's ID.
- **Order.** Lists in collection order; in a list, parents by position
  (text), then those without one by title, each parent followed by its
  subtasks the same way.
- **Writes.** Google tasks change through `tasks.insert`, `tasks.patch` and
  `tasks.delete` ops whose payload is the change (`gtasks.Fields`, and the
  parent for an insert); the object's JSON is patched at once and replaced
  by the server's answer. A new Google task waits as `local-<uuid>` until
  its insert names it; its subtasks and later changes follow the new ID.
  CalDAV tasks change through `put` and `delete` ops whose source
  `internal/calendar` patches (`SUMMARY`, `DESCRIPTION`, `DUE`, `STATUS`,
  `COMPLETED`, `PERCENT-COMPLETE`), with golden tests. Rescheduling keeps a
  timed due's clock and zone, and picks the date in maild's zone. It
  moves `DTSTART` if necessary to keep it before `DUE` and replaces any
  `DURATION` with the explicit due. An edit that would move the start of
  a repeating task is refused rather than shifting its recurrence.
  A new task is `<uid>.ics` in its list, with `RELATED-TO` for a parent. A
  put waiting for an object writes its source as it is when it runs, so
  edits made before the pass add no ops. Deleting a task deletes its subtasks: Google
  takes them with the parent's `tasks.delete`; CalDAV gets a delete per
  object, on its ETag. A task the server never had is only dropped, with
  its waiting ops.

### Testing

- `internal/davtest`: an in-process CalDAV and CardDAV server with memory
  collections, sync tokens, ETags and hooks for other clients' changes, as
  `imapxtest` is for IMAP; `davx` is tested against it.
- A fake Tasks server (`httptest`) for `internal/gtasks`.
- Golden tests for every patch function (ADR-0018): source in, source out.
- Radicale in the `frostmail-mailtest` container for integration tests
  (`make engine-it`).
- Recordings of Google's and iCloud's DAV and Google's Tasks sessions
  (`MAILD_DAV_TRACE`, `internal/httprec`), scrubbed by `tools/davrec` and
  replayed in `internal/pimsync/replay_test.go` (testing.md, DAV and Tasks
  recordings).
- `internal/graphtest`: an in-process Microsoft Graph with calendars,
  contact folders, paged delta rounds, series with their exceptions,
  photos and other clients' changes, for `internal/pimsync/graph_test.go`.
  The derivations have golden tests in `internal/graph`, run through
  `calendar.Parse` and `Expand` and `vcardx.Parse`. A scrubbed recording
  of the user's Outlook.com account replays in `graph_replay_test.go`;
  `davrec` scrubs Graph's names, addresses, subjects, bodies, notes,
  numbers and links.

#### Planned: invitation cases

Not built. These are test cases for the change that builds
[ADR-0078](../adr/0078-follow-the-organizers-changes-to-a-meeting.md), not
decisions: its decisions and invariants set the expected result. A result that
goes beyond the ADR is a proposal for that change's review.

Who sent it, and for whom:

- **S1** The sender check fails: a request warns and keeps its buttons; a
  cancel warns and changes nothing.
- **S2** `From` is not the organizer: as S1, and the card shows the address
  the reply goes to before the user answers.
- **S3** The user answers a request that failed the check, then perhaps undoes
  the reply: its `SEQUENCE` must not make the organizer's real messages look
  old.
- **S4** The message has no `Authentication-Results`: the check has not failed.
  If it has one, the first counts, whoever added it.
- **S5** The calendar has the `UID` from another organizer: the message changes
  nothing and has no buttons.
- **S6** The user is not an `ATTENDEE`, organizes the meeting, or has a
  read-only account or calendar: no buttons, the card says why, and
  `calendar.respond` refuses.
- **S7** The organizer's genuine `CANCEL` names only other attendees (RFC 5546
  §3.2.5): the user's accepted meeting stays as it is.
- **S8** An update invites another of the user's addresses: the answer is kept,
  and the user can see that nobody was told for the new address.

Order and versions:

- **V1** An older request or cancel arrives after a newer one: it changes
  nothing, and its card says it is out of date, without buttons.
- **V2** The same messages in any order end in the same calendar and cards,
  also with an equal `SEQUENCE`, an equal `DTSTAMP`, or either missing.
- **V3** A cancel and a request have the same `SEQUENCE`, including an
  organizer who invites again without raising it.
- **V4** The copy's `SEQUENCE` is not the organizer's: maild and iCloud raise
  it, and Outlook's copy has none.
- **V5** An old message arrives late, just after the update that starts keeping
  versions.
- **V6** The `put` gets a 412: the retry decides again from the new copy.
- **V7** The card, `calendar.respond`, the arrival of the mail and a retry agree
  about the same message.

Series:

- **R1** One occurrence changes: it joins the series' object, one object per
  `UID`.
- **R2** One occurrence without its own answer gets a new room (the series'
  answer stays) or a new time (it asks).
- **R3** One occurrence is cancelled: it stays visible, marked, unless the
  server removes it (C3).
- **R4** A series update or cancel meets older and newer messages about one
  occurrence.

Answers:

- **A1** A new time or repeat pattern asks again and shows both times; a new
  room, text or guest list does not ask.
- **A2** A cancelled meeting is called again, also at the same time: it asks,
  and the answer is sent even when it is the one given before the cancel.
- **A3** The user answers in another client, also after a cancel and a new
  invitation: that answer is kept. One given for the old time is not taken for
  the new time.
- **A4** The server resets the answer to `NEEDS-ACTION` after a change of only
  the room: the user's answer is not lost.
- **A5** Undo Send on a reply: the user's answer is not cleared silently, the
  card does not claim the organizer was told, and the same answer again is
  sent.
- **A6** The reply fails, or the server refuses the `put`: as A5, unless the
  organizer was already told; then the same answer is not sent again.
- **A7** A meeting moved, the server's copy has the new time but still says
  `ACCEPTED`, and the user accepts again: the answer reaches the organizer, or
  the card says it did not. Today nothing is sent and nothing says so.
- **A8** The same answer again, without a note, once the organizer was told:
  nothing is sent. Today a decline without a stored copy is mailed each time.
- **A9** The same answer again with a note: the note is new content, so where
  maild mails the reply, it mails a second `REPLY`, as today.
- **A10** A note where the server replies: it is not passed on today; the user
  must be able to see that.
- **A11** The user deleted the accepted meeting: an update that keeps the time
  and repeat pattern neither brings it back nor asks. One that changes either
  asks, and the meeting comes back only when the user accepts.
- **A12** A cancelled meeting: its mails show it as cancelled, without buttons,
  until it is called again (A2).

The calendar copy:

- **C1** A copy maild keeps follows a move and a cancel (it stays, with
  `STATUS:CANCELLED`), and keeps the user's alarms and edits made in other apps.
- **C2** Where the server schedules, it applies the organizer's changes and
  maild writes only the answer.
- **C3** A server removes the cancelled meeting from the calendar: maild does
  not put it back, and its mail shows it as cancelled.
- **C4** The server's copy is behind the mail (time, pattern, occurrence, title,
  room, `SEQUENCE`): the old version is not answered as the new one, and the
  card says so if a sync does not help. Rewritten text or guests are no
  difference; a server that always rewrites the title or room, or an organizer
  who changes a meeting without mail, must not block the answer silently.
- **C5** Outlook's copy: when it has attendees but not the account's address,
  and the user is not the organizer, `people` in `internal/graph/source.go`
  adds that address, if known, as an `ATTENDEE`. `Answer` in
  `internal/graph/writes.go` cannot name an address. A stale copy is never
  answered for the wrong address, also when it is found by `UID` at the write.
- **C6** The server that schedules has no copy: Accept and Maybe go as
  [ADR-0022](../adr/0022-mail-the-reply-the-server-will-not-send.md) says; when
  Outlook has none, the refusal is shown and no answer is claimed. A decline is
  mailed today, and may be a second reply when the server removed the meeting
  after a decline in another client.
- **C7** A meeting known only from the calendar (`eventId`) is answered as the
  copy has it.
- **C8** An answer sets `PARTSTAT` and removes `RSVP`, and changes nothing else
  on the `ATTENDEE` line.

Who replies:

- **P1** One answer goes by the server or by mail, never both, and names the
  version answered.
- **P2** A copy carries `SCHEDULE-AGENT=CLIENT`, set by maild or by another
  client: ADR-0022's rule stays, and maild mails the reply. Dropping the rule
  could leave an answer with nobody told; keeping it could send two if a server
  ignores the parameter, which is not checked for an attendee's copy.
- **P3** iCloud: a copy it delivered, one maild created, and one maild created
  before it kept a record.

## Operational notes

- `mailctl verify` grows a check per service: hrefs and ETags on the
  server against the store, changing nothing. It asks for what it finds
  missing locally and leaves out what the server cannot serve (Google's
  listing keeps objects its sync calls deleted).
- Google's sync-collection also calls some objects deleted that its
  listing, a multiget and a GET do serve and Google Calendar shows: on
  the user's account in 2026-10, two single occurrences from 2020 whose
  series is gone (a VEVENT with a `RECURRENCE-ID` and no master), called
  deleted from no token as well and again whenever the occurrence
  changes. A Gmail pass asks for every object its sync calls deleted
  (above) and keeps what comes back; a multiget of Google's other
  tombstones finds nothing. Migration 0016 lists Gmail calendars again
  once to fetch those missed before. `tools/davprobe` compares, read-only,
  what sync-collection, `PROPFIND` and a multiget say of a collection.
- A collection whose objects fail to parse keeps the source and its
  `parse_error`, so a parser fix can rebuild the index without a resync.
- Reminders for a series far in the future come from the instances window;
  the window moves daily with the first pass of the day.
