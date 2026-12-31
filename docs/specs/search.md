# Spec: the search language

What the search field (and `mailctl search`, `view.open {query: {text}}`)
accepts, and what it means. `internal/search` parses the text into a
`search.Query`; the store turns that into SQL over `messages` and the FTS5
table `messages_fts` (columns `subject`, `from_text`, `to_text`,
`body_text`, `attachment_names`). The language is a small, forgiving
subset of Gmail's: anything it does not understand is searched as text.

## Interface

```go
// Parse never fails: unknown or malformed operators become text terms.
func Parse(text string, now time.Time, loc *time.Location) Query

type Query struct {
    Terms         []Term          // full-text conditions, in input order
    Unread        *bool           // is:unread / is:read
    Flagged       *bool           // is:flagged / -is:flagged
    HasAttachment *bool           // has:attachment / -has:attachment
    After         time.Time       // inclusive lower bound (zero: none)
    Before        time.Time       // exclusive upper bound (zero: none)
    Roles         []api.MailboxRole // in:inbox, in:sent, … (any of them)
    // newer_than: and older_than:'s values ("2d"), when After or Before
    // came from one; a later after:, before: or on: clears them.
    AfterRel, BeforeRel string
}

type Term struct {
    Column string // "" (any column), "subject", "from_text", "to_text", "attachment_names"
    Text   string // the words, as typed, quotes removed
    Phrase bool   // typed in double quotes
    Not    bool   // prefixed with "-"
}

// Match is the FTS5 expression for the positive terms ("" when none).
func (q Query) Match() string
// Exclude is the FTS5 expression matching any negated term ("" when none).
func (q Query) Exclude() string
// Empty reports whether the query has no condition at all.
func (q Query) Empty() bool

// ToConditions turns a query into conditions listing the same messages,
// for Save as Smart Mailbox (docs/design/organize.md, From a search).
func ToConditions(q Query, loc *time.Location) api.Conditions
// Words splits a condition's value into terms on a column: a value wholly
// in double quotes is one phrase, else each word with a letter or digit.
func Words(value, column string) []Term
// ParseRelative reads newer_than:'s Nd, Nw, Nm or Ny as a day in loc.
func ParseRelative(v string, now time.Time, loc *time.Location) (time.Time, bool)
```

## Rules

- **Tokens.** The text is split on whitespace, except inside double quotes;
  an unclosed quote runs to the end. A quote opens a phrase only at the start
  of a token or right after `name:`; elsewhere it is part of the word. A
  token may start with `-` (negation)
  and may be `name:value`, where the value may itself be quoted
  (`subject:"lunch plans"`).
- **Text terms.** A bare word or quoted phrase is a `Term` with no column.
  Words with no letter or digit are dropped (`-`, `--`, `"…"` of
  punctuation).
- **Operators** (names case-insensitive):

  | Operator | Meaning |
  | --- | --- |
  | `from:x` | `Term{Column: "from_text"}` |
  | `to:x`, `cc:x` | `Term{Column: "to_text"}` |
  | `subject:x` | `Term{Column: "subject"}` |
  | `filename:x` | `Term{Column: "attachment_names"}` |
  | `is:unread`, `is:read` | `Unread` true / false (`-` inverts) |
  | `is:flagged`, `is:starred` | `Flagged` true (`-` makes it false) |
  | `has:attachment` | `HasAttachment` true (`-` makes it false) |
  | `after:D`, `before:D`, `on:D` | `After` = D 00:00, `Before` = D 00:00, or both for D and the next day, in `loc` |
  | `newer_than:Nd`, `older_than:Nd` | `After` / `Before` = start of the day N days before `now` (also `Nw` weeks, `Nm` 30-day months, `Ny` 365-day years) |
  | `in:inbox`, `in:drafts`, `in:sent`, `in:junk` (`in:spam`), `in:trash`, `in:archive` | add the role to `Roles` |

  `D` is `YYYY-MM-DD` or `YYYY/MM/DD`. An operator with an empty, unknown or
  malformed value (`in:nowhere`, `after:yesterday`, `size:3`), or an unknown
  name, is a text term with the whole token as its text (`size:3`). A later
  `is:`, `has:`, `after:` or `before:` replaces an earlier one; `in:`
  accumulates without repeats. Negation applies to text terms, `is:` and
  `has:`; a negated `in:`, `after:`, `before:`, `on:`, `newer_than:` or
  `older_than:` is a negated text term whose text is the token without its
  `-` (`-in:trash` searches the words "in" and "trash" out).
- **Match.** Each positive term becomes a quoted FTS5 phrase with every
  `"` in its text doubled, prefixed with `column : ` when it has a column
  (`subject : "lunch"*`); bare words get a trailing `*` (prefix match),
  phrases do not. Terms are joined by spaces (AND), in input order.
- **Exclude.** The negated terms, formatted the same way, joined with
  ` OR `, wrapped in parentheses when there is more than one.

## Examples

| Input | Query |
| --- | --- |
| `lunch` | Terms `[{"" lunch}]`; Match `"lunch"*` |
| `from:ann subject:"q3 plan"` | Match `from_text : "ann"* subject : "q3 plan"` |
| `report -draft` | Match `"report"*`; Exclude `"draft"*` |
| `-from:bob -spam` | Match ``; Exclude `(from_text : "bob"* OR "spam"*)` |
| `is:unread has:attachment` | Unread true, HasAttachment true; no terms |
| `-is:unread` | Unread false |
| `after:2026-09-01 before:2026/10/01` | After 2026-09-01 00:00, Before 2026-10-01 00:00 (loc) |
| `on:2026-10-07` | After 2026-10-07 00:00, Before 2026-10-08 00:00 |
| `newer_than:2d` (now 2026-10-08 15:00) | After 2026-10-06 00:00 |
| `in:sent in:inbox in:sent` | Roles `[sent inbox]` |
| `size:3 in:nowhere after:yesterday` | three text terms, as typed |
| `say "hi` | Terms `[{"" say} {"" hi phrase}]` |
| `it's 5"x` | Match `"it's"* "5""x"*` (a quote inside a word is text) |

## Older mail on the server

`serversearch.search`, `serversearch.open` and `serversearch.cancel` are
additive maild calls. The window does not call them yet. They do not change
`view.open`, `message.get`, local search, the sync window, or mail on the
server. See the [RPC contract](rpc-api.md#serversearch) for the wire types.

- **Scope.** Search one selectable server folder by account and mailbox
  ID. The result names its server path and exclusive cutoff day when known.
  The cutoff is the applied sync window's first day. Sync uses inclusive
  IMAP `SINCE`; server search uses `BEFORE` on the same day. Both use IMAP
  arrival days, not the Date header or a comparison of UTC timestamps. For
  Gmail labels (including Inbox, Sent, Drafts, Starred and Important), local
  memberships come from All Mail, so search uses All Mail's applied cutoff
  but searches only the selected label folder. All Mail, Spam and Trash
  each use their own cutoff. If the applicable window hasn't finished
  syncing (also after changing the window), wait for it. An account that
  keeps every day has nothing outside its window to search.
- **Query.** Space-separated words, quoted text, `from:` and `subject:`
  (case-insensitive names). Quote a term to include literal spaces or a
  leading operator. All predicates must match. The limit is 4,096 bytes and
  32 terms. Maild rejects unsupported operators or negation by name, for
  example `filename: works only in mail on this computer`. A malformed
  `from:` or `subject:` is refused, not searched as a general word. IMAP
  `TEXT`, `FROM` and `SUBJECT` match substrings; results can differ from
  local search. No provider-specific search language is accepted.
- **Limits and outcomes.** One running operation per account (a second
  client gets `conflict`) and a ten-second deadline per search or open.
  Each disposable IMAP connection has a 2 MiB read budget. For search, the
  byte limit before header fetching is 64 KiB; more than 4,096 candidate UIDs
  or an over-budget SEARCH reply is `toobroad`. Return at most 50 hits, newest UIDs first. `empty` means
  no hits; `limited` means the hit or read budget was reached, and is not
  proof that no other mail matched. Timeout, unreachable server, and
  other failure are separate outcomes. For OAuth, search and open use
  maild's normal mail token refresh within the same ten-second deadline,
  including any wait for another exchange. If IMAP rejects the token,
  maild invalidates it, refreshes once and retries the login. If a usable
  sign-in is missing or IMAP rejects the retry, the call answers
  `unavailable`. The OAuth manager can save a rotated grant or mark an
  account for sign-in again, just as when sync asks for a token.
- **Lifetime and opening.** Only the requesting connection can open its
  current search's handles. They expire five minutes after starting the
  search, and a new search (even if refused), `cancel`, or disconnect
  discards them and stops outstanding work. A client ignores replies to
  requests it has already cancelled or replaced. The handle identifies
  no stored message. Hit summaries contain decoded sender display text.
  Search records the UIDVALIDITY of the folder it actually searched, even
  for a Gmail label. On a new, separate IMAP session, `open` uses `EXAMINE`,
  checks that UIDVALIDITY and fetches the exact UID with `PEEK`. A stale handle,
  reset folder, or missing UID tells the client to search again. Open
  returns only readable plain text. A large read can return `limited`
  without text. The daemon does not retain the returned text.
- **No effects.** Search and open use their own disposable, untraced
  read-only IMAP sessions. They do not use sync's sessions or queue,
  insert messages, write blobs, emit arrivals, update flags or counts,
  announce mail, or apply retention. Search terms are not logged, even
  when a server error repeats them.

## References

- Local search: [storage design](../design/storage.md) (the FTS table),
  [reader UI](ui.md) (the search field)
- Server search cutoff: [sync window decision](../adr/0016-sync-a-window-of-recent-mail.md)
  and [sync design](../design/sync.md)
