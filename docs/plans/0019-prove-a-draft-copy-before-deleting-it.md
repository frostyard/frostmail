# Plan 0019: Prove a draft copy before deleting it

- **Status:** Proposed (2026-12-02), with
  [ADR-0065](../adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md)
  (Proposed). No phase has started.

This plan fixes [#449](https://github.com/frostyard/frostmail/issues/449).
Today maild deletes a draft's old server copy by its UID alone, so a role
change, a renumbered mailbox, a server without UIDPLUS, a changed server,
Gmail's Trash or a resync can make it delete unrelated mail. After this plan,
every deletion proves at the moment of deletion that the message is that copy:
its Message-ID and a per-save tag must match exactly. Anything that is not
proven is kept and shown in Activity
([ADR-0065](../adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md),
[design/send.md — Drafts](../design/send.md#drafts)).

The phases are ordered so that no build ever deletes by Message-ID alone a
copy that could be the draft's current one. Phase 1 tags every new copy and
deletes nothing new. Phase 2 makes every deletion go through the proof.
Choosing the From address from another account (`draft.move`,
[#447](https://github.com/frostyard/frostmail/pull/447),
[#448](https://github.com/frostyard/frostmail/pull/448)) is a separate later
plan, built on the proven path.

Every step is risk-path work (data loss): its PR is tier 3 and carries
`risk:high` from the `L1` entries that the steps add to
`.github/risk-paths.json`. The steps' tests name the mail they keep. Each
one fails on an assertion that the unrelated message was deleted when the fix
is reverted.

## Phase 1 — Tag every copy (M)

Each save writes `X-Frostmail-Copy: <tag>` into the Drafts copy and records the
copy's path, UID and tag. A save without UIDPLUS binds only a UID it proves,
which closes case 3 of #449. `draft.open` reads an adopted copy's tag. Deletion
is unchanged in this phase.

| Step | Repo | Work | Stop condition | Size | Depends on |
| --- | --- | --- | --- | --- | --- |
| P1-S1 | frostyard/frostmail | **Store:** a migration adds `drafts.server_path`, `server_tag` and `pending_tag`. **Tag:** 128 random bits, base32, a new value for every save. The Drafts copy builder writes `X-Frostmail-Copy`; the sent message never carries it. **Saving** (`internal/mailsync/drafts.go`): write the tag as `pending_tag` in its own transaction before the APPEND. After the APPEND, one transaction reads the row and records `server_path`, `server_uid` and `server_tag`, then clears `pending_tag`. **Exact fetch:** a new `internal/imapx` helper fetches `Message-ID` and `X-Frostmail-Copy` for a set of UIDs (`BODY.PEEK[HEADER.FIELDS (…)]`) and returns each field's values, unfolded and not merged, so a caller can see duplicate fields. **Without UIDPLUS:** `UID SEARCH HEADER X-Frostmail-Copy <tag>`, then the exact fetch. Bind only a UID whose single Message-ID and single tag both equal the save's; otherwise bind UID 0, with the path and the tag still recorded. Replace the old highest-UID Message-ID search. **`draft.open`** (`internal/engine/compose.go`): parse the tag from the raw bytes it already loads. One field: tagged. None: untagged. More than one, or a parse failure: record no copy (UID 0, no tag, no path). **Risk paths:** add `internal/mailsync/drafts.go`, `internal/engine/compose.go` and the helper's file at `L1`, with why "data loss: draft copies, ADR-0065". Must not change: the deletion op or its replay (`send.go`). | `make check` and `make engine-it` green. New tests: `TestDraftCopyGetsANewTagEachSave` (2 saves give 2 different tags, each stored on the row); `TestSentMessageCarriesNoTag`; `TestSaveWithoutUIDPlusBindsOnlyItsOwnCopy` (on a test server without UIDPLUS, another client appends `<other-x@y>` after the draft's `<x@y>`; the draft is bound to its own UID, never the other one; fails on the current highest-UID search); `TestDraftOpenReadsTheCopyTag` (1, 0 and 2 tag fields, and a malformed header: tagged, untagged, no copy, no copy); `TestPendingTagIsClearedAfterTheSave`. The PR's risk-paths job labels it `risk:high`. | M | – |

- **Done when:** with the P1-S1 build on the Dovecot test server
  (`dev/incus/mailtest.sh`, in the `openbot-sandbox` Incus project), a draft
  saved twice shows 2 different `X-Frostmail-Copy` values in the raw source of
  its successive copies, and the sent message's raw source has no such field.
  The no-UIDPLUS test is the failure case: run against the old search, it binds
  `<other-x@y>`.

## Phase 2 — Delete only proven copies (M + S)

Every deletion of a copy goes through one op and one replay that proves the
copy first. That closes cases 1, 2, 4 and 6 of #449 (P2-S1), and case 5,
Gmail's Trash (P2-S2).

| Step | Repo | Work | Stop condition | Size | Depends on |
| --- | --- | --- | --- | --- | --- |
| P2-S1 | frostyard/frostmail | **One path:** a new `internal/mailsync/draftcopy.go` holds `QueueRemoveDraftCopy(ctx, tx, accountID, store.DraftCopy{Path, UID, MessageID, Tag})` and the replay. All 4 triggers call it: a replaced copy and a copy saved while its draft was discarded (`drafts.go`), `draft.delete` (`compose.go`), and a sent draft (`send.go`). Remove `replayRemoveCopy` from `send.go`. **Op:** kind stays `delete`; the payload is `{path, uid, messageId, tag}`, with no `mailbox` field. **Replay** (ADR-0065, non-Gmail): SELECT the recorded path; exact-fetch the UID; delete only when the message has exactly 1 Message-ID and 1 tag, both equal. When the UID is gone or does not match, search the tag and delete every exact match. Untagged: delete only the recorded UID, and only if its Message-ID is exactly equal and it has no tag field; no search. Proof, `STORE \Deleted` and `UID EXPUNGE` (UIDPLUS only) run in one selection on one connection; a reconnect or re-SELECT means proving again. **Settle or retry:** connection, auth and timeout errors, cancellation and lost replies leave the op queued. Deleted, nothing matching, the mailbox missing (`SELECT` `NO`) and not proven all settle. **Kept:** settle with the Activity entry `draftcopykept {accountId, path, reason: notProven \| legacyOp}` (`schema/rpc/activity.yaml`, `make gen`, `docs/specs/rpc-api.md`, `internal/activity`). An op with the old payload (`mailbox`, `uid`) deletes nothing and records `legacyOp`. **Risk paths:** add `draftcopy.go` at `L1`. **Gmail:** prove the copy in its folder before the MOVE; the Trash side stays as today until P2-S2. Must not change: the erase op (ADR-0051), the Sent-copy append. | `make check` and `make engine-it` green. Each new test sets an unrelated message at the UID the op holds and asserts it survives; each fails when the replay is reverted to today's UID-only delete. `TestCopyDeleteAfterDraftsRoleChangeKeepsOtherMail` (case 1); `TestCopyDeleteAfterUIDValidityChangeKeepsOtherMail` (case 2); `TestCopyDeleteAfterServerChangeKeepsOtherMail` (case 4: same mailbox ID, other server mailbox); `TestDraftOpenDuringResyncCannotDeleteOtherMail` (case 6). Also: `TestCopyFoundByTagWhenItsUIDMoved` (the copy is deleted, other mail kept); `TestUntaggedCopyNeedsExactIDAndNoTag` (deleted on an exact match; kept for `<other-x@y>` and for a tagged message with the same Message-ID); `TestDuplicateHeaderFieldsAreNotProven`; `TestEveryExactMatchOfTheTagIsDeleted`; `TestLegacyDeleteOpDeletesNothing` (`draftcopykept`, `legacyOp`); `TestEveryTriggerQueuesTheProvenOp` (all 4 triggers, payload asserted); `TestTransientErrorKeepsTheOp`; `TestRetryAfterLostStoreReplyProvesAgain`. The PR is labelled `risk:high`. | M | P1-S1 |
| P2-S2 | frostyard/frostmail | **Gmail** (`draftcopy.go`): prove the copy in its folder, MOVE it to Trash, then in one selection of Trash exact-prove the moved UID before `STORE \Deleted` and `UID EXPUNGE`. Without `COPYUID`, or on a retry after an uncertain MOVE, search Trash by tag and exact-prove each match first. A copy not proven in Trash stays there and records `draftcopykept` (`notProven`). **Interrupted save:** a draft whose row still holds a `pending_tag` at its next save queues the deletion of that tag's copy (UID 0, found by tag) in the same transaction as the new copy's record. | `make check` and `make engine-it` green. `TestGmailCopyDeleteRenumberedTrashKeepsOtherMail` (case 5: an unrelated message at the moved UID in a renumbered Trash survives; fails with today's replay); `TestGmailCopyWithoutCopyUIDIsFoundByTagInTrash`; `TestGmailRetryAfterUncertainMoveProvesAgain`; `TestInterruptedSaveCopyIsDeletedByTag` (stop after the APPEND, before the record; the next save deletes the orphan by its tag and nothing else). | S | P2-S1 |

- **Done when:** on the Dovecot test server in the `openbot-sandbox` Incus
  project, with the P2-S2 build:
  - **Role change:** a draft is saved, the Drafts role moves to another
    mailbox, and an unrelated message is placed at the UID of the old copy.
    Then the draft is discarded. Afterwards the unrelated message is still on
    the server, and `mailctl activity` shows a `draftcopykept` entry with
    reason `notProven`.
  - **Control:** a draft saved twice without a role change leaves exactly 1
    copy in Drafts, and `mailctl activity` shows no `draftcopykept` entry.
  - **Gmail:** P2-S2's Gmail tests are the evidence for case 5. No live Gmail
    account is used.

## Later / ideas

- The Sent copy's replay skips its APPEND when `SEARCH HEADER Message-ID`
  finds a substring match (`internal/mailsync/send.go`), so a sent message can
  miss its Sent copy. It loses no mail, but it is the same substring fault: a
  follow-up issue, proved with the same exact fetch.
- Choosing the From address from another account (`draft.move`, #447/#448): a
  separate plan that deletes the moved draft's old copy through
  `QueueRemoveDraftCopy`.

## Open questions

- **How the integration run renumbers a Dovecot mailbox (a new
  `UIDVALIDITY`) and changes a role on the test server:** P2-S1 designs this
  as its first part. The failure case must reach the replay unchanged.

## References

- Implements: [ADR-0065](../adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md),
  [design/send.md — Drafts](../design/send.md#drafts)
- Contracts: [specs/rpc-api.md](../specs/rpc-api.md) (Activity's
  `draftcopykept`)
- Builds on: [ADR-0051](../adr/0051-erase-old-trash-and-junk-when-the-user-asks.md),
  [ADR-0012](../adr/0012-gmail-labels-as-memberships.md),
  [ADR-0055](../adr/0055-maild-streams-its-activity-as-typed-entries.md)
- Issue: [#449](https://github.com/frostyard/frostmail/issues/449); prior
  attempt [#447](https://github.com/frostyard/frostmail/pull/447),
  [#448](https://github.com/frostyard/frostmail/pull/448)
