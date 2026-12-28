import { create } from "zustand";

import type {
  Client,
  FlagChanges,
  Mailbox,
  MessageCopyParams,
  MessageDismissFollowUpParams,
  MessageSetFlagsParams,
  MessageSummary,
} from "../rpc/gen/api";

/** UNDO_LIMIT is the number of actions the main window remembers. */
export const UNDO_LIMIT = 20;

/** UndoCall restores a message's earlier mailbox membership or flags, or its place in Follow Up. */
export type UndoCall =
  | { method: "move"; params: { ids: number[]; mailboxId: number; fromMailboxId: number } }
  | { method: "copy"; params: MessageCopyParams }
  | { method: "setFlags"; params: MessageSetFlagsParams }
  | { method: "dismissFollowUp"; params: MessageDismissFollowUpParams };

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

interface PlacementDelta {
  row: MessageSummary;
  returnTo: number[];
  leave: number[];
}

function reversed(delta: PlacementDelta, now: MessageSummary | undefined): boolean {
  return (
    !!now &&
    !now.deleted &&
    delta.returnTo.every((id) => now.mailboxIds.includes(id)) &&
    delta.leave.every((id) => !now.mailboxIds.includes(id))
  );
}

function planMoveBack(before: MessageSummary[], after: MessageSummary[], mailboxes: Mailbox[]) {
  const current = new Map(after.map((row) => [row.id, row]));
  const byID = new Map(mailboxes.map((box) => [box.id, box]));
  const gmail = new Set(mailboxes.filter((box) => box.label).map((box) => box.accountId));
  const allMail = new Map(mailboxes.filter((box) => box.role === "all").map((box) => [box.accountId, box.id]));
  const moves: UndoCall[] = [];
  const writes: UndoCall[] = [];
  const placements: PlacementDelta[] = [];
  for (const row of before) {
    const next = current.get(row.id);
    if (!next || next.deleted) continue;
    const left = row.mailboxIds.filter((id) => !next.mailboxIds.includes(id));
    const entered = next.mailboxIds.filter((id) => !row.mailboxIds.includes(id));
    if (left.length === 0 && entered.length === 0) continue;
    const isGmail = gmail.has(row.accountId);
    const all = isGmail ? allMail.get(row.accountId) : undefined;
    const fromMailboxId = entered[0];
    const fromRole = fromMailboxId === undefined ? undefined : byID.get(fromMailboxId)?.role;
    const restoreFromGmail = isGmail && (fromRole === "trash" || fromRole === "junk");
    let returnTo = left;
    if (restoreFromGmail && fromMailboxId !== undefined) {
      const inbox = left.find((id) => byID.get(id)?.role === "inbox");
      const mailboxId = inbox ?? (all !== undefined && left.includes(all) ? all : left[0]);
      if (mailboxId === undefined) continue;
      moves.push({ method: "move", params: { ids: [row.id], mailboxId, fromMailboxId } });
      // Only the move back is ours; Gmail supplies its other labels on sync.
      returnTo = [mailboxId];
    } else {
      const mailboxId = left[0] ?? (all !== undefined && row.mailboxIds.includes(all) ? all : undefined);
      if (mailboxId !== undefined && fromMailboxId !== undefined) {
        moves.push({ method: "move", params: { ids: [row.id], mailboxId, fromMailboxId } });
      }
      for (const id of left) {
        if (fromMailboxId !== undefined && id === mailboxId) continue;
        const box = byID.get(id);
        if (isGmail && !box?.label) continue; // Gmail COPY only files in labels.
        if (isGmail && box?.role === "flagged") {
          writes.push({ method: "setFlags", params: { ids: [row.id], changes: { flagged: true } } });
        } else {
          writes.push({ method: "copy", params: { ids: [row.id], mailboxId: id } });
        }
      }
    }
    placements.push({ row, returnTo, leave: entered });
  }
  return { calls: mergeCalls([...moves, ...writes]), placements };
}

/** moveBack restores the memberships each surviving message left. */
export function moveBack(before: MessageSummary[], after: MessageSummary[], mailboxes: Mailbox[] = []): UndoCall[] {
  return planMoveBack(before, after, mailboxes).calls;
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

// Mailbox entries verify the expected local placement. Flag-only Undo
// entries have no mailbox expectation and keep their RPC error behavior.
const placementsByEntry = new WeakMap<UndoCall[], PlacementDelta[]>();

export class UndoMailError extends Error {
  constructor(readonly rows: MessageSummary[]) {
    super("Original mailbox placement could not be verified");
  }
}

function remember(calls: UndoCall[], placements?: PlacementDelta[]): UndoCall[] | undefined {
  if (calls.length === 0) return undefined;
  if (placements) placementsByEntry.set(calls, placements);
  useUndo.setState((state) => ({ entries: [...state.entries, calls].slice(-UNDO_LIMIT) }));
  return calls;
}

export function rememberMove(before: MessageSummary[], after: MessageSummary[], mailboxes: Mailbox[]) {
  const { calls, placements } = planMoveBack(before, after, mailboxes);
  return remember(calls, placements);
}

/** undoableMove remembers the inverse of a successful move, including Spam. */
export async function undoableMove(client: Client, ids: number[], act: () => Promise<void>, mailboxes: Mailbox[] = []) {
  if (ids.length === 0) return;
  const before = await client.message.summaries({ ids });
  await act();
  const after = await client.message.summaries({ ids });
  rememberMove(before, after, mailboxes);
}

/** undoableFlags changes flags and remembers the earlier values. */
export async function undoableFlags(client: Client, ids: number[], changes: FlagChanges): Promise<void> {
  if (ids.length === 0) return;
  const before = await client.message.summaries({ ids });
  await client.message.setFlags({ ids, changes });
  remember(flagsBack(before, changes));
}

/** undoableDismissal takes a message out of Follow Up and remembers how to
 *  bring it back, unless it was dismissed already: that one is not ours to undo. */
export async function undoableDismissal(client: Client, id: number): Promise<UndoCall[] | undefined> {
  const changed = await client.message.dismissFollowUp({ ids: [id], dismissed: true });
  if (!changed.includes(id)) return undefined;
  return remember([{ method: "dismissFollowUp", params: { ids: [id], dismissed: false } }]);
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
        case "dismissFollowUp":
          await client.message.dismissFollowUp(call.params);
          break;
      }
    } catch (err) {
      failures.push(err);
    }
  }
  const placements = placementsByEntry.get(entry);
  if (placements) {
    const missing: MessageSummary[] = [];
    for (let i = 0; i < placements.length; i += 200) {
      const batch = placements.slice(i, i + 200);
      try {
        const rows = await client.message.summaries({ ids: batch.map(({ row }) => row.id) });
        const byId = new Map(rows.map((row) => [row.id, row]));
        for (const delta of batch) {
          if (!reversed(delta, byId.get(delta.row.id))) missing.push(delta.row);
        }
      } catch {
        missing.push(...batch.map(({ row }) => row));
      }
    }
    if (missing.length > 0) throw new UndoMailError(missing);
    // The reply may have been lost after commit. The observed local
    // placement, not the reply, tells us which mailbox inverses landed.
    return true;
  }
  if (failures.length > 0) throw new AggregateError(failures, "Some inverse mail actions failed");
  return true;
}
