import { create } from "zustand";

import type {
  Client,
  FlagChanges,
  Mailbox,
  MessageCopyParams,
  MessageSetFlagsParams,
  MessageSummary,
} from "../rpc/gen/api";

/** UNDO_LIMIT is the number of actions the main window remembers. */
export const UNDO_LIMIT = 20;

/** UndoCall restores a message's earlier mailbox membership or flags. */
export type UndoCall =
  | { method: "move"; params: { ids: number[]; mailboxId: number; fromMailboxId: number } }
  | { method: "copy"; params: MessageCopyParams }
  | { method: "setFlags"; params: MessageSetFlagsParams };

/** useUndo keeps inverse actions in memory, oldest first. */
export const useUndo = create<{ entries: UndoCall[][] }>(() => ({ entries: [] }));

function mergeCalls(calls: UndoCall[]): UndoCall[] {
  const merged = new Map<string, UndoCall>();
  for (const call of calls) {
    const { ids, ...params } = call.params;
    const key = JSON.stringify({ method: call.method, ...params });
    const existing = merged.get(key);
    if (existing) existing.params.ids.push(...ids);
    else merged.set(key, call);
  }
  return [...merged.values()];
}

const fromTrashOrJunk = (from?: Mailbox) => from?.role === "trash" || from?.role === "junk";

function gmailAllMail(mailboxes: Mailbox[]) {
  const gmail = new Set(mailboxes.filter((box) => box.label).map((box) => box.accountId));
  return new Map(
    mailboxes.filter((box) => box.role === "all" && gmail.has(box.accountId)).map((box) => [box.accountId, box.id]),
  );
}

/** moveBack restores the memberships each surviving message left. */
export function moveBack(before: MessageSummary[], after: MessageSummary[], mailboxes: Mailbox[] = []): UndoCall[] {
  const current = new Map(after.map((row) => [row.id, row]));
  const byID = new Map(mailboxes.map((box) => [box.id, box]));
  const allMail = gmailAllMail(mailboxes);
  const moves: UndoCall[] = [];
  const copies: UndoCall[] = [];
  for (const row of before) {
    const next = current.get(row.id);
    if (!next) continue;
    const left = row.mailboxIds.filter((id) => !next.mailboxIds.includes(id));
    const entered = next.mailboxIds.filter((id) => !row.mailboxIds.includes(id));
    const all = allMail.get(row.accountId);
    const fromMailboxId = entered[0];
    const from = fromMailboxId === undefined ? undefined : byID.get(fromMailboxId);
    // Restoring from Trash/Spam directly to a Gmail label files the
    // message back in All Mail on the server. Never COPY to All Mail.
    const label = fromTrashOrJunk(from) ? left.find((id) => byID.get(id)?.label) : undefined;
    const mailboxId = label ?? left[0];
    if (mailboxId === undefined) {
      if (all !== undefined && row.mailboxIds.includes(all) && fromMailboxId !== undefined) {
        moves.push({ method: "move", params: { ids: [row.id], mailboxId: all, fromMailboxId } });
      }
      continue;
    }
    if (fromMailboxId !== undefined) {
      moves.push({ method: "move", params: { ids: [row.id], mailboxId, fromMailboxId } });
    }
    for (const id of left) {
      if ((fromMailboxId !== undefined && id === mailboxId) || id === all) continue;
      copies.push({ method: "copy", params: { ids: [row.id], mailboxId: id } });
    }
  }
  return mergeCalls([...moves, ...copies]);
}

/** flagsBack restores the earlier read marks and flag colors that changed. */
export function flagsBack(before: MessageSummary[], changes: FlagChanges): UndoCall[] {
  const calls: UndoCall[] = [];
  for (const row of before) {
    if (changes.seen !== undefined && changes.seen !== row.flags.seen) {
      calls.push({ method: "setFlags", params: { ids: [row.id], changes: { seen: row.flags.seen } } });
    }
    const flagColor = row.flags.flagged ? row.flags.flagColor : 0;
    if (changes.flagColor !== undefined && changes.flagColor !== flagColor) {
      calls.push({ method: "setFlags", params: { ids: [row.id], changes: { flagColor } } });
    }
  }
  return mergeCalls(calls);
}

// The app verifies mailbox placement for the grouped actions. Flag and Spam
// entries keep their existing behavior.
const originals = new WeakMap<UndoCall[], { rows: MessageSummary[]; implicitAllMail: Map<number, number> }>();

export class UndoMailError extends Error {
  constructor(readonly rows: MessageSummary[]) {
    super("Original mailbox placement could not be verified");
  }
}

export function remember(
  calls: UndoCall[],
  before?: MessageSummary[],
  mailboxes: Mailbox[] = [],
): UndoCall[] | undefined {
  if (calls.length === 0) return undefined;
  if (before) {
    const byID = new Map(mailboxes.map((box) => [box.id, box]));
    const allMail = gmailAllMail(mailboxes);
    const implicitAllMail = new Map<number, number>();
    for (const call of calls) {
      if (call.method !== "move" || !fromTrashOrJunk(byID.get(call.params.fromMailboxId))) continue;
      const to = byID.get(call.params.mailboxId);
      const all = to?.label ? allMail.get(to.accountId) : undefined;
      if (all !== undefined) for (const id of call.params.ids) implicitAllMail.set(id, all);
    }
    originals.set(calls, { rows: before, implicitAllMail });
  }
  useUndo.setState((state) => ({ entries: [...state.entries, calls].slice(-UNDO_LIMIT) }));
  return calls;
}

/** undoableMove remembers the inverse of a successful move or delete. */
export async function undoableMove(client: Client, ids: number[], act: () => Promise<void>): Promise<void> {
  if (ids.length === 0) return;
  const before = await client.message.summaries({ ids });
  await act();
  const after = await client.message.summaries({ ids });
  remember(moveBack(before, after));
}

/** undoableFlags changes flags and remembers the earlier values. */
export async function undoableFlags(client: Client, ids: number[], changes: FlagChanges): Promise<void> {
  if (ids.length === 0) return;
  const before = await client.message.summaries({ ids });
  await client.message.setFlags({ ids, changes });
  remember(flagsBack(before, changes));
}

/** undo removes and performs the newest inverse action, if there is one. */
export async function undo(client: Client, expected?: UndoCall[]): Promise<boolean> {
  const entry = useUndo.getState().entries.at(-1);
  if (!entry || (expected !== undefined && entry !== expected)) return false;
  useUndo.setState((state) => ({ entries: state.entries.slice(0, -1) }));
  const failures: unknown[] = [];
  for (const call of entry) {
    try {
      switch (call.method) {
        case "move":
          await client.message.move(call.params);
          break;
        case "copy":
          await client.message.copy(call.params);
          break;
        case "setFlags":
          await client.message.setFlags(call.params);
          break;
      }
    } catch (err) {
      failures.push(err);
    }
  }
  const before = originals.get(entry);
  if (before) {
    const missing: MessageSummary[] = [];
    for (let i = 0; i < before.rows.length; i += 200) {
      const batch = before.rows.slice(i, i + 200);
      try {
        const rows = await client.message.summaries({ ids: batch.map(({ id }) => id) });
        const byId = new Map(rows.map((row) => [row.id, row]));
        for (const row of batch) {
          const now = byId.get(row.id);
          const implicitAll = before.implicitAllMail.get(row.id);
          if (
            !now ||
            now.deleted ||
            now.mailboxIds.some((id) => !row.mailboxIds.includes(id)) ||
            row.mailboxIds.some((id) => id !== implicitAll && !now.mailboxIds.includes(id))
          ) {
            missing.push(row);
          }
        }
      } catch {
        missing.push(...batch);
      }
    }
    if (missing.length > 0) throw new UndoMailError(missing);
  }
  if (failures.length > 0) throw new AggregateError(failures, "Some inverse mail actions failed");
  return true;
}
