# Spec: the compose window and sending UI (M3)

The look and behavior of Frostmail's compose window (one window per
draft) and of the sending feedback in the main window: the undo toast and
the outbox. It binds the presentational components in
`cmd/frostmail-wails/frontend/src/features/compose/` and `cmd/frostmail-wails/frontend/src/features/outbox/`, the containers
that wire them to maild, and the app tests. Tokens, type, button styles and
the conventions for measurements and shortcuts are those of the reader UI
([ui.md](ui.md)); this spec adds no new tokens.

## Layout

In a narrow window ([ui.md](ui.md#narrow-windows-m8)) the toolbar's
buttons are 44 × 44 targets. Minimize and Maximize are the desktop app's
alone.

```
┌──────────────────────────────────────────────────────────────┐
│ ➤   New Message                    ≣  📎  Aa  🗑    – □ ✕ │  toolbar 52
├──────────────────────────────────────────────────────────────┤
│      To: (Ann Example) (bob@x.test) typed…                    │  30+
│      Cc:                                                      │  30+
│ Subject: Lunch                                                │  30
│    From: Ann Example <ann@x.test>  ▾                          │  30 (several identities)
├──────────────────────────────────────────────────────────────┤
│ B I U S │ • 1. ❝ │ 🔗 ⌧                                        │  format bar 32 (toggled)
├──────────────────────────────────────────────────────────────┤
│ body (TipTap)                                                 │
│                                                               │
├──────────────────────────────────────────────────────────────┤
│ [📄 notes.pdf 1.2 MB ✕] [🖼 photo.jpg 3.4 MB ✕]   2 files, 4.6 MB │  attachments
└──────────────────────────────────────────────────────────────┘
```

- **Window:** default 720 × 560, minimum 480 × 360, no system title bar.
  Its title is the subject, or "New Message" when the subject is empty.
- **Toolbar (`ComposeToolbar`, 52, `--bg-toolbar`, 1px `--separator`
  bottom, drag region):** 8px side padding, 4px gaps.
  - Left: Send (Lucide `Send`), enabled only when the draft can be sent;
    enabled it is drawn in `--accent`, disabled at 40% opacity. Right after
    it, Send Later (M5): a 16 × 28 button with a 12px `chevron-down`,
    named "Send Later", enabled with Send, which opens the Send Later menu.
  - Then the title (toolbar title role, truncated) in the flexible middle,
    which is part of the drag region. When the draft has Bcc recipients,
    `Bcc: N` beside the title shows how many, even when the Bcc row is
    scrolled out of view.
  - Right: Insert Snippet (`ScrollText`, plan 0014 Phase 3; it opens the
    Snippets menu), Attach Files (`Paperclip`), Show Format Bar (`Type`,
    pressed while the format bar shows), Delete Draft (`Trash2`), then the
    window controls exactly as in the main toolbar.
  - Buttons are the main toolbar's: 28 × 28, 16px icons in
    `--text-secondary`, hover `--selection-inactive`, a tooltip naming the
    action and its shortcut.
- **Header (`ComposeHeader`):** To, Cc and Bcc each grow up to 56px
  (two ordinary lines of address tokens with their gap and padding), then
  scroll within their own row. Fields that fit keep their natural height.
  If the rows still take more than half the space below the toolbar, the whole
  header can scroll without moving the toolbar or body. Rows in this order:
  To, Cc, Bcc (only while Bcc is shown), Subject, From (when more than one
  identity is available; see [Changing From](#changing-from)). Each row is
  at least 30 high with a 1px `--separator` bottom,
  16px left padding and 16px right padding; a 64px label column holds the
  label ("To:", "Cc:", "Bcc:", "Subject:", "From:") right-aligned in 13/18
  `--text-secondary` with 8px space after it.
  - To, Cc, Bcc: a `RecipientField`.
  - While Bcc is hidden, the right end of the To row has the quiet text
    button "Bcc". It is named "Show Bcc", has the tooltip
    "Show Bcc (Ctrl+Shift+B)", and takes no part in tab order. It exposes its
    shortcut through `aria-keyshortcuts`. Clicking it shows Bcc and puts the
    cursor in Bcc. Showing or hiding the row does not itself edit the draft.
  - Subject: a borderless text input, 13/18 `--text-primary`.
  - From: a borderless `select` listing "Name <email>" per identity.
- **Recipient field (`RecipientField`):** the field's addresses as tokens,
  then a borderless text input (minimum 80 wide, flexible), wrapping onto
  more lines as needed with 4px gaps and 4px vertical padding.
  - A token is at least 22 high, 6px horizontal padding, rounded 4, 13/18;
    it shows the name, or the address when there is no name, and its
    tooltip is "Name <address>" (or the address). Long addresses wrap
    within the field rather than losing their ends off the right edge.
  - Tokens are drawn in `--accent`; a selected token is `--accent` filled
    with `--accent-contrast` text; an invalid address is drawn in
    `--flag-1`.
  - **Suggestions:** a list below the field (`--bg-window`, 1px
    `--separator` border, rounded 6, shadow, at most 8 rows). In the
    compose window it opens below the input, outside the field and header
    scroll areas. Each row is 36 high with
    8px padding: the name (13/18
    `--text-primary`) over the address (12/16 `--text-secondary`), or only
    the address. The highlighted row is `--accent` filled with
    `--accent-contrast` text for both lines.
- **Format bar (`FormatBar`, 32, `--bg-window`, 1px `--separator` bottom,
  8px side padding, 2px gaps):** toggles 28 × 24, rounded 4, 16px icons in
  `--text-secondary`, pressed toggles on `--selection-inactive` in
  `--text-primary`. Groups are split by a 1 × 16 `--separator` rule with
  4px margins:
  1. Bold (`Bold`, Ctrl+B), Italic (`Italic`, Ctrl+I), Underline
     (`Underline`, Ctrl+U), Strikethrough (`Strikethrough`).
  2. Bulleted List (`List`), Numbered List (`ListOrdered`), Quote
     (`TextQuote`).
  3. Link (`Link`, Ctrl+K), Clear Formatting (`RemoveFormatting`, not a
     toggle).
- **Body:** the TipTap editor, 16px vertical and 20px horizontal padding,
  14/21 `--text-primary`; it scrolls; it fills the space between the header
  (and format bar) and the attachments.
  - Backspace and Delete are the editor's own, as the web view gives
    them: the app adds no rule for a character of several runes (a letter
    and its accent, a joined emoji, a flag). The NSGo client had one,
    Backspace by 1 rune and Delete by a whole character, and it went with
    that client
    ([plan 0022](../plans/0022-the-wails-client-on-windows.md), Phase 6).
- **Attachments (`ComposeAttachments`, only when there are any):**
  `--bg-banner`, 1px `--separator` top, 8px vertical and 12px horizontal
  padding, chips wrapping with 8px gaps, then the total pushed to the right.
  - A chip is 32 high, rounded 6, `--bg-window` with a 1px `--separator`
    border, 8px horizontal padding, 6px gaps: a 16px icon in
    `--text-secondary` (`FileImage` for `image/*`, `FileText` for `text/*`
    and `application/pdf`, `FileArchive` for zip, gzip, tar and 7z, `File`
    otherwise), the file name (13/18, truncated at 200 wide), the size
    (12/16 `--text-secondary`), and Remove (`X` 14px).
  - A file still being attached is a chip with a spinning `LoaderCircle`
    instead of the icon, its name, no size and no Remove.
  - The total reads "1 file, 1.2 MB" or "3 files, 4.6 MB" in 12/16
    `--text-secondary`; over the size limit it is `--flag-1` and adds
    " — over the … limit" using the limit maild returned. The strip and
    attachment-budget refusals show the limit in exact bytes below 1 KB,
    rounded down to whole KB below 1 MB, and rounded down to tenths of
    an MB otherwise. The check uses the exact byte limit. If none was
    returned, the strip shows the total without a warning.
- **Undo toast (`UndoToast`, main window):** fixed 16px above the bottom
  edge, centered, 36 high, rounded 8, `--bg-toolbar`, 1px `--separator`
  border, shadow, 12px horizontal padding, 12px gaps, 13/18: "Sending
  “Subject”…" (the subject truncated at 280 wide, "(no subject)" when
  empty), then Undo (13/18 600 `--accent`) and the seconds left (12/16
  `--text-secondary`, tabular). One toast per queued message, newest on
  top, stacked 8px apart.
- **Outbox (`OutboxStatus`):** a section at the bottom of the sidebar,
  shown while any message is not yet sent: the heading "Outbox" (sidebar
  section role), then one row per message (8px vertical, 16px horizontal
  padding): the subject (13/18 600, truncated; "(no subject)" when
  empty), "To: " and the recipients (12/16 `--text-secondary`, at most 2
  names then "& N more"), the state line (12/16), and the row's buttons
  (12/16 `--accent`, 12px gaps). In the desktop app the Outbox is a
  section of the sidebar's source list after Follow Up. Its row actions
  depend on the send state and on whether the message has a draft. Send
  Later stays under the tree, with its rows' actions.

## Behavior

### Recipients

- Typing `,` or `;` commits what was typed (the character is not
  inserted), as do Enter and Tab while no suggestion is highlighted, and
  leaving the field. Committing parses the text (`parseAddresses`): every
  address becomes a token, unless the field already has it (compared
  case-insensitively), and every piece that did not parse becomes an
  invalid token whose address is the piece as typed. Tab still moves focus
  when nothing was typed.
- Pasting text that contains `,`, `;` or a line break commits the pasted
  text at once; other pastes insert normally.
- Backspace in the empty input selects the last token; Backspace or Delete
  with a token selected removes it. Clicking a token selects it. Typing, or
  the input losing focus, clears the selection. In compose, Left from the
  empty input selects the last token. Left and Right move through the tokens;
  Right after the last token returns to the text cursor. The field scrolls
  to follow the selected token or the cursor when typing resumes.
- While the trimmed text is not empty, the field asks for suggestions
  (`address.suggest`, through the container) and lists them, without the
  addresses already in the field. The list holds only results for the
  trimmed text now in the field: changing the text drops the previous list
  until the new results arrive, results for text that has since changed
  are dropped, and a failed lookup leaves no list. New results clear the
  highlight. ArrowDown and ArrowUp move the highlight (none at first);
  Enter or Tab adds the highlighted address; a click adds the clicked one;
  Escape closes the list. Adding a suggestion clears the text.

### Formatting

- The format bar's toggles reflect the marks and nodes at the selection.
  Pressing a control runs the matching editor command and leaves focus and
  the selection in the editor. Quote is available from the format bar's Quote
  toggle; it has no compose-wide keyboard shortcut.
- Link asks for a URL; an empty answer removes the link. Only `http:`,
  `https:` and `mailto:` URLs are accepted.

### Spelling

- Spelling is checked while the user writes, in the subject and the body
  (`spellcheck="true"`): a misspelled word gets the engine's mark, and its
  context menu offers the engine's suggestions. The To, Cc and Bcc fields
  (every recipient field, also in Redirect and the event editor's
  invitees) and the link bar's URL are never checked
  (`spellcheck="false"`): addresses and URLs are not words.
- WebKitGTK on Linux checks nothing until the app turns it on: the shell
  turns spell checking on in the web context of every window it builds
  and sets the languages
  from the system's locale names (`g_get_language_names`), most preferred
  first. Each name loses its encoding (`.UTF-8`) and modifier (`@euro`);
  `C` and `POSIX` are dropped, and a name is kept once; with none left,
  the language is `en_US`. WebKitGTK checks through enchant, so a language
  with no installed dictionary is not checked.
- The app's other text fields follow the engine's default, as they do in a
  browser.

### Changing From

- A new message can choose a From address from another writable account.
  Replies and forwards with a stored reply or forward kind, and drafts
  whose server copy has In-Reply-To, stay in their own account. Read-only
  accounts are not offered as From choices.
- Before changing accounts the editor finishes recording file changes and
  saves the old draft locally. It keeps the old content on screen and
  disables Send while waiting. The desktop keeps both drafts assigned to
  the same window until discard is attempted. Maild creates an ordinary
  new draft with the same recipients, subject, body and attachment blobs.
  Maild marks the new draft for ordinary server upload, which can wait
  while offline.
- After confirmation the editor switches to the new draft. It discards the
  old one through [the usual copy proof](../adr/0065-delete-a-draft-copy-only-when-its-content-proves-it.md),
  only if the old version still matches and no outbox row has appeared. If
  creation is unconfirmed or discard fails, there may be another copy in
  Drafts. Changing From does not send mail. Size checks for the new account
  still happen at Send.
- In a fresh new message, changing From (including to an alias) replaces
  the body with the new address's starter body only if the entire body
  still exactly matches the previous address's empty starter (including
  its signature, if any) and the editor has recorded no body edits. This
  also adds or removes a signature when
  one address has none. When switching to an alias replaces the starter,
  the body cursor goes above the signature, as in a new message. Changing
  From never replaces the body of a reply, forward or reopened draft.
- The open editor refuses to change accounts after Send was pressed, even
  when Send failed before queueing. Maild refuses while any outbox row is
  linked to the draft, including a failed row. Undo deletes the row, so a
  reopened editor has no send history to check after Undo (or after a
  refusal that never wrote a row). A retained server copy is still a draft;
  someone can open it and send it explicitly.

### Saving and sending

- Each edit updates the draft (`draft.update`) at most every 500 ms and on
  close; maild saves the server copy after 5 seconds of quiet. Closing a
  fresh compose window (including Reply, Reply All and Forward) discards
  the draft if the user did not edit its content or start attaching a file.
  Prefilled content such as recipients, quotes and forwarded attachments
  is not an edit; opening and focusing the editor does not start autosave.
  A changed or reopened draft is kept. Delete Draft (Ctrl+Backspace)
  discards it, at once when it is empty and after a confirmation otherwise.
- Closing from the compose toolbar, Ctrl+W or the desktop follows the
  same draft handling. The app waits for pending attachments and inline
  picture reads before saving or discarding. An already absent draft counts
  as discarded. If the page does not acknowledge a desktop close request
  within three seconds, the window closes without saving or discarding
  anything further. Quit settles compose drafts after the event questions.
  When saving on Close fails, Close asks before losing the unsaved changes.
  Pasted pictures are kept while the draft's HTML stays
  within 8 MiB in all; remote pictures are never kept.
- Send (Ctrl+Enter) is enabled when the draft has at least one valid
  recipient and no invalid one, and nothing is still being attached or
  inserted. Sending
  closes the window at once and shows the undo toast in the main window;
  a Send Later message (`scheduled`) shows none.
- Undo, before the delay runs out, cancels the send (`outbox.cancel`) and
  reopens its draft in a compose window, if it has one. When the delay
  runs out the toast leaves.
- Send Later messages show in their own section until they go. In the
  Outbox, a message queued with no attempt says "Waiting to send"; a
  message going out says "Sending…"; an accepted message says "Saving to
  Sent…". After a definite send failure, the row says "Couldn’t send this
  message." If the SMTP connection is known to have failed before reaching
  the outgoing server (`serverUnreachable`), it says "Frostmail couldn’t
  reach the outgoing mail server." instead. The last error, including any
  server reply, stays readable below the summary. A row waiting to retry
  still shows "Retrying in N min" (N at least 1, rounded up). A failed
  row’s summary is in `--flag-1`. A failed row with `deliveryUnknown`
  instead warns that the message may
  have been sent, and to check Sent before retrying. Its actions are Retry
  send and Dismiss warning, even without a draft. A superseded invitation
  reply is removed from the Outbox instead of offering a Retry. Dismissing
  leaves any draft intact and does not mark the message sent. A queued retry
  of an unconfirmed submission says it is waiting to check Sent before retrying
  and offers Dismiss warning instead of Cancel sending. Ordinary failed
  rows offer Retry. Rows with a draft offer Edit when failed or waiting
  for an ordinary queued send. An ordinary queued message without a draft
  (such as a redirect, invitation answer, or unsubscribe mail) offers
  Cancel sending in its row, including while waiting to retry after a
  definite failure. Cancel sending calls `outbox.cancel` and does not
  open a compose window.

### Send Later

- The Send Later menu (`menu`, as the main window's menus) holds the send
  choices (`sendChoices`, [ui.md](ui.md#times-m5): "Send 9:00 PM Tonight"
  before 9 PM, "Send 8:00 AM Tomorrow"), a separator, and "Send Later…",
  which opens the time sheet titled "Send Later", starting tomorrow at
  8:00 AM.
- Choosing a time sends as Send does, with `draft.send {id, sendAt}`: the
  window closes, and the message waits in the main window's Send Later
  section ([ui.md](ui.md#sidebar)) instead of showing an undo toast.
- maild builds the message with that time as its `Date` and sends it then,
  with the app closed or not; a time already past sends it now
  ([send.md](../design/send.md#outbox)).

### Attachment reminder (plan 0014 Phase 2)

Before a message goes, the window checks that a message whose own text
mentions an attachment has one.

- **When:** Send (the button or Ctrl+Enter), a Send Later choice, and the
  Send Later time sheet's OK, before `draft.send`. Not Redirect, which has
  no text of the user's, and not `mailctl`.
- **Attached** means at least one attachment chip (a forward's
  attachments and Forward as Attachment's `.eml` count) or at least one image in the body outside every
  `blockquote` (an image the user pasted; a quoted message's images do
  not count).
- **Text of HTML** (`htmlText(html)`, pure, used for the body and the
  signature alike): the text of the nodes in document order; each block
  (`p`, `div`, `li`, `blockquote`, `h1`–`h6`, `pre`) and each `br` ends a
  line, so `<p>I attached</p><p>the file.</p>` is "I attached" and "the
  file." on two lines; inline elements (`b`, `i`, `a`, `span`, and the
  rest) add nothing, so `<b>attach</b>ed` is "attached". Then every run of
  white space, line ends included, becomes one space, and the ends are
  trimmed.
- **Own text** (`ownText(html, signatureHtml)` in
  `cmd/frostmail-wails/frontend/src/features/compose/attachmentReminder.ts`, pure): `htmlText` of
  the body's HTML without:
  - every `blockquote` and all it holds: a reply's or a forward's quote,
    and quotes the user made with the format bar's Quote;
  - the paragraph right before a top-level `blockquote` when its trimmed
    text ends with "wrote:" (a reply's attribution line, "On <date>,
    <name> wrote:") or is "Begin forwarded message:";
  - the From identity's signature: `htmlText` of its `signatureHtml`,
    removed once, at its last place in the text. A signature that is not
    found (the user changed it) removes nothing.

  The subject is not checked: in a reply or a forward it is the other
  person's.
- **Mentions** (`mentionsAttachment(text)`, pure): the own text holds,
  without regard to case, one of these words as a whole word: `attach`,
  `attaches`, `attached`, `attaching`, `attachment`, `attachments`,
  `enclosed`, `enclosure`, `enclosures`. A whole word has no letter or
  digit (Unicode) right before or after it, so "unattached",
  "detached" and "attachés" do not match. The list is English, as the
  app is.
- **The dialog** (the time sheet's frame, as the unsubscribe dialog in
  [ui.md](ui.md#reader)): titled "Send without an attachment?", the text
  "Your message mentions an attachment, but nothing is attached.", and
  three buttons: Cancel (Escape too; nothing is sent and the window stays),
  Attach Files… (closes the dialog and opens Attach Files; nothing is
  sent), and Send Anyway, which sends as the user first chose (now, or
  the Send Later time). Attach Files… has focus.
- **Skipping it:** Send Anyway sends the message this once; a draft that
  comes back (Undo, Edit in the Outbox) is checked again at its next send.
  There is no setting to turn the check off.

### Snippets (plan 0014 Phase 3)

Named pieces of text kept by maild
([send.md](../design/send.md#snippets)), edited in Settings
([settings-ui.md](settings-ui.md#snippets-pane)).

- The window lists them with `snippet.list` when it opens and again on
  `snippet.changed`.
- **The Snippets menu** (`menu`, as the Send Later menu), opened by
  Insert Snippet: one item per snippet, its name, in maild's order; a
  separator; and "Edit Snippets…", which opens the settings window on its
  Snippets pane (`openSettings("snippets")`). With no snippets, a disabled
  "No Snippets" item comes first.
- Choosing a snippet inserts its HTML at the editor's selection,
  replacing selected text, through the editor's own schema
  (`composeExtensions`), so a snippet holds only what a typed body can
  hold. Focus returns to the editor, after the inserted text. The draft
  saves as after any edit.
- There is no shortcut; Insert Snippet is in the toolbar's tab order.

### Attachments

- Attach Files (Ctrl+Shift+A) opens the system file dialog; files dropped
  on the editor, or on a sheet open over it, are attached as well. Each
  file shows as being attached until maild has stored it.
- On the desktop, Wails takes file drops through GTK in both installs.
  The compose editor root is a Wails drop target, and only the window
  that receives the drop attaches its files. Outside the Flatpak, a drop
  attaches by path (`draft.attach`).
- A link or text dragged into the body is the page's: the editor inserts
  it. A dragged link offers `text/uri-list` as a file does, so the shell
  reads the list during the drag, and GTK takes the drop only when every
  entry has a local path (`native_linux.go`, `fm_on_drag`). A drop made
  before the list is read goes to the page, unless the drag offers the
  file transfer portal's types.
- In the Flatpak the shell reads dropped files from the document portal
  and the editor sends their bytes in chunks (`draft.attachData`), so maild
  does not need to open the portal path from its own sandbox. A path
  outside the portal or an unreadable file shows an attachment error.
  See [ADR-0084](../adr/0084-take-compose-file-drops-through-gtk.md) and
  [the desktop design](../design/desktop.md#the-flatpaks-own-maild).
- Attach Files in the Flatpak still clicks the webview's own file input,
  whose chooser goes through the file chooser portal; the editor sends
  the chosen files' bytes. Outside the Flatpak the desktop dialog still
  attaches by path.
- maild checks the sum of the files against the [sending account's budget](../design/send.md#attachments)
  and reports the limit if an addition is too large. Forward, reopen and a
  From switch keep existing files even if the total is over budget. The strip
  warns and maild refuses Send; remove files to bring the total within budget.
  The window refreshes the budget when it gets focus, without reloading edits.
- Remove takes the file off the draft (`draft.detach`).

### Entry points

- Compose (Ctrl+N), Reply (Ctrl+R), Reply All (Ctrl+Shift+R) and Forward
  (Ctrl+Shift+F) in the main window create a draft and open its window,
  from the toolbar, the message context menu or the keyboard; Reply, Reply
  All and Forward act on the selected message (the last one of a selected
  conversation). With text selected in a message body of the reader,
  Reply and Reply All answer that message and quote only that text, in
  the desktop app (ui.md, Reply with the selected text).
- If Frostmail is the system's mail link handler, a readable `mailto:`
  link opens its own new compose window. It uses the same account as New
  Message and fills the To, Cc and Bcc fields, subject and plain-text
  body. Scroll within a long recipient field to review its addresses. If the
  link fills Bcc, the header includes a Bcc row and the toolbar shows the count.
  The link supplies no attachments and sends nothing.
  Closing the fresh editor untouched discards this draft too.
- Replies, forwards and mail links that start a draft show “Opening
  compose window…” in an overlay in the main window. It clears when the
  compose window is created; if draft creation or window creation fails,
  it shows a dismissible error. Neither notice moves the window's content.
- **A new message's account** is the selected mailbox's (`app/commands.ts`,
  `newMessageAccount`): Compose with a mailbox of an account selected
  asks `draft.create` for that account, when the account can send.
  A reply or forward takes its source's account.
  With no account that can send, Compose names none, and the draft it opens
  cannot be sent.
- Double-click or Enter on a saved message in a Drafts mailbox opens its
  draft in a compose window, including after a failed send. If the copy
  is queued, sending or already accepted, the app shows why it can't be
  opened; use Edit in Send Later or Outbox to change a queued send.

### Keyboard (compose window)

| Keys | Action |
| --- | --- |
| Ctrl+Enter | Send |
| Ctrl+Shift+A | Attach Files |
| Ctrl+Shift+B | Show Bcc and put the cursor there, or hide it if it has no addresses or typed text. If the cursor was in Bcc when it hides, move it to To. If Bcc has addresses or typed text, keep it shown and put the cursor there. This works in the message body too, but not while a modal sheet is open. |
| Ctrl+Backspace | Delete Draft |
| Ctrl+W | Close the window (discards a fresh, untouched draft; keeps edited or reopened drafts) |
| Ctrl+B, Ctrl+I, Ctrl+U, Ctrl+K | Bold, Italic, Underline, Link |

## Rules

- With no modal sheet open, the compose window handles Ctrl+Shift+B at the
  capture level before the TipTap editor sees it. The chord does not format
  the message body or itself edit the draft.
- Components use tokens only and import nothing from `cmd/frostmail-wails/frontend/src/data/` or
  `cmd/frostmail-wails/frontend/src/rpc/` except generated types.
- The compose window never loads remote content: the editor's paste
  handling drops remote images, and quoted messages are maild's sanitized
  rendering.
- Controls have accessible names and are reachable by keyboard, with Show
  Bcc available through its shortcut instead of Tab. Format toggles expose
  `aria-pressed`; the recipient input is a combobox
  (`aria-expanded`, `aria-controls`, `aria-activedescendant`).

## References

- Rationale: [ADR-0010](../adr/0010-compose-and-send.md),
  [ADR-0009](../adr/0009-ui-architecture.md)
- Context: [design/send.md](../design/send.md),
  [desktop design](../design/desktop.md#app-windows), [ui.md](ui.md)
