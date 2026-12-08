# Plan 0019: Prove a draft copy before deleting it

- **Status:** Done (2026-12-04), with
  [ADR-0065](../adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md)
  (Accepted, Brian, 2026-12-02, in
  [#461](https://github.com/frostyard/frostmail/pull/461)). Phase 1 is done
  (2026-12-02, [#466](https://github.com/frostyard/frostmail/pull/466),
  [the Dovecot check](#phase-1-dovecot-check-2026-12-02)). Phase 2 is closed
  (2026-12-04, [#469](https://github.com/frostyard/frostmail/pull/469),
  [#471](https://github.com/frostyard/frostmail/pull/471),
  [#480](https://github.com/frostyard/frostmail/pull/480),
  [#484](https://github.com/frostyard/frostmail/pull/484)) without 1 piece of
  its "Done when" evidence; Brian's merge of this record
  ([#518](https://github.com/frostyard/frostmail/pull/518)) is his acceptance
  ([the Dovecot check](#phase-2-dovecot-check-2026-12-04) names it).

This plan addresses [#449](https://github.com/frostyard/frostmail/issues/449).
Before this plan, maild deleted a draft's old server copy by its UID alone, so
a role change, a renumbered mailbox, a server without UIDPLUS, a changed
server, Gmail's Trash or a resync could make it delete unrelated mail. After this plan,
every deletion proves at the moment of deletion that the message is that copy:
its Message-ID and a per-save tag must match exactly. Untagged copies and
anything else that is not proven are kept and shown in Activity
([ADR-0065](../adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md),
[design/send.md — Drafts](../design/send.md#drafts)).

The steps are ordered so that no build between them deletes more than `main`
does today:

- Phase 1 tags every new copy. It changes no deletion.
- P2-S1 adds the proven replay, but nothing queues its op yet. Its Gmail side
  moves a proven copy to Trash and deletes nothing there.
- P2-S2 sends every deletion through it.
- P2-S3 adds the Trash proof and expunge.
- P2-S4 recovers pending copies.

Choosing the From address from another account (`draft.move`,
[#447](https://github.com/frostyard/frostmail/pull/447),
[#448](https://github.com/frostyard/frostmail/pull/448)) is addressed
separately by [ADR-0072](../adr/0072-choose-the-sending-account-in-new-compose.md)
and uses the proven path.

Every step is risk-path work (data loss). Its PR is tier 3 and carries
`risk:high` from the `L1` entries that the steps add to
`.github/risk-paths.json`. Each test that keeps mail sets an unrelated message
where the deletion looks, and asserts it survives. Each fails on that
assertion when the step's fix is reverted.

**Test seams.** Unit tests run on the in-memory IMAP server
(`internal/imapx/imapxtest`):
- `StartMem` has no UIDPLUS and `StartMemFull` has it.
- A session wrapper, in the way of `startMemWith`, renumbers a mailbox (delete
  and recreate it: a new `UIDVALIDITY`) and holds a command, so that a
  reconcile and a proof interleave deterministically.
- Gmail runs on the scripted `conn` fake of `internal/mailsync/gmail_test.go`.
- `make engine-it` against the Dovecot container is the real-path control
  (Phase 2's Done when).

## Phase 1 — Tag every copy (M)

Each save writes `X-Frostmail-Copy: <tag>` into the Drafts copy and records the
copy's path, UID and tag. A save without UIDPLUS binds only a UID it proves,
which closes case 3 of #449. `draft.open` reads an adopted copy's tag. Deletion
is unchanged in this phase.

| Step | Repo | Work | Stop condition | Size | Depends on |
| --- | --- | --- | --- | --- | --- |
| P1-S1 | frostyard/frostmail | **Store:** a migration adds `drafts.server_path`, `server_tag`, `pending_path` and `pending_tag`. **Tag:** 128 random bits, base32, a new value for every save. The Drafts copy builder writes `X-Frostmail-Copy`; the sent message never carries it. **Saving** (`internal/mailsync/drafts.go`): before the APPEND, one transaction writes `pending_path` and `pending_tag`. After the APPEND, one transaction reads the row, records `server_path`, `server_uid` and `server_tag`, and clears the pending pair. **Exact fetch:** a new `internal/imapx` helper fetches `Message-ID` and `X-Frostmail-Copy` for a set of UIDs (`BODY.PEEK[HEADER.FIELDS (…)]`). It returns each field's values unfolded and not merged, so a caller sees duplicate fields. **Without UIDPLUS:** `UID SEARCH HEADER X-Frostmail-Copy <tag>`, then the exact fetch. Bind only a UID whose single Message-ID and single tag both equal the save's; otherwise bind UID 0, still recording the path and the tag. This replaces the highest-UID Message-ID search. **`draft.open`** (`internal/engine/compose.go`): parse the tag from the raw bytes it already loads. One field: tagged. None: untagged. More than one, or a parse failure: record no copy (UID 0, no tag, no path). **Risk paths:** add `internal/mailsync/drafts.go`, `internal/engine/compose.go` and the helper's file at `L1`, with why "data loss: draft copies, ADR-0065". Must not change: the deletion op and its replay (`send.go`). | `make check` and `make engine-it` green. New tests: `TestDraftCopyGetsANewTagEachSave` (2 saves give 2 different tags, each stored on the row); `TestSentMessageCarriesNoTag`; `TestSaveWithoutUIDPlusBindsOnlyItsOwnCopy` (`StartMem`: another client appends `<other-x@y>` after the draft's `<x@y>`; the draft is bound to its own UID, never the other; fails on today's highest-UID search); `TestDraftOpenReadsTheCopyTag` (1, 0 and 2 tag fields, and a malformed header give tagged, untagged, no copy, no copy); `TestSaveRecordsAndClearsThePendingCopy` (the pending pair is on the row while the APPEND is held, and cleared after). The PR's risk-paths job labels it `risk:high`. | M | – |

- **Done when:** with the P1-S1 build on the Dovecot test server
  (`dev/incus/mailtest.sh`, in the `openbot-sandbox` Incus project), a draft
  saved twice shows 2 different `X-Frostmail-Copy` values in the raw source of
  its successive copies, and the sent message's raw source has no such field.
  The no-UIDPLUS test is the failure case: on today's search it binds
  `<other-x@y>`.

### Phase 1 Dovecot check (2026-12-02)

Phase 1 is done. P1-S1 merged in
[#466](https://github.com/frostyard/frostmail/pull/466) (`074567d`).

- **Build:** `main` at `074567d`. The `mailsync` integration tests were built
  for Linux with `CGO_ENABLED=0` and run inside the `frostmail-mailtest`
  container against `127.0.0.1`. The planning host cannot reach the
  container's address on the sandbox's bridge.
- **Test runs:** `TestDraftCopiesCarryFreshTagsOnDovecot` ran 5 times, each
  after a restore of the `clean` snapshot.
  - It passed 4 times (0.68 s to 2.36 s).
  - It failed once, in 0.46 s, inside the test helper `mailboxMessages`, with
    `imapx: message not on the server`. The helper searches the Drafts
    mailbox by Message-ID and then fetches each UID, so this error fits a copy
    that the old deletion expunged between the search and the fetch. The run
    does not prove that cause. The failure was in the test's own read, before
    any assertion about tags.
- **What the server held:** during one of the passing runs, `doveadm fetch`
  read test4's Drafts and Sent mailboxes in a loop. It saw 3 messages, all
  with Message-ID `<cafdf3643b1af02ae9668cb3234a5384@mailtest.test>`:

  | Mailbox | UID | Subject | `X-Frostmail-Copy` |
  | --- | --- | --- | --- |
  | Drafts | 1 | Integration: tagged copies | `ACUOAW6RM4C2QJLWJTIIM733C4` |
  | Drafts | 2 | Integration: tagged copies, again | `ANW667B6WXNZ6XNC2PAVUJ2H64` |
  | Sent | 1 | Integration: tagged copies, again | (no field) |

- **Failure case:** this was not re-run here. The PR records that putting the
  old highest-UID lookup back made `TestSaveWithoutUIDPlusBindsOnlyItsOwnCopy`
  fail, because it bound the unrelated UID.
- **Clean-up:** after the check, the container was restored to `clean` and
  stopped. `frostmail-desktop` was not touched.

## Phase 2 — Delete only proven copies (M + 3 × S)

Every deletion of a copy goes through one op and one replay that proves the
copy first. P2-S1 closes cases 1, 2 and 4 of #449, P2-S2 case 6, and P2-S3
case 5 (Gmail's Trash). P2-S4 cleans up copies a stop left pending.

| Step | Repo | Work | Stop condition | Size | Depends on |
| --- | --- | --- | --- | --- | --- |
| P2-S1 | frostyard/frostmail | **The proven replay, with no producer yet.** A new `internal/mailsync/draftcopy.go` holds `QueueRemoveDraftCopy(ctx, tx, accountID, store.DraftCopy{Path, UID, MessageID, Tag})` and the replay of its op. Kind `delete`; payload `{path, uid, messageId, tag}` with no `mailbox` field; the dispatcher tells the 2 payloads apart by `path`. Nothing calls it yet, and the old payload keeps today's replay. **Replay** (ADR-0065): SELECT the recorded path, exact-fetch the UID, and delete it only when it has exactly 1 Message-ID and 1 tag, both equal. Then search the tag and delete every other exact match. An op with an empty tag deletes nothing and settles as `untagged`. Proof, `STORE \Deleted` and `UID EXPUNGE` (UIDPLUS only) run in one selection on one connection; a reconnect or re-SELECT means proving again. **Settle or retry** (ADR-0065, Errors): the replay classifies its own errors and never returns an IMAP `NO`/`BAD` to the generic replay handling, which settles ops through `undo`. The op stays queued after connection, auth and timeout errors, a cancellation, a lost reply, a `SELECT` refused with `NO` without `[NONEXISTENT]` or with `BAD`, and a refused `STORE` or `UID EXPUNGE`. It settles when the copy was deleted, nothing matches, `SELECT` answers `NO [NONEXISTENT]`, or the copy is not proven. **Defer and continue:** transport, auth and timeout errors and cancellation keep today's session-failure path. A refusal in a healthy session (`NO`, `BAD`, a refused `STORE` or `UID EXPUNGE`) returns a new sentinel that the replay loop treats as `errAfterListing` is treated (`continue`). A new store method moves the op's `pending_ops.next_try_at` on a doubling backoff from 1 minute to 1 hour and counts `attempts`. An op whose `created_at` is 7 days old settles as `notProven`. **Kept:** the Activity entry `draftcopykept {accountId, path, reason: notProven \| untagged \| legacyOp}` (`schema/rpc/activity.yaml`, `make gen`, `docs/specs/rpc-api.md`, `internal/activity`). **Gmail (interim):** prove the copy in its folder, MOVE it to Trash, and stop. No STORE or EXPUNGE in Trash until P2-S3. **Risk paths:** add `draftcopy.go` at `L1`. Must not change: the erase op (ADR-0051), the Sent-copy append, any caller of the old op. | `make check` and `make engine-it` green. The tests queue the new op directly; each puts an unrelated message at the op's UID and asserts it survives, and each fails if the replay deletes by UID alone. `TestCopyDeleteAfterDraftsRoleChangeKeepsOtherMail` (case 1); `TestCopyDeleteAfterUIDValidityChangeKeepsOtherMail` (case 2, renumbered by the session wrapper); `TestCopyDeleteAfterServerChangeKeepsOtherMail` (case 4: same path, another server's mailbox). Also: `TestProvenCopyIsDeleted` (the success control); `TestCopyFoundByTagWhenItsUIDMoved`; `TestEveryExactMatchOfTheTagIsDeleted` (a duplicate is deleted even when the UID proved); `TestUntaggedCopyIsKept` (2 untagged messages with the draft's exact Message-ID both stay; `draftcopykept` `untagged`); `TestDuplicateHeaderFieldsAreNotProven`; `TestReplayClassifiesRefusals`, run through the actor's real replay loop: `SELECT` `NO [NONEXISTENT]` settles; `SELECT` `NO` with no code, `NO [UNAVAILABLE]` and `BAD` keep the op; a refused `STORE` keeps the op and expunges nothing; an op 7 days old settles as `notProven`. While a refused op stays queued with its `next_try_at` moved forward, an unrelated later op in the same account replays and a poll pass runs. It fails if a refusal reaches the generic handler or ends the session. `TestTransientErrorKeepsTheOp`; `TestRetryAfterLostStoreReplyProvesAgain`; `TestGmailInterimMovesTheProvenCopyAndDeletesNothingInTrash` (scripted conn: no STORE or EXPUNGE is sent in Trash). The PR is labelled `risk:high`. | M | P1-S1 |
| P2-S2 | frostyard/frostmail | **Every deletion goes through the proof.** All 4 triggers call `QueueRemoveDraftCopy` with the draft's recorded copy: a replaced copy and a copy saved while its draft was discarded (`drafts.go`), `draft.delete` (`compose.go`), and a sent draft (`send.go`). An old-payload op (`mailbox`, `uid`) now deletes nothing and settles as `legacyOp`; the entry's path is the current path of its mailbox ID, or empty when the ID names no mailbox. Remove `replayRemoveCopy` from `send.go`. **Older maild:** an older maild decodes the new payload with `mailbox` 0. `MailboxByID` then returns `ErrNotFound`, and its replay settles the op without a command to the server. | `make check` and `make engine-it` green. `TestDraftOpenDuringResyncCannotDeleteOtherMail` (case 6: the session wrapper holds a reconcile that writes a new `UIDVALIDITY` while `draft.open` adopts; then a discard; the unrelated message at the adopted UID survives; fails on today's path). `TestEveryTriggerQueuesTheProvenOp` (all 4 triggers; payload asserted). `TestLegacyDeleteOpDeletesNothing` (no STORE sent; the `draftcopykept` `legacyOp` event is asserted with the mailbox's path, and with an empty path when its ID no longer exists). `TestOlderDecodeOfTheNewOpFindsNoMailbox`: the new payload decoded as the old struct gives `mailbox` 0, and `MailboxByID` returns `ErrNotFound` (negative); the old payload still resolves its mailbox (positive). | S | P2-S1 |
| P2-S3 | frostyard/frostmail | **Gmail Trash** (`draftcopy.go`, ADR-0065 Gmail): after the MOVE, in one selection of Trash, exact-prove the moved UID before `STORE \Deleted` and `UID EXPUNGE`. Without `COPYUID`, search Trash by the tag and exact-prove each match first. Before a Gmail op settles because nothing matches at its source path, or because that path answers `NO [NONEXISTENT]`, search Trash by the tag and handle each match the same way: a MOVE whose reply was lost leaves no record in the op. Every Gmail cleanup, including one whose MOVE gave a `COPYUID` that proved, ends with a Trash search for the tag and deletes every exact match there before the op settles (a partial MOVE can leave a copy in each place). A copy that is not proven in Trash stays there and records `draftcopykept` `notProven`. | `make check` and `make engine-it` green. `TestGmailCopyDeleteRenumberedTrashKeepsOtherMail` (case 5: an unrelated message at the moved UID of a renumbered Trash survives; fails if Trash is expunged by the destination UID); `TestGmailCopyWithoutCopyUIDIsFoundByTagInTrash`; `TestGmailMoveLostAcrossRestartIsFinishedInTrash` (the scripted server has already moved the copy; a newly built actor that holds only the persisted op finds it in Trash by its tag, proves it and expunges it; a second subtest has the source path answer `NO [NONEXISTENT]`); `TestGmailSourceEmptyAndTrashEmptySettles`; `TestGmailPartialMoveLeavesNoCopyInTrash` (a newly built actor with the persisted op; 1 exact match at the source and 1 in Trash; both are deleted and an unrelated message in Trash survives; fails if the Trash search runs only on an empty source). | S | P2-S2 |
| P2-S4 | frostyard/frostmail | **Pending copies** (ADR-0065): a row's `pending_path` and `pending_tag` queue a deletion (UID 0, found by tag) and are cleared at 3 points: the actor's start, before any save; the next save, in its pending-write transaction; and `draft.delete` or a send, in the transaction that queues the current copy's deletion. | `make check` and `make engine-it` green. `TestPendingCopyIsDeletedByTag`, with 1 subtest each for the actor's start, the next save, discard and send: stop after the APPEND and before the record; the orphan is deleted by its tag, and an unrelated message survives. | S | P2-S2 |

- **Done when:** on the Dovecot test server in the `openbot-sandbox` Incus
  project, with a build that holds P2-S3 and P2-S4:
  - **Role change:** a draft is saved, the Drafts role moves to another
    mailbox, and an unrelated message is placed at the old copy's UID. Then
    the draft is discarded. The unrelated message is still on the server, and
    `mailctl activity` shows `draftcopykept` (`notProven`).
  - **Control:** a draft saved twice without a role change leaves exactly 1
    copy in Drafts, and `mailctl activity` shows no `draftcopykept` entry.
  - **Gmail:** P2-S1's and P2-S3's Gmail tests are the evidence for case 5. No
    live Gmail account is used.

### Phase 2 Dovecot check (2026-12-04)

Phase 2 is closed without 1 piece of its "Done when" evidence (below,
Missing piece). Its 4 steps merged in
[#469](https://github.com/frostyard/frostmail/pull/469) (`84403bd`),
[#471](https://github.com/frostyard/frostmail/pull/471) (`d31357b`),
[#480](https://github.com/frostyard/frostmail/pull/480) (`b000ec1`) and
[#484](https://github.com/frostyard/frostmail/pull/484) (`182aa97`). The
test gaps that P2-S3's review left were closed by
[#486](https://github.com/frostyard/frostmail/pull/486) (issue
[#479](https://github.com/frostyard/frostmail/issues/479)), before this check.

- **Build and server:** the integration tests of
  [#511](https://github.com/frostyard/frostmail/pull/511) (`56c452a`, reviewed
  head `224df40`) ran against the `frostmail-mailtest` Dovecot container in the
  `openbot-sandbox` Incus project. The values below come from the run at that
  head; Message-IDs and tags are new on every run.
- **Role change:** a draft was saved to `Drafts` (`UIDVALIDITY` 1796354430,
  copy UID 2). The original mailbox was renamed away and a new `Drafts` was
  created (`UIDVALIDITY` 1796354435), with an unrelated message at UID 2. The
  draft was then discarded.
  - The unrelated message was still on the server.
  - The typed Activity entry was `draftcopykept` with path `Drafts` and
    reason `notproven` (its wire value).
- **Control:** a draft saved twice without a role change (UIDs 3, then 4) left
  exactly 1 copy in Drafts (UID 4), and Activity held no `draftcopykept`
  entry. So [#483](https://github.com/frostyard/frostmail/issues/483) (a
  misleading `draftcopykept` when no copy exists) did not show here; it stays
  a follow-up.
- **Failure cases:** the role-change test failed its survival assertion with
  UID-only deletion in scratch. The double-save control failed its
  no-kept-entry assertion when a scratch build emitted a kept entry for a
  proven replacement. Neither claim says both failed under the same revert.
- **`mailctl activity`:** [#514](https://github.com/frostyard/frostmail/pull/514)
  (`cc33a40`) makes the default output name the path and the reason. On
  `main` at `cdeda27`, `TestLineDraftCopyKept` and the `mailctl` activity test
  pass. The second runs the real `mailctl activity` command over RPC on a
  separate, synthetic `draftcopykept` entry with path `Drafts` and reason
  `notproven`, not on the Dovecot run's entry, and it
  prints `Drafts: kept a draft's server copy (notProven: not proven to be that
  copy)`.
- **Gmail:** P2-S1's and P2-S3's Gmail tests, with #486's, are the evidence for
  case 5. No live Gmail account was used.
- **Missing piece:** "Done when" asks that `mailctl activity` show
  `draftcopykept` (`notProven`) after the role change on the Dovecot server.
  No single run did that. The Dovecot run recorded the typed Activity entry,
  and the `mailctl` test printed a synthetic entry of the same kind and
  reason. Brian's merge of this record
  ([#518](https://github.com/frostyard/frostmail/pull/518)) accepts closing the
  phase without that single run; until then the phase stays open.
- **Limit of the role change:** the `Drafts` role stayed at the same path, on
  a new mailbox. So the run does not tell whether the deletion uses the saved
  path or the mailbox that has the role now. The property the plan protects,
  that unrelated mail survives, held in the run.
- **#449, case 3 (a server without UIDPLUS):** `TestSaveWithoutUIDPlusBindsOnlyItsOwnCopy`
  shows that the save binds its own UID and not the unrelated one. No run
  discards that draft and shows the unrelated message survives on such a
  server, so this record does not close #449; it stays open for that control
  or Brian's word.
- **Evidence:** the PR bodies of #511 and #514.

## Later / ideas

- The Sent copy's replay skips its APPEND when `SEARCH HEADER Message-ID`
  finds a substring match (`internal/mailsync/send.go`), so a sent message can
  miss its Sent copy. It loses no mail, but it is the same substring fault: a
  follow-up issue, proved with the same exact fetch.
- Choosing the From address from another account ([ADR-0072](../adr/0072-choose-the-sending-account-in-new-compose.md), #495) reuses the same proof through `QueueDraftDeletions`.
- Untagged copies stay as duplicates. If they turn out to be common, a later
  decision could prove them by something stored per copy at save or adoption
  time.

## Open questions

_None._ The test seams are fixed above.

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
