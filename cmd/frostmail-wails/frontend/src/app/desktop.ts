// What the main window does for the desktop around it
// (cmd/frostmail-wails): it gives the launcher icon and the tray the All
// Inboxes unread count, and runs the commands the tray's menu asks for.
import { useMail } from "../data/stores";
import type { Command } from "../lib/keymap";
import type { Mailbox } from "../rpc/gen/api";
import { invoke, isDesktop } from "../shell/core";
import { listen } from "../shell/event";

/** inboxesUnread is All Inboxes' unread count: every account's inbox. */
export function inboxesUnread(mailboxes: readonly Mailbox[]): number {
  let n = 0;
  for (const m of mailboxes) if (m.role === "inbox") n += m.unread;
  return n;
}

/** watchBadge keeps the shell's unread count current; it returns the cleanup. */
export function watchBadge(): () => void {
  if (!isDesktop()) return () => {};
  let shown = -1;
  const show = (mailboxes: readonly Mailbox[]) => {
    const count = inboxesUnread(mailboxes);
    if (count === shown) return;
    shown = count;
    void invoke("badge", { count }).catch((err: unknown) => console.warn("badge", err));
  };
  show(useMail.getState().mailboxes);
  return useMail.subscribe((state) => show(state.mailboxes));
}

/** SHELL_COMMANDS are the commands the shell may ask the main window for. */
const SHELL_COMMANDS: readonly Command[] = ["compose", "getMail"];

/** watchShellCommands runs each command the shell asks for; it returns the cleanup. */
export function watchShellCommands(run: (command: Command) => void): () => void {
  if (!isDesktop()) return () => {};
  let stop: (() => void) | null = null;
  let stopped = false;
  void listen<unknown>("frostmail:command", (event) => {
    const command = SHELL_COMMANDS.find((c) => c === event.payload);
    if (command !== undefined) run(command);
  }).then((off) => {
    if (stopped) off();
    else stop = off;
  });
  return () => {
    stopped = true;
    stop?.();
  };
}
