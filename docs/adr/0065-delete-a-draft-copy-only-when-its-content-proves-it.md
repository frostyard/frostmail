# 0065 — Delete a draft's server copy only when its content proves it

- **Status:** Accepted (Brian, 2026-12-02)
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
- **The search.** After the UID's proof, whether it matched or not, the replay
  searches the mailbox for the tag and proves each result the same way. The tag
  is random, so a substring match of it is another copy of the same save.
- **Untagged copies are kept.** Copies saved before this decision have no tag,
  and neither do copies that other clients saved and a draft adopted. A
  Message-ID alone cannot tell such a copy from another untagged copy with the
  same Message-ID, for example another client's own save of the same draft. maild
  never deletes an untagged copy: the replay settles its op and records that it
  was kept.
- **Ops queued before this decision.** These record a mailbox ID and a UID, with
  no Message-ID. They never delete anything: the replay settles them and
  records that the copy was kept.
- **Keep what is not proven.** A copy that is not proven stays on the server.
  maild settles the op and records the Activity entry `draftcopykept`. It
  holds the account, the mailbox path and a reason: `notproven` for a message
  that fails the proof, `untagged` for an untagged copy, and `legacyop` for an
  op queued before this decision. The path of a `legacyop` entry is the
  current path of the op's mailbox ID, or empty when that ID names no
  mailbox. This mailbox path is the one narrow exception to ADR-0055's
  no-string rule: it is a server mailbox path, never message text, a subject,
  an address or a server's words, and only a `draftcopykept` entry may carry
  it. The enums' wire values are lowercase because the API generator requires
  it.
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
- **`draft.open`.** When a draft is made from a stored copy, the tag is parsed
  from the message's raw bytes, which `draft.open` already loads. Exactly one
  `X-Frostmail-Copy` field makes the copy tagged. No field makes it untagged.
  More than one field, or a parse failure, makes it unprovable: the draft
  records no copy, and no deletion can take that message. The path and UID
  are the Drafts membership of the message opened. The proof at deletion
  makes a stale UID harmless.
- **Exact means exact.** A message with more than one `Message-ID` or
  `X-Frostmail-Copy` field is not proven. Folded header lines are unfolded
  first. The tag is compared byte for byte after trimming white space. The
  Message-ID is compared case-sensitively without its angle brackets and
  surrounding white space.
- **Every exact match goes.** A tag names one save, so every message in the
  mailbox whose Message-ID and tag both match exactly is that save's copy, for
  example a duplicate another client made. All of them are deleted. A message
  that matches only one of the two fields is kept.
- **One selection.** The proof and the `STORE`, `MOVE` and `UID EXPUNGE` that
  act on it run on one connection in one selection of the mailbox. UIDs cannot
  change within a selection. A reconnect or a new `SELECT` between them means
  proving again from the start.
- **Errors.** Settling an op never deletes anything, so the replay settles
  only on an answer that ends the cleanup, and keeps the op otherwise. The op
  stays queued for the next replay, which proves again from the start, after:
  - a connection, authentication or timeout error, a cancellation, or a lost
    reply;
  - a `SELECT` refused with `NO` without the `NONEXISTENT` response code, or
    with `BAD`;
  - a refused `STORE`, `MOVE` or `UID EXPUNGE`.

  A copy already marked `\Deleted` or already moved still proves, so a retry
  after a lost reply is safe. The op settles when the copy was deleted, when
  nothing matches, when `SELECT` answers `NO [NONEXISTENT]`, or when the copy
  is not proven. The new op never reaches the replay's generic handling of
  `NO` and `BAD`, which settles an op.

  A connection, authentication or timeout error, or a cancellation, ends the
  session as any op's does. A refusal in a healthy session (`NO`, `BAD`) does
  not end it: the op is deferred, with its next try moved later on a doubling
  backoff from 1 minute up to 1 hour, and the replay goes on to the next op.
  A refused op therefore never holds up the account's other ops or its sync.
  An op still queued 7 days after it was queued settles as kept (`notProven`).
- **Gmail.** A `MOVE` whose reply is lost leaves no record of it in the op. So
  on Gmail, before the op settles because nothing matches at the source path,
  or because that path does not exist, the replay searches Trash for the tag.
  It proves each match there before any flag change, and so it does when the
  `MOVE` gives no `COPYUID`. Every Gmail cleanup, including one whose `MOVE`
  gave a `COPYUID` that proved, ends with a search of Trash for the tag and
  deletes every exact match there before the op settles: a partial `MOVE`
  can leave one copy in Trash and one at the source. A copy that cannot be
  proven in Trash stays in Trash.
- **Saving.** Before the `APPEND`, one transaction writes the new tag and the
  path the copy goes to into the draft's row as its pending copy. After the
  `APPEND`, one transaction reads the row, records the new copy (path, UID or 0,
  tag), clears the pending copy, and queues the deletion of the copy the row
  held before. If the draft was deleted or sent in the meantime, it queues the
  new copy's deletion instead.
- **A pending copy whose outcome is unknown.** maild can stop between the
  `APPEND` and its record, so a pending copy may or may not exist on the server.
  Each of these queues its deletion by its path and tag, with UID 0, and clears
  it: the actor's start, before any save; the next save, in the transaction
  that writes the new pending copy; and the deletion or sending of the draft, in
  the transaction that queues the current copy's deletion. No copy is left
  untracked.
- **The op's format.** The op keeps its kind (`delete`). Its new payload holds
  `path`, `uid`, `messageId` and `tag`, with no `mailbox` field. An older maild
  that replays it finds no mailbox and settles it without deleting anything.

## Consequences

- No stored number, mailbox ID or `UIDVALIDITY` can make maild delete a message
  that is not the draft's copy. Cases 1 to 6 need no special handling of their
  own.
- A deletion costs two more round trips: the header fetch and the tag
  search.
- Copies that cannot be proven stay in Drafts on the server, and in other
  clients, as duplicates of the draft until the user deletes them. Activity shows
  when this happens. Every draft saved before this decision leaves its untagged
  copy once, at its next save. So does a draft adopted from another client's
  copy.
- Drafts copies carry one more header, which other clients show only in the raw
  source.
- The copy-deletion code is an `L1` (data loss) path in
  `.github/risk-paths.json`: the file that queues, proves and deletes copies
  (`internal/mailsync/draftcopy.go`), the save that records them
  (`internal/mailsync/drafts.go`), `draft.open` and `draft.delete`
  (`internal/engine/compose.go`), and the IMAP helpers for the exact fetch and
  the deletion.
- Changing From to another account creates a new ordinary draft first
  ([compose spec](../specs/compose-ui.md#changing-from)). Only after maild
  confirms that draft is stored does the app discard the old draft. It uses
  `draft.delete` and the same copy proof; it does not move any server message
  to another account. An unproven copy stays where it was.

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
