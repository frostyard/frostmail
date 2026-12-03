// What the settings window's search finds: each setting by the words on its
// row, the pane it is in, and the text of the label that marks it there, so
// that choosing a result shows the pane and goes to the row.
import type { SettingsPane } from "../../app/settingsPane";

export interface SettingEntry {
  /** What the result list says. */
  label: string;
  pane: SettingsPane;
  /** The start of the row's label in its pane, which the window scrolls to; none goes to the pane's top. */
  find?: string;
  /** Other words a user may type for it. */
  words?: string;
}

/** PANE_LABEL names each pane as its tab does. */
export const PANE_LABEL: Record<SettingsPane, string> = {
  general: "General",
  accounts: "Accounts",
  signatures: "Signatures",
  snippets: "Snippets",
  rules: "Rules",
  signin: "Sign-In",
  server: "Server",
};

/** SETTINGS lists the settings, in the panes' order. */
export const SETTINGS: readonly SettingEntry[] = [
  {
    label: "New message notifications",
    pane: "general",
    find: "New message notifications",
    words: "notify alerts vip contacts inbox",
  },
  { label: "Undo send delay", pane: "general", find: "Undo send delay", words: "unsend cancel seconds" },
  { label: "List preview", pane: "general", find: "List preview", words: "lines message list rows" },
  { label: "Text size", pane: "general", find: "Text size", words: "font larger smaller zoom" },
  { label: "Flag names", pane: "general", find: "Flag names", words: "colors colours red orange" },
  { label: "Blocked mail", pane: "general", find: "Blocked mail", words: "block trash" },
  { label: "Blocked senders", pane: "general", find: "Blocked senders", words: "unblock block list" },
  {
    label: "Keep Frostmail in the tray",
    pane: "general",
    find: "When the window closes",
    words: "close tray background quit",
  },
  { label: "Accounts", pane: "accounts", words: "add remove mail account" },
  { label: "Email address", pane: "accounts", find: "Email Address" },
  { label: "Full name", pane: "accounts", find: "Full Name" },
  { label: "Account type", pane: "accounts", find: "Account Type", words: "imap gmail microsoft icloud outlook" },
  { label: "Password and sign-in", pane: "accounts", find: "Sign In", words: "password oauth login authentication" },
  {
    label: "Incoming and outgoing servers",
    pane: "accounts",
    find: "Server",
    words: "imap smtp host port security tls starttls user name",
  },
  { label: "Keep mail from", pane: "accounts", find: "Keep mail from", words: "sync window days history" },
  { label: "Read only, and notify about new mail", pane: "accounts", words: "read-only never change notifications" },
  { label: "Erase Trash and Junk automatically", pane: "accounts", words: "erase delete old trash junk spam" },
  { label: "Contacts, calendars and tasks", pane: "accounts", words: "carddav caldav services people events" },
  { label: "Signatures", pane: "signatures", words: "signature identity sender" },
  { label: "Addresses and identities", pane: "signatures", find: "Add Address", words: "alias from name" },
  { label: "Reply-To", pane: "signatures", find: "Reply-To", words: "reply address" },
  { label: "Snippets", pane: "snippets", words: "saved text templates insert" },
  { label: "Rules", pane: "rules", words: "filters conditions actions move flag" },
  { label: "Google sign-in client", pane: "signin", find: "Google Client", words: "oauth client id secret gmail" },
  {
    label: "Microsoft sign-in client",
    pane: "signin",
    find: "Microsoft Client",
    words: "oauth client id secret outlook hotmail entra",
  },
  { label: "Server: this computer or lodge", pane: "server", find: "Server", words: "maild lodge connection address" },
];

const words = (text: string) =>
  text
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter((w) => w !== "");

/**
 * searchSettings finds the settings every word of query begins a word of, in
 * the label, the pane's name or the entry's other words, among the panes the
 * window has. An empty query finds none.
 */
export function searchSettings(query: string, panes: readonly SettingsPane[]): SettingEntry[] {
  const asked = words(query);
  if (asked.length === 0) return [];
  return SETTINGS.filter((entry) => {
    if (!panes.includes(entry.pane)) return false;
    const have = words(`${entry.label} ${PANE_LABEL[entry.pane]} ${entry.words ?? ""}`);
    return asked.every((a) => have.some((h) => h.startsWith(a)));
  });
}

/**
 * locateSetting finds the element that marks a setting's row inside root: the
 * first label, heading or legend whose text starts with find. It returns the
 * control the label is for when it has one, to focus, with the element to
 * show.
 */
export function locateSetting(root: ParentNode, find: string): { show: Element; focus: HTMLElement | null } | null {
  const want = find.toLowerCase();
  for (const el of root.querySelectorAll("label, h2, h3, legend, span, button")) {
    const text = (el.textContent ?? "").trim().toLowerCase();
    if (!text.startsWith(want) || text.length > want.length + 40) continue;
    const id = el instanceof HTMLLabelElement ? el.htmlFor : "";
    const control = id === "" ? null : document.getElementById(id);
    return { show: el, focus: control };
  }
  return null;
}
