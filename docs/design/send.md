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
  message), a Message-ID chosen at creation, and the server copy (its
  mailbox path, UID and copy tag).
- `draft.create` makes an empty draft with the identity's signature, or a
  reply, reply-all or forward of a message (below). `draft.update` replaces
  the content and moves `updated_at` forward: to the clock, or 1 ms past its
  old value when the clock has not moved on (times have millisecond
  resolution, and an edit must always be newer than the copy saved before
  it). Every change emits `draft.changed`.
- **Changing accounts** ([ADR-0072](../adr/0072-choose-the-sending-account-in-new-compose.md)):
  `draft.move` replaces a new message's draft in one transaction. It stores
  the submitted content under the destination identity, creates a destination
  Message-ID, transfers attachment references and retires the old ID. The
  old account's saved and pending copies go through the same proof as discard.
  After a source APPEND disconnect, cleanup deletes only a copy it can prove
  when it checks. It records an absent or unproven copy in Activity and
  settles, releasing the folder rename and delete guard. A copy that
  becomes visible later can remain in the original account. A server refusal
  during the move's ownership lookup also settles as unproven. Waiting for
  the seven-day retry limit would hold folder changes for a copy maild
  cannot safely delete. A transport failure still requires reconnecting.
  Gmail still checks Trash after an empty source search or a successful
  MOVE. Refusals during deletion of an already proven copy retain their
  usual retry policy.
  A draft with an active outbox submission cannot move. As with a new send,
  failed rows are removed when the move succeeds. A retry with the original
  ID and destination returns the replacement without saving the submitted
  content again. The destination account owns the new copy and authenticates
  submission. Lodge replaces the frame's route with the saved draft's ID
  and keeps the editor mounted. The desktop keeps its native window name
  for Quit and close handling, updates its reload address, and uses the
  current draft ID to find and raise the existing editor. During the move
  reply, the destination draft's previous ID still points to that editor.
  Compose saves further edits after the desktop registers the new ID.
  Compose follows the original generated signature's position through editor
  transactions. It
  replaces an untouched signature when From changes, and stops tracking it
  after an edit or removal. The position is local to the open editor.
  Each later move updates both addresses again. A restarted desktop webview
  asks the shell for the current draft before rendering, even if it starts at
  the original URL. Ordinary autosaves can proceed during an upload. A sender move waits
  for earlier attachment operations, and attachment errors do not change
  the content save result.
- **Closing an untouched editor:** maild marks a newly created draft
  disposable. The first saved edit or attachment change and any queued send
  clear that marker. Adopted and moved drafts are durable from creation.
  Automatic close sends `draft.delete` with `ifUntouched`; the delete
  transaction checks the marker, so a stale fresh URL or another editor's
  save cannot cause automatic discard. Explicit Delete Draft still discards
  the draft after the usual confirmation.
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
  draft was discarded or moved, `draft.delete`, a sent draft) goes through an op that
  records the copy's path, UID, the draft's Message-ID and the copy's tag.
  - The replay selects that path and fetches the UID's `Message-ID` and
    `X-Frostmail-Copy`. It deletes the message only when both equal the
    recorded values exactly. Then it searches the mailbox for the tag and
    proves and deletes every other exact match the same way.
  - An untagged copy, saved before ADR-0065 or adopted from another client,
    is never deleted.
  - Ops queued before ADR-0065 hold no Message-ID and delete nothing.
  - A copy that is not proven stays on the server, and Activity records that
    it was kept (`draftcopykept`).
  - A proven copy gets `\Deleted`, then `UID EXPUNGE` when the server has
    UIDPLUS; without UIDPLUS it is never expunged.
  - On Gmail the proven copy moves to Trash and is proven again there before
    it is expunged. Before a Gmail op settles on an empty or missing source,
    it looks for the tag in Trash, where a MOVE with a lost reply left it.
  - A connection error ends the session as for any op. A refusal normally
    defers the op on a backoff while replay continues. A refused ownership
    lookup during account-move cleanup settles as kept. Deletion, no match,
    a nonexistent mailbox or a failed proof also settles the op. An op still
    queued after 7 days settles as kept.
  - Every Gmail cleanup ends with a search of Trash for the tag, so a partial
    MOVE leaves no copy behind.
  - Without UIDPLUS the save searches for its tag and binds only a UID it
    proves; otherwise it binds no UID.
  - Before the APPEND the row records the pending copy's path and tag. A
    pending copy left by a stop between the APPEND and its record is deleted
    by its tag at the actor's start, at the next save, or when the draft is
    deleted, moved or sent.
  - The sent message carries no tag.
- **Before the copy:** `draft.unsaved` lists the drafts no stored message
  of their account holds (by Message-ID) and the Outbox does not hold.
  The Drafts list shows them, marked Not Saved, until their copy arrives
  ([ui.md](../specs/ui.md#message-list)), so a draft made with sync off,
  offline, or by an agent through `/mcp/mail` is never out of sight.
- `draft.open` on a message (normally in Drafts) returns the draft with the
  same Message-ID if there is one; otherwise it parses the message into a
  new draft (recipients including Bcc, subject, HTML or text body,
  attachments) that keeps the Message-ID and adopts the message as its
  server copy, with the tag read from the message's own header (untagged
  when there is none), so the next save replaces it.

## Replies and forwards

- **Reply:** To is the source's Reply-To, else From. **Reply all** adds the
  source's To and Cc to Cc, without the account's own addresses and without
  duplicates. Subject gets `Re: ` unless it already starts with a reply
  prefix. `In-Reply-To` is the source's Message-ID; `References` is the
  source's References plus its Message-ID.
- **Forward:** no recipients; subject gets `Fwd: `; the body starts with a
  header block (From, Date, Subject, To) and the source's text; the source's
  attachments are attached again.
- **Forward as Attachment** (draft kind `attached`): as a forward, but the
  body is only the signature and the source is attached whole, as
  `<subject>.eml` (`message/rfc822`, sent as `application/octet-stream`
  with the rest); the draft is stored as a forward.
- **Redirect** (`message.redirect {id, to}`): the source as it is, with
  `Resent-From` (the account's default identity), `Resent-To`,
  `Resent-Date` and `Resent-Message-ID` above its header (RFC 5322
  3.6.6), queued in the outbox to the new recipients only; the undo delay
  applies and the Sent copy is filed as for any send.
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
  Cc, Bcc), the Message-ID. A draft already queued, sending or accepted is a
  conflict; a failed row of the same draft is replaced. The draft row is
  kept, linked to the outbox row, until the message is accepted.
- **The undo delay** is the `undoDelay` setting (0, 10, 20 or 30 seconds,
  10 by default; [organize.md](organize.md#settings)). 0 queues the row due
  at once. `FROSTMAIL_UNDO_DELAY`, when set, overrides it (tests).
- **Send Later** ([ADR-0025](../adr/0025-maild-keeps-send-later-remind-me-and-undo-send.md)):
  `draft.send {id, sendAt}` with a time later than the undo delay builds
  the message with `sendAt` as its `Date` and queues the row `scheduled`,
  due at `sendAt`. `outbox.reschedule {id, sendAt}` rebuilds a scheduled
  row's message from its draft with the new `Date` and moves `send_at`; a
  `sendAt` within the undo delay makes it an ordinary send, after the undo
  delay and dated now, as `draft.send` would. `OutboxItem.scheduled` tells
  the app which rows are Send Later rather than in their undo window. The
  sender waits at most a minute between looks at the clock: timers stop
  while the computer sleeps, so a scheduled time is checked against the
  wall clock.
- `outbox.cancel` on a `queued` row deletes it, emits `outbox.changed` with
  `deleted`, and returns the draft; for a scheduled row this is Edit, and
  the app reopens the draft. `outbox.retry` queues a `failed` row again,
  now.
- **Sender** (one goroutine per account beside its IMAP actor, so mail goes
  out while IMAP is down): wakes when a row is queued and when the next
  falls due; claims due rows oldest first (`queued` → `sending`, compare and
  set); SMTP (`internal/smtpx`): connect (implicit TLS or STARTTLS), AUTH
  PLAIN or LOGIN, the announced `SIZE` checked, `MAIL FROM` (identity),
  `RCPT TO` each recipient (any refusal aborts the whole message), `DATA`.
- **Accepted:** one transaction marks the row `accepted`, deletes the draft
  and queues its server copy's deletion, counts the recipients for
  suggestions, and queues the Sent copy as an offline op. The IMAP actor
  replays it: unless Sent already holds the Message-ID, it APPENDs the
  message with `\Seen`, then marks the row `sent`. Gmail and Outlook.com
  file sent mail themselves (the profile's `SavesSent`), so their rows go
  straight to `sent`; without a Sent mailbox, or when
  the server refuses the copy, the row is marked `sent` too (the message did
  go out).
- **Errors:** an unreachable server or broken connection retries after a
  minute (so queued mail goes out soon after the server returns); a 4xx
  reply retries after 1, 2, 5 and 15 minutes by attempt, then hourly;
  `last_error` is set either way. A 5xx reply, a rejected login or a
  message over the server's `SIZE` marks the row `failed` and keeps the
  draft, for the app to show with Retry and Edit.
- **After a crash or restart:** `accepted` rows need nothing, since their
  Sent copy is a durable op. Rows left in `sending` (found at startup, or
  stopped mid-send by an account restart) are settled after the account's
  next full pass has synced Sent: found there by Message-ID, they are
  accepted without a new copy; otherwise they are queued again at once.
  Outlook.com gives what it sends a Message-ID of its own and keeps the
  client's in `X-Microsoft-Original-Message-ID` (the profile's
  `OriginalMessageID`). There, a row the store does not find is looked for
  in Sent on the server by that header (`UID SEARCH HEADER`) before it is
  queued again. Replies thread on Outlook's Message-ID, which its Sent copy
  carries. A
  crash between the server's acceptance and maild's commit can therefore
  send twice on servers that do not file sent mail themselves; the window
  is the time to commit one transaction.

## Attachments

- `draft.attach {id, path}` reads a local file (the app's file dialog or a
  drop), stores it in the blob store, and adds `{blob, name, type, size}`
  to the draft; the type comes from the file name, then sniffing.
- A draft's attachments and its built message count against the account's
  size limit: the SMTP server's `SIZE` when known, else 25 MB of attachments.
  `draft.send` refuses larger messages with `invalidParams`.
  maild reads the server's `SIZE` at each submission and keeps it on the
  account (`accounts.smtp_max_size`). Changing the SMTP settings forgets
  it. Until a submission learns it, or when the server announces none, the
  25 MB rule applies.

## Addresses

`addresses (address, name, count, last_seen)` is updated by `InsertHeaders`
for every From, To and Cc address and by sending. `address.suggest {prefix,
limit}` matches the address or any word of the name by prefix,
case-insensitively, ranked by `count` and then `last_seen`.

## Compose windows

- The main window opens a compose window for the draft (an existing window
  for that draft is focused instead); in lodge's web app, the route
  `/compose/<draftId>` ([specs/lodge-app.md](../specs/lodge-app.md)).
- The compose UI: identity menu (when the account has several), To, Cc and
  Bcc fields with address tokens and suggestions, subject, a TipTap editor
  with a formatting bar, an attachment strip, Send, and close (which keeps the
  draft; Delete Draft discards it).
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
  lodge kit's `netguard` (`kit/netguard`, shared with frostread and
  frostnotes; [ADR-0017](https://github.com/frostyard/lodge/blob/main/docs/adr/0017-the-kit-guards-outbound-fetches-against-inside-addresses.md)).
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
- The methods keep the IDL's default callers (`local`, `session`):
  agents do not get them.
- `mailctl` has no snippet commands, as it has none for VIPs or smart
  mailboxes.
- Snippets and manually inserted signatures go in at the cursor. From
  switches only track the signature generated for new Compose
  ([Drafts](#drafts)).

## Operational notes

- `mailctl send` builds and sends a draft from flags and stdin, for tests and
  scripts.
- The test server's Postfix allows 50 MB messages (`message_size_limit`),
  so 25 MB attachments fit after base64.
