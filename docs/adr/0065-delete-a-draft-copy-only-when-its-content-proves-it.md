# 0065 — Delete a draft's server copy only when its content proves it

- **Status:** Proposed
- **Date:** 2026-12-02

## Context

maild keeps a server copy of each draft in the account's Drafts mailbox
([design/send.md](../design/send.md#drafts)). A new save APPENDs a new copy and
queues the old one's deletion. Discarding a draft and sending it queue the
deletion of its copy too.

The deletion names the copy by its UID alone. `QueueRemoveDraftCopy` takes the
Drafts mailbox by role when it queues the op. The replay marks that UID
`\Deleted` and expunges it, with no check that the message is still the draft's
copy. A UID names a message only within one mailbox and one `UIDVALIDITY`, so
the op can delete unrelated mail
([#449](https://github.com/frostyard/frostmail/issues/449)):

1. The Drafts role moves to another mailbox.
2. The server renumbers the Drafts mailbox (a new `UIDVALIDITY`).
3. Without UIDPLUS, the save binds the highest UID of a `SEARCH HEADER
   Message-ID`, which matches a substring, so another client's message can be
   bound as the copy.
4. A local mailbox ID can come to name another server mailbox: a change of the
   account's server or user, or a refused rename.
5. On Gmail the copy is moved to Trash and expunged there, by a destination UID
   that is not checked against Trash's numbering.
6. `draft.open` can read an adopted copy's UID together with an old
   `UIDVALIDITY` while a reconcile pass writes.

Binding the UID more tightly (server, mailbox, `UIDVALIDITY`) leaves more stored
state that can go stale. Cases 3 to 6 are holes found in such a binding.

maild chooses each draft's Message-ID at creation, from random bytes and the
account's domain. IMAP lets a client read a single message's header fields by
UID (`UID FETCH … BODY.PEEK[HEADER.FIELDS (…)]`) and compare them exactly.

## Decision

A deletion of a draft's server copy proves, at the moment of deletion, that the
message it deletes is that copy. Stored numbers only say where to look first.

- **The tag.** Each save writes a header `X-Frostmail-Copy: <tag>` into the
  Drafts copy. The tag is a new random value for every save, at least 128 bits,
  base32. The sent message never carries it. maild stores the tag of the draft's
  current copy beside its UID.
- **The op.** A copy deletion records the copy's Drafts mailbox path when it was
  saved, its UID, the draft's Message-ID and the copy's tag. One function
  queues it for every trigger: a replaced copy, a copy saved while its draft
  was discarded, `draft.delete`, and a sent draft.
- **The proof.** The replay selects the recorded path. It fetches the UID's
  `Message-ID` and `X-Frostmail-Copy` fields and deletes the message only when
  both equal the recorded values exactly. The Message-ID is compared without
  its angle brackets and surrounding white space.
- **The search.** When the UID is gone or does not match, the replay searches
  the mailbox for the tag and proves each result the same way. The tag is random,
  so a substring match of it is another copy of the same save.
- **Untagged copies.** A copy saved before this decision has no tag. It is
  deleted only when its UID's Message-ID equals the draft's exactly and the
  message has no `X-Frostmail-Copy` field. The draft's current copy always has a
  tag, so this cannot take it.
- **Ops queued before this decision.** These record a mailbox ID and a UID, with
  no Message-ID. They never delete anything: the replay settles them and
  records that the copy was kept.
- **Keep what is not proven.** A copy that is not proven stays on the server.
  maild records an Activity entry that names the account and the mailbox, and
  settles the op.
- **Without UIDPLUS.** After the APPEND, the save searches for its tag and binds
  only the UID it proves. Without a proof it binds no UID, and a later deletion
  finds the copy by its tag.
- **Expunge.** A proven copy is marked `\Deleted` and removed with
  `UID EXPUNGE` when the server has UIDPLUS. Without UIDPLUS it stays marked and
  is not expunged: a plain `EXPUNGE` would also remove other clients' deleted
  messages. This is as before.
- **Gmail.** The copy is proven in its folder, then moved to Trash. In Trash the
  moved UID is proven again before it is marked `\Deleted` and expunged. If that
  proof fails, the message stays in Trash.
- **`draft.open`.** When a draft is made from a stored copy, the copy's tag is
  read from the message's own header, not from a membership row. When the
  header cannot be read, the draft adopts the copy as untagged.

## Consequences

- No stored number, mailbox ID or `UIDVALIDITY` can make maild delete a message
  that is not the draft's copy. Cases 1 to 6 need no special handling of their
  own.
- A deletion costs one more round trip, the header fetch, and a search when the
  UID has moved.
- Copies that cannot be proven stay in Drafts on the server, and in other
  clients, as duplicates of the draft until the user deletes them. Activity shows
  when this happens.
- Drafts copies carry one more header, which other clients show only in the raw
  source.
- The copy-deletion code is a high-risk path in `.github/risk-paths.json`.
- `draft.move`, choosing the From address from another account
  ([#447](https://github.com/frostyard/frostmail/pull/447),
  [#448](https://github.com/frostyard/frostmail/pull/448)), is not part of this
  decision. A later decision can delete a moved draft's old copy through the
  same proof.

## Alternatives considered

- **Bind the copy to its server, mailbox path, `UIDVALIDITY` and UID, and check
  them before deleting.** This keeps trusting stored state. Each new binding
  found a new way to go stale (cases 3 to 6).
- **Never delete server copies.** No mail could be lost, but every save, which
  happens after 5 quiet seconds, would leave another copy in Drafts.
- **Delete every message with the draft's Message-ID except the newest.** Other
  clients and devices save copies with the same Message-ID. Newest by UID is not
  newest by content.

## References

- Shapes: [design/send.md — Drafts](../design/send.md#drafts),
  [specs/rpc-api.md](../specs/rpc-api.md) (the Activity entry)
- Builds on: [ADR-0051](0051-erase-old-trash-and-junk-when-the-user-asks.md)
  (UIDs bound before an erase), [ADR-0012](0012-gmail-labels-as-memberships.md)
  (Gmail deletes through Trash),
  [ADR-0055](0055-maild-streams-its-activity-as-typed-entries.md) (Activity)
- Built in: [plan 0019](../plans/0019-prove-a-draft-copy-before-deleting-it.md)
