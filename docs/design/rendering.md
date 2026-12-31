# Message rendering

Living document. Rationale: [ADR-0005](../adr/0005-html-mail-rendering.md).
Contracts: [specs/rpc-api.md](../specs/rpc-api.md) (`message.render`,
`message.setRemoteImagePolicy`, `message.part`), [specs/rpc-protocol.md](../specs/rpc-protocol.md)
(`mailpart://`).

## Overview

`message.render` turns a stored message into something the reader can show
without touching the network: sanitized HTML whose images are embedded as
`data:` URLs (WebKitGTK loads no `mailpart://` image inside the reader's
frame, [ADR-0014](../adr/0014-images-embedded-in-the-reader-frame.md)),
plus the readable text. Decoded parts also land in maild's parts cache,
which the app reads as `mailpart://localhost/` for attachments. `internal/render` does the work; the engine calls it after the sync
engine has fetched the body: the whole message when it is stored, else its
display copy, which leaves attachments out
([ADR-0037](../adr/0037-fetch-what-the-reader-shows.md),
[sync.md](sync.md#bodies)). An inline image the display copy omitted (over
4 MB) is left out as a missing `cid:` image, and `message.part` of an
omitted part (`render.ErrOmitted`) fetches the whole message first.

```
blob (raw .eml) ─► mimex: pick the HTML part ─► sanitize ─► rewrite URLs ─► Rendering
                                                   │            │
                                    inline parts ──┘            └── remote images: blocked,
                                    into parts/m/<id>/              or fetched into parts/r/
```

## Design

- **Choosing the body.** The HTML part `mimex.Body` returns is rendered. A message
  without one returns `html: ""` and the app shows `text` itself.
- **HTML too large to parse** ([ADR-0091](../adr/0091-bound-the-tree-of-a-mails-html.md)):
  `mimex.ParseHTML` counts what the parser's tree takes while the parser
  makes it, and stops when the count passes 192 MiB. It counts 112 bytes for
  a node, 48 for an attribute and the length of the source. For a formatting
  element that the parser opens again, it counts the node and its attributes
  again, with 16 times the length of the attributes. A tag of 1 MiB or more with
  more than about a million separators between attributes is too large too.
  Such a message returns `html: ""`, and no remote image is counted or
  fetched for it.
  - Its `text` is the plain part, or text made from the HTML with a tokenizer
    when that is blank. When the plain part is not in one
    `multipart/alternative` with the HTML, `text` has both. When there is no
    text at all, a sentence says so.
  - A message whose parts would be shown together (below) returns the text of
    all of them when one HTML part is too large.
  - Text that does not fit in a reply (16 MiB as JSON) is an error, as for
    every message.
- **Text after an inline file** (`mimex.JoinedBody`), such as a PDF or a
  photo in the middle of a letter, is shown and quoted too in some messages:
  a `multipart/mixed` with no other multipart in it, whose text parts are all
  plain or all HTML, blank ones too, and have at most 1 MiB. An inline file is
  a part marked `inline` that has a file name, or is neither text nor a
  message. The text parts that have text are then shown in the order of the
  message. A later part without text, such as one with only an image, is left
  out.
  - Known limit: a list item with only an image counts as text, because
    `mimex.HTMLToText` writes a dash for each list item. A later part with
    only such a list is therefore not left out, and the plain text has a `-`
    for it.
  - A plain-text or HTML file marked `inline` counts as a text part when it is
    the first part of its kind, and the first part of the other kind, if one
    comes before it, has no text.
  - The message shows what it shows without this rule when its first HTML part
    is empty, or when text would be missing from the joined
    text: a text part cannot be read to its end, a later one was left out of
    the display copy, `mimex.HTMLToText` finds less text in an HTML part than
    its parsed document has (a `<head>` without its end tag), or a part is of
    another text type, is not a file and is not an invitation.
  - Each HTML part is sanitized on its own and put in a `<div>` that contains
    its floats and paints nothing above its top. `<style>` elements are left
    out of all of them, the first too, because their rules would apply to
    every part.
  - The later parts have a smaller budget for embedded images
    (`maxLaterImages` in `internal/render/joined.go`).
  - When the sanitizer leaves nothing of the first part, the reader shows the
    joined text. Otherwise, when a later part has no text left after the
    sanitizer, or the page and its text are over 14 MiB as JSON, the first
    part is shown alone, with its `<style>` elements. Both tries together ask
    for each remote image at most once, and for at most 32 images.
- **Attachments** (`mimex.IsAttachment`): a part marked `attachment`, or
  a part with a file name that is not an image marked `inline`. This decides
  what a forward or a reopened draft takes along. The reader's list and the
  paperclip (`has_attachments`, set by sync) also count `message/rfc822`
  even without a filename or disposition (`mimex.IsReaderAttachment`). The
  reader leaves out an invitation shown as a card. These rules do not
  decide the body: a text file marked `inline` can be both.
- **Attached messages** ([ADR-0090](../adr/0090-read-attached-mail-in-the-desktop-reader.md)):
  the desktop shell parses a cached `message/rfc822` or `.eml` attachment
  on open and calls the same renderer without a remote fetcher. A message
  attachment is a leaf of the containing MIME tree. Each explicit open
  checks the attachment file size before MIME decoding (80 MiB), the
  nesting of attached messages (five), and the opened message's own MIME
  tree (16 levels and 256 entities). The combined size of MIME leaf bodies
  after transfer and charset decoding is limited to 64 MiB. The file and
  decoded limits leave room for the [sending budget](send.md#attachments)
  (25 MB of attachments by default, just under 50 MB on large SMTP servers),
  MIME base64 line wrapping, and ordinary message bodies.
  The validation tokenizer accepts up to 131,072 tokens in total across
  decoded HTML body candidates and uses a 16 MiB buffer limit. The tree has
  the limit of the main mail reader: HTML too large to parse is shown as text.
  After rendering, the shell refuses output with more than 16 MiB of
  combined HTML and text, excluding base64 bytes generated for inline
  images. The separate 16 MiB image embedding budget is measured before
  base64 encoding. Data URLs already in the source HTML are not exempt
  from the rendered body limit.
  The resulting attachments and inline images use a separate namespace
  in the parts cache; the attached message has no identity in maild.
- **Sanitizer** (`internal/render/sanitize.go`): parses with
  `golang.org/x/net/html` (through `mimex.ParseHTML`) and rebuilds the tree from an allowlist.
  - Kept elements: structure and text (`div span p br hr h1–h6 blockquote
    pre code ul ol li dl dt dd table thead tbody tfoot tr td th caption col
    colgroup center font b strong i em u s strike sub sup small big tt
    abbr address cite q mark ins del`), `a`, `img`, `style`. The content of
    `html`, `head` and `body` is kept without the tags themselves, so
    head `<style>` blocks survive.
  - Dropped with their content: `script noscript iframe frame
    frameset object embed applet form input button select textarea option
    svg math template link meta base title audio video source track canvas
    portal dialog`. Unknown elements are unwrapped (children kept).
  - Kept attributes: `align valign width height border cellpadding
    cellspacing bgcolor color face size dir lang title alt colspan rowspan
    nowrap start type class id style`, plus `href` on `a`, `src` on `img`,
    `background` on table elements. Every `on*` attribute and every other
    attribute is dropped.
  - URLs: `href` keeps `http`, `https` and `mailto` (anything else removes
    the attribute); image URLs (`src`, `background`, CSS `url()`) follow the
    URL rules below. Mailto links keep only their address and the `to`,
    `cc`, `bcc`, `subject` and `body` fields in ASCII case and as written.
    Other fields, fields without `=`, and fragments are removed without
    decoding ([ADR-0056](../adr/0056-filter-mailto-links-before-opening-them.md)).
  - CSS (`style` attributes and `<style>` text) goes through a tokenizer:
    `@import`, `@font-face`, `@namespace`, `@page`, `expression(`,
    `behavior`, `-moz-binding` and `javascript:` are removed; every `@layer`
    name gets a `message-` prefix, so a message cannot join the app's print
    guard; `url()` follows the image rules; everything else is kept, so
    layout survives. A message's CSS always sees a light page: a
    `prefers-color-scheme` feature in an `@media` query answers light
    (`light` becomes `grid:0`, any other value `grid:1`), and the
    `color-scheme` property is removed. So a message's dark design never
    draws on the white page, in any appearance of the desktop
    ([#269](https://github.com/frostyard/frostmail/issues/269)).
- **Image URLs:**
  - `cid:X` → the part with Content-ID X is decoded into
    `parts/m/<messageID>/<part>.<ext>` and embedded as a `data:` URL.
    Unknown CIDs are removed.
  - `data:image/(png|gif|jpeg|webp);base64,…` is kept; other `data:` URLs
    are removed.
  - `http(s)://…`: if it is a **tracker**, it is removed and counted in
    `trackers`. Otherwise, unless loading is allowed, it is removed and
    counted in `remote`. When allowed, it is fetched into `parts/r/<sha256 of the
    URL>.<ext>` (or found there) and embedded as a `data:` URL, or removed
    and counted in `remote` when the fetch fails.
  - Embedding covers PNG, GIF, JPEG and WebP up to 16 MiB of image data
    per rendering; an image past that, or of another type, keeps its
    `mailpart://localhost/` URL, which the frame does not load.
- **Remote image choices** live in the current profile, keyed by exact
  sender address (trimmed and lowercased, like blocked addresses).
  For messages in a mailbox, the reader's remote content banner offers
  **Always load**, **Never load**, and **Use default**. Use default deletes the saved choice and
  restores per-message opt-in. Never load also suppresses explicit loads.
  Always load does not load automatically when the sender is blocked or
  the provider's sender check failed; the existing explicit load remains
  available on those messages. All loads still run through tracker
  detection and the same remote fetcher.
- **Trackers** are images with `width` and `height` of at most 2 (attributes
  or inline style), images hidden by inline style (`display: none`,
  `visibility: hidden`, `opacity: 0`), and images whose host is on the
  built-in tracker list (`internal/render/trackers.go`). They are never
  fetched.
- **Remote fetcher** (`internal/render/remote.go`): an `http.Client` without
  a cookie jar, sending no `Referer` and a generic User-Agent. Its dialer
  checks every resolved address before connecting and refuses loopback,
  private, link-local, multicast and unspecified ones, so a message cannot
  reach the local network (DNS rebinding included). At most 3 redirects, a
  10-second deadline per image, 5 MB per image, 32 images per message, 4 at a
  time. The response must be `image/*` by header and by
  `http.DetectContentType`. Results are cached by URL hash.
- **`message.part`** decodes one part into `parts/m/<messageID>/` with a
  safe file name (the part's name with `/`, `\`, control characters and
  leading dots removed, or `part-<path>.<ext>` from its type) and returns
  the relative path.
- **Parts cache** files are written to a temp file in the same directory and
  renamed. In M2 nothing evicts them; M4 adds a size cap with LRU eviction.

## Sender check

[ADR-0050](../adr/0050-warn-when-the-providers-sender-checks-fail.md):
the reader warns when the receiving provider's checks of the sender
failed. `message.get` returns `Message.senderCheck`, which a small
package (`internal/authres`) works out from the stored first
`Authentication-Results` header (`messages.auth_results`). It reads no
other header, verifies nothing, and makes no request.

- **Parsing** (RFC 8601): the value is unfolded and its comments (text in
  parentheses, nested, outside quoted strings) are removed. It splits on
  `;` outside quoted strings; the first piece is the `authserv-id` and is
  not checked. Each other piece starts with
  `method=result`, where the method may carry a `/version`; method and
  result compare without case, and the rest of the piece (`header.d=`,
  `smtp.mailfrom=`, and so on) is not read. A piece that does not parse
  is skipped. `dkim` may appear many times (one per signature); the
  first `dmarc` counts and later ones are skipped.
- **The verdict**, in this order:
  1. a `dmarc` result `pass` gives `pass`;
  2. a `dmarc` result `fail` gives `fail`;
  3. any other `dmarc` result (`none`, `temperror`, `permerror`, and
     the rest) gives none, whatever DKIM says;
  4. with no `dmarc` result: any `dkim=pass` gives `pass`; else any
     `dkim=fail` gives `fail`;
  5. anything else, an empty header included, gives none (the field is
     absent).
- `spf`, `arc`, `iprev`, `auth` and other methods never decide.
  `softfail`, `neutral`, `policy`, `temperror` and `permerror` are never
  a fail.
- Examples: `mx.google.com; dkim=pass header.i=@a.example; spf=pass;
  dmarc=pass (p=REJECT) header.from=a.example` is a pass;
  `mx.example; dkim=fail; spf=pass; dmarc=fail header.from=bank.example`
  a fail; `mx.example; dkim=fail (body hash did not verify); dkim=pass
  header.d=list.example` a pass; `mx.example; dkim=fail` a fail;
  `mx.example; dkim=fail; dmarc=none` none; `mx.example; spf=fail` none;
  `mx.example; dkim=passed` none (not a known result).
- ADR-0027's one-click rule keeps its own test (`dkim=pass` anywhere in
  the header); this package may serve it later without changing what it
  accepts.
- The reader's banner: [specs/ui.md](../specs/ui.md#reader) (Sender
  check banner).

## Operational notes

- `render` needs the body: like `message.body`, it fails with
  `unavailable` while the account is offline and neither the display copy
  nor the whole message was ever fetched.
- Tests: a table test of `internal/authres` over every example and
  rule of [Sender check](#sender-check); golden files for the sanitizer (`internal/render/testdata/*.html`
  and `*.golden.html`); a fuzz test asserting that output reparses to
  allowlisted elements and attributes only; fetcher tests against
  `httptest` servers through an injected resolver, including refused private
  addresses; and the app's hostile-HTML suite (zero network requests).
