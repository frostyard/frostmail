# Design: sync engine

Status: designed in M0, built in M1 (generic IMAP,
[plan 0003](../plans/0003-m1-headless-read-path.md)) and M4 (Gmail,
Microsoft, iCloud). Written by the planner, not by task cards
([ADR-0008](../adr/0008-local-executor-workflow.md)).

## Actors and connections

Code: `internal/mailsync` (`Manager`, `actor`, `reconcile`, `ops`) over
`internal/imapx.Session`.

- One actor goroutine per account owns that account's connections and
  schedules work by priority: **P0** what the user is viewing (a body, an
  attachment) > **P1** replaying `pending_ops` > **P2** INBOX > **P3**
  incremental sync of other folders > **P4** backfill and prefetch.
- Connections per account (Gmail allows 15): C1 runs commands and
  polling; C2 IDLEs on INBOX (All Mail on Gmail), re-issuing IDLE every 25
  minutes (`IdleMax`) so a server timeout does not end the watch; C3 fetches
  the bodies the user opens and prefetches others
  (`internal/mailsync/bodies.go`), so reading never waits behind a long pass
  on C1. C3 opens on demand, examines mailboxes read-only, keeps the mailbox
  it examined for the next request, and closes after two minutes with
  nothing to fetch. Provider profiles can lower the count.
- TCP keepalive stays on: the default `net.Dialer` in
  `internal/imapx/dial.go` sends a probe after 15 silent seconds, so a path
  that died without a close is noticed without an application heartbeat.
  A peer can still acknowledge TCP packets without answering IMAP.
- Reads during sync and body loads time out after 30 seconds without more
  response data. The limit is renewed as transport reads complete, including
  during a FETCH literal. With implicit TLS, this means complete TLS records,
  not individual bytes on the wire. The limit applies to the replies at the
  start and end of IDLE, not to the watch between them.
- Replay uses the same limit only for reads before the op's first server
  write. A stall there closes the connection and leaves the op queued. Server
  writes and reads after a write within that op keep their existing deadlines.
- Connect: CAPABILITY, ID; CONDSTORE needs no ENABLE because
  `SELECT … (CONDSTORE)` turns it on (RFC 7162 3.1);
  `LIST "" "*" RETURN (SPECIAL-USE SUBSCRIBED)`, with role fallback by name
  ("Sent Messages", "Deleted Messages" on iCloud).

## Initial sync

INBOX, then Sent, Drafts, then the rest. Fetch headers newest-first in UID
chunks of 500:
`UID FLAGS INTERNALDATE RFC822.SIZE ENVELOPE BODYSTRUCTURE MODSEQ
BODY.PEEK[HEADER.FIELDS (References In-Reply-To List-Id List-Unsubscribe
Authentication-Results)]`, plus `X-GM-MSGID X-GM-THRID X-GM-LABELS` on
Gmail. Preview text decodes one remaining layer of HTML entities, removes
Unicode format characters and the combining grapheme joiner, then collapses
whitespace. This removes newsletter preheader padding from newly computed
previews; stored previews are not rewritten by this formatting change.
The preview comes from a partial fetch of the first text part chosen
from BODYSTRUCTURE: `BINARY.PEEK[part]<0.2048>` with BINARY, else
`BODY.PEEK[part]<0.2048>` decoded locally (`mimex.DecodePart`).

## Bodies

Opening a message (P0) fetches what the reader shows
([ADR-0037](../adr/0037-fetch-what-the-reader-shows.md)):

- **The display copy** (`imapx.Session.FetchDisplay`): one `UID FETCH` of
  `BODYSTRUCTURE` and `BODY.PEEK[HEADER]`, then one of each part's
  `[path.MIME]` header and the content of the parts a reader shows: body
  text, invitations, images with a Content-ID or shown inline (up to 4 MB),
  attached messages (up to 1 MB). The parts are reassembled between the
  original boundaries. Other parts keep their header, with
  `X-Frostmail-Omitted: <size>`, and an empty body. It is stored in the
  blob store as `messages.display_sha`.
- **Small messages whole:** a message of 256 KB or less (`RFC822.SIZE`) is
  fetched whole, since one round trip is quicker than the display copy's
  two. So is a message whose structure has no boundary to rebuild.
- **Exchange's sections** (Outlook.com) carry the CRLF of the boundary
  after a part, two bytes more than BODYSTRUCTURE's size. The display copy
  cuts a part to its size when that is all there is more, which changes
  nothing on other servers. Exchange also lists its header lines in
  another order in `BODY[HEADER]` than in `BODY[]`; nothing reads that
  order. On 2026-10-16 the 37 display copies of the user's Outlook.com
  test account gave the same text, HTML and inline images as the whole
  messages.
- **Exchange's stand-ins:** a deleted calendar item lands in Deleted Items,
  which IMAP shows as a "Retrieval using the IMAP4 protocol failed"
  message. Exchange once answered the first FETCH of three such UIDs, which
  its SEARCH had listed, with no data. The next pass fetched them, so the
  store caught up within a pass.
- **The whole message** (`BODY.PEEK[]`, `messages.blob_sha`, `body_state
  = 'full'`) is fetched for Raw Source, Save, forwarding, redirecting,
  reopening a draft, and opening an attachment the display copy left out.
  `message.get`'s `bodyFetched` reports it.

C3 checks the store before each fetch, so a body two requests asked for is
fetched once. When a pass settles, C3 prefetches (P4) the bodies of
messages within 90 days in INBOX or from a VIP that have neither copy,
newest first and one at a time, by the same rules; a request from the user
goes before the next prefetch. A message that fails is not tried again
until maild restarts, and a connection failure stops prefetch until the
next pass.

**The sync window** ([ADR-0016](../adr/0016-sync-a-window-of-recent-mail.md)):
an account keeps the messages that arrived in its last `syncDays` days (0
keeps everything); the account's "Keep mail from" choice in Settings sets
it (`docs/specs/settings-ui.md`), as `mailctl account set --sync-days`
does. A pass that searches asks for
`UID SEARCH SINCE <first day>` instead of every UID, so S is the window:
older stored messages leave the store as deleted ones do, and a wider
window fetches what it adds. Without a window a pass searches when UIDNEXT
or the count moved or the store's count differs from the server's; with
one, when UIDNEXT or the count moved or the window's first day moved since
the last pass (`internal/mailsync/window.go`). Changing `syncDays` clears
the mailboxes' sync state, so the fast path does not skip the next pass; a
pass of the old window still running stores no state over the cleared one.
The [server-search RPCs](../specs/search.md#older-mail-on-the-server) use
standard IMAP to reach older mail with `BEFORE` on the applied window's
first day, without queuing work on the sync actor. The window still searches
only local mail and says how far back it looked (`docs/specs/ui.md`, Search
coverage).

## The reconcile pass

Every sync of a mailbox, initial or incremental, is one reconcile pass
(M1). It is safe to kill at any point and to run again.

1. `SELECT box (CONDSTORE)` (plain SELECT without CONDSTORE). Compare
   UIDVALIDITY with the stored value; on a change, see below.
2. **Fast path:** if UIDNEXT, HIGHESTMODSEQ and the message count all equal
   the stored state, the pass ends.
3. **Server UIDs:** if UIDNEXT or the count changed (or the sync window
   moved, above), ESEARCH `UID SEARCH RETURN (ALL) ALL`, or `SINCE` the
   window's first day (plain `UID SEARCH` without ESEARCH), gives the server
   set S; L is the local set.
4. **New:** fetch headers for S \ L, newest first, in chunks of 500,
   leaving out the UIDs that queued moves are taking out of the mailbox:
   the store has moved those already and the server will when the moves
   replay. Each chunk is one transaction: insert (idempotent on
   `(mailbox, uid)`), thread, index, emit `message.changed`.
5. **Gone:** delete L \ S in one transaction and emit `message.removed`.
6. **Flags:** with CONDSTORE, `UID FETCH <L ∩ S> (FLAGS MODSEQ)
   (CHANGEDSINCE stored)`; without it, fetch FLAGS for the local window and
   compare. Flags with a pending local op are not overwritten.
7. Store UIDVALIDITY, UIDNEXT, HIGHESTMODSEQ and the count, which arms the
   fast path for the next pass.

QRESYNC (`SELECT … (QRESYNC …)` with `VANISHED (EARLIER)`) would replace
steps 3 and 5 with one round trip, but the go-imap client does not implement
it, and Gmail and Outlook do not offer it. It is a later patch to the fork for
Dovecot and Fastmail.

## Change detection

- INBOX: C2 IDLEs; any unsolicited EXISTS, EXPUNGE or FETCH ends the IDLE and
  queues a reconcile pass for INBOX (target: visible to clients within 5 s).
- The poll backstop: every poll interval (default 5 minutes) C1 also
  reconciles INBOX, by `SELECT` and the pass's fast path, and never with a
  `STATUS` on the mailbox C2 may have selected (RFC 3501 §6.3.10). Mail an
  IDLE watch stops reporting therefore arrives within one interval. A pass
  that inserts new mail records an activity entry for it; an unchanged pass
  takes the fast path and records nothing, and a flag-only change records no
  new-mail entry.
- Other mailboxes: `STATUS (MESSAGES UIDNEXT UIDVALIDITY HIGHESTMODSEQ)` on
  C1 every poll interval, and a pass for each mailbox whose status differs
  from the stored state. NOTIFY (Dovecot) can replace polling later.

## UIDVALIDITY change

M1 drops the mailbox's local messages and runs the pass as if new; bodies
are refetched on demand and land on the same blob (content addressing).
Later: refetch UIDs with Message-ID (and `X-GM-MSGID`), re-attach existing
messages by (Message-ID, date, size) to keep local IDs and avoid the
refetch. Queued actions already re-resolve their targets as described below.

## Gmail

Sync All Mail, Trash and Spam keyed by `gm_msgid`; labels from
`X-GM-LABELS` become `message_mailbox` rows (`\Inbox` is a label). Archive
removes `\Inbox`; move edits labels; delete moves to `[Gmail]/Trash`. Threads
come from `X-GM-THRID`. Never append to Sent (Gmail saves sent mail itself).
The decision and every operation's mapping are in
[ADR-0012](../adr/0012-gmail-labels-as-memberships.md); provider quirks in
[accounts.md](accounts.md).

- **Selection:** an account syncs this way when its profile says Gmail and
  the server offers `X-GM-EXT-1` (`internal/mailsync/gmail.go`). After the
  first pass its labels are marked, which is how offline actions, taken
  without a connection, know the account is Gmail.
- **The Gmail pass** reconciles All Mail, Spam and Trash in that order, each
  with the CONDSTORE fast path, then prunes messages no folder holds. Any
  change runs the whole pass, because a message that leaves one folder may
  have arrived in another; removing a UID keeps the row until the prune, so
  a message moved to Trash keeps its ID and cached body. C2 idles on All
  Mail, which reports new mail; Gmail's IDLE does not report label or flag
  changes made elsewhere, so every minute (`GmailPoll`) a poll checks All
  Mail, Spam and Trash with `STATUS` and runs a pass when the
  account-wide HIGHESTMODSEQ moved.
- **Older mail in a label.** The All Mail `SINCE` window determines which
  server mail can populate local label memberships: their rows come from
  the `X-GM-LABELS` of All Mail messages. Server search takes the complementary
  `BEFORE` day from All Mail's completed pass, not from the clock or a
  label's sync state. It uses the label's own IMAP `EXAMINE` and UIDVALIDITY
  for its result handles. Spam and Trash keep their independent windows.
- **Offline actions** (`internal/mailsync/gmailops.go`) act on the message's
  copy in its synced folder. `message.move` takes an optional
  `fromMailboxId`, the label being left; without it a message leaves INBOX
  when it is there. Label edits queue a `labels` op (`STORE ±X-GM-LABELS`
  on All Mail UIDs); moves into or out of Spam and Trash queue a `move` op.
  Out of Spam or Trash into a label, the MOVE's UIDs belong to the label
  folder and are dropped: the All Mail copy arrives with the next pass.
  `message.copy` into a label adds it (a `labels` op); only labels take
  copies, and only messages in All Mail are copied. Starred follows
  `\Flagged` locally at once, so it takes no copies. Like flags, server labels do
  not overwrite a message a queued op covers; a refused op makes the next
  pass refetch the source's flags and labels.

## Threading (non-Gmail)

Incremental JWZ over `thread_refs`: each Message-ID (seen or referenced) maps
to a thread; a message referencing two threads merges them. Subject grouping
(`mimex.NormalizeSubject`, compared case-insensitively) only joins a message
that has a `Re:` prefix and no references, within 7 days.

## Offline actions

A server that keeps no keywords (Outlook.com, the profile's `NoKeywords`)
answers OK to a `STORE` of `$MailFlagBit0-2` or another keyword and stores
nothing. Such an account sends only system flags, `$Forwarded` and
`$MDNSent`, so a color reaches the server as `\Flagged` alone. Its passes
read flags back with `UpdateSystemFlags`, which keeps the stored keywords,
and the stored color while the server has the message flagged.

M1 implements flags (`\Seen`, `\Flagged`, `\Answered`, Mail.app color bits),
moves, and deletes (to Trash; expunge when already in Trash or when the
account has no Trash). M5 adds mailbox create, rename and delete
([organize.md](organize.md#mailboxes)). Copies (M4.5, the list's Copy to) queue a `copy` op
and change nothing locally: on a folder server each copy is a new message,
so after the replay's `UID COPY` the actor reconciles the destination at
once and the copies arrive as messages of their own (a copy older than the
account's sync window is not fetched, like any message there). A refused op (a NO from the server) is marked failed
and its local change undone: moves return to the source mailbox, and flag
and expunge failures clear the mailbox's stored modseq so the next pass
refetches every flag.

One transaction: optimistic change, a `pending_ops` row, a
`pending_op_messages` row per message it covers, and a durable event. Ops
replay in order, before every pass. The action queues the source mailbox and
its UID with the UIDVALIDITY that gives it meaning. If SELECT returns a
new generation (or a legacy queue entry has no generation), UID SEARCH by
Message-ID only narrows the candidates. Replay requires exactly one match
on the full Message-ID, size, and Date header (or INTERNALDATE if the Date
header was absent or invalid). It never trusts the old number in the new
generation. A bulk Trash or Junk erase still requires the original
generation, so a reset restarts the local age used by retention (ADR-0051).

Flags go as `+FLAGS`/`-FLAGS` deltas. Until replay finishes, reconcile leaves
the flags of messages covered by a queued action alone. A dropped action
restores local placement or clears flag state for refetch. Every action
(move, delete, flags, copy, Gmail label edit) finds its messages on the
server one by one: it applies to those it can prove, and for the missing or
unproven ones maild records a refusal for the main window and logs it in
Activity. On Gmail, a flag change made before a message restored from Spam or
Trash is synced in All Mail finds it there by Gmail message ID. Actions
that depended on an unproven move result are dropped and reported, not sent
against another copy. Connection failures leave work queued for retry rather
than declaring the actions refused. A server with neither MOVE nor UIDPLUS
cannot safely move mail: the actor refuses the move (including Delete to
Trash), restores the source placement, and reports the refusal without
interrupting sync.

A Delete of a message whose move to Trash is still queued is refused, not
turned into an expunge: it may be the same Delete repeated. Once the move
completes, Delete in Trash erases. The desktop also leaves out a message that
reached Trash after the list was drawn.

Moves use MOVE, or COPY + `\Deleted` + `UID EXPUNGE` with UIDPLUS, never
bare EXPUNGE. Undo queues the inverse in the same way as a move. If the
first move still has no destination UID, the inverse waits in the durable
queue, even through a maild restart. The first move hands its server UID
and generation from COPYUID to the dependent action in the same transaction
that completes the first move. On a MOVE-only server without COPYUID, the
actor requires a unique identity beyond the destination's pre-MOVE UID
frontier. On Gmail, moving out of Spam or Trash into a label restores the
message to All Mail. Before All Mail syncs, an inverse move back to Spam
or Trash resolves the source by Gmail message ID, not the label's COPYUID.
Other moves that would need to edit that copy's labels, and Delete without
a local All Mail copy, are refused visibly in this window. A reminder still
fires if its move to the inbox is refused. If a sent move
leaves no usable local source for Undo, maild reports the refusal instead
of guessing. The optimistic membership shows the latest queued move even
if an earlier move is on the wire. One inverse call can cover several
messages. The window's history is lost when the window closes.

## Sending (M3)

The outbox sets `send_at = now + undo delay` (or the send-later time) and
assigns the Message-ID at queue time. State becomes `sending` before DATA; on
restart a `sending` row first searches Sent for its Message-ID. SMTP 4xx
retries, 5xx fails. Append to Sent unless the account's `server_saves_sent`
(probed once: search Sent for the Message-ID 30 seconds after the first
send). Drafts: APPEND the new version, then delete the old UID.

## Auth (M4)

OAuth with a loopback redirect and PKCE through xdg-open or the OpenURI
portal; refresh tokens in Secret Service, access tokens in memory, refreshed
5 minutes before expiry; one retry on an auth failure, then `needs_reauth`.
Microsoft: `IMAP.AccessAsUser.All`, `SMTP.Send`, `offline_access`; work
tenants need admin consent for new apps (since November 2025). Gmail:
restricted scope; for personal use an unverified app in production status or
an app password (testing-status refresh tokens expire after 7 days).
