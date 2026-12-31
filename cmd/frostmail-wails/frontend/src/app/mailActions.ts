// In-app Archive, Delete, Move and Copy (docs/specs/ui.md, Behavior).
import { create } from "zustand";
import { MESSAGE_BATCH as BATCH, messageSummaries as summaries } from "../data/messageSummaries";
import { listQuery, type Source, useMail, useUI } from "../data/stores";
import type { ViewModel } from "../data/view";
import {
  type AwaitingThread,
  type Client,
  ErrorCode,
  type Mailbox,
  type MessageSummary,
  type ViewQuery,
} from "../rpc/gen/api";
import { CodeNotConnected, RPCError } from "../rpc/session";
import { archiveOf, copyMessages, toggleSpam } from "./commands";
import { rememberMove, type UndoCall, UndoMailError, undo, undoableDismissal, useUndo } from "./undo";

export type MailAction = { kind: "archive" | "delete" } | { kind: "move"; to: number };

interface Target {
  id: number;
  row?: MessageSummary | undefined;
  single: boolean;
}

interface Selection {
  query: ViewQuery;
  targets: Target[];
}

/** Capture the actual list query, not the sidebar source behind a global search. */
export function listTargets(model: ViewModel | null, ids: number[]): Selection {
  const ui = useUI.getState();
  const pinned = ui.revealing;
  return {
    query: model?.query ?? listQuery(ui),
    targets: [...new Set(ids)].map((id) => ({
      id,
      row: pinned?.id === id ? pinned : model?.row(model.indexOf(id)),
      single: pinned?.id === id,
    })),
  };
}

/** A reader's message menu names exactly one message, even outside the list's folder. */
export function messageTarget(row: MessageSummary): Selection {
  return { query: listQuery(useUI.getState()), targets: [{ id: row.id, row, single: true }] };
}

// A drag may outlive the list view it came from. Only our own drag can
// expand conversations; the transfer's plain data is not a scope claim.
let drag: { data: string; selection: Selection } | undefined;
export function startMailDrag(data: string, selection: Selection) {
  drag = { data, selection };
}
export function takeMailDrag(data: string): Selection | undefined {
  const selection = drag?.data === data ? drag.selection : undefined;
  drag = undefined;
  return selection;
}
export function endMailDrag() {
  drag = undefined;
}

function memberships(row: MessageSummary, mailboxes: Mailbox[]) {
  return mailboxes.filter((mb) => mb.accountId === row.accountId && row.mailboxIds.includes(mb.id));
}

function fromMailbox(row: MessageSummary, query: ViewQuery, single: boolean, action: MailAction, mailboxes: Mailbox[]) {
  const held = memberships(row, mailboxes);
  if (query.mailboxId !== undefined || query.role !== undefined) {
    const matching = held.filter((mb) =>
      query.mailboxId !== undefined ? mb.id === query.mailboxId : mb.role === query.role,
    );
    if (matching.length === 1) return matching[0];
    if (!single || matching.length > 1) return undefined;
  }
  const inbox = held.filter((mb) => mb.role === "inbox");
  if (inbox.length > 0) return inbox.length === 1 ? inbox[0] : undefined;
  const folders = held.filter((mb) => mb.role !== "all" && mb.role !== "flagged" && !mb.important);
  const all = held.find((mb) => mb.role === "all");
  if (folders.length === 1) return folders[0];
  // Delete This Message targets an exact ID, not one of its Gmail labels.
  return folders.length === 0 || (single && action.kind === "delete") ? all : undefined;
}

function sentOnly(row: MessageSummary, mailboxes: Mailbox[]) {
  const held = memberships(row, mailboxes);
  return (
    held.some((mb) => mb.role === "sent" && mb.label) &&
    held.every((mb) => mb.role === "sent" || mb.role === "all" || mb.role === "flagged" || mb.important)
  );
}

interface Planned {
  row: MessageSummary;
  from: Mailbox;
  to: Mailbox | undefined;
  erase: boolean;
}

interface Problem {
  row: Pick<MessageSummary, "id" | "subject">;
  reason: string;
}

export const describeMessage = (row: Problem["row"]) => `${row.subject || "(no subject)"} · message ${row.id}`;
export const messageCount = (n: number) => `${n} message${n === 1 ? "" : "s"}`;

interface Notice {
  text: string;
  problems: Problem[];
  entry?: UndoCall[] | undefined;
}
interface Confirmation {
  count: number;
  finish: (confirmed: boolean) => void;
}
export const useMailAction = create<{ notice: Notice | null; confirm: Confirmation | null }>(() => ({
  notice: null,
  confirm: null,
}));

async function plan(client: Client, selection: Selection, action: MailAction, problems: Problem[]) {
  const { mailboxes, accounts } = useMail.getState();
  const { query, targets } = selection;
  const current = await summaries(
    client,
    targets.map(({ id }) => id),
  );
  const planned = new Map<number, Planned>();
  const threads = new Map<number, Promise<MessageSummary[]>>();
  const destination = action.kind === "move" ? mailboxes.find((mb) => mb.id === action.to) : undefined;
  const knownAccounts = new Set(
    targets.flatMap(({ id, row }) => {
      const account = row?.accountId ?? current.get(id)?.accountId;
      return account === undefined ? [] : [account];
    }),
  );
  for (const target of targets) {
    const { id, single, row: shown } = target;
    const row = current.get(id);
    const unavailable = (reason: string) => problems.push({ row: shown ?? row ?? { id, subject: "" }, reason });
    if (!row || row.deleted || !shown || row.accountId !== shown.accountId || row.threadId !== shown.threadId) {
      unavailable("The original message is no longer available in this view.");
      continue;
    }
    if (accounts.find((a) => a.id === row.accountId)?.readOnly) {
      unavailable("The account is read-only.");
      continue;
    }
    if (action.kind === "move" && (!destination || destination.accountId !== row.accountId || knownAccounts.size > 1)) {
      unavailable("Move needs one destination in the selected mail's account.");
      continue;
    }
    const from = fromMailbox(shown, query, single, action, mailboxes);
    if (!from || !row.mailboxIds.includes(from.id)) {
      unavailable("No longer in the original mailbox, or more than one source is possible.");
      continue;
    }
    if (
      !single &&
      query.threads &&
      sentOnly(row, mailboxes) &&
      (from.role !== "sent" || (query.mailboxId === undefined && query.role !== "sent"))
    ) {
      unavailable("Sent-only mail stays in Sent. Open Sent to act on this message.");
      continue;
    }
    const archive = action.kind === "archive" ? archiveOf(row.accountId, mailboxes) : undefined;
    const trash =
      action.kind === "delete"
        ? mailboxes.find((mb) => mb.accountId === row.accountId && mb.role === "trash")
        : undefined;
    const to = action.kind === "delete" ? trash : (archive ?? destination);
    if (!to && action.kind !== "delete") {
      unavailable("The destination mailbox is not available.");
      continue;
    }
    if (to?.id === from.id && action.kind !== "delete") continue;
    let members = [row];
    if (!single && query.threads && !row.flags.draft && row.threadId !== 0 && !(from.role === "sent" && from.label)) {
      let thread = threads.get(row.threadId);
      if (!thread) {
        thread = client.thread.messages({ id: row.threadId });
        threads.set(row.threadId, thread);
      }
      try {
        const rows = await thread;
        if (!rows.some((r) => r.id === row.id && r.mailboxIds.includes(from.id))) {
          unavailable("The selected message left its mailbox.");
          continue;
        }
        members = rows.filter(
          (r) =>
            r.accountId === row.accountId &&
            r.mailboxIds.includes(from.id) &&
            !r.flags.draft &&
            !sentOnly(r, mailboxes),
        );
      } catch {
        unavailable("Could not load the conversation.");
        continue;
      }
    }
    for (const member of members) {
      if (planned.has(member.id)) continue;
      // All Mail to a label the message already has does nothing.
      if (from.role === "all" && to?.label && member.mailboxIds.includes(to.id)) continue;
      planned.set(member.id, {
        row: member,
        from,
        to,
        erase: action.kind === "delete" && (!trash || from.id === trash.id),
      });
    }
  }
  return [...planned.values()];
}

function confirmErase(n: number) {
  return new Promise<boolean>((resolve) => {
    useMailAction.setState({
      confirm: {
        count: n,
        finish: (confirmed) => {
          useMailAction.setState({ confirm: null });
          resolve(confirmed);
        },
      },
    });
  });
}

const sameMembership = (a: MessageSummary, b: MessageSummary) =>
  a.mailboxIds.length === b.mailboxIds.length && a.mailboxIds.every((id) => b.mailboxIds.includes(id));

async function apply(client: Client, selection: Selection, action: MailAction) {
  const problems: Problem[] = [];
  const planned = await plan(client, selection, action, problems);
  const permanent = planned.filter(({ erase }) => erase).length;
  if (permanent > 0 && !(await confirmErase(permanent))) return;
  const groups = new Map<string, Planned[]>();
  for (const item of planned) {
    const key = `${item.from.id}:${item.to?.id ?? 0}`;
    const group = groups.get(key);
    if (group) group.push(item);
    else groups.set(key, [item]);
  }
  const originals: MessageSummary[] = [];
  const after: MessageSummary[] = [];
  let moved = 0;
  let erased = 0;
  for (const group of groups.values()) {
    for (let i = 0; i < group.length; i += BATCH) {
      let batch = group.slice(i, i + BATCH);
      // No new IDs can enter a confirmed batch. After the dialog, also
      // leave out messages whose placement changed while it was open.
      if (permanent > 0) {
        try {
          const current = await summaries(
            client,
            batch.map(({ row }) => row.id),
          );
          batch = batch.filter(({ row }) => {
            const now = current.get(row.id);
            if (now && !now.deleted && sameMembership(row, now)) return true;
            problems.push({ row, reason: "The message changed mailboxes before confirmation." });
            return false;
          });
        } catch {
          for (const { row } of batch) problems.push({ row, reason: "Could not verify the original mailbox." });
          continue;
        }
      }
      const first = batch[0];
      if (!first) continue;
      const ids = batch.map(({ row }) => row.id);
      let failed = false;
      try {
        if (action.kind === "delete") {
          await client.message.delete({ ids, fromMailboxId: first.from.id, expectedTrashId: first.to?.id ?? 0 });
        } else if (first.to) {
          await client.message.move({ ids, fromMailboxId: first.from.id, mailboxId: first.to.id });
        }
      } catch {
        failed = true;
      }
      // A successful RPC can skip individual messages. Count observed local
      // results rather than requests, even if a batch's reply was lost.
      let now: Map<number, MessageSummary>;
      try {
        now = await summaries(client, ids);
      } catch {
        for (const { row } of batch) problems.push({ row, reason: "Could not verify the result." });
        continue;
      }
      for (const { row, from, to, erase } of batch) {
        const next = now.get(row.id);
        if (erase && (next?.deleted || (!failed && !next))) erased++;
        else if (
          !erase &&
          next &&
          !next.deleted &&
          to &&
          next.mailboxIds.includes(to.id) &&
          (from.role === "all" && to.label ? !row.mailboxIds.includes(to.id) : !next.mailboxIds.includes(from.id))
        ) {
          moved++;
          originals.push(row);
          after.push(next);
        } else {
          problems.push({
            row,
            reason: next && !next.deleted ? "The action was not applied." : "The result could not be verified.",
          });
        }
      }
    }
  }
  const { mailboxes } = useMail.getState();
  const entry = rememberMove(originals, after, mailboxes);
  const text = [
    moved &&
      `${action.kind === "archive" ? "Archived" : "Moved"} ${messageCount(moved)}${action.kind === "delete" ? " to Trash" : ""}.`,
    erased && `Queued permanent deletion for ${messageCount(erased)}.`,
    !moved && !erased && "No messages changed.",
  ]
    .filter(Boolean)
    .join(" ");
  useMailAction.setState({ notice: { text, problems, entry } });
}

let lastAction = Promise.resolve();
const pendingDeletes = new WeakMap<Client, Map<string, Promise<void>>>();

/** Run one action at a time so a stale repeat cannot promote a move to an erase. */
export function runMailAction(client: Client, selection: Selection, action: MailAction): Promise<void> {
  if (selection.targets.length === 0 || useMailAction.getState().confirm) return Promise.resolve();
  // Coalesce a second press on the same rows before the first Delete
  // finishes, keeping its count and Undo available.
  const key =
    action.kind === "delete"
      ? JSON.stringify([
          selection.query,
          [...selection.targets].sort((a, b) => a.id - b.id).map(({ id, single }) => [id, single]),
        ])
      : undefined;
  const pending = pendingDeletes.get(client) ?? new Map<string, Promise<void>>();
  const existing = key === undefined ? undefined : pending.get(key);
  if (existing) return existing;
  lastAction = lastAction
    .then(() => apply(client, selection, action))
    .catch(() => {
      useMailAction.setState({
        notice: {
          text: "Could not complete the mail action.",
          problems: selection.targets.map(({ row, id }) => ({
            row: row ?? { id, subject: "" },
            reason: "Could not verify the result.",
          })),
        },
      });
    })
    .finally(() => {
      if (key !== undefined) pending.delete(key);
    });
  if (key !== undefined) {
    pending.set(key, lastAction);
    pendingDeletes.set(client, pending);
  }
  return lastAction;
}

/** copyRefusal tells maild's refusal of a copy from an answer the app did not get. */
function copyRefusal(err: unknown): boolean {
  // An internal error or a lost connection can follow a copy maild queued;
  // maild's own error code settles that nothing was copied.
  return err instanceof RPCError && err.code !== CodeNotConnected && err.code !== ErrorCode.internal;
}

/**
 * runCopy copies messages to a mailbox and reports a failed or unconfirmed
 * copy in the mail action toast, as a move does. A successful copy says
 * nothing; a lost reply says nothing only when message.summaries still
 * answers and every message already holds the destination.
 */
export async function runCopy(
  client: Client,
  ids: number[],
  to: Mailbox | undefined,
  rows: Pick<MessageSummary, "id" | "subject">[] = [],
): Promise<void> {
  if (!to || ids.length === 0) return;
  try {
    await copyMessages(client, ids, to);
  } catch (err) {
    console.warn("copy messages", err);
    const refused = copyRefusal(err);
    // As a move's result is verified: on Gmail the destination label is
    // stored at once, so a lost reply may still have filed the copy. If the
    // connection is closed, message.summaries fails and nothing is verified.
    let copied: number[] = [];
    if (!refused) {
      try {
        const now = await summaries(client, ids);
        copied = ids.filter((id) => now.get(id)?.mailboxIds.includes(to.id));
      } catch (readErr) {
        console.warn("verify copy", readErr);
      }
    }
    const unreached = ids.filter((id) => !copied.includes(id));
    if (unreached.length === 0) return;
    const problems = unreached.map((id) => ({
      row: rows.find((row) => row.id === id) ?? { id, subject: "" },
      reason: refused ? "The action was not applied." : "The result could not be verified.",
    }));
    const text =
      copied.length > 0
        ? `Copied ${messageCount(copied.length)}.`
        : refused
          ? `Could not copy ${messageCount(unreached.length)}.`
          : "The copy was not confirmed; check the destination.";
    useMailAction.setState({ notice: { text, problems } });
  }
}

/** Report spam failures in the same place as Archive and Delete failures. */
export async function runSpamAction(
  client: Client,
  model: ViewModel | null,
  ids: number[],
  source: Source,
  mailboxes: Mailbox[],
  offeredNotSpam?: boolean,
) {
  try {
    await toggleSpam(client, model, ids, source, mailboxes, offeredNotSpam);
  } catch (err) {
    console.warn("spam move", err);
    useMailAction.setState({ notice: { text: "Could not complete the spam action for the selection.", problems: [] } });
  }
}

/** The dismissals from Follow Up that maild has not answered yet, and the
 *  last one it accepted. */
export const usePendingDismissals = create<{ pending: AwaitingThread[]; accepted: AwaitingThread | null }>(() => ({
  pending: [],
  accepted: null,
}));

/** Take a conversation's newest message out of Follow Up, in turn with the
 *  other mail actions. */
export function dismissFollowUp(client: Client, thread: AwaitingThread): Promise<void> {
  const row = thread.message;
  usePendingDismissals.setState(({ pending }) => ({ pending: [...pending, thread] }));
  lastAction = lastAction.then(async () => {
    let accepted = false;
    try {
      const entry = await undoableDismissal(client, row.id);
      accepted = true;
      const text = entry ? "Dismissed from Follow Up." : "Already dismissed from Follow Up.";
      useMailAction.setState({ notice: { text, problems: [], entry } });
    } catch (err) {
      console.warn("dismiss follow up", err);
      useMailAction.setState({
        notice: {
          text: "Could not dismiss from Follow Up.",
          problems: [{ row, reason: "The result could not be verified." }],
        },
      });
    }
    usePendingDismissals.setState((now) => ({
      pending: now.pending.filter((other) => other !== thread),
      accepted: accepted ? thread : now.accepted,
    }));
  });
  return lastAction;
}

export function undoMailAction(client: Client, entry?: UndoCall[]): Promise<void> {
  lastAction = lastAction.then(() => applyUndo(client, entry));
  return lastAction;
}

async function applyUndo(client: Client, entry?: UndoCall[]) {
  const notice = useMailAction.getState().notice;
  if (entry && notice?.entry !== entry) return;
  const newest = useUndo.getState().entries.at(-1);
  try {
    if (
      (await undo(client, entry)) &&
      useMailAction.getState().notice === notice &&
      notice?.entry &&
      notice.entry === newest
    ) {
      useMailAction.setState({
        notice: notice.problems.length ? { text: "Undid the mailbox changes.", problems: notice.problems } : null,
      });
    }
  } catch (err) {
    useMailAction.setState({
      notice: {
        text:
          err instanceof UndoMailError
            ? `Undo could not restore ${messageCount(err.rows.length)}.`
            : "Undo could not complete.",
        problems:
          err instanceof UndoMailError
            ? err.rows.map((row) => ({ row, reason: "Original mailbox placement could not be verified." }))
            : [],
      },
    });
  }
}
