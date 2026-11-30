# 0065 — Choose the From address from every account; the draft moves with it

- **Status:** Proposed
- **Date:** 2026-11-30

## Context

A draft belongs to 1 account (`drafts.account_id`,
[ADR-0010](0010-compose-and-send.md)). That account sends it over its own
SMTP server, and its own Drafts mailbox keeps the draft's server copy. The
compose window's From menu lists only that account's identities, and
`draft.update` refuses an identity of another account (invalidParams).

`draft.create` picks the account: the one the caller names, else the source
message's, else the first account. The main window names the account of
the selected mailbox. From All Inboxes, a smart mailbox or another view
that is not 1 account's mailbox, a new message goes to the first account.
A user with 2 accounts then cannot send from the second account without
leaving the compose window and starting again from that account's
mailbox. The user reported this as "my Gmail account is not in From".

Mail.app's From menu lists the addresses of every account. Choosing one
sends the message through that address's account.

Facts that shape a change of account:

- The server copy lives in the old account's Drafts mailbox. Only that
  account's IMAP actor can delete it, as an offline op of that account.
- maild stored a copy only as its UID (`drafts.server_uid`), and queued
  its deletion in the account's Drafts mailbox at that time. A UID names a
  message only within 1 mailbox and 1 UIDVALIDITY: after the user gives
  the Drafts role to another mailbox (Use This Mailbox For), or after the
  server renumbers the mailbox, the same UID can name another message.
- Identity IDs can be given again (`identities.id` is an `INTEGER PRIMARY
  KEY` without `AUTOINCREMENT`), so an identity ID that a client read
  earlier can name an identity of another account now.
- The draft's Message-ID is chosen at creation from the identity's domain
  (`compose.NewMessageID`). The Drafts list matches a draft to its stored
  copy by Message-ID within the draft's account (`draft.unsaved`,
  `draft.open`).
- The account's actor saves a copy in steps: it reads the draft, APPENDs
  the copy, then records the UID in a transaction of its own. The draft
  can change between these steps.
- A compose window holds the draft's ID (the route `/compose/<draftId>` in
  Lodge), and sends the whole content with `draft.update` after each edit.
- A draft with an Outbox row that is queued, sending or accepted is being
  sent. `draft.send` refuses it, and deletes the draft's failed rows before
  it queues a new one.

## Decision

- **The From menu lists the identities of every account that is not
  read-only,** in the order of the accounts, each by its address. When 2
  listed identities have the same address, each label adds its account's
  kind and address in parentheses. The draft's identity is selected, and
  is listed even when its account is read-only. `draft.create` keeps its
  choice of account.
- **An identity of the draft's own account changes the draft as now,**
  with `draft.update`.
- **An identity of another account moves the draft,** with a new method,
  `draft.move` (`id`, `accountId`, `content`). It is additive within protocol 1. Its
  callers are local and session (the default): `/mcp/mail`'s tools do not
  change a draft's account. `content.identityId` names the target
  account's identity, and `accountId` is that identity's account as the
  caller saw it: maild refuses the move (conflict) when the identity is of
  another account now.
- **A move is a create and a delete, in 1 transaction. A draft's account
  never changes in place.** maild checks the content as `draft.update`
  does, against the target account. In the transaction, it reads again
  the draft, the identity and the target account, and:
  - refuses a read-only target account, a draft that changed account,
    and a draft with an Outbox row that is queued, sending or accepted
    (conflict); a missing draft or identity is notFound or invalidParams;
  - deletes the draft's failed Outbox rows, as `draft.send` does: their
    built message has the old account's From;
  - makes a new draft in the target account with the content, the old
    draft's kind, reply context (`In-Reply-To`, `References`, the source
    message) and attachments (the same blobs: blobs belong to no
    account), and a new Message-ID made from the new identity's address
    (`compose.NewMessageID`: its domain, or `frostmail.invalid` when the
    domain is not usable). It has no server copy, so the new account's
    actor saves one after the quiet period;
  - records that the old ID moved to the new draft (`draft_moves`);
  - deletes the old draft as `draft.delete` does: it queues the deletion
    of the old server copy (below), and emits `draft.changed` with
    `deleted` for it;
  - emits `draft.changed` for the new draft.

  The result is the new draft, with a new ID. With an identity of the
  draft's own account, `draft.move` acts as `draft.update`, and the draft
  keeps its ID.
- **A call again after a lost reply updates the moved draft.** When the
  `id` of `draft.move` is not a draft, but moved to a draft that still
  exists in `accountId`, maild acts as `draft.update` of that draft. A
  move records each old ID against the newest draft, so a chain of moves
  ends at 1 draft. The record goes with that draft (a delete or a send).
- **A copy is bound to the mailbox and the UIDVALIDITY it was saved in,
  and maild never deletes a copy by its UID alone.** This holds for every
  deletion of a draft copy: a replaced copy, `draft.delete`, a sent
  draft and a move.
  - A save records the mailbox, the UIDVALIDITY and the UID of the copy
    (`drafts.server_mailbox`, `server_uidvalidity`, `server_uid`): the
    UIDVALIDITY of UIDPLUS's `APPENDUID`, or the one the server gives
    when maild selects the mailbox to search for the copy.
    `draft.open` binds the message it adopts to its Drafts mailbox and
    the UIDVALIDITY of that mailbox's last sync.
  - The deletion op names that mailbox, not the account's Drafts mailbox
    at the time. Its replay selects the mailbox and deletes the UID only
    when the UIDVALIDITY is the same. Else the op deletes nothing.
  - A copy without a mailbox or a UIDVALIDITY (saved before this change,
    or adopted from a mailbox that was never synced) is never deleted,
    and nor is a deletion op queued before this change. Such a copy stays
    in the Drafts mailbox, where the user can delete it.
- **The compose window calls `draft.move` with its whole content,** in
  place of the save that would send `draft.update`. Saves are serial, so
  no `draft.update` with the old identity runs after the move. The window
  then takes the new draft's ID and account from the result, and in
  Lodge its route becomes `/compose/<new id>`.

## Consequences

- The user can send from any account that is not read-only, from any
  compose window.
- Every step that holds the old draft's ID, and read it before the move,
  finds no draft after it: a window's save, an agent's call, a send being
  built, an attachment upload, the actor saving a copy. Each already
  handles a draft that `draft.delete` removed, so a move adds no new case
  to them. Only `draft.move` with the account the draft moved to reaches
  the new draft. A link to the old draft's route finds no draft.
- A move costs 1 APPEND in the new account and 1 deletion in the old
  account, as 2 saves of the same draft cost.
- After a change of the Drafts role or of the UIDVALIDITY, maild deletes
  no other message. After a change of the Drafts role, it deletes the old
  copies in the mailbox that holds them. After a new UIDVALIDITY, the
  old copies stay, as they do after an update from a version before
  this change.
- Offline, the old copy stays in the old account's Drafts mailbox until
  its deletion op runs. If the user opens that copy before then, it
  becomes a separate draft.
- The new Message-ID does not name the old account's domain, unless the 2
  accounts share it. A reply that moves keeps `In-Reply-To` and
  `References`, so it threads as before.
- The signature is not replaced when the identity changes. This is the
  same as a change of identity within 1 account now.
- A client that does not know `draft.move` keeps the old behaviour: its
  From menu lists only the draft's account.

## Alternatives considered

- **Change the draft's account in place, and keep its ID:** every step
  that reads a draft and then writes for its account assumes the account
  does not change: the copy saver records a UID, `draft.send` builds then
  queues, the sender deletes the sent message's draft, `draft.update`,
  `draft.delete` and the attachment calls check the scope or the identity
  first. Each would need to check the draft again where it writes. The
  first implementation of this ADR did so, and its cross-review found
  more of these steps in each round.
- **`draft.update` accepts another account's identity and moves the
  draft:** it changes the meaning of an existing method, and an update
  that was sent before the user's choice would move the draft back.
- **Check the copy's Message-ID before a deletion, without a binding:**
  IMAP's `SEARCH HEADER` matches a substring, so `<a@x>` also finds
  `<other-a@x>`; a copy that `draft.open` adopted can lack the header; and
  a copy of the draft that the user put in another mailbox has the same
  Message-ID.
- **The client makes a new draft in the target account and deletes the
  old one:** the attachments must be copied through the client, and a
  failure between the 2 calls leaves 2 drafts or none.
- **The main window picks the account (the selected message's account,
  or a default account in Settings):** it does not let the user change
  the account in the compose window, which is what Mail.app does.

## References

- Shapes: [design/send.md](../design/send.md),
  [specs/rpc-api.md](../specs/rpc-api.md) (`draft.move`),
  [specs/compose-ui.md](../specs/compose-ui.md) (From)
- Builds on: [ADR-0010](0010-compose-and-send.md),
  [ADR-0063](0063-make-the-nsgo-client-the-only-client.md)
