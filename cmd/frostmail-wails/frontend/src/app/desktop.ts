// What the main window does for the desktop around it
// (cmd/frostmail-wails): it gives the launcher icon and the tray the All
// Inboxes unread count, and runs the commands the tray's menu asks for.
import type { RefObject } from "react";
import { useMail } from "../data/stores";
import type { Command } from "../lib/keymap";
import type { Mailbox } from "../rpc/gen/api";
import { invoke, isDesktop } from "../shell/core";
import { listen, MAIN_CLOSE, MAIN_QUITTING, mainCloseState } from "../shell/event";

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

/** MainWindowCloseHandle is the part of People that can protect its draft. */
export interface MainWindowCloseHandle {
  requestClose: () => Promise<boolean>;
}

/** watchMainWindowClose lets the main page answer native Close and Quit. */
export function watchMainWindowClose(handle: RefObject<MainWindowCloseHandle | null>): () => void {
  if (!isDesktop()) return () => {};
  let stopped = false;
  let quitID: number | null = null;
  let offClose: (() => void) | null = null;
  let offQuit: (() => void) | null = null;
  const warn = (err: unknown) => console.warn("main window close", err);
  const requestClose = () => Promise.resolve().then(() => handle.current?.requestClose() ?? true);
  void listen<{ id: number }>(MAIN_CLOSE, ({ payload }) => {
    if (stopped) return;
    // Acknowledge first: a responsive editor's dialog is not timed out.
    void mainCloseState(payload.id).catch(warn);
    void requestClose()
      .then((ok) => mainCloseState(ok ? "finish" : "keep"))
      .catch(warn);
  }).then((off) => {
    if (stopped) off();
    else offClose = off;
  });
  void listen<number>(MAIN_QUITTING, ({ payload: id }) => {
    if (stopped) return;
    // Acknowledge before asking: an open question has no Quit deadline.
    void invoke("main_quit_state", { id, state: "ack" }).catch(warn);
    if (quitID === id) return;
    quitID = id;
    void requestClose()
      .then((ok) => invoke("main_quit_state", { id, state: ok ? "finish" : "keep" }))
      .catch(warn);
  }).then((off) => {
    if (stopped) off();
    else offQuit = off;
  });
  void mainCloseState("watch").catch(warn);
  return () => {
    stopped = true;
    offClose?.();
    offQuit?.();
    void mainCloseState("unwatch").catch(warn);
  };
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
