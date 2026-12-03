// What this window is, from its URL: the shell opens every window on the
// app's one page and says in the query, as one JSON value, which draft,
// event or pane the window shows and which maild owns it (windows.go's
// role). The rest of the app reads the globals this sets, as it did when a
// shell's script set them, so the role is applied before anything renders.

interface Role {
  compose?: number;
  fresh?: boolean;
  event?: unknown;
  settings?: boolean;
  pane?: string;
  reminders?: boolean;
  activity?: boolean;
  maild?: string;
}

/** parseRole reads a window's role from its query; an unreadable one is no role. */
export function parseRole(search: string): Role {
  const raw = new URLSearchParams(search).get("role");
  if (raw === null) return {};
  try {
    const value: unknown = JSON.parse(raw);
    return typeof value === "object" && value !== null && !Array.isArray(value) ? (value as Role) : {};
  } catch {
    return {};
  }
}

/** applyRole sets the window's globals from its role. */
export function applyRole(search: string = window.location.search): void {
  const role = parseRole(search);
  const w = window as unknown as Record<string, unknown>;
  if (typeof role.compose === "number" && Number.isSafeInteger(role.compose)) {
    w.__frostmailCompose = role.compose;
    w.__frostmailComposeFresh = role.fresh === true;
  }
  if (typeof role.event === "object" && role.event !== null) w.__frostmailEvent = role.event;
  if (role.settings === true) {
    w.__frostmailSettings = true;
    if (typeof role.pane === "string") w.__frostmailSettingsPane = role.pane;
  }
  if (role.reminders === true) w.__frostmailReminders = true;
  if (role.activity === true) w.__frostmailActivity = true;
  if (typeof role.maild === "string") w.__frostmailMaild = role.maild;
}
