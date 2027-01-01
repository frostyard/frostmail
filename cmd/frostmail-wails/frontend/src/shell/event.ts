// Events between the app's windows and from the shell: Wails carries them
// through the Go program, which hands each to every window that listens.
import { Events } from "@wailsio/runtime";

export interface ShellEvent<T> {
  payload: T;
}

/** listen calls handler with each event of the name; it resolves to the cleanup. */
export function listen<T>(name: string, handler: (event: ShellEvent<T>) => void): Promise<() => void> {
  const off = Events.On(name, (event) => handler({ payload: event.data as T }));
  return Promise.resolve(off);
}

/**
 * emitTo sends an event to the windows that listen for its name. The first
 * argument names the window it is meant for, as a note to the reader: only
 * that window listens for the name.
 */
export async function emitTo(_window: string, name: string, payload: unknown): Promise<void> {
  await Events.Emit(name, payload);
}

/** QUITTING asks each compose window to settle its draft before the app quits. */
export const QUITTING = "frostmail:quitting";

/** FILES_DROPPED is the shell's event of files dropped on the window, with their paths. */
export const FILES_DROPPED = "frostmail:files-dropped";

/** COMPOSE_CLOSE asks the draft's editor to handle a native close request. */
export const COMPOSE_CLOSE = "frostmail:compose-close";

/** MAIN_QUITTING asks the main page to protect its contact draft before the app quits. */
export const MAIN_QUITTING = "frostmail:main-quitting";

/** MAIN_CLOSE asks the main window's page to handle a native close request. */
export const MAIN_CLOSE = "frostmail:main-close";

/** A number acknowledges a close request; other states change the calling editor's handling. */
export async function composeCloseState(state: "watch" | "unwatch" | "finish" | number): Promise<void> {
  await Events.Emit("frostmail:compose-close-state", state);
}

/** mainCloseState answers the main window's native close watcher. */
export async function mainCloseState(state: "watch" | "unwatch" | "keep" | "finish" | number): Promise<void> {
  await Events.Emit("frostmail:main-close-state", state);
}

/** EVENT_CLOSE and EVENT_QUITTING ask only the event editor they are sent to. */
export const EVENT_CLOSE = "frostmail:event-close";
export const EVENT_QUITTING = "frostmail:event-quitting";

export async function eventCloseState(state: "watch" | "unwatch" | "keep" | "finish" | number): Promise<void> {
  await Events.Emit("frostmail:event-close-state", state);
}
