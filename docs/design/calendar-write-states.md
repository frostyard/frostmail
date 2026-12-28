# Design: write states for contacts, events and tasks

Status: being built, in the order of the [pull requests](#pull-requests)
below. The parts that are built are called out below. The rest is the
approved target; what the app does until then is in [pim.md](pim.md#editing).
Rationale:
[ADR-0030](../adr/0030-edit-contacts-and-events-as-patches.md) (patches and
refusals), [ADR-0032](../adr/0032-undo-restores-what-a-change-replaced.md)
(undo), [ADR-0078](../adr/0078-follow-the-organizers-changes-to-a-meeting.md)
(the organizer's changes) and
[ADR-0081](../adr/0081-refuse-a-save-over-a-value-the-editor-did-not-show.md)
(the editor's values). Contracts: `schema/rpc/{people,calendar,tasks}.yaml`,
[specs/pim-ui.md](../specs/pim-ui.md).

## Overview

A change to a contact, an event or a task goes to a server that may answer
late, or not at all, while other devices change the same item. **The main
rule: only what is proven not done, or cannot do harm twice, is sent again
by itself. Everything else stops and asks.**

```
           claim                2xx
waiting ─────────► claimed ─────────────► done
   ▲  ▲               │                    ▲
   │  └───────────────┤ proven not done    │ the server names its ID
   │ Try again        ▼                    │
   └────────────── stopped ────────────────┘
waiting, stopped ─── Discard ───► discarded
```

## Design

### 1. States

One change is one request, with a random ID that is never used again. In any
state it can also be **maybe**: a request left, and its result is unknown. An
answer to another request never clears that.

| From | To | Who, when |
| --- | --- | --- |
| waiting | claimed | replay: due, and nothing in section 5 holds it |
| claimed | waiting | its attempt: proven not done, or maybe and section 3 goes on |
| claimed | stopped, done | its attempt. Stopped says "Not saved", "May be saved" (maybe) or "Saved, not linked" (section 2) |
| claimed | waiting, stopped | start-up, as the store opens, before replay or the app |
| stopped | waiting | user: Try again, for one new send; not if "not linked" |
| stopped | done | "not linked", and the server names its ID |
| waiting, stopped | discarded | user: Discard |

- **Claim.** Only a claim reads for, sends or checks a change, and an item
  has one at a time. Before the request leaves, one commit saves the attempt
  number, target, guard, exact body and *maybe*. Only that attempt can
  settle it, even if the request is cancelled. Both commits are on disk
  (`TxDurable`, not `Tx`) before anything follows.
- **Revision.** Every step raises the item's revision. A button sends the
  revisions it showed, for all items involved; if one moved, it is refused
  and the notice loads again.

### 2. Answers

A claim sends one write; the clients stop repeating it. Status, ID,
`Location` and ETag are saved before any other request. A body never changes
what a status means.

- **2xx:** done, never sent again. 202 counts only for Outlook's accept,
  decline and tentativelyAccept, as documented (Graph docs, event-decline,
  "Response"). Without an ETag, later changes wait until a read succeeds.
- **A create's 2xx without a usable ID:** stopped, "Saved, not linked". The
  copy here stays visible; what needs it waits. When the server names the ID
  (never by likeness), one transaction gives it to the item, its later edits,
  subtasks and move. Until then the user can only discard the copy here.
- **Not done:** no connection, 401, 423, 425, or a failed read before the
  write: waiting. 404 to a delete: done. 412 with no earlier maybe: an edit
  is checked anew, a create stops; else section 3. Other 4xx except 408 and
  429: stopped.
- **All else is maybe:** any other 202 (RFC 9110 §15.3.3), 408, 429, 5xx, no
  status. A Google quota 403 is a refusal.

### 3. Each write

Before every send of an edit or delete, also after a 401, the claim reads the
item. The old values as the user saw them (for a delete, the version) must
still be there; else it stops. Only "same" below skips this: the saved body
on the saved guard. A *look* is a read after a maybe, at 0, 1, 5, 15 and 60
minutes; then it stops. Done means "the server has it", not "mail went out".

| Write | Guard sent | After a maybe | Done if |
| --- | --- | --- | --- |
| CalDAV, CardDAV create | `If-None-Match: *` on a random name; one UID per collection (RFC 4791 §5.3.2.1, RFC 6352 §6.3.2.1) | same; after a 412, or on Google (repeat unverified), look | our UID at our name, and only one body was ever sent |
| CalDAV, CardDAV edit, delete | strong `If-Match` (RFC 9110 §13.1.1), edits merged into the whole object just read. No strong ETag: stop | same; after a 412, look | new values there; deleted: 404 |
| Outlook fields, delete | `If-Match` (412 seen on one account, [pim.md](pim.md#microsoft-graph)) | look | new values there; deleted: 404 |
| Outlook series, time or pattern | `If-Match`. Drops exceptions and cancellations ([pim.md](pim.md#microsoft-graph)): these must be as the user saw them, and are first saved as later changes to put back. One without a sure place in the new series: stop first | look | new values there |
| Outlook occurrence | none | look | new values there; listed as cancelled |
| Outlook answer (mails) | none | look | 202. Without it: answer shown; gone: stop |
| Outlook photo | none | stop | never (re-encoded) |
| Google task edit, delete | none. Delete takes the subtasks: they must be unchanged too | look | new values there; gone |
| Outlook, Google task create | events: `transactionId`, unverified for how long | stop | never |

Anything else (our UID elsewhere, equal content, a missing item) proves
nothing: stop. Undo obeys all this.

### 4. Buttons

Claimed, done and discarded changes take none.

- **Try again**, waiting: changes only the due time. Stopped: the next claim
  reads again. Old values still there: sends. Changed: shows the server's
  version and asks "Replace it?"; a yes holds for that version only. After a
  maybe it warns that a create may make a second copy, or an answer mail
  twice.
- **Discard** lists every change that ends with it, warns if maybe, and ends
  exactly those. A new item goes to the safety copies; after a maybe, the
  item is read again.
- **Delete** of a never-sent create discards it; of a stopped maybe-create
  too, warning that a copy may be on the server. **Undo** of a never-sent
  change withdraws it; of a stopped one it is refused. Both wait for a claim
  to end.

### 5. Order and the copy shown

- A change names those it needs *done* first: earlier ones on its item, a
  parent task's create, the series before its occurrences, a move's create.
  All parts are saved before the first is sent. Ended rows stay a day and
  while named.
- Only one of these is soft: later edits and deletes may pass their item's
  stopped edit if it is not maybe, as their own old values protect them. An
  unreadable edit stops at once.
- The server's copy is stored apart; the app shows it with waiting changes on
  top. A stopped edit leaves the view and stays readable in the notice; a
  stopped create stays visible.
- One function takes in every server copy, from a reply, read or listing. In
  one transaction it replaces the server's copy, joins rows with the same
  server ID, puts waiting changes back on top and sends the changed event. It
  never ends a change. A read older than the item's revision is dropped and
  its cursor not saved, so it is read again.
- **Saving compares what the editor showed with the copy here.** A field
  differs: the save is refused and the draft kept.

The last rule is built (PR 3):

- `calendar.update`, `people.update`, `people.setPhoto` and `tasks.update`
  take `shown`: what the editor showed for the fields it sets.
  `internal/engine/shown.go` compares each with what the API gives now, and
  answers `conflict`, which names the fields, when one differs. Nothing is
  written or queued. A field that is set but missing from `shown` is
  `invalidParams`, a task's completion too; an event's times count as one
  field. A photo is compared with the contact's own (`people.contactPhoto`),
  which the save replaces, not with the one its person shows.
  A save of a contact's field replaces every entry the vCard has of it, also
  a second note or an unreadable birthday, which no editor shows.
  `Contact.unshown` and `ContactPhoto.unshown` name those with a digest
  (`internal/vcardx/unshown.go`), and the save is refused when they changed.
- The comparison is with what was read no earlier than the object the write
  patches. A sync pass that replaces the object before the write commits
  makes both start again (`retryWrite`), so no change falls between them.
- A field that changed elsewhere and that the save does not set is no reason
  to refuse. Both changes are kept.
- A caller without `shown` (`mailctl`, a drag in the calendar, a task's tick)
  writes as before.
- The editors keep the values they opened with, beside the draft: a refresh
  replaces neither, nor does the answer to a save, which can hold another
  device's change. After a save the values shown are those it sent. The
  event window and the contact editor stay open on a refusal. The task pane
  saves each field as it is left, one save of a field at a time
  (`lib/taskDrafts.ts`). A refused draft stays with its task, also after the
  user goes to another, until the user discards it
  ([specs/pim-ui.md](../specs/pim-ui.md#task-pane-taskpane)).
- The check runs when the user saves. The one before each send is section 3's.

### 6. Moves

Create, read, delete. The source is deleted, on its old guard, only if the
copy at our name (or returned ID) equals all we sent, occurrences included.
Else, or if the delete stops, both stay and the user is asked. Before the
create is claimed, moving on replaces it and the delete's link in one
transaction; moving back withdraws both. Later moves wait. Discarding the
create discards the delete.

### 7. Upgrade

Tasks, contacts and events switch separately, each in one transaction at
start-up, so each has one replay owner (`maild.lock`). Rows are copied whole:
source, target, guard, payload, old `transactionId`; the old table stays as a
record. An older maild refuses the database: no way back.

- Every row is maybe, and none is sent by itself: the old table doesn't
  record what was sent and can pair old content with a new ETag. After a
  look, a row (*failed* too) is done only if the server has its whole source;
  else it stops, even if hidden.
- Try again always asks, showing the server's version, and sends only the
  edits the old table recorded; with none recorded, the yes is for the whole
  item. A combined Outlook row becomes one change per request.
- A move's delete follows section 6 only if its create is still queued with
  the same UID. Else the source stays, with a notice of a possible duplicate.

### 8. Removed meetings

Per account, UID, occurrence and organizer, maild keeps the highest
`SEQUENCE` and times of a copy that sync removed, alone or with its calendar,
unless a change was waiting. A local delete clears it. With no live copy, the
card and the transaction that queues the answer refuse only a lower
`SEQUENCE` with another time. A copy whose `SEQUENCE` Frostmail raised is no
evidence.

### Pull requests

| PR | Turns on | Still held back | Test |
| --- | --- | --- | --- |
| 1 Old invitations | section 8 | Outlook | a removed copy; an Undo-raised copy |
| 2 Answer kept | Photo-free Outlook contact creates only | All other write rows | 403 after a create: one contact; held rows unchanged |
| 3 Editor's values | stale save refused | check when sending | same field changed elsewhere |
| 4 Notice, no buttons | late, failed changes | wake-ups send nothing | maild: deadline to notice, no account event |
| 5 Server's copy | section 5's one function | rows already queued | edit during a listing; old cursor |
| 6 New queue (planned) | nothing yet | all | crash at each step; stale button |
| 7 Tasks (planned) | sections 1 to 5, 7 | contacts, events | lost create; subtask added during a 401 |
| 8 Contacts (planned) | the same | events | old row, newer server field; photo gets a 503 |
| 9 Events (planned) | all, with moves | nothing | A→B→A→C; old move without its create; new or unplaceable exception |

**Notice, no buttons:** Built on the safety copies' notice
([pim.md](pim.md#kept-copies)).

**Answer kept, in part:** For an Outlook contact created without a photo,
maild commits the successful POST's status, ID, Location and ETag to the
existing row before reading the contact back. Replay does not send a POST
again once its answer is kept. A 404 uses the existing safety-copy path.
If the answer names no usable ID, maild keeps the local copy and does not
match it by likeness. An absent response is not a kept answer. A 202 uses
the existing create and read-back handling. The remaining write rows are
left for later.

## Operational notes

What this design cannot prevent:

- **L1** Lost creates in Outlook and Google Tasks, and lost photos, need the
  user; so does a 429 there.
- **L2** Without a guard, a change made between our read and our write is
  lost; so is a new subtask (Google delete) or exception (Outlook series).
- **L3** After a lost answer, mail may go out twice or not at all.
- **L4** A new CalDAV or CardDAV item deleted elsewhere before our repeat
  comes back. A move's copy can vanish before the source goes.
- **L5** Outlook has no organizer `SEQUENCE`, and another device may raise
  one. Without evidence the invitation can be answered.

## References

- Rationale: [ADR-0030](../adr/0030-edit-contacts-and-events-as-patches.md),
  [ADR-0032](../adr/0032-undo-restores-what-a-change-replaced.md),
  [ADR-0077](../adr/0077-sync-outbox-handoffs-to-disk.md) (`TxDurable`),
  [ADR-0078](../adr/0078-follow-the-organizers-changes-to-a-meeting.md),
  [ADR-0081](../adr/0081-refuse-a-save-over-a-value-the-editor-did-not-show.md)
- Contracts: [specs/pim-ui.md](../specs/pim-ui.md),
  [specs/rpc-api.md](../specs/rpc-api.md)
- Context: [pim.md](pim.md)
- Built in: the [pull requests](#pull-requests) above; the writes they change
  came with [plan 0009](../plans/0009-m5.5-edit-events-and-contacts.md)
