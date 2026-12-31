// What the settings window's search finds: each setting by the words on its
// row, the pane it is in, and the marks of its row there (data-setting), so
// that choosing a result shows the pane and goes to the row. A setting the
// window does not show now is not found.
import type { SettingsPane } from "../../app/settingsPane";

/** SettingsFacts are what the window knows that decides which settings it shows. */
export interface SettingsFacts {
  /** The desktop app, not a browser. */
  desktop: boolean;
  /** A panel hosts the tray icon, or the tray choice is on: General shows its row. */
  tray: boolean;
  /** How many accounts there are: an account's own rows need one. */
  accounts: number;
}

export interface SettingEntry {
  /** What the result list says. */
  label: string;
  pane: SettingsPane;
  /**
   * The marks of the setting's row in its pane (data-setting), in the order
   * tried: a row whose form differs by account names each form's mark.
   */
  targets: readonly string[];
  /** Other words a user may type for it. */
  words?: string;
  /** Whether the window shows the setting now; absent, it always does. */
  when?: (facts: SettingsFacts) => boolean;
}

/** PANE_LABEL names each pane as its tab does. */
export const PANE_LABEL: Record<SettingsPane, string> = {
  general: "General",
  accounts: "Accounts",
  signatures: "Signatures",
  snippets: "Snippets",
  rules: "Rules",
  signin: "Sign-In",
};

/** An account's own rows are in the form of an account that exists. */
const hasAccount = (facts: SettingsFacts) => facts.accounts > 0;

/** SETTINGS lists the settings, in the panes' order. */
export const SETTINGS: readonly SettingEntry[] = [
  {
    label: "New message notifications",
    pane: "general",
    targets: ["notify"],
    words: "notify alerts vip contacts inbox",
  },
  { label: "Undo send delay", pane: "general", targets: ["undo-delay"], words: "unsend cancel seconds" },
  { label: "List preview", pane: "general", targets: ["list-preview"], words: "lines message list rows" },
  {
    label: "Text size",
    pane: "general",
    targets: ["text-size"],
    words: "font larger smaller zoom",
    when: (facts) => facts.desktop,
  },
  {
    label: "Reading font",
    pane: "general",
    targets: ["reading-font"],
    words: "default system serif prose",
    when: (facts) => facts.desktop,
  },
  {
    label: "Use a fixed-width font for plain-text messages",
    pane: "general",
    targets: ["plain-text-fixed-width"],
    words: "monospace",
    when: (facts) => facts.desktop,
  },
  { label: "Flag names", pane: "general", targets: ["flag-names"], words: "colors colours red orange" },
  { label: "Blocked mail", pane: "general", targets: ["block-action"], words: "block trash" },
  { label: "Blocked senders", pane: "general", targets: ["blocked-senders"], words: "unblock block list" },
  {
    label: "Keep Frostmail in the tray",
    pane: "general",
    targets: ["tray"],
    words: "close tray background quit window",
    when: (facts) => facts.tray,
  },
  { label: "Accounts", pane: "accounts", targets: ["accounts"], words: "add remove mail account" },
  { label: "Email address", pane: "accounts", targets: ["account-email"] },
  { label: "Full name", pane: "accounts", targets: ["account-name"] },
  {
    label: "Account type",
    pane: "accounts",
    targets: ["account-kind"],
    words: "imap gmail microsoft icloud outlook",
  },
  {
    label: "Password and sign-in",
    pane: "accounts",
    // An account signs in with a password or with its provider: the form has one row or the other.
    targets: ["account-password", "account-sign-in"],
    words: "password oauth login authentication",
  },
  {
    label: "Incoming and outgoing servers",
    pane: "accounts",
    targets: ["account-servers"],
    words: "imap smtp host port security tls starttls user name",
  },
  {
    label: "Keep mail from",
    pane: "accounts",
    targets: ["account-sync-days"],
    words: "sync window days history",
    when: hasAccount,
  },
  {
    label: "Read only, and notify about new mail",
    pane: "accounts",
    targets: ["account-options"],
    words: "read-only never change notifications",
  },
  {
    label: "Erase Trash and Junk automatically",
    pane: "accounts",
    targets: ["account-erase"],
    words: "erase delete old trash junk spam deleted messages",
    when: hasAccount,
  },
  {
    label: "Contacts, calendars and tasks",
    pane: "accounts",
    targets: ["account-services"],
    words: "carddav caldav services people events",
  },
  {
    label: "Signatures",
    pane: "signatures",
    targets: ["signature"],
    words: "signature identity sender",
    when: hasAccount,
  },
  {
    label: "Addresses and identities",
    pane: "signatures",
    targets: ["identity-add"],
    words: "alias from name",
    when: hasAccount,
  },
  { label: "Reply-To", pane: "signatures", targets: ["identity-reply-to"], words: "reply address", when: hasAccount },
  { label: "Snippets", pane: "snippets", targets: ["snippets"], words: "saved text templates insert" },
  { label: "Rules", pane: "rules", targets: ["rules"], words: "filters conditions actions move flag" },
  {
    label: "Google sign-in client",
    pane: "signin",
    targets: ["oauth-google"],
    words: "oauth client id secret gmail",
  },
  {
    label: "Microsoft sign-in client",
    pane: "signin",
    targets: ["oauth-microsoft"],
    words: "oauth client id secret outlook hotmail entra",
  },
];

const words = (text: string) =>
  text
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter((w) => w !== "");

/**
 * searchSettings finds the settings every word of query begins a word of, in
 * the label, the pane's name or the entry's other words, among the panes the
 * window has and the settings it shows now. An empty query finds none.
 */
export function searchSettings(query: string, panes: readonly SettingsPane[], facts: SettingsFacts): SettingEntry[] {
  const asked = words(query);
  if (asked.length === 0) return [];
  return SETTINGS.filter((entry) => {
    if (!panes.includes(entry.pane)) return false;
    if (entry.when && !entry.when(facts)) return false;
    const have = words(`${entry.label} ${PANE_LABEL[entry.pane]} ${entry.words ?? ""}`);
    return asked.every((a) => have.some((h) => h.startsWith(a)));
  });
}

const CONTROLS = "input, select, textarea, button";

/**
 * locateSetting finds a setting's row inside root: the first element that
 * carries one of targets as its data-setting, in targets' order. It answers
 * the element to show and the control to put the keyboard in: the one a
 * label is for, the element when it is a control, or the first control in
 * it; a control that is disabled takes no keyboard, so its row is shown
 * alone. It answers null while the pane shows none of them.
 */
export function locateSetting(
  root: ParentNode,
  targets: readonly string[],
): { show: Element; focus: HTMLElement | null } | null {
  for (const target of targets) {
    const el = root.querySelector(`[data-setting="${target}"]`);
    if (!el) continue;
    const labelled = el instanceof HTMLLabelElement && el.htmlFor !== "" ? document.getElementById(el.htmlFor) : null;
    const control = labelled ?? (el.matches(CONTROLS) ? (el as HTMLElement) : el.querySelector<HTMLElement>(CONTROLS));
    const disabled = control !== null && "disabled" in control && control.disabled === true;
    return { show: el, focus: disabled ? null : control };
  }
  return null;
}
