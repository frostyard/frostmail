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
  `draft.move` (`id`, `content`). It is additive within protocol 1. Its
  callers are local and session (the default): `/mcp/mail`'s tools do not
  change a draft's account.
  `content.identityId` names the target account's identity. maild checks
  the content as `draft.update` does, against the target account, and in
  1 transaction:
  - refuses a missing draft (notFound) and a read-only target account
    (conflict);
  - refuses a draft with an Outbox row that is queued, sending or accepted
    (conflict), and deletes its failed rows, as `draft.send` does: their
    built message has the old account's From;
  - sets the draft's account and content, and gives it a new Message-ID
    made from the new identity's address (`compose.NewMessageID`: its
    domain, or `frostmail.invalid` when the domain is not usable);
  - clears the server copy (`server_uid`, `saved_at`) and moves
    `updated_at` forward, so the new account's actor saves a copy after
    the quiet period;
  - queues the deletion of the old server copy, when the draft has one and
    the old account has a Drafts mailbox, as an offline op of the old
    account, as `draft.delete` does;
  - emits `draft.changed` for the old account and for the new account.

  Every check of the move reads the store in the transaction that writes
  it: the draft, the caller's scope, the identity and the target account.
  With an identity of the draft's own account, `draft.move` acts as
  `draft.update`. The draft keeps its ID, its kind, its attachments (blobs
  belong to no account), and its reply context (`In-Reply-To`,
  `References` and the source message).
- **Work that read the draft before a move does not act on it after.** A
  draft's account can now change, so each step that read the draft earlier
  checks it again where it writes:
  - The actor records a saved copy's UID only while the draft has the
    account and the Message-ID that the actor read. Else the copy is stale
    (the draft moved, or was discarded, while the copy was saved), and the
    actor queues its deletion in its own account.
  - `draft.send` builds the message, then queues it only while the draft
    is still in that account with that Message-ID (conflict otherwise).
  - When the server takes a message, the sender deletes its draft only
    while the draft is in the message's account with its Message-ID.
  - `draft.update` and `draft.delete` read the draft, check the caller's
    scope and the identity, and write in 1 transaction.
- **The compose window calls `draft.move` with its whole content.** The
  content names the new identity, so no `draft.update` of the old account
  runs after the move. The window then takes the draft's new account from
  the result.

## Consequences

- The user can send from any account that is not read-only, from any
  compose window.
- A move costs 1 APPEND in the new account and 1 deletion in the old
  account, as 2 saves of the same draft cost.
- Offline, the old copy stays in the old account's Drafts mailbox until
  its deletion op runs. If the user opens that copy before then, it
  becomes a separate draft: its Message-ID is not the moved draft's.
- The new Message-ID does not name the old account's domain, unless the 2
  accounts share it. A reply that
  moves keeps `In-Reply-To` and `References`, so it threads as before.
- The signature is not replaced when the identity changes. This is the
  same as a change of identity within 1 account now.
- A client that does not know `draft.move` keeps the old behaviour: its
  From menu lists only the draft's account.

## Alternatives considered

- **`draft.update` accepts another account's identity and moves the
  draft:** it changes the meaning of an existing method, and an update
  that was sent before the user's choice would move the draft back.
- **The client makes a new draft in the target account and deletes the
  old one:** the draft's ID changes under an open window and a Lodge
  route, the attachments must be copied, and a failure between the 2
  calls leaves 2 drafts or none.
- **The main window picks the account (the selected message's account,
  or a default account in Settings):** it does not let the user change
  the account in the compose window, which is what Mail.app does.

## References

- Shapes: [design/send.md](../design/send.md),
  [specs/rpc-api.md](../specs/rpc-api.md) (`draft.move`),
  [specs/compose-ui.md](../specs/compose-ui.md) (From)
- Builds on: [ADR-0010](0010-compose-and-send.md),
  [ADR-0063](0063-make-the-nsgo-client-the-only-client.md)
