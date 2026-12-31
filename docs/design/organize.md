# Design: organizing mail

Living document. Rationale: [ADR-0023](../adr/0023-one-condition-language-for-smart-mailboxes-and-rules.md),
[ADR-0024](../adr/0024-rules-run-in-maild-on-new-mail.md),
[ADR-0025](../adr/0025-maild-keeps-send-later-remind-me-and-undo-send.md),
[ADR-0026](../adr/0026-preferences-live-in-maild.md).
Contracts: [specs/rpc-api.md](../specs/rpc-api.md) (`settings.*`, `vip.*`,
`smart.*`, `rule.*`, `message.remind`),
[specs/organize-ui.md](../specs/organize-ui.md),
[specs/parity.md](../specs/parity.md).

## Overview

Mail.app's ways of organizing mail, kept by maild: conditions, and what is
built on them (smart mailboxes, rules, filters, the notification scope);
VIPs and flag names; Remind Me. Everything here is maild's, on this
machine, and works with the app closed.

```
Conditions ──compile (store)──► SQL predicate ──┬─► view (smart mailbox, Flagged color, VIPs, filter)
                                                ├─► rules over waiting mail (mailsync, before announce)
                                                └─► notification scope (announce)
```

## Conditions

A `Conditions` is `match` (`all` or `any`) and a list of `Condition`s
`{field, op, value}`. `value` is a string; what it holds depends on the
field. maild checks every condition when a smart mailbox or rule is saved
(`invalidParams` names the first bad one). The store compiles conditions
into one predicate over `messages m` each time a view or rule needs it
(`store.CompileConditions`), so relative dates use the current day in
`time.Local`.

### Fields and operators

Field and operator names are single lowercase words, as the IDL's enums
require.

| Field | Ops | Value | SQL |
| --- | --- | --- | --- |
| `from` | `contains`, `notcontains` | words | FTS `from_text` |
| `from` | `is`, `begins`, `ends` | text | `from_addr` or `from_name`, case-insensitive |
| `to`, `cc` | `contains`, `is`, `begins`, `ends` | text | any address or name in `to_json` or `cc_json` |
| `recipient` | `contains`, `notcontains` | words | FTS `to_text` (To and Cc) |
| `tome`, `ccme` | `is` | `true`, `false` | an address of the account's identities in `to_json` or `cc_json` |
| `subject` | `contains`, `notcontains` | words | FTS `subject` |
| `subject` | `is`, `begins`, `ends` | text | `subject`, case-insensitive |
| `content` | `contains`, `notcontains` | words | FTS, every column |
| `filename` | `contains`, `notcontains` | words | FTS `attachment_names` |
| `listid` | `contains`, `is` | text | `list_id` |
| `account` | `is`, `isnot`, `anyof` | account IDs | `m.account_id` |
| `mailbox` | `is`, `isnot`, `anyof` | mailbox IDs | a membership |
| `role` | `is`, `isnot`, `anyof` | mailbox roles | a membership in a mailbox of the role |
| `received`, `sent` | `today`, `yesterday`, `thisweek`, `thismonth`, `thisyear` | none | the arrival date (`internal_date`) or the `Date` header |
| `received`, `sent` | `within`, `notwithin` | `N` and `d`, `w`, `m` or `y` (`7d`) | since the start of the day N days (weeks, 30-day months, 365-day years) ago |
| `received`, `sent` | `on`, `since`, `before` | `YYYY-MM-DD` | that day; from that day; before that day |
| `unread`, `flagged`, `attachments` | `is` | `true`, `false` | `seen`, `flagged`, `has_attachments` |
| `color` | `is`, `isnot`, `anyof` | 1–7 | flagged with that color |
| `vip` | `is` | `true`, `false` | `from_addr` in `vips` |
| `contact` | `is` | `true`, `false` | `from_addr` in `contact_emails` |
| `reminder` | `is` | `true`, `false` | a row in `message_reminders` |

- "Words" are as in the search language: each word a prefix match, all of
  them required, and a value in double quotes a phrase.
- `anyof` takes IDs, roles or colors separated by commas.
- Weeks start on Monday. "This month" and "this year" are calendar ones.
- `isnot` and `notcontains` include messages with no value at all (no
  Cc, no attachment names).
- A condition naming an account or mailbox that no longer exists matches
  nothing.

### From a search

`search.ToConditions(q)` turns a parsed search into conditions with
`match: all`, exactly: a bare word or phrase is `content contains`;
`from:`, `subject:` and `filename:` are their fields' `contains`; `to:`
and `cc:` are `recipient contains`; a negated term is `notcontains`;
`is:` and `has:` are `unread`, `flagged` and `attachments`; `in:` roles
are one `role anyof`; `after:`, `before:` and `on:` are `received
since`, `before` and `on`; `newer_than:` and `older_than:` are
`received within` and `notwithin`. A search scoped to one mailbox adds
`mailbox is`. The smart mailbox it saves includes Trash and Sent, as the
search does.

## Views

`ViewQuery` gains `conditions`, `filter` (more conditions that must also
hold: the filter bar's, beside a source's own) and `smartMailboxId`;
`store.ViewFilter` gains all three. `ViewIDs` adds the compiled predicate to its other conditions
and, for a smart mailbox, reads its row each time, so an edit shows at the
next recompute. Besides the commits that touch an account's messages,
the view manager recomputes every view with conditions when VIPs, people,
smart mailboxes or settings change, and at local midnight.

`view.count {queries}` counts what each query lists, messages and unread
ones, without opening views (`store.CountView`); the sidebar counts its
built-in sources with it. `store.MatchingIDs` runs conditions over given
messages, and `store.FilterIDs` a whole view filter (a smart mailbox's
included), for rules and the notification scope.

The sidebar's built-in sources are conditions too: Flagged's color rows
are `color is N`, VIPs is `vip is true`, one VIP is `from is
<address>` (each of a person's addresses, `any`), and Remind Me is
`reminder is true`.

## Smart mailboxes

`smart_mailboxes (id, name, position, conditions_json, include_trash,
include_sent)`, the conditions as JSON with a version. `smart.list`,
`create`, `update`, `delete` and `move` (position, the others moving
along); `smart.changed`. Unless a smart mailbox includes them, messages in
a Trash or a Sent mailbox (by role) are left out; on Gmail, where sent
mail is also in All Mail, that is still the Sent label. A view of a smart
mailbox (`ViewQuery.smartMailboxId`) reads its row at every recompute, so
an edit shows at once, and `smart.list` counts its unread messages.
`smart.fromSearch {text, mailboxId, role}` is `search.ToConditions`, with
`mailbox is` for a search scoped to one mailbox or `role is` for All Inboxes
or a unified role source, for Save as Smart Mailbox. A role already named
in the search stays in the conditions alongside the source restriction.
Deleting the smart mailbox that is the notification scope makes
the scope Inbox only.

## VIPs

`vips (address, name)`, the address lowercased. `vip.list`, `add`
(addresses, or a person's ID for each of their addresses), `remove`;
`vip.changed`. The list and the reader star a VIP sender. The VIPs
section shows one row per person People knows, else per address.

## Flags

Seven colors as `$MailFlagBit0–2` ([storage.md](storage.md)). Their names
are a setting (`Settings.flagNames`, seven strings, empty for the default
name). Flagged lists every flagged message; under it, one row per color
in use, with its count.

## Settings

`settings (key, value_json)`, read and written as one `Settings` record
by `settings.get` and `settings.set`; `settings.changed` after a change.

| Setting | Values | Default |
| --- | --- | --- |
| `undoDelay` | 0, 10, 20, 30 (seconds) | 10 |
| `notifyScope` | `inbox`, `vips`, `contacts`, `all`, `smart` | `inbox` |
| `notifySmartId` | a smart mailbox, with `notifyScope: smart` | none |
| `flagNames` | seven strings | empty (Red … Gray) |
| `favorites` | mailbox IDs, at most 50 | none |
| `blockAction` | `mark`, `trash` | `mark` |
| `previewLines` | 0 to 5 (lines of preview in the message list) | 2 |
| `textSize` | `smaller`, `default`, `larger`, `largest` (the desktop app's text size) | `default` |
| `readingFont` | `default`, `system`, `serif` (the desktop reader's on-screen font) | `default` |
| `plainTextFixedWidth` | `true` or `false` (fixed-width font in the desktop plain-text reader) | `false` |

## Notifications

The actor collects the new mail of every folder that has synced before,
not only the inbox. Then `announceNew` keeps:

1. Nothing, when the account has notifications off or is read-only.
2. Nothing of a muted conversation or from a blocked sender
   ([Mute and block](#mute-and-block)), even when a rule asks.
3. Unread messages only.
4. By the scope:
   - `inbox`: messages in the inbox (today's behavior).
   - `vips`: in the inbox, from a VIP.
   - `contacts`: in the inbox, from an address in People.
   - `all`: in any mailbox but Junk, Trash and Sent.
   - `smart`: matching the smart mailbox, in any mailbox.
5. Plus the messages a rule's Send Notification named, whatever the scope.

A smart mailbox deleted while it is the scope makes the scope `inbox`.

## Rules

`rules (id, position, name, enabled, conditions_json, actions_json)`.
`rule.list`, `create`, `update`, `delete`, `move`, `apply`;
`rule.changed`. Actions are
`{kind: move | copy | read | flag | delete | notify | stop, mailboxId,
color}`.

- **Waiting mail.** `messages.rules_waiting` is set, in the inserting
  transaction, on a message a pass stores in an inbox (`\Inbox` on Gmail)
  of a writable account, in a folder that has synced before. A partial
  index finds them.
- **The run.** In `settled`, before `announceNew`, the actor reads its
  account's waiting messages and the enabled rules. For each rule in
  order, it compiles the conditions, restricted to the messages still in
  the run, and records each match's actions. Every rule sees the messages
  as they were before the run: a rule that marks read does not stop a
  later "Unread is Yes" from matching. Stop takes the matched messages
  out of the rest of the run. Then one transaction applies every action
  through the transaction-level forms of `SetFlags`, `Move`, `Copy` and
  `Delete` (`setFlagsTx` and the rest in `internal/mailsync/ops.go`),
  queues their ops, and clears `rules_waiting` on every message it read.
  When that transaction fails, the marks are cleared on their own and the
  failure is logged: the messages stay as they came, and one bad message
  cannot hold the rules for the rest.
- **Order of actions** for one message: flags and read marks first, then
  copies, then the move or delete. The last move wins; a delete overrides
  any move. A move or copy acts only on messages of its mailbox's account.
  The ops replay in that order, and a flags op names the UIDs the messages
  had when it was queued, so the flags reach the server before the move
  and travel with the message.
- **Send Notification** puts the message in the run's announcement
  whatever the scope, and even when a move took it out of the inbox.
- **Activity** counts each message once if the committed rule run queued
  an operation for it (including a move to Trash by the blocked-sender
  setting) or requested a notification. A match alone does not count.
- **Replay first.** The actor replays queued ops before every pass, so a
  rule's move reaches the server before the inbox is reconciled again;
  otherwise the moved message's old UID would come back as new mail.
- `rule.apply {ids}` runs the same on chosen messages of writable
  accounts in one transaction, and returns how many matched a rule. A
  message of a read-only account makes it a conflict; a missing one,
  `notFound`.
- **Problems.** `rule.update` checks only the fields it changes, so a rule
  whose mailbox is gone can still be renamed or turned off. `Rule.problem`
  names the first action whose mailbox is gone; the run skips that move
  or copy.

## Remind Me

`message_reminders (message_id, remind_at)`, and `messages.list_date`,
which views order by. `list_date` is the arrival date, set by every
insert, until a reminder fires. `message.remind {ids, at}` sets (a time in
the future; a read-only account's messages are a conflict) or, with no
`at`, clears, and emits `message.changed`. Deleting a message drops its
reminder. The reminder scheduler (`internal/reminders`), at each minute,
has mailsync fire the message reminders due by now
(`Manager.FireReminders`), so one that fell due while maild was stopped
fires at its next start. For each account, one transaction:

1. deletes the reminders;
2. sets `list_date` to now;
3. moves the messages that left the inbox back to it (an op, as
   `message.move`; a label edit on Gmail), except on a read-only account;
4. emits `message.changed`.

maild then notifies, with "Reminder: " before the subject, whatever the
notification scope. `MessageSummary.remindAt` shows a pending reminder.

## Mailboxes

Mailbox operations made here (M5 Phase 6, P-102 and P-107 to P-110) work
as message actions do ([sync.md](sync.md#offline-actions)): the store
changes at once, and the server follows when the op replays.

- **Create** (`mailbox.create {accountId, name, parentId?}`): a row with
  no sync state (a label on Gmail) and an `mbcreate` op (`CREATE`; one
  the server already has is fine). The name is trimmed, 1–100
  characters, without control characters or the hierarchy delimiter (the
  parent's, else any mailbox's); a taken path, INBOX in any case, is a
  conflict.
- **Rename and move** (`mailbox.rename {id, name}`, `mailbox.move {id,
  parentId?}`): the mailbox and those inside it get their new paths and
  keep their IDs; the account's role choices follow; an `mbrename` op
  (`RENAME`, which carries the ones inside along).
- **Delete** (`mailbox.delete {id}`): the mailbox and those inside it go,
  with their messages left in no mailbox (on Gmail a label goes; its
  messages stay in All Mail), and an `mbdelete` op per mailbox, deepest
  first (`DELETE`; one the server does not have is fine).
- Rename, move and delete refuse a mailbox with a role and Gmail's
  `[Gmail]` folders, and refuse while the account has ops waiting for the
  server: those name mailboxes by path at replay, and a rename must not
  overtake them. Online they replay within a moment.
- A refused mailbox op is marked failed and wakes a full pass, whose
  listing puts the store back as the server has it.
- **Use This Mailbox For** (`mailbox.setRole {id, role}`: drafts, sent,
  junk, trash or archive): `mailbox_roles (account_id, role, path)`, which
  `ReplaceMailboxes` puts over the server's roles at every listing; the
  mailbox that had the role loses it. Gmail's mailboxes keep their roles.
- **Mark All Messages as Read** (`mailbox.markRead {id}`): in one
  transaction maild reads the mailbox's unread messages and marks them as
  `message.setFlags` marks the ones it is given: seen in the store at
  once, `message.changed` and `mailbox.changed`, and flags ops for the
  server, at most 500 messages an op. Reading inside the transaction
  keeps mail that arrives meanwhile whole: marked with the rest, or left.
  It returns how many it marked; a read-only account is a `conflict`.
- **Erase** (`mailbox.erase {id}`, a trash or junk mailbox): every message
  in it is hidden at once and expunged by one `expunge` op; it returns
  how many.
- **Favorites**: the `favorites` setting, mailbox IDs in order; a mailbox
  since deleted is left out when the settings are read.
- `pending_ops.kind` takes `mbcreate`, `mbrename` and `mbdelete`
  (migration 0012 rebuilds the table, keeping its rows).

## Erase old mail

[ADR-0051](../adr/0051-erase-old-trash-and-junk-when-the-user-asks.md),
plan 0014 Phase 4, P-114: maild erases what has been in an account's Trash
or Junk for a chosen time, when the user asks for it.

- **Settings:** `accounts.erase_trash_days` and `erase_junk_days`
  (`Account.eraseTrashDays`, `eraseJunkDays`): 0 (Never, the default), 1,
  7 or 30; any other value is `invalidParams`. `account.update` sets
  them, and `mailctl account set ID --erase-trash-days N
  --erase-junk-days N`.
- **Age:** `message_mailbox.added_at`, the time maild first saw the
  message in that mailbox (a migration; rows that exist then get the
  migration's time). It is set to now whenever a row comes to name a
  mailbox: an insert (sync, a local copy, a Gmail label) and every update
  that changes `mailbox_id` to another mailbox (a local move,
  `MoveMembership`, which updates the row in place; `SetMembership` when
  the server's answer names another mailbox). An update that keeps the
  mailbox, such as a pending row that gets its UID, keeps the time. So a
  message that sat 8 days in the Inbox starts at 0 days in Trash.
- **The pass** (`Manager.EraseOld`): the reminder scheduler
  (`internal/reminders`) runs it at maild's start and then once an hour.
  For each account that is writable and has a setting above 0, and for
  each of its mailboxes with the `trash` or `junk` role when the pass
  runs (after `mailbox_roles`), one transaction as `mailbox.erase`'s:
  the members `mailbox.erase` would take whose `added_at` is at least the
  setting's days before now, oldest first, at most 1,000; hidden at
  once, one `expunge` op, `message.changed` and `mailbox.changed`. A
  mailbox with no such role is never looked at.
- **The UIDs stay bound to their mailbox's `UIDVALIDITY`.** `expungeOp`
  gains `uidValidity`, the mailbox's stored `UIDVALIDITY` when the op is
  queued; `mailbox.erase` and the pass both set it. At replay, when the
  `SELECT` answers another `UIDVALIDITY`, the op stores and expunges
  nothing: it is dropped as failed, its messages are shown again, and the
  next full pass syncs the mailbox anew (with new rows and new
  `added_at`). A UID the server has given to a new message is never
  erased. Ops queued before the field have none and replay as today.
- **Not erased:** a read-only account's mail; a message whose move into
  the mailbox is still pending (no UID yet, as for `mailbox.erase`); mail
  outside the sync window, which is not in the store.

## Mute and block

[ADR-0028](../adr/0028-mute-and-block-in-maild-undo-in-the-app.md):
both stay on this computer.

- **Mute** (P-410): `threads.muted` (migration 0014). `message.mute {ids,
  muted}` sets it on the conversations of messages and emits
  `message.changed` for every message of them; a message not yet in a
  conversation is left as it is. `MessageSummary.muted` is present and
  true for a muted conversation's messages. When conversations merge, the
  merged one is muted if either was; a conversation whose last message
  goes is gone, mute and all.
- **Block** (P-411): `blocked (address, name, at)`, the address
  lowercased and matched against `from_addr` in any case. `block.list`,
  `add`, `remove` (addresses); `block.changed`. The app marks a blocked
  sender's mail from the list it keeps, as it stars VIPs.
- **New mail from a blocked sender** never notifies. With `blockAction`
  `trash`, the actor's rule run first takes the account's waiting inbox
  mail from blocked senders out of the run and deletes it as Delete does
  (to the Trash); without a Trash it stays, marked. Mail that arrived
  before the block stays where it is.

## Follow Up

`thread.awaitingOthers` picks the conversations whose newest message is the
user's and has no answer. The user can dismiss one: `message.dismissFollowUp
{ids, dismissed}` stores the message in `dismissed_follow_ups` (migration
0032) or takes it out again, and emits `message.followUpChanged`. A
message that is already as asked is left alone: a call that changes nothing
stores nothing and emits nothing.

- The dismissal is of the message, not of its conversation: the
  conversation stays out while that message is its newest. When the user
  sends another one there and nobody answers, it can show again.
- It is kept by account and Message-ID, so it holds when the message gets a
  new row, for example after another client moved it. A message without a
  Message-ID is kept by its row ID.
- The row ID that was dismissed is kept with it, and dismissing the message
  again by its new row ID adds none. The app's Undo names the
  message by that ID, so it works after the message got a new row too.
- `thread.awaitingOthers` gives the newest message's Message-ID, so that the
  app knows the message in a new row while its dismissal is pending. A
  dismissal of a row that is gone before maild handles it is `notFound`:
  the app says so, and shows the message's new row.
- It stays on this computer. The message, its conversation and the server
  do not change, so mail in a read-only account can be dismissed too.
- It takes no conversation out of `thread.awaitingReply`.
- Undo is the app's, as for a move
  ([ADR-0028](../adr/0028-mute-and-block-in-maild-undo-in-the-app.md)): the
  same call with `dismissed: false`. maild answers with the IDs that a call
  changed, and the app remembers its dismissal for Undo only when it changed
  something: a message that another client dismissed first stays dismissed.
  maild does not keep who dismissed a message: when another client takes the
  app's dismissal back and dismisses the message again, the app's Undo takes
  that one back.

## References

- Rationale: ADRs 0023–0026 and 0028
- Contracts: [specs/organize-ui.md](../specs/organize-ui.md),
  [specs/rpc-api.md](../specs/rpc-api.md)
- Built in: [plan 0008](../plans/0008-m5-mail-app-parity.md), Phases 2–5
