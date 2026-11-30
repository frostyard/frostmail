# Drafts and sending

Living document. Rationale: [ADR-0010](../adr/0010-compose-and-send.md).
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
  message), a Message-ID chosen at creation, and the server copy: its
  mailbox, UIDVALIDITY and UID
  ([ADR-0065](../adr/0065-choose-the-from-address-from-every-account.md)).
- `draft.create` makes an empty draft with the identity's signature, or a
  reply, reply-all or forward of a message (below). `draft.update` replaces
  the content and moves `updated_at` forward: to the clock, or 1 ms past its
  old value when the clock has not moved on (times have millisecond
  resolution, and an edit must always be newer than the copy saved before
  it). Every change emits `draft.changed`.
- **Server copy:** the account's IMAP actor looks for drafts quiet for 5
  seconds whose server copy is older than their content (`saved_at <
  updated_at`); it builds the message (Bcc kept, half-typed recipients left
  out), APPENDs it to the Drafts mailbox with `\Draft` and `\Seen`, records
  the mailbox, the UIDVALIDITY and the new UID (UIDPLUS `APPENDUID`, else
  the UIDVALIDITY of a SELECT and a search for the Message-ID) with
  `saved_at` = the `updated_at` it built from, and queues the previous
  copy's deletion (`\Deleted`, then `UID EXPUNGE` with UIDPLUS) as an
  offline op. The op names the copy's own mailbox and UIDVALIDITY; its
  replay deletes nothing when the mailbox has another UIDVALIDITY now,
  and a copy without both is never deleted (a UID alone can name another
  message after a change of the Drafts role or a renumbering). Offline,
  it waits. A new draft counts as saved until its first edit, so drafts
  opened and closed untouched never reach the server.
  Deleting a draft queues its copy's deletion the same way. A copy the
  server refuses is retried after the draft changes again.
- **Moving a draft** ([ADR-0065](../adr/0065-choose-the-from-address-from-every-account.md)):
  `draft.move` replaces the content, as `draft.update` does, with an
  identity of another account. A draft's account never changes in place:
  in 1 transaction maild refuses a read-only target account and a draft
  with a queued, sending or accepted Outbox row (conflict), deletes the
  draft's failed rows, makes a new draft in the target account (the
  content, the attachments' blobs, the kind and the reply context, a new
  Message-ID made from the new identity's address), and deletes the old
  draft as `draft.delete` does. `accountId` names the identity's account
  as the caller saw it: an identity of another account now is a conflict.
  `draft_moves` records the old ID against the new draft, so a call again
  with the old ID and the same account, after a lost reply, updates the
  new draft. The result is the new draft. Other work that holds the old
  ID finds no draft, as after a delete. The new account's
  actor saves a copy as for any edited draft. With an identity of the
  draft's own account, `draft.move` is `draft.update`.
- **Before the copy:** `draft.unsaved` lists the drafts no stored message
  of their account holds (by Message-ID) and the Outbox does not hold.
  The Drafts list shows them, marked Not Saved, until their copy arrives
  ([ui.md](../specs/ui.md#message-list)), so a draft made with sync off,
  offline, or by an agent through `/mcp/mail` is never out of sight.
- `draft.open` on a message (normally in Drafts) returns the draft with the
  same Message-ID if there is one; otherwise it parses the message into a
  new draft (recipients including Bcc, subject, HTML or text body,
  attachments) that keeps the Message-ID and adopts the message as its
  server copy, so the next save replaces it.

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
- The compose UI: the From menu (the identities of every account that is
  not read-only; choosing another account's moves the draft, ADR-0065), To, Cc and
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
- A snippet is not a signature: it goes in at the cursor, and a draft's
  signature is still the identity's
  ([Drafts](#drafts)). A second signature is a snippet named for it.

## Operational notes

- `mailctl send` builds and sends a draft from flags and stdin, for tests and
  scripts.
- The test server's Postfix allows 50 MB messages (`message_size_limit`),
  so 25 MB attachments fit after base64.
