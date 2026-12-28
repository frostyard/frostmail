# Design: storage

Decided in [ADR-0003](../adr/0003-sqlite-store.md) and
[ADR-0077](../adr/0077-sync-outbox-handoffs-to-disk.md). Code: `internal/store`.

## Files

- `$FROSTMAIL_DATA_DIR/frostmail.db` (+ `-wal`, `-shm`): SQLite in WAL mode,
  `foreign_keys=ON`, `busy_timeout=5000`, writes with `BEGIN IMMEDIATE`.
  Ordinary transactions use `synchronous=NORMAL`. Must be on a local filesystem.
- `$FROSTMAIL_DATA_DIR/blobs/<sha[:2]>/<sha>`: raw RFC 5322 messages, written
  to a synced temp file and renamed (M1). The outbox also syncs directory
  entries for newly built outgoing mail before committing its reference.
- `$FROSTMAIL_CACHE_DIR/parts/`: decoded parts for `mailpart://`;
  disposable.

## Schema

`internal/store/migrations/0001_init.sql` is the source of truth. Times are
UTC text in `store.TimeFormat` (`2006-01-02T15:04:05.000Z`), which sorts
lexically. Highlights:

- `accounts`: server settings per account; `email` is unique without case.
  Credentials are not stored here (Secret Service, M4; a dev store in M1).
  `erase_trash_days` and `erase_junk_days` say how long mail stays in the
  account's trash or junk mailbox before maild erases it: 0 (Never), 1, 7
  or 30 ([organize.md](organize.md#erase-old-mail); ADR-0051).
  `smtp_max_size` keeps the SMTP server's last announced `SIZE` in bytes;
  0 means unknown or no announced limit. Changing the SMTP settings resets
  it ([send.md](send.md#attachments)).
- `mailboxes`: one per server folder or Gmail label, with sync state
  (`uidvalidity`, `uidnext`, `highestmodseq`, `synced_low_uid`).
- `messages`: one per message per account (Gmail: per `gm_msgid`), with
  envelope fields, flags, `flag_color` (Apple's `$MailFlagBit0-2`), and
  `body_state` (`headers` until the body is fetched into the blob store).
- `message_mailbox`: memberships. Generic IMAP has exactly one row per
  message; Gmail has one per label, with the UID on the All Mail row.
  `(mailbox_id, uid)` is unique when `uid` is set.
  `added_at` is when maild first saw the message in that mailbox, the age that erasing old
  Trash and Junk uses ([organize.md](organize.md#erase-old-mail); plan
  0014). Rows that exist when the column arrives get the migration's
  time, and the erase pass never takes a row whose `added_at` is NULL: it
  fails safe.
- `threads`, `thread_refs`: thread rows and every Message-ID seen, mapped to a
  thread (JWZ containers, [sync.md](sync.md)).
- `parts`: the MIME structure from BODYSTRUCTURE.
- `messages_fts`: contentless FTS5 (`unicode61 remove_diacritics 2`,
  prefixes 2 and 3); rowid = `messages.id`.
- `outbox`, `pending_ops`: queued sends and offline actions;
  `pending_op_messages` names the messages each action covers, whose flags
  sync leaves alone until the action is replayed or fails.
- `settings`, `vips`, `smart_mailboxes`, `rules`, `message_reminders`
  (M5), `snippets` (plan 0014, [send.md](send.md#snippets)): preferences and what is built on them
  ([organize.md](organize.md)). Views order by `messages.list_date`, the
  arrival date until a Remind Me reminder fires, unless `ViewQuery.sort`
  names another key (from, to, subject, size, flags, unread,
  attachments, either way); ties keep the list date. With threads, the
  newest matching non-draft message represents a thread and its sort key
  sets the row's position. Each matching draft (by flag or Drafts mailbox)
  and unthreaded message keeps its own row.
- `dismissed_follow_ups`: sent messages the user no longer waits on, by
  Message-ID ([organize.md](organize.md#follow-up)). The rows go with the
  account.
- `kept_copies`: changes to events, contacts and tasks that failed, until
  the user dismisses them or removes the account, and changes that have
  waited long, until they end ([pim.md](pim.md#kept-copies)); its IDs are
  AUTOINCREMENT too.
- `changes`: the durable event log; `seq` is AUTOINCREMENT, so it is never
  reused after `PruneChanges`.
- `messages_unseen`: a partial index on `messages (id)` where `seen = 0 AND
  deleted = 0`. It serves the unread count of every inbox, used by the launcher badge.

## Writes and events

`DB.Tx(ctx, fn)` holds the write mutex, begins, runs `fn`, commits, then
passes the events `fn` emitted to `DB.OnCommit` (the broker) while still
holding the mutex, so delivery order equals commit order. `DB.TxDurable`
uses the same mutex and event path, but on a separate `synchronous=FULL`
connection, so an outbox handoff flushes its WAL frames before returning. `Tx.Emit` inserts
durable events into `changes` inside the transaction; a rollback drops them.
Store functions that write take `*Tx` and emit their own events; readers are
`*DB` methods.

## Errors

`ErrNotFound` and `ErrConflict` (from `IsUniqueViolation`, which checks the
SQLite extended code) are the store's sentinels; the engine maps them to
`api.ErrNotFound` and `api.ErrConflict`.
