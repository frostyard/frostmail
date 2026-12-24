# Spec: the settings window (M4)

The desktop now uses only the local Unix socket. A saved server selection
blocks startup of the mailbox with instructions for switching to local use
([ADR-0075](../adr/0075-use-only-the-local-mail-daemon.md)). The former
desktop server-selection behavior below is historical.

The look and behavior of Frostmail's settings window: accounts (adding one
with discovery and Google sign-in, editing, removing), signatures and
identities, and the Google OAuth client. It binds the presentational
components in `cmd/frostmail-wails/frontend/src/features/settings/`, the containers that wire them
to maild, and the app tests. Tokens, type, button styles and the
conventions for measurements are those of the reader UI ([ui.md](ui.md));
this spec adds no tokens.

## Window

```
┌──────────────────────────────────────────────────────────────────┐
│          [@ Accounts] [✎ Signatures] [🔑 Sign-In]          ✕   │  toolbar 52
├─────────────────┬────────────────────────────────────────────────┤
│ Ann Example     │ Ann Example                                    │
│ Gmail           │   Email Address: ann@gmail.com                 │
│▌iCloud          │       Full Name: Ann Example                   │
│ iCloud · Read…  │    Account Type: Gmail ▾                       │
│                 │         Sign In: Google sign-in ▾              │
│                 │          Google: Signed in  [Sign In Again…]   │
│                 │ Incoming Mail (IMAP) …                         │
│                 │ Outgoing Mail (SMTP) …                         │
│ + −             │ ☐ Read only  ☑ Notify               [Save]     │
└─────────────────┴────────────────────────────────────────────────┘
```

- One window, label `settings`, 760 × 560, minimum 640 × 440, no system
  title bar. Opening it again (Ctrl+, in the main window, or the main
  toolbar's Settings button) shows and focuses the open one. It is created
  hidden and shown after its first render, like compose windows. It closes
  when the main window closes: the shell closes it on the main window's
  `Destroyed` event, so that it never keeps the app running alone.
- **Toolbar (52, `--bg-toolbar`, 1px `--separator` bottom, drag region):**
  the pane tabs centered, the Close button (`X`, as in the main toolbar) at
  the right. A tab is a `button` 72 × 44, rounded 6, an 18px Lucide icon
  over its 11/13 label, `--text-secondary`; the open pane's tab is
  `--selection-inactive` filled with `--text-primary` and
  `aria-pressed="true"`. Tabs: General (`Settings2`, M5), Accounts
  (`AtSign`), Signatures (`PenLine`), Snippets (`ScrollText`, plan 0014
  Phase 3), Rules (`ListFilter`, M5), Sign-In
  (`KeyRound`), and in the desktop app only Server (`Server`, M8). The
  window opens on Accounts, or on the pane its opener names (M6): the
  app's `openSettings(pane)`, which the desktop app passes to
  `open_settings {pane}`. When the window is already open, the shell sends
  it the `settings-pane` event with that pane, and it switches to it. The
  open pane is kept outside the window's connection, so a reconnection
  keeps it.
- The pane fills the rest of the window.
- **Without a maild (desktop app, M6):** while no maild answers (the
  first connection, a lost one, or lodge unreachable), the window still
  shows its toolbar and the Server pane, so the user can always change the
  mode. Every other pane shows the main window's connecting text in its
  place ("Connecting to maild…", or "Reconnecting to maild… (reason)"),
  centered, `text-secondary`.
- **In a narrow window** ([ui.md](ui.md#narrow-windows-m8)), a pane with
  a list and a form (Accounts, Signatures, Snippets) stacks the list, the full width
  and at most 35% of the height, over its form; the labeled grids' label
  column is 104 and their controls shrink to fit; panes have 16px
  padding, and the Rules pane's buttons wrap.

## Shared pieces

`cmd/frostmail-wails/frontend/src/features/settings/labels.ts` holds what the panes share:
`KIND_LABEL` (imap "IMAP", gmail "Gmail", microsoft "Microsoft", icloud
"iCloud"), `TLS_MODES` and `TLS_LABEL`, and the classes named below:
`GRID` (labeled rows), `LABEL`, `FIELD` (text inputs and selects),
`BUTTON` (secondary), `PRIMARY_BUTTON` and `ALERT`. Components use these
constants rather than repeating the classes.

## General pane

Maild's preferences ([organize.md](../design/organize.md#settings)), read
with `settings.get` when the pane opens and again on `settings.changed`.
`cmd/frostmail-wails/frontend/src/features/settings/GeneralPane.tsx` is presentational; the window's
container calls maild.

```
 New message notifications:  [Inbox Only ▾]
          In this browser:   [Allow Notifications…]     (the web build)
          Undo send delay:   [10 Seconds ▾]
             List preview:   [2 Lines ▾]
               Flag names:   ⚑ [Red          ]
                             ⚑ [Orange       ]
                             …  (seven rows)
             Blocked mail:   [Mark it, and leave it where it arrives ▾]
          Blocked senders:   Spam Co  spam@y.test          [Unblock]
```

- A `GRID` of labeled rows, 24px padding, `LABEL` right-aligned.
- **In this browser** (M8), only where the page can show notifications (the
  web build; [lodge-app.md](lodge-app.md#the-web-build)): while the
  browser has not been asked, an Allow Notifications… button (`BUTTON`),
  which asks it (`Notification.requestPermission`); then "Notifications
  are on." or "Notifications are blocked in the browser's settings." in
  13/18 `--text-secondary`.
- **New message notifications:** a `select`: Inbox Only (`inbox`), VIPs
  (`vips`), Contacts (`contacts`), All Mailboxes (`all`), then, in an
  `optgroup` labeled "Smart Mailboxes", each smart mailbox by name
  (`smart:<id>`). Choosing one calls `settings.set {notifyScope}`, or
  `{notifyScope: "smart", notifySmartId}` for a smart mailbox.
- **Undo send delay:** a `select`: Off (0), 10 Seconds, 20 Seconds, 30
  Seconds. Choosing one calls `settings.set {undoDelay}`.
- **List preview** (P-211): a `select`: No Preview (0), 1 Line, 2 Lines,
  3 Lines, 4 Lines, 5 Lines. Choosing one calls
  `settings.set {previewLines}`; the message list follows
  ([ui.md](ui.md), Message list). In the desktop app it is the
  fourth row of the pane's first group.
- **Text size** (P-957, desktop app only): a drop-down after List preview:
  Smaller, Default, Larger, Largest. Choosing one calls
  `settings.set {textSize}`; every window of the desktop app draws its text
  at 0.9, 1, 1.15 or 1.3 times the usual size at once ([ui.md](ui.md),
  Tokens). The web build has no such row. Like the others in the group it is
  off while the window is not connected.
- **Flag names:** seven rows, each a 12px filled `flag` in `--flag-<n>`
  and a `FIELD` text input (named "Flag <n> name", placeholder the
  color's own name, at most 40 characters) holding the custom name, empty
  for none. Leaving a changed field, or Enter in it, calls
  `settings.set {flagNames}` with all seven, trimmed.
- **Blocked mail** (M5, P-411): a `select`: "Mark it, and leave it where
  it arrives" (`mark`), "Move it to the Trash" (`trash`). Choosing one
  calls `settings.set {blockAction}`.
- **Blocked senders** (M5): a list named "Blocked senders" of the window's
  blocked list (`block.list`, again on `block.changed`), by address: each
  row the name (13/18) when there is one, then the address (12/16
  `--text-secondary`), and at the right a `BUTTON` "Unblock" named
  "Unblock <address>" calling `block.remove {addresses: [address]}`.
  "None" in `--text-secondary` when it is empty. Senders are blocked from
  the contact card ([pim-ui.md](pim-ui.md#contact-card)).
- An error from maild shows in an `ALERT` under the rows, until the next
  change succeeds; an unblock's error too.
- **This Computer** (the desktop app only, and only while it shows a tray
  icon; [ADR-0060](../adr/0060-close-to-the-tray-is-an-opt-in-setting.md)):
  the second group of the pane, with 1 switch, "Close to tray", subtitle
  "Closing the main window keeps Frostmail in the tray while a panel shows
  its icon. Quit from the tray's menu." Off by default. It is not maild's:
  the app keeps it as the file `close-to-tray` beside `app.json` (present
  means on). The pane shows it with its other rows, once maild's
  settings have loaded. A failed write turns the
  switch back and shows a toast, "Could not save the tray setting"
  ([design/desktop.md](../design/desktop.md#tray-icon)).

## Rules pane

Maild's rules ([organize.md](../design/organize.md#rules)), from the mail
store's `rules` (`rule.list`, reloaded on `rule.changed`), in the order
they run. `cmd/frostmail-wails/frontend/src/features/settings/RulesPane.tsx` is presentational and
keeps which rule is selected; the window's container calls maild and opens
the rule sheet ([organize-ui.md](organize-ui.md#the-rule-sheet)).

```
 ┌──────────────────────────────────────────────────────────────┐
 │ ☑ Receipts                                                   │
 │ ☐ Newsletters                                             ⚠  │
 │ ☑ From Ann                                                   │
 └──────────────────────────────────────────────────────────────┘
 [Add Rule] [Edit] [Duplicate] [Remove]         [↑ Move Up] [↓ Move Down]
 maild's error, if any
```

- 24px padding. The list is a `ul` named "Rules", 1px `--separator`
  border, rounded 6, filling the pane's height above the buttons and
  scrolling. A row (`li`, 28 high, 8px side padding) holds a checkbox
  named "Enable <name>", checked when the rule is enabled; a `button`
  filling the row with the rule's name, left-aligned, 13/18,
  `--text-secondary` when the rule is off, `aria-pressed="true"` and
  `--selection-inactive` behind the row when selected; and, when the rule
  has a `problem`, a 14px `TriangleAlert` in `--text-secondary`, a
  `role="img"` named by the problem, with the problem as its tooltip.
  With no rules, the list holds one row, "No Rules", in
  `--text-secondary`, centered.
- Clicking a name selects the rule; double-clicking it edits it. The
  checkbox turns the rule on or off without selecting it.
- Under the list, 8px apart: Add Rule, Edit, Duplicate and Remove
  (`BUTTON`; all but Add Rule disabled without a selection), and at the
  right Move Up and Move Down (`BUTTON`, a 14px `ArrowUp` or `ArrowDown`
  before the label), disabled without a selection and at the top or the
  bottom of the list.
- When the selected rule is gone from `rules`, nothing is selected.
- An error from maild shows in an `ALERT` under the buttons, until the
  next change succeeds.

### Behavior (container)

- **Add Rule** opens the rule sheet titled "New Rule" with
  `newRuleDraft(rules.length + 1)`; OK calls `rule.create {name,
  conditions, actions}`. **Edit** (or a double-click) opens it titled
  "Edit Rule" with the rule; OK calls `rule.update {id, name, conditions,
  actions}`. The sheet closes when the call succeeds and shows maild's
  error when it fails.
- **The checkbox** calls `rule.update {id, enabled}`.
- **Duplicate** calls `rule.create` with the rule's conditions, actions
  and enabled and the name "<name> Copy", then `rule.move` to just after
  the original.
- **Remove** asks first, as removing an account does (title "Remove
  Rule?", the text `Remove the rule "<name>"?`, OK labeled Remove;
  `window.confirm` on the web), then calls `rule.delete`.
- **Move Up** and **Move Down** call `rule.move {id, position}` with the
  position one less or one more.
- The sheet's mailboxes, accounts and flag names come from the mail
  store; `today` is the local date.

## Accounts pane

A list on the left (`AccountList`) and the selected account's form on the
right (`AccountForm`). With no account, the pane starts adding one.

### `AccountList`

```ts
interface AccountListProps {
  accounts: Account[];
  selected: number | "new" | null; // an account ID, or "new" while adding
  onSelect: (id: number) => void;
  onAdd: () => void;
  onRemove: (id: number) => void;
}
```

- A `nav` with `aria-label="Accounts"`: `flex h-full w-[220px] shrink-0
  flex-col border-r border-separator bg-sidebar`.
- A `ul` (`flex-1 overflow-y-auto py-2`) with one `li` per account, in the
  given order, holding a `button type="button"` (`flex w-full flex-col
  px-3 py-1.5 text-left`, plus `bg-selection-sidebar` when selected) with
  `aria-current="true"` when selected; clicking calls `onSelect(id)`. The
  button holds two `span`s:
  1. the display name, or the email when the trimmed name is empty
     (`truncate text-[13px] leading-[18px] font-semibold`);
  2. the status (`truncate text-[12px] leading-4`, plus `text-secondary`,
     or `text-flag-1` when not signed in): `Sign in again` when
     `signedIn` is false, else the kind's label (`KIND_LABEL`) followed by
     ` · Read-only` for a read-only account.
- While `selected` is `"new"`, a last `li` holds a `div` (`flex w-full
  flex-col bg-selection-sidebar px-3 py-1.5`) with `aria-current="true"`
  and a `span` "New Account" (`truncate text-[13px] leading-[18px]
  font-semibold`).
- Below the list, a bar (`flex h-8 shrink-0 items-center gap-1 border-t
  border-separator px-2`) with two icon buttons (`button type="button"`,
  `flex h-6 w-6 items-center justify-center rounded text-secondary
  hover:bg-selection-inactive disabled:opacity-40`, 14px icons):
  - `aria-label="Add Account"` (`Plus`): calls `onAdd`; disabled while
    `selected` is `"new"`;
  - `aria-label="Remove Account"` (`Minus`): calls `onRemove(selected)`;
    disabled unless an account is selected.

### `ServerFields`

```ts
interface ServerFieldsProps {
  id: "imap" | "smtp"; // the inputs' ID prefix and the default ports
  legend: string;      // "Incoming Mail (IMAP)" or "Outgoing Mail (SMTP)"
  value: ServerConfig;
  onChange: (v: ServerConfig) => void;
  disabled?: boolean;
}
```

- A `fieldset` (`grid grid-cols-[128px_1fr] items-center gap-x-3
  gap-y-2`) with `disabled` when `disabled`; its `legend` (`mb-2
  text-[13px] leading-[18px] font-semibold`) is the legend.
- Four rows, each a `label` (`text-right text-[13px] leading-[18px]
  text-secondary`, `htmlFor` its control) and its control:

| Label | Control | `id` | Value and change |
| --- | --- | --- | --- |
| `Server:` | `input type="text"` | `<id>-host` | `host` |
| `Port:` | `input type="number"`, `min=1`, `max=65535`, plus `w-24` | `<id>-port` | `port`, shown empty when 0; a change sets `Number.parseInt(text, 10)`, or 0 when that is not a number |
| `Security:` | `select` | `<id>-tls` | `tls`; options in order `tls` "TLS", `starttls` "STARTTLS", `insecure` "None (insecure)" |
| `User Name:` | `input type="text"` | `<id>-username` | `username` |

- Text inputs and the select share `h-7 rounded-md border border-separator
  bg-window px-2 text-[13px] leading-[18px] focus:outline-none
  focus:ring-2 focus:ring-focus`; text inputs also have
  `autoComplete="off"` and `spellCheck={false}`.
- **Default ports:** `defaultPort(id, tls)` is 993 / 143 / 143 for IMAP
  over `tls` / `starttls` / `insecure`, and 465 / 587 / 25 for SMTP.
  Changing Security also changes the port to the new mode's default when
  the port is 0 or the old mode's default; any other port stays.
- Every change calls `onChange` with a new object; the value passed in is
  never mutated.

### `AccountForm`

```ts
interface AccountFormValue {
  kind: AccountKind;
  email: string;
  displayName: string;
  auth: AuthKind;
  imap: ServerConfig;
  smtp: ServerConfig;
  readOnly: boolean;
  notify: boolean;
  syncDays?: number; // the sync window (ADR-0016); 0 or absent keeps every message
  eraseTrashDays?: 0 | 1 | 7 | 30; // plan 0014 Phase 4; 0 or absent is Never
  eraseJunkDays?: 0 | 1 | 7 | 30;
  password: string; // a new password; "" keeps the stored one
  services?: ServiceKind[]; // add mode: turned on with mail; absent means none
}
type DiscoveryState =
  | { kind: "idle" }
  | { kind: "finding" }
  | { kind: "found"; source: DiscoverySource }
  | { kind: "failed"; message: string };
interface AccountFormProps {
  mode: "add" | "edit";
  value: AccountFormValue;
  onChange: (v: AccountFormValue) => void;
  discovery: DiscoveryState; // add mode
  onDiscover: () => void;    // add mode
  signedIn: boolean;         // edit mode: Account.signedIn
  onSignIn: () => void;      // edit mode, oauth2: browser sign-in
  signInWaiting?: boolean;   // edit mode: this window's sign-in waits for the shown account
  onFinishSignIn?: (url: string) => Promise<void>; // edit mode: finishes it with a pasted address
  busy: boolean;             // a request is running
  error: string | null;      // the last request's error
  onSubmit: () => void;
  onCancel: () => void;      // add mode
  eraseMailboxes?: { trash?: string; junk?: string }; // edit mode: the names of the account's trash and junk mailboxes
}
```

- A `form` (`flex h-full flex-1 flex-col overflow-y-auto px-6 py-5`);
  submitting it prevents the default and calls `onSubmit`.
- An `h2` (`mb-4 text-[15px] leading-5 font-semibold`): "Add Account" in
  add mode; in edit mode the display name, or the email when the trimmed
  name is empty.
- A grid (`grid grid-cols-[128px_1fr] items-center gap-x-3 gap-y-2`) of
  labeled rows, labels and controls styled as in `ServerFields`:

| Label | Control | `id` | Notes |
| --- | --- | --- | --- |
| `Email Address:` | `input type="email"` | `account-email` | `readOnly` in edit mode |
| `Full Name:` | `input type="text"` | `account-name` | `displayName` |
| `Account Type:` | `select` | `account-kind` | options `imap` "IMAP", `gmail` "Gmail", `microsoft` "Microsoft", `icloud` "iCloud"; `disabled` in edit mode |
| `Sign In:` | `select` | `account-auth` | options `password` "Password" except for `microsoft`, `oauth2` "Google sign-in" only when the kind is `gmail`, and `oauth2` "Microsoft sign-in" only when it is `microsoft`; `disabled` in edit mode |
| `Password:` | `input type="password"`, `autoComplete="new-password"` | `account-password` | only when auth is `password`; placeholder "Unchanged" in edit mode |
| `Google:` or `Microsoft:` | see below | | only when auth is `oauth2`, named for the kind's provider; the label is a `span` |

- **Add mode, after the email row:** a row whose second column holds a
  `button type="button"` "Find Settings" (secondary style) calling
  `onDiscover`, disabled while `busy`, while finding, or when the trimmed
  email does not match `^[^@\s]+@[^@\s]+$`; then a `span` (`text-[12px]
  leading-4`) after it with the discovery state: finding `Looking up
  servers…` (`text-secondary`); found with source `none`: `No settings
  found; enter the servers below.` (`text-secondary`); found otherwise:
  `Found settings for this address.` (`text-secondary`); failed: the
  message (`text-flag-1`); idle: no span.
- **Changing the kind** to `microsoft` sets auth to `oauth2`, and to
  anything but `gmail` or `microsoft` sets it to `password`; it also sets
  `services` to the new kind's defaults (`defaultServices`).
- **The sign-in row, add mode:** "After adding the account, sign in with
  Google (or Microsoft) in your browser", followed by ", once for mail and
  the services checked below" when the kind offers services, then a
  period. The Services section is left out when the kind offers none.
- **Services by kind:** `offeredServices(kind)` is contacts, calendar and
  tasks for `imap` and `gmail`, contacts and calendar for `icloud` (and
  none for `microsoft`); `defaultServices(kind)` is all of them for
  `gmail` and `icloud` and none for `imap`, whose servers rarely have
  them. Both keep the order contacts, calendar, tasks.
- **Password hint:** under the password row, for kind `gmail`: "Use an app
  password from your Google account."; for `icloud`: "Use an app-specific
  password from appleid.apple.com."; a `p` (`col-start-2 text-[12px]
  leading-4 text-secondary`).
- **Google row (oauth2):** in add mode a `p` (`text-[12px] leading-4
  text-secondary`): "After adding the account, sign in with Google in your
  browser, once for mail and the services checked below."; in edit mode a `span` (`text-[13px] leading-[18px]`): `Signed
  in` (`text-secondary`) or `Not signed in` (`text-flag-1`), then a
  `button type="button"` (secondary style, `ml-3`) `Sign In Again…` when
  signed in, else `Sign In…`, calling `onSignIn`, disabled while `busy`.
- **Finishing with a pasted address (edit mode):** when `signInWaiting`
  is true and `onFinishSignIn` is set, and `pasteSignIn()` is true (a
  browser, or the desktop app on a maild behind lodge; not the desktop
  app on its own maild, which the loopback return reaches), a `div`
  (`col-start-2 flex flex-col gap-2`) follows the provider row:
  - a `p` (`text-[12px] leading-4 text-secondary`): "If your browser
    cannot open the page after you sign in, copy that page's address and
    paste it here."
  - a `div` (`flex items-center gap-2`) with a `label` (the label style)
    `Address`, an `input type="url"` (its `id` from `useId`,
    `autoComplete="off"`, `spellCheck={false}`, the field style,
    `min-w-0 flex-1`, disabled while `busy`), and a `button
    type="button"` `Finish Sign-In` (secondary; disabled while the field
    is empty or `busy`). The button calls `onFinishSignIn` with the
    trimmed address. The row goes when the sign-in finishes (see Edit
    below); after an error the address stays, and the error shows in the form's
    alert like every other request's.
- Then, each in a `div` with `mt-5`: `ServerFields id="imap"` "Incoming
  Mail (IMAP)" and `ServerFields id="smtp"` "Outgoing Mail (SMTP)",
  disabled while `busy`.
- Then options (`mt-5 flex flex-col gap-2`), each a `label` (`flex
  items-center gap-2 text-[13px] leading-[18px]`) around an `input
  type="checkbox"` and its text: "Read only: never change anything on the
  server" (`readOnly`), "Notify me about new mail" (`notify`).
- **Keep mail from (edit mode,
  [ADR-0016](../adr/0016-sync-a-window-of-recent-mail.md)):** after the
  options and before Mailbox Behaviors, a `GRID` (`mt-5`) with a `label`
  `Keep mail from:` and a
  `select` (`account-sync-days`, the field style, disabled while `busy`)
  for `syncDays`, with the options in order: "All mail" (0), "Last 30
  days" (30), "Last 90 days" (90), "Last 6 months" (183), "Last year"
  (365), "Last 2 years" (730). A stored value that is not in the list
  (set with `mailctl account set --sync-days`) adds an option "Last N
  days" at the end, which stays selected. Under it a `p` (`col-start-2
  text-[12px] leading-4 text-secondary`): "A longer time downloads older
  mail from the server. A shorter time removes older mail from this
  computer only; it stays on the server." A read-only account can change
  it too: the window is local. Not in add mode: a new account keeps every
  message (0), as `account.create` does by default.
- **Mailbox behaviors (edit mode, plan 0014 Phase 4,
  [ADR-0051](../adr/0051-erase-old-trash-and-junk-when-the-user-asks.md)):**
  after the options, a `section` (`mt-5`) labeled by its `h3` "Mailbox
  Behaviors" (as `ServicesSection`'s), holding a `GRID` with two rows:
  `Erase deleted messages:` (`account-erase-trash`, a `select`,
  `eraseTrashDays`) and `Erase junk messages:` (`account-erase-junk`,
  `eraseJunkDays`), each with the options Never (0), After One Day (1),
  After One Week (7) and After One Month (30). A select is disabled while
  `busy`, while `readOnly` is checked, and when `eraseMailboxes` names no
  mailbox for it (then it shows Never). Under them a `p` (`col-start-2
  text-[12px] leading-4 text-secondary`): "Messages are erased from the
  server after they have been in “<trash>” or “<junk>” that long, and
  cannot be recovered. Mail older than this account's sync window is
  left on the server." (only the names it has, joined with " or "). Not
  in add mode, where both are Never.
- **Add mode, after the options:** a `section` labeled by its `h3`,
  "Contacts, Calendars and Tasks" (as `ServicesSection`'s), with a `label`
  (as the options') around an `input type="checkbox"` per service
  `offeredServices(kind)` lists: "Contacts", "Calendars", "Tasks",
  checked when `services` holds it; toggling one reports `services` with
  it added or removed, in the kinds' order. Under them a `p` (`text-[12px]
  leading-4 text-secondary`): for auth `oauth2`, "Google asks once for
  mail and the services checked here."; otherwise "Frostmail finds them
  with the account's password." Disabled while `busy`. Mail itself is
  always on and has no checkbox.
- When `error` is set, a `p` with `role="alert"` (`mt-4 text-[12px]
  leading-4 text-flag-1`) shows it.
- Buttons (`mt-auto flex justify-end gap-2 pt-5`): in add mode "Cancel"
  (`button type="button"`, secondary, `onCancel`) then "Add Account"; in
  edit mode "Save". The submit button is `type="submit"` (primary style)
  and disabled while `busy`.
- Button styles: secondary `h-7 rounded-md border border-separator
  bg-window px-3 text-[13px] leading-[18px] disabled:opacity-40`; primary
  `h-7 rounded-md bg-accent px-3 text-[13px] leading-[18px] font-semibold
  text-accent-contrast disabled:opacity-40`.

### `ServicesSection`

An existing account's contacts, calendar and tasks services (ADR-0017),
inside `AccountForm` in edit mode: the form takes it as `services`, a
`ReactNode` placed after the options, and ignores it in add mode.

```ts
interface ServicesSectionProps {
  services: ServiceSettings[]; // account.services: contacts, calendar, tasks
  busy: ServiceKind | null;    // the service a request is running for
  errors: Partial<Record<ServiceKind, string>>; // each service's last request error
  now: Date;
  onToggle: (service: ServiceKind, enabled: boolean, url?: string) => void;
  onSignIn: () => void;
}
```

- A `section` labeled by its `h3`, "Contacts, Calendars and Tasks" (`mt-5
  mb-2 text-[13px] leading-[18px] font-semibold`).
- One row per **available** service, in order, a `div` (`flex
  items-center gap-3`): a `label` (`flex items-center gap-2 text-[13px]
  leading-[18px]`) around an `input type="checkbox"` (checked when
  enabled, disabled while that service is busy) and the name: "Contacts",
  "Calendars", "Tasks"; then its status, a `span` (`text-[12px]
  leading-4`):
  - busy: `Connecting…` (`text-secondary`);
  - enabled without `signedIn`: `Waiting for Google sign-in`
    (`text-secondary`);
  - enabled with an `error`: the error (`text-flag-1`);
  - enabled with `lastSyncAt` on `now`'s day: `Synced at ` and the local
    time (`toLocaleTimeString(undefined, { hour: "numeric", minute:
    "2-digit" })`); on an earlier day `Synced ` and the short date
    (`toLocaleDateString(undefined, { year: "2-digit", month: "numeric",
    day: "numeric" })`);
  - enabled otherwise: `Waiting for the first sync` (`text-secondary`);
  - not enabled: nothing.
- **One sign-in for all:** when any enabled service lacks `signedIn`,
  after the rows a `div` (`mt-2 flex items-center gap-3`) holds a `span`
  (`text-[12px] leading-4 text-flag-1`), "Sign in to Google to allow " and
  those services' names joined as a list ("Contacts", "Contacts and
  Calendars", "Contacts, Calendars and Tasks") and ".", and a `button
  type="button"` `Sign In…` (secondary) calling `onSignIn`. Turning on
  several services and then signing in once asks Google for all of them.
- Toggling the checkbox calls `onToggle(service, checked)`.
- When `errors` has a message for a service that is not enabled, under its
  row: a `p` with `role="alert"` (`text-[12px] leading-4 text-flag-1`)
  with the message, then a row with a `label` `Server:` for an `input
  type="url"` (`id` `service-url-<service>`, placeholder
  `https://dav.example.com/`, the shared field style) and a `button
  type="button"` `Connect` (secondary, disabled while the field is empty
  or the service busy) calling `onToggle(service, true, url)` with the
  trimmed text.
- With no available service, only a `p` (`text-[12px] leading-4
  text-secondary`): `This account has no contacts, calendars or tasks
  Frostmail can reach.`
- **Reasons:** for each service that is not available and has a `reason`
  (iCloud's tasks: Apple Reminders is out of reach), in service order, a
  `p` (`mt-2 text-[12px] leading-4 text-secondary`) with the reason: after
  the rows and the sign-in prompt, or after the paragraph above when no
  service is available.

### Behavior (container)

- **Add:** + selects "New Account" with an empty form (kind `imap`, auth
  `password`, TLS defaults, notify on, read-only off; parity P-952). Find Settings calls
  `account.discover` and fills kind, the first auth kind, and the servers
  it found; a found username left empty becomes the email. Add Account
  calls `account.create`; then for password auth `account.setPassword`
  (when one was typed) and `account.setService` with `enabled: true` for
  each of the form's `services`, in order; for oauth2 the same
  `account.setService` calls first (maild records them without discovery,
  waiting for the sign-in), then one `account.authorize`, whose URL opens
  in the system browser, so one Google consent covers mail and every
  service. A service that fails to turn on does not stop the others, the
  sign-in or the selection; the form's alert says "Could not turn on
  Calendars: " and maild's message for the first that failed. Find
  Settings sets `services` to the found kind's defaults. It then selects
  the new account, which stays selected though the account
  list shows it only after maild's `account.changed` (create returns
  first). Only a selected account that leaves the list (removed, here or
  elsewhere) moves the selection to the first account. Servers with an
  empty host are left out, so a Gmail or iCloud profile fills them. An
  `unavailable` error from authorize means no Google client is stored: the
  error says "Set up your Google client under Sign-In first." An error
  from any other step, such as `account.create` when the secret store
  cannot keep a secret, says maild's own message.
- **Edit:** the form's `eraseMailboxes` are the names of the selected
  account's mailboxes with the `trash` and `junk` roles (`mailbox.list`,
  again on `mailbox.changed`; only the latest read counts, so a slow
  reply cannot name a mailbox that is gone). Save sends `account.update`
  with every editable field (`syncDays`, `eraseTrashDays` and
  `eraseJunkDays` among them; maild changes nothing when `syncDays`
  equals the stored window). It leaves out `eraseTrashDays` or
  `eraseJunkDays` when `eraseMailboxes` names no mailbox for it, or the
  names have not loaded: the control shows Never and cannot be used, so
  maild keeps the stored value. Then
  `account.setPassword` when a new password was typed. Sign In… calls
  `account.authorize`, remembers the account whose sign-in it started and
  whether it was signed in then, and opens the URL; `account.changed`
  updates the status. The remembered sign-in waits, whether the account
  was signed in or not, and clears when Finish Sign-In succeeds, when an
  account that was not signed in reports `signedIn`, when another account
  is selected, when authorize fails, or after 5 minutes (maild's limit for
  a sign-in). Finish Sign-In calls `account.finishSignIn` with the
  address; its error goes to the form's alert.
- **Remove:** asks "Remove <email>? Its mail is deleted from this computer,
  not from the server." and calls `account.delete` when confirmed.
- **Services (edit mode):** `account.services` of the selected account,
  fetched when it is selected and after each `account.changed` for it.
  Toggling calls `account.setService` with the service, the new state and
  the URL when one was typed; while it runs that service is busy. Success
  clears the service's error and refetches; an error stays under its row
  (for `unavailable`, maild's message, which asks for the server's
  address). Sign In… does what the Google row's Sign In… does.
- Errors from maild show in the form's alert; the form keeps its values.

## Signatures pane

### `IdentityEditor`

```ts
interface IdentityChange { name: string; replyTo: string; signatureHtml: string }
interface IdentityEditorProps {
  accounts: Account[];
  identities: Identity[];
  busy: boolean;
  error: string | null;
  onSave: (id: number, change: IdentityChange) => void;
  onAdd: (accountId: number, email: string, name: string) => void; // name "" takes the account's
  onRemove: (id: number) => void;
}
```

- A `div` (`flex h-full`) with the list and the form.
- **List:** a `ul` with `aria-label="Identities"` (`w-[220px] shrink-0
  overflow-y-auto border-r border-separator bg-sidebar py-2`). For each
  account in order with at least one identity: an `li` (`px-3 pt-2 pb-1
  text-sidebar-section text-secondary`) with the account's email, then one
  `li` per identity of that account, in the given order, holding a
  `button type="button"` (`flex w-full flex-col px-3 py-1.5 text-left`,
  plus `bg-selection-sidebar` when selected, `aria-current="true"` when
  selected) with the name, or the email when the trimmed name is empty
  (`truncate text-[13px] leading-[18px] font-semibold`), then the email
  (`truncate text-[12px] leading-4 text-secondary`).
- The list sits in a column `div` (`flex shrink-0 flex-col`; the `ul`
  keeps its classes and adds `flex-1`) with, below it, a bar (`flex h-8
  w-[220px] shrink-0 items-center gap-1 border-t border-r
  border-separator bg-sidebar px-2`) of icon buttons styled as
  `AccountList`'s: `aria-label="Add Address"` (`Plus`), which opens the add form,
  disabled while it is open or while `busy`; and `aria-label="Remove
  Address"` (`Minus`), calling `onRemove(id)` for the selected identity,
  disabled while `busy`, while the add form is open, or when the selected
  identity `isDefault` (an account's own address stays).
- The first identity in list order starts selected; clicking another
  selects it and closes the add form. When an identity that was not in
  `identities` when Add was pressed, with the email added (ignoring case),
  appears, it becomes selected and the add form closes; an error leaves
  the form open.
- **Add form** (in place of the identity form while open): the same
  `form` and grid, an `h2` (`mb-4 text-[15px] leading-5 font-semibold`)
  "Add Address", then `Account:` (`identity-new-account`, a `select` of
  the accounts shown in the list, by email, starting at the selected
  identity's account), `Email Address:` (`identity-new-email`, `input
  type="email"`), `Full Name:` (`identity-new-name`, placeholder the
  chosen account's default identity's name). Under them a `p`
  (`col-start-2 text-[12px] leading-4 text-secondary`): "An address your
  provider delivers to this account, such as an alias or your own
  domain. Frostmail sends from it and answers invitations to it." Then
  the alert, then buttons as `AccountForm`'s: "Cancel" (closes the form)
  and an "Add" submit button, disabled while `busy` or while the trimmed
  email does not match `^[^@\s]+@[^@\s]+$`. Submitting calls
  `onAdd(accountId, email.trim(), name.trim())`.
- **Form:** a `form` (`flex flex-1 flex-col px-6 py-5`) for the selected
  identity, in the grid of `AccountForm`: `Name:` (`identity-name`),
  `Email:` (a `span`, `text-[13px] leading-[18px]`, with the email; not
  editable), `Reply-To:` (`identity-reply-to`, `input type="email"`,
  placeholder "None"), `Signature:` (`identity-signature`, a `textarea`
  with `rows={8}`, classes `min-h-[160px] rounded-md border
  border-separator bg-window p-2 text-[13px] leading-[18px]
  focus:outline-none focus:ring-2 focus:ring-focus`; the label is
  `self-start pt-1` as well).
- The fields show the selected identity's stored values (the signature
  through `signatureText`) when it is selected and whenever its stored
  values change.
- An alert as in `AccountForm`, then a "Save" submit button (primary
  style, right-aligned, `mt-auto pt-5`), disabled while `busy` or while no
  field differs from the stored values. Saving calls `onSave(id, {name,
  replyTo, signatureHtml: signatureHtml(text)})` with the fields' values
  as typed.
- With no identity, the pane shows only a `p` (`px-6 py-5 text-[13px]
  leading-[18px] text-secondary`): "Add an account to edit its
  signature."

- **Container:** the pane loads `identity.list` and reloads it after each
  change. Add calls `identity.create({accountId, email, name})`, leaving
  out `name` when it is empty. Remove asks "Remove <email>? Drafts from
  it will be sent from <the account's email>." (the app's dialog, or
  `window.confirm` in a browser) and calls `identity.delete` when
  confirmed. maild's errors show in the alert.

### Signature text

`cmd/frostmail-wails/frontend/src/lib/signature.ts` converts between the stored HTML and the plain
text the editor shows:

- `signatureHtml(text)`: "" when the text is blank; otherwise one
  `<p>…</p>` per line, with `&`, `<`, `>` and `"` escaped, an empty line
  becoming `<p><br></p>`; trailing empty lines are dropped.
- `signatureText(html)`: the text of each top-level block, one per line,
  with `<br>` inside a block becoming a line break; text outside blocks is
  kept as is.

## Snippets pane

Plan 0014 Phase 3: the snippets of [send.md](../design/send.md#snippets),
which compose inserts ([compose-ui.md](compose-ui.md#snippets-plan-0014-phase-3)).
`cmd/frostmail-wails/frontend/src/features/settings/SnippetsPane.tsx` is presentational; the
window's container calls maild.

```ts
interface SnippetChange { name: string; html: string }
interface SnippetsPaneProps {
  snippets: Snippet[];   // in maild's order
  busy: boolean;
  error: string | null;
  onCreate: (change: SnippetChange) => void;
  onSave: (id: number, change: SnippetChange) => void;
  onRemove: (id: number) => void;
}
```

- A `div` (`flex h-full`) with the list and the form, laid out as
  `IdentityEditor`'s.
- **List:** a `ul` with `aria-label="Snippets"` and the identity list's
  classes, one `li` per snippet holding a `button type="button"` with its
  name (`truncate text-[13px] leading-[18px]`), selected as identities
  are (`bg-selection-sidebar`, `aria-current="true"`). Below it, the
  identity list's bar with `aria-label="Add Snippet"` (`Plus`), which
  opens the new form, disabled while it is open or while `busy`, and
  `aria-label="Remove Snippet"` (`Minus`), calling `onRemove(id)` for the
  selected snippet, disabled while `busy`, while the new form is open, or
  with nothing selected.
- The first snippet starts selected; clicking another selects it and
  closes the new form. A snippet that appears with the name just added
  (ignoring case) becomes selected and the new form closes; an error
  leaves it open. When the selected snippet leaves the list, the first is
  selected.
- **Form** (for the selected snippet, or the new form while open): the
  `AccountForm` grid with an `h2` "New Snippet" in the new form, else the
  snippet's name; `Name:` (`snippet-name`, `input type="text"`,
  `maxLength={60}`) and `Text:` (`snippet-text`, the signature's
  `textarea` and classes, label `self-start pt-1`). The text field shows
  `signatureText(html)` and saves `signatureHtml(text)`
  ([Signature text](#signature-text)). Then the alert, then the buttons:
  in the new form "Cancel" (closes it) and an "Add" submit button; else a
  "Save" submit button; each disabled while `busy` or while the trimmed
  name is empty, and Save also while nothing differs from the stored
  snippet. Submitting calls `onCreate` or `onSave` with the trimmed name.
- With no snippets and the new form closed, the form's place shows a `p`
  (`px-6 py-5 text-[13px] leading-[18px] text-secondary`): "Snippets are
  text you insert in a message with Insert Snippet in the compose
  window."
- **Container:** `snippet.list` when the pane opens and again on
  `snippet.changed`. Add calls `snippet.create`, Save `snippet.update`.
  Remove asks "Remove the snippet “<name>”?" (the app's dialog, or
  `window.confirm` in a browser) and calls `snippet.delete` when
  confirmed. maild's errors show in the alert.

## Sign-In pane

### `OAuthClientForm`

```ts
interface OAuthClientFormProps {
  client: OAuthClient | null; // the stored Google client, or null
  busy: boolean;
  error: string | null;
  onSave: (clientId: string, clientSecret: string) => void; // "" keeps the secret
}
```

- A `form` with `aria-label="Google client"` (`flex max-w-[560px]
  flex-col px-6 py-5`).
- An `h2` "Google Client" (as in `AccountForm`), then a `p` (`mb-4
  text-[12px] leading-4 text-secondary`): "Gmail sign-in uses your own
  Google OAuth client until Frostmail has a verified one. Create a Desktop
  app client in Google Cloud and enter it here."
- The `AccountForm` grid with `Client ID:` (`oauth-client-id`, text,
  starting as the stored client ID or empty) and `Client Secret:`
  (`oauth-client-secret`, `input type="password"`,
  `autoComplete="off"`, starting empty, placeholder "Stored" when a
  secret is stored).
- A status `p` (`mt-3 text-[12px] leading-4 text-secondary`): "No client
  stored", "Client and secret stored", or "Client stored without a
  secret".
- An alert as in `AccountForm`, then "Save" (primary, submit, `mt-5
  self-end`), disabled while `busy`, while the trimmed client ID is empty,
  or while the trimmed client ID equals the stored one and the secret is
  empty. Saving calls `onSave(trimmed ID, secret)`; afterwards the secret
  field is emptied.

## Server pane

The desktop app only: which maild it asks (ADR-0041,
[design/desktop.md](../design/desktop.md#on-a-maild-behind-lodge)). A
browser reaches the maild that served it, and shows no Server tab. In the
Flatpak the choice is a mode
([ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md)):
local, the default, runs the Flatpak's own maild; lodge is a connection the
user chooses, and no maild runs on the desktop. A change of mode stops or
starts this computer's maild, and never copies, moves, merges or deletes
mail, accounts or settings.

### `ServerPane`

```ts
interface ServerPaneProps {
  lodge: string | null; // lodge's address, or null for this computer's maild
  flatpak: boolean; // the Flatpak: a change of mode stops or starts its maild
  localData: boolean; // this computer's data directory holds a database
  busy: boolean;
  status: string | null; // what the running save does (saveStatus)
  error: string | null;
  onSave: (lodge: string | null) => void;
}
```

- A `form` with `aria-label="Server"`, laid out as `OAuthClientForm`: an
  `h2` "Server", then a `p`: "Frostmail reads your mail through maild: the
  one on this computer, or the one behind lodge on your tailnet, which your
  phone and browsers use too."
- Two radios, "maild on this computer" and "maild behind lodge". With the
  second, the `AccountForm` grid shows `lodge:` (`server-lodge`, `input
  type="url"`, placeholder `https://lodge.example.ts.net`).
- **What the change does (M6, `flatpak` only).** Before the user saves, a
  `p` with `role="note"` (`mt-3 text-[12px] leading-4 text-secondary`)
  says what saving the chosen mode does, from these props alone, so the
  text is the same while lodge is unreachable:
  - from this computer to lodge: "This computer's maild stops. Its
    accounts and mail stay on this computer, not synced, until you switch
    back. Nothing moves to lodge.";
  - from lodge to this computer, with `localData`: "This computer's maild
    starts again with the accounts it had. It runs their rules, Send Later
    and reminders here. If lodge's maild has the same accounts, both run
    them.";
  - from lodge to this computer, without it: "Mail on lodge keeps running
    there. If you add the same accounts here, both run their rules, Send
    Later and reminders."
  No note shows when the mode stays the same (a new lodge address, or no
  change), or outside the Flatpak, where the app neither stops nor starts
  a maild.
- An alert as in `AccountForm`, then "Save" (primary), disabled while
  `busy`, while lodge is chosen with an empty address, and while the
  choice equals the stored one. Saving calls `onSave` with the trimmed
  address, or null.
- While `busy`, a status `p` (`role="status"`, `mt-3 text-[12px] leading-4
  text-secondary`) shows `status`. The container fixes it when the save
  starts, with `saveStatus(flatpak, stored, chosen)`: "Stopping this
  computer's maild…" for a change to lodge, "Starting this computer's
  maild…" for a change to this computer, and none otherwise or outside the
  Flatpak. The pane cannot tell the change from its props during the save:
  it remounts with the new choice already stored.

### Behavior (container)

- The container reads the stored choice with `app_config_get`, and
  `flatpak` and `localData` with `server_facts` (`{flatpak, localData}`):
  `flatpak` is true when `FLATPAK_ID` is `org.frostyard.Frostmail`, and
  `localData` when `frostmail.db` exists in maild's data directory
  (`FROSTMAIL_DATA_DIR`, else `$XDG_DATA_HOME/frostmail`, else
  `~/.local/share/frostmail`, as `internal/config` resolves it). The shell
  only checks that the file exists; it never opens it.
- Saving calls `app_config_set {config}`. The shell checks the address
  (https, or http on loopback only) before anything else. Outside the
  Flatpak, it saves the choice and ends every window's connection, so each
  reconnects to the maild now chosen. In the Flatpak it changes the mode
  in a fixed order (ADR-0046):
  - **To lodge:** it writes `app.json` with lodge (a temporary file,
    renamed), closes the compose windows once their last save has ended
    (the desktop app), then runs `mailctl shutdown`, bounded at 35 s: it calls
    `rpc.shutdown` while a maild answers, and returns once the socket is
    silent and the data directory's lock is free, within 30 s. On success
    it ends every window's connection. On failure it writes the previous
    `app.json` back, runs `frostmail --start-maild` (which keeps a maild
    that answers, and starts one that took `rpc.shutdown` late and
    exited), leaves the windows on this computer's maild, and
    fails with "This computer's maild did not stop. Frostmail still uses
    it." The mode never changes half-way.
  - **To this computer:** it writes `app.json` without lodge, then runs
    `frostmail --start-maild`, bounded at 60 s, which starts maild through
    the Flatpak portal as a normal start does, and ends every window's
    connection. When maild does not start, the mode stays local, and it
    fails with "This computer's maild did not start: " and the launcher's
    last line.
  - **A new lodge address, lodge to lodge:** it saves and ends every
    window's connection, as outside the Flatpak.
- A window whose new connection reaches another maild forgets the old
  maild's ids: `maild_connect` answers the lodge URL it reached (`lodge`,
  null for the local socket), and a window whose answer differs from the
  last one's clears its source, its search, its selection, its anchor and
  reveal, the smart sheet, and the calendar, task and people selections
  (`useUI.forgetMaild`). Message, mailbox, smart mailbox, contact, task and
  event ids belong to one maild, so it opens nothing and marks nothing read
  by an id the new maild does not share. A reconnect to the same maild, as
  after a maild restart or a network drop, keeps them.
- A compose window and an event window belong to the maild they opened on:
  their draft or event is that maild's, and the id names other data on
  another one. The opener passes that maild's key with the target (the
  `maild` argument of `open_compose` and `open_event`, from the opener's
  transport, which the window's initialization script sets as
  `window.__frostmailMaild`), and the window compares every connection with
  it, the first one too, so a window that could not reach its own maild does
  not take the next one for it. A connection that reaches another maild
  closes the window, and the window never loads its id there (a fresh draft
  closed on the wrong maild would delete that maild's draft). The app closes
  the window, shows "This draft is on the
  maild you left." or "This event is on the maild you left.", and never
  mounts the draft or the event on the new maild. The main, reminders and
  settings windows keep the behavior above, and a window with no key (a
  browser tab, or an older opener) behaves as before.
- After each save, failed or not, the mounted container (also one mounted
  during the save) reads `app_config_get` again and shows the stored
  choice afresh (the radios and the address), never the one it asked for:
  a failed stop has written the previous choice back.
- **One change at a time.** The shell holds a lock from the first write of
  `app.json` to its last connection change. A window that connects in the
  meantime waits, so it never reads a lodge that a failed stop then writes
  back, and a second save waits for the first. A connection whose choice
  was read before the shell ended every connection is refused, and the
  window connects again.
- The container keeps `busy`, `status`, `error` and the count of finished
  saves outside the window's connection
  (a store of its own), because a change of mode ends the settings
  window's connection too: the pane remounts on reconnection and still
  shows that a save runs, or how it failed.
- In the desktop app, a window that has no maild (the connecting text
  reads "Reconnecting to maild… (reason)": a lost connection, or a first
  one that failed) shows a "Server Settings…" button (`BUTTON`, `mt-3`)
  under that text, which opens the settings window on this pane. The
  first "Connecting to maild…" of a launch shows none.

## References

- Rationale: [ADR-0011](../adr/0011-sign-in-and-credentials.md), [ADR-0041](../adr/0041-maild-runs-as-a-lodge-app.md) and [ADR-0046](../adr/0046-the-desktop-flatpak-carries-its-own-maild.md) (Server)
- Context: [design/accounts.md](../design/accounts.md),
  [plan 0006](../plans/0006-m4-daily-driver.md)
- Shared conventions: [ui.md](ui.md), [compose-ui.md](compose-ui.md)
