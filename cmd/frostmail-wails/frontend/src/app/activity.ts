// The activity window (ADR-0055): what maild does in the background, as the
// desktop app shows it in a window of its own, the way Mail.app does. In the
// app it is the shell's window named activity, which learns its role from
// its URL (shell/role.ts).
import type { ActivityEntry, ActivityLevel } from "../rpc/gen/api";
import { invoke, isDesktop } from "../shell/core";

declare global {
  interface Window {
    /** Set by the shell in the activity window. */
    __frostmailActivity?: boolean;
  }
}

/** isActivityWindow reports whether this window shows maild's activity. */
export function isActivityWindow(): boolean {
  return window.__frostmailActivity === true;
}

/** activityAvailable reports whether the activity window exists here: in the desktop app. */
export function activityAvailable(): boolean {
  return isDesktop();
}

/** openActivity shows the activity window, raising it when it is open. */
export async function openActivity(): Promise<void> {
  if (isDesktop()) await invoke("open_activity");
}

/** KEEP is how many entries the window holds: the most maild gives of its recent ones. */
export const KEEP = 500;

/** A line of the console: an entry, with the text the shell's formatter wrote for it. */
export interface ActivityRow {
  seq: number;
  at: string;
  level: ActivityLevel;
  source: string;
  text: string;
}

/** LevelFilter is which entries the window shows. */
export type LevelFilter = "all" | "info" | "warn" | "error";

/** LEVELS names the filters, in the window's order. */
export const LEVELS: readonly { id: LevelFilter; label: string }[] = [
  { id: "all", label: "All" },
  { id: "info", label: "Information" },
  { id: "warn", label: "Warnings" },
  { id: "error", label: "Errors" },
];

/** shown is the rows of a filter, newest first. */
export function shown(rows: readonly ActivityRow[], filter: LevelFilter): ActivityRow[] {
  const kept = filter === "all" ? [...rows] : rows.filter((row) => row.level === filter);
  return kept.sort((a, b) => b.seq - a.seq);
}

/**
 * merge adds rows to the ones held, each seq once, and keeps the newest KEEP.
 * maild's seq starts again at 1 when maild does: rows from an earlier run
 * (a seq above every new one's) are dropped, since their numbers would hide
 * the new run's.
 */
export function merge(held: readonly ActivityRow[], added: readonly ActivityRow[], restarted = false): ActivityRow[] {
  const bySeq = new Map<number, ActivityRow>();
  if (!restarted) for (const row of held) bySeq.set(row.seq, row);
  for (const row of added) bySeq.set(row.seq, row);
  return [...bySeq.values()].sort((a, b) => a.seq - b.seq).slice(-KEEP);
}

/** Names of the accounts and mailboxes the entries mention, by id and server path. */
export interface ActivityNames {
  accounts: Record<number, string>;
  mailboxes: Record<number, string>;
  mailboxPaths: Record<string, string>;
}

/**
 * toRows asks the shell to write the entries' lines. An entry holds no text
 * (ADR-0055): the one formatter every client uses writes it
 * (internal/activity/entry), so the page writes no line itself.
 */
export async function toRows(entries: readonly ActivityEntry[], names: ActivityNames): Promise<ActivityRow[]> {
  if (entries.length === 0) return [];
  const lines = await invoke<{ seq: number; source: string; text: string }[]>("activity_lines", {
    entries,
    accounts: names.accounts,
    mailboxes: names.mailboxes,
    mailboxPaths: names.mailboxPaths,
  });
  const bySeq = new Map(lines.map((line) => [line.seq, line]));
  return entries.flatMap((entry) => {
    const line = bySeq.get(entry.seq);
    return line ? [{ seq: entry.seq, at: entry.at, level: entry.level, source: line.source, text: line.text }] : [];
  });
}
