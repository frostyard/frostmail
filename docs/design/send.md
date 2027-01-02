# Drafts and sending

Living document. Rationale: [ADR-0010](../adr/0010-compose-and-send.md),
[ADR-0065](../adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md)
(deleting a draft's copy; built in
[plan 0019](../plans/0019-prove-a-draft-copy-before-deleting-it.md)).
Contracts: [specs/rpc-api.md](../specs/rpc-api.md) (`draft.*`, `outbox.*`,
`address.suggest`).

## Overview

```
compose window ── draft.update ──► drafts (store) ──5 s quiet──► Drafts mailbox (APPEND, replace)
               ── draft.send ────► outbox row (queued, due in 10 s) ──► worker ──► SMTP
                                         ▲ outbox.cancel                     │
                                         └────────── draft ◄────────────────┘ accepted ──► Sent (APPEND) ──► sent
```

## Drafts

- A **draft** is structured content in the `drafts` table: account,
  identity, To/Cc/Bcc, subject, HTML body, the attachments (blob ID, name,
  type, size), the reply context (`In-Reply-To`, `References`, the source
  message), a stable Message-ID for its Drafts copy, and the server copy's
  mailbox path, UID and copy tag.
- `draft.create` makes an empty draft with the identity's signature, or a
  reply, reply-all or forward of a message (below). `draft.update` replaces
  the content and moves `updated_at` forward: to the clock, or 1 ms past its
  old value when the clock has not moved on (times have millisecond
  resolution, and an edit must always be newer than the copy saved before
  it). Every change emits `draft.changed`.
- `draft.copyToAccount` copies a locally confirmed version into a new draft
  for another writable account. The same transaction reads the source,
  refuses a reply or forward kind, an In-Reply-To, a stale version or any
  linked outbox row, then creates, attaches by blob ID, touches and announces
  the new draft. It does not call the outbox or delete the source. The
  editor discards the source only after confirmation, passing that same
  version to `draft.delete`, which then checks the version and the absence
  of outbox rows again before using the existing discard path. There is no
  stored link between the drafts.
- **Server copy:** the account's IMAP actor looks for drafts quiet for 5
  seconds whose server copy is older than their content (`saved_at <
  updated_at`). It builds the message with Bcc kept, half-typed recipients
  left out, and a new copy tag (`X-Frostmail-Copy`, below). It APPENDs the
  message to the Drafts mailbox with `\Draft` and `\Seen` and records the
  copy: the mailbox path, the UID and the tag, with `saved_at` = the
  `updated_at` it built from. Then it queues the previous copy's deletion as
  an offline op. Offline, it waits. A new draft counts as saved until its
  first edit, so drafts opened and closed untouched never reach the server.
  Deleting a draft and sending it queue its copy's deletion the same way. A
  copy the server refuses is retried after the draft changes again.
- **Deleting a copy** ([ADR-0065](../adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md)):
  every deletion of a draft's copy (a replaced copy, a copy saved while its
  draft was discarded, `draft.delete`, a sent draft) goes through 1 op that
  records the copy's path, UID, the draft's Message-ID and the copy's tag.
  - The replay selects that path and fetches the UID's `Message-ID` and
    `X-Frostmail-Copy`. It deletes the message only when both equal the
    recorded values exactly. Then it searches the mailbox for the tag and
    proves and deletes every other exact match the same way.
  - An untagged copy, saved before ADR-0065 or adopted from another client,
    is never deleted.
  - Ops queued before ADR-0065 hold no Message-ID and delete nothing.
  - A copy that is not proven stays on the server, and Activity records that
    it was kept (`draftcopykept`). The app and `mailctl activity` show the
    matching mailbox's display name, or an unknown server path without
    control characters. A missing path is "a mailbox"; only an explicitly
    empty path says "a mailbox that no longer exists".
  - A proven copy gets `\Deleted`, then `UID EXPUNGE` when the server has
    UIDPLUS; without UIDPLUS it is never expunged.
  - On Gmail the proven copy moves to Trash and is proven again there before
    it is expunged. Before a Gmail op settles on an empty or missing source,
    it looks for the tag in Trash, where a MOVE with a lost reply left it.
  - A connection error ends the session as for any op. A refusal defers the
    op on a backoff and the replay goes on with the next op. Only a deletion,
    no match, a nonexistent mailbox or a failed proof settles it, and an op
    still queued after 7 days settles as kept.
  - Every Gmail cleanup ends with a search of Trash for the tag, so a partial
    MOVE leaves no copy behind.
  - Without UIDPLUS the save searches for its tag and binds only a UID it
    proves; otherwise it binds no UID.
  - Before the APPEND the row records the pending copy's path and tag. A
    pending copy left by a stop between the APPEND and its record is deleted
    by its tag at the actor's start, at the next save, or when the draft is
    deleted or sent.
  - The sent message carries no tag.
- **Before the copy:** `draft.unsaved` lists the drafts no stored message
  of their account holds (by Message-ID) and the Outbox does not hold.
  The Drafts list shows them, marked Not Saved, until their copy arrives
  ([ui.md](../specs/ui.md#message-list)), so a draft made offline or
  with sync off stays visible.
- **After an edit:** `draft.olderCopies` lists the IDs of the stored copies
  of drafts whose latest edit the server does not have. The app marks them
  ([ui.md](../specs/ui.md#message-list)). It only reads.
  - A copy is found by its Message-ID. One without a Message-ID is found by
    the path and UID it was opened from, so not after the first save or
    when its UID changes.
  - After the save, the old copy stays listed until it is removed, if it has
    a Message-ID and its date is in an earlier second than the new copy's.
- `draft.open` on a message (normally in Drafts) returns the draft with the
  same Message-ID if there is one; otherwise it parses the message into a
  new draft (recipients including Bcc, subject, HTML or text body,
  attachments) that keeps the Message-ID and adopts the message as its
  server copy, with the tag read from the message's own header (untagged
  when there is none), so the next save replaces it. This lookup still
  returns the draft after a failed send. Sending it again replaces a
  definitively failed row; a new send of an edited draft keeps the old
  unconfirmed warning separate. Summary editability is separate: the
  desktop uses it to avoid offering ordinary editing while a previously
  built send is queued, sending, or already accepted.

## Replies and forwards

- **Reply:** To is the source's Reply-To, else From. **Reply all** adds the
  source's To and Cc to Cc, without the account's own addresses and without
  duplicates. Subject gets `Re: ` unless it already starts with a reply
  prefix. `In-Reply-To` is the source's Message-ID; `References` is the
  source's References plus its Message-ID.
- **Forward:** no recipients; subject gets `Fwd: `; the body starts with a
  header block (From, Date, Subject, To) and the source's text; the source's
  attachments are attached again ([rendering.md](rendering.md), Attachments).
  A corrupt attachment marked `inline` is left out, here and in a reopened
  draft.
- **Forward as Attachment** (draft kind `attached`): as a forward, but the
  body is only the signature and the source is attached whole, as
  `<subject>.eml` (`message/rfc822`, sent as `application/octet-stream`
  with the rest); the draft is stored as a forward.
- **Redirect** (`message.redirect {id, to}`): the source without its
  `Bcc` header, with `Resent-From` (the account's default identity),
  `Resent-To`, `Resent-Date` and `Resent-Message-ID` above the original
  headers (RFC 5322 3.6.6). The outbox queues it to the new recipients
  only; the undo delay applies and the Sent copy is filed as for any send.
- **Quoting:** replies quote the source's HTML (or its text, escaped and with
  line breaks) inside `<blockquote type="cite">` after an attribution line
  "On <date>, <name> wrote:". The quoted HTML is the sanitized rendering, so
  remote images stay out.
- **Quoting the selected text** (P-508): `draft.create` of a reply or a
  reply-all takes an optional `quote`, the plain text the user selected in
  the reader ([ui.md](../specs/ui.md#reply-with-the-selected-text)). maild
  turns CR LF and CR into LF, trims the white space around it, and quotes
  what is left as it quotes a text-only message (escaped, line breaks as
  `<br>`, in 1 paragraph), under the same attribution line and in the same
  cite blockquote. It is text, never HTML, so nothing in it is sanitized or
  rendered, and a quoted message's inline images do not come with it. A
  `quote` that is empty or only white space quotes the whole message. A
  `quote` with any other kind (new, forward, attached) is `invalidParams`.
  maild does not check that the text is in the source: the selection is
  the user's own choice, and the draft is theirs to change.

## Building a message

`internal/compose` turns a draft into RFC 5322 bytes:

- Headers: `Date`, `From` (identity), `To`, `Cc`, `Subject` (RFC 2047 when
  needed), `Message-ID`, `In-Reply-To`, `References`, `MIME-Version`.
  `Bcc` is written only in the Drafts copy, so the recipients survive on the
  server; a sent message's Bcc recipients only go into the SMTP envelope.
  Before writing anything, the builder rejects CR, LF or NUL in any header
  value (header injection), addresses that are not bare addr-specs, and
  malformed message or content IDs.
- Body: `multipart/alternative` with `text/plain; charset=utf-8` (made from
  the HTML with `mimex.HTMLToText`) and `text/html; charset=utf-8` (the
  draft's HTML in a minimal document), both quoted-printable. The HTML part
  sits in `multipart/related` with the inline images when there are any,
  and the alternative in `multipart/mixed` with the attachments when there
  are any. Attachments are base64 with the file name in
  `Content-Disposition` (RFC 2231) and in `Content-Type`'s `name` (RFC 2047,
  for older readers); `multipart/*` and `message/*` types are sent as
  `application/octet-stream`. The result is 7-bit with CRLF line endings.
- **Inline images:** a quoted message's inline images appear in the draft's
  HTML as base64 `data:` image sources or `mailpart:` URLs. When building,
  maild replaces them with `cid:` URLs and adds each distinct image URL
  once as an inline part. Images pasted into the editor use the same path.
  The stored draft and reader keep their original URLs; invalid data
  sources stay as written. Remote images were never in the quoted rendering.
- The same builder makes the Drafts copy and the sent message.

## Outbox

- `draft.send` validates (at least one recipient, every address parses,
  attachments within the limit), builds the message, stores it as a blob,
  and inserts an outbox row: state `queued`, `send_at` = now + the undo
  delay (10 seconds; `FROSTMAIL_UNDO_DELAY`), the envelope recipients (To,
  Cc, Bcc), and a fresh submission Message-ID, separate from the draft's
  stable ID. A draft already queued, sending or accepted is a conflict.
  A new send replaces a definitively failed row of the same draft; an
  unconfirmed row keeps its snapshot and warning but loses the draft link
  when an edited draft is sent. An unchanged unconfirmed draft must be
  handled from Outbox. The outbox records which draft version it built. The outbox
  syncs the built blob's directory entries and commits the queue row with
  a WAL flush ([ADR-0077](../adr/0077-sync-outbox-handoffs-to-disk.md)).
- **The undo delay** is the `undoDelay` setting (0, 10, 20 or 30 seconds,
  10 by default; [organize.md](organize.md#settings)). 0 queues the row due
  at once. `FROSTMAIL_UNDO_DELAY`, when set, overrides it (tests).
- **Send Later** ([ADR-0025](../adr/0025-maild-keeps-send-later-remind-me-and-undo-send.md)):
  `draft.send {id, sendAt}` with a time later than the undo delay builds
  the message with `sendAt` as its `Date` and queues the row `scheduled`,
  due at `sendAt`. `outbox.reschedule {id, sendAt}` rebuilds a scheduled
  row's message from its unchanged draft with the new `Date`, keeping the
  submission ID, and moves `send_at`; a
  `sendAt` within the undo delay makes it an ordinary send, after the undo
  delay and dated now, as `draft.send` would. `OutboxItem.scheduled` tells
  the app which rows are Send Later rather than in their undo window. The
  sender waits at most a minute between looks at the clock: timers stop
  while the computer sleeps, so a scheduled time is checked against the
  wall clock.
- `outbox.cancel` deletes a `queued` row unless an earlier submission may
  already have gone out. It emits `outbox.changed` with `deleted` and
  returns the draft, which the app reopens. For mail queued without a draft,
  Cancel sending stops the send without opening a composer. `outbox.retry`
  queues a `failed` row again, now, with the same message and envelope. `outbox.dismiss` removes an
  unconfirmed failed row (or one still queued to retry) without submitting
  mail, filing a Sent copy or deleting its draft. It works whether or not
  there is a draft. A superseded [invitation reply](pim.md#invitations)
  waiting to send or retry is removed from the Outbox, even when unconfirmed.
  Removing it does not establish whether its earlier submission went out.
- **Sender** (one goroutine per account beside its IMAP actor, so mail goes
  out while IMAP is down): wakes when a row is queued and when the next
  falls due; claims due rows oldest first (`queued` → `sending`, compare and
  set) and syncs that claim to disk before SMTP (`internal/smtpx`): connect
  (implicit TLS or STARTTLS), AUTH
  PLAIN or LOGIN, the announced `SIZE` checked, `MAIL FROM` (identity),
  `RCPT TO` each recipient (any refusal aborts the whole message), `DATA`.
- **Accepted:** one transaction marks the row `accepted`, deletes the draft
  if unchanged and queues its server copy's deletion, counts the recipients for
  suggestions, and queues the Sent copy as an offline op. Older outbox
  rows without a draft version keep drafts edited after the queue time.
  The IMAP actor replays the op: unless Sent already holds the Message-ID,
  it APPENDs the message with `\Seen`, then marks the row `sent`. Gmail and
  Outlook.com file sent mail themselves (the profile's `SavesSent`), so their rows go
  straight to `sent`; without a Sent mailbox, or when
  the server refuses the copy, the row is marked `sent` too (the message did
  go out). After filing the copy, or after SMTP acceptance for a provider that
  files it, the IMAP actor refreshes Sent without waiting for its next poll.
  On Gmail this is the normal label sync through All Mail, not an extra copy.
  A sync error retries through normal IMAP recovery; it neither fails the
  send nor queues the message again.
- **Definite failures:** a temporary error without an SMTP reply retries
  after a minute; an explicit 4xx reply retries after 1, 2, 5 and 15 minutes
  by attempt, then hourly. A 5xx reply, a rejected login or a message over
  the server's `SIZE` marks the row `failed` and keeps the draft for Retry
  and Edit. `last_error` keeps the reason. A confirmed TCP connection failure
  tags that reason for the Outbox summary, not for deciding retries. See
  [the compose UI spec](../specs/compose-ui.md#saving-and-sending).
- **Unconfirmed submission:** if maild tries to finish DATA but gets no
  conclusive reply, it checks Sent on a read-only IMAP connection. This
  also handles `sending` claims left by a crash or account restart. A copy
  with the exact Message-ID settles the outbox row as `sent`, without a
  new submission or Sent copy. Redirects use their `Resent-Message-ID`.
  Outlook.com can rewrite the Message-ID;
  its original is checked in `X-Microsoft-Original-Message-ID` (the
  profile's `OriginalMessageID`). Replies thread on Outlook's Message-ID.
  If no copy is found or Sent cannot be checked, the row is `failed` with
  `deliveryUnknown`; the draft is kept, and the user is warned to check
  Sent before choosing Retry or Dismiss warning. Retry checks Sent again
  before submitting, in case the copy arrived late. Even a definite
  refusal on retry leaves the original warning in place. There is no
  automatic resend while delivery is unconfirmed. Activity reports the
  unconfirmed submission separately from a definite failure.
- **After a crash or restart:** `accepted` rows need nothing, since their
  Sent copy is a durable op. Restoring an older VM snapshot can discard
  even synced commits; the outbox cannot undo a send the server accepted.

## Attachments

- `draft.attach {id, path}` reads a local file (the app's file dialog or a
  drop), stores it in the blob store, and adds `{blob, name, type, size}`
  to the draft; the type comes from the file name, then sniffing.
- maild budgets the **total raw bytes** of a draft's attachments per
  sending account ([ADR-0086](../adr/0086-budget-attachments-for-the-smtp-account.md)).
  With a known SMTP `SIZE`, it reserves 1,000,000 bytes for the body and MIME
  overhead, divides the remainder by 1.37 for base64 and wrapping, rounds
  down, and clamps the result to 0–49,999,999 bytes. With no known `SIZE`
  (including zero), the budget is 25,000,000 bytes.
- `draft.get` and `draft.copyToAccount` return `attachmentLimitBytes`.
  A forward, reopened draft or account switch keeps its existing files
  even over budget. The window warns; `draft.attach` and `draft.attachData`
  refuse additions that would exceed the budget and check it in the same
  transaction as the attachment insert.
- `draft.send` refuses an over-budget attachment total with `invalidParams`.
  The built message still must fit known SMTP `SIZE`; if both limits are
  exceeded, the built-message error takes precedence. A large body can
  make the message too large even with attachments within budget.
- maild reads `SIZE` at each submission and saves it on the account without
  emitting an event, only if the SMTP settings still match the submission.
  Changing the SMTP settings forgets it.

## Addresses

`addresses (address, name, count, last_seen)` is updated by `InsertHeaders`
for every From, To and Cc address and by sending. `address.suggest {prefix,
limit}` matches the address or any word of the name by prefix,
case-insensitively, ranked by `count` and then `last_seen`.

## Compose windows

- The main window opens a compose window for the draft (an existing window
  for that draft is focused instead).
- The compose UI: identity menu (when the account has several), To, Cc and
  Bcc fields with address tokens and suggestions, subject, a TipTap editor
  with a formatting bar, an attachment strip, Send, and close. Closing
  (including on Quit) keeps edited and reopened drafts, but discards a
  fresh draft if the user did not edit it or start attaching a file.
  Prefilled mail links, replies, reply-alls and forwards are still
  untouched. A draft maild already removed counts as discarded. If the
  editor does not acknowledge a native Close within three seconds, the
  desktop closes it without further draft handling. Delete Draft discards
  a draft explicitly.
- Each window has its own bridge connection to maild; closing the window
  closes it.

## Unsubscribing

[ADR-0027](../adr/0027-unsubscribe-with-one-click.md) decides the methods
and limits.

- **Which methods** (`internal/unsubscribe.Parse`): the stored
  `List-Unsubscribe` gives an `https:` URI and a `mailto:` address;
  one-click needs the stored message's `List-Unsubscribe-Post:
  List-Unsubscribe=One-Click` and `dkim=pass` in the stored first
  `Authentication-Results`. `message.unsubscribeInfo {id}` returns the
  methods best first (oneclick, mail, web), the list's name (List-Id's
  phrase, else its ID, else the sender), where each goes, and whether the
  user left the list before.
- **One-click** (`unsubscribe.Poster`): an `http.Client` with no cookie
  jar, no proxy, no redirects, 10 seconds, `User-Agent: Frostmail`; its
  dialer checks each address it is about to connect to, after DNS, with
  `internal/netguard` ([ADR-0074](../adr/0074-own-the-local-mail-runtime.md)).
  It refuses loopback, private, link-local, multicast, unspecified, shared
  (RFC 6598), the IETF protocol block, benchmarking, the reserved block,
  the documentation ranges, NAT64, Teredo, 6to4 and site-local, IPv4-mapped
  included. A 2xx is success; anything else is `unavailable` with why, and
  nothing is remembered.
- **Mail:** a message from the account's default identity to the
  `mailto:` address, with its subject (else "unsubscribe") and body,
  queued in the outbox.
- **Web:** `message.unsubscribe` returns the URL; the app opens it as it
  opens links.
- **Remembered:** `unsubscribes (key, at)`, keyed `list:<List-Id>`, else
  `message:<id>`; later mail from the list reports `done`.

## Snippets

Named pieces of text the user inserts in compose (plan 0014 Phase 3,
[specs/parity.md](../specs/parity.md) P-503). They are a list preference
as [ADR-0026](../adr/0026-preferences-live-in-maild.md) has them: a table,
methods and an event of their own, local to this machine.

- `snippets (id, name, html, updated_at)` (a migration). `name` is
  trimmed, 1 to 60 characters, with no control characters, and unique
  without case. `html` is at most 64 KiB; the app makes it from plain text
  as it makes a signature (`signatureHtml`), and maild stores it as it is
  given, as it stores a signature. At most 200 snippets.
- `snippet.list` returns every snippet by name without case, then by id.
  `snippet.create {name, html}` and `snippet.update {id, name?, html?}`
  return the snippet; `snippet.delete {id}`. A taken name is `conflict`,
  an unknown id `notFound`, a name or text out of bounds and the 201st
  snippet `invalidParams`. Every change emits the durable
  `snippet.changed`.
- `mailctl` has no snippet commands, as it has none for VIPs or smart
  mailboxes.
- A snippet is not a signature: it goes in at the cursor, and a draft's
  signature is still the identity's
  ([Drafts](#drafts)). A second signature is a snippet named for it.

## Operational notes

- `mailctl send` builds and sends a draft from flags and stdin, for tests and
  scripts. If `--wait` times out, delivery is not confirmed; the daemon may
  still be sending. `mailctl outbox dismiss` clears an unconfirmed warning
  without sending or claiming delivery. `--attach` names a path that
  maild must be able to read; see [Flatpak command line](desktop.md#flatpak-command-line).
- The test server's Postfix allows 50 MB messages (`message_size_limit`),
  so 25 MB attachments fit after base64.
