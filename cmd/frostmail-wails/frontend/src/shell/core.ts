// The desktop shell as the app calls it: the Go program of
// cmd/frostmail-wails, which Wails v3 binds to the page (shell.go's Shell).
// Every call the page makes of the shell passes here, by the name the Go
// method has, so the two cannot drift without a test seeing it
// (shell_test.go lists the same names).
import { Call } from "@wailsio/runtime";

/**
 * isDesktop reports whether the page runs in the desktop app's window. Wails
 * serves the app at wails://localhost/ on Linux and macOS and at
 * http://wails.localhost/ on Windows; a browser, lodge's frame and the tests
 * are none of them.
 */
export function isDesktop(): boolean {
  if (typeof window === "undefined") return false;
  const { protocol, hostname } = window.location;
  return protocol === "wails:" || hostname === "wails.localhost";
}

/** The shell's methods, by the command the app names, with their arguments in order. */
const COMMANDS = {
  open_link: (a: Args) => ["OpenLink", a.url],
  open_part: (a: Args) => ["OpenPart", a.path, a.contentPath ?? null, a.filename ?? null],
  save_content: (a: Args) => ["SaveContent", a.contentPath, a.path],
  save_part: (a: Args) => ["SavePart", a.path, a.contentPath ?? null, a.filename],
  part_thumbnail: (a: Args) => ["PartThumbnail", a.path, a.contentPath ?? null],
  in_flatpak: () => ["InFlatpak"],
  notify_mail: (a: Args) => ["NotifyMail", a.accountId, a.notes],
  open_compose: (a: Args) => ["OpenCompose", a.draftId, a.fresh, a.maild ?? null, a.movedFrom ?? null],
  compose_draft: () => ["ComposeDraft"],
  move_compose: (a: Args) => ["MoveCompose", a.oldId, a.draftId],
  open_event: (a: Args) => ["OpenEvent", a.label, a.target, a.title, a.maild ?? null],
  open_settings: (a: Args) => ["OpenSettings", a.pane ?? null],
  open_reminders: () => ["OpenReminders"],
  open_activity: () => ["OpenActivity"],
  activity_lines: (a: Args) => ["ActivityLines", a.entries, a.accounts, a.mailboxes],
  startup_message: () => ["StartupMessage"],
  app_config_get: () => ["AppConfigGet"],
  app_config_set: (a: Args) => ["AppConfigSet", a.config],
  server_facts: () => ["ServerFacts"],
  host_mail_found: () => ["HostMailFound"],
  connection: () => ["Connection"],
  window_title: (a: Args) => ["SetWindowTitle", a.title],
  window_menu: () => ["ShowWindowMenu"],
  window_ready: () => ["WindowReady"],
  print: () => ["Print"],
  chrome: () => ["Chrome"],
  context_menu: (a: Args) => ["ContextMenu", a.items, a.x, a.y],
  badge: (a: Args) => ["SetBadge", a.count],
  tray_choice: () => ["TrayChoice"],
  set_tray_choice: (a: Args) => ["SetTrayChoice", a.on],
  quit_saved: (a: Args) => ["QuitSaved", a.ok],
} as const satisfies Record<string, (a: Args) => readonly [string, ...unknown[]]>;

type Args = Record<string, unknown>;

/** Command is a name the shell answers. */
export type Command = keyof typeof COMMANDS;

/** invoke calls the shell's command with its named arguments. */
export async function invoke<T = void>(command: Command, args: Args = {}): Promise<T> {
  const [method, ...params] = COMMANDS[command](args);
  return (await Call.ByName(`main.Shell.${method}`, ...params)) as T;
}
