// Commands on the selection and the window, shared by the keyboard, the
// toolbar and context menus (docs/specs/ui.md, Behavior).
import { type Source, useMail, useUI } from "../data/stores";
import { isUnread } from "../data/unread";
import type { ViewModel } from "../data/view";
import type { QuoteSelection } from "../features/reader/quoteSelection";
import type { Client, Mailbox, MessageSummary } from "../rpc/gen/api";
import { startDraft, startNewMessage } from "./compose";
import { undoableFlags, undoableMove } from "./undo";

/** DRAG_TYPE identifies messages dragged from the list to a mailbox. */
export const DRAG_TYPE = "application/x-frostmail-messages";

/**
 * selectedSummaries returns the summaries of the selected IDs: their loaded
 * rows, and for a message the list has not loaded, the one a reveal pinned,
 * so a command acts on it as on a row.
 */
export function selectedSummaries(model: ViewModel | null, ids: number[]) {
  const pinned = useUI.getState().revealing;
  return ids.flatMap((id) => {
    const i = model === null ? -1 : model.indexOf(id);
    const row = i >= 0 ? model?.row(i) : undefined;
    if (row) return [row];
    return pinned?.id === id ? [pinned] : [];
  });
}

/** inTrash reports whether a message, as summarized, is in a Trash mailbox. */
export function inTrash(row: MessageSummary): boolean {
  return useMail.getState().mailboxes.some((mb) => mb.role === "trash" && row.mailboxIds.includes(mb.id));
}

let lastDelete: Promise<void> = Promise.resolve();

/**
 * deleteMessages moves messages to Trash, or erases the ones the list showed
 * there. Deleting twice before the list catches up must not erase: deletes
 * run one at a time, and each leaves out what reached Trash unseen.
 */
export function deleteMessages(client: Client, model: ViewModel | null, ids: number[]): Promise<void> {
  const shown = new Set(selectedSummaries(model, ids).flatMap((row) => (inTrash(row) ? [row.id] : [])));
  const run = async () => {
    const now = await client.message.summaries({ ids });
    const unseen = new Set(now.flatMap((row) => (inTrash(row) && !shown.has(row.id) ? [row.id] : [])));
    const rest = ids.filter((id) => !unseen.has(id));
    await undoableMove(client, rest, () => client.message.delete({ ids: rest }));
  };
  const result = lastDelete.then(run);
  lastDelete = result.catch(() => undefined);
  return result;
}

/**
 * sourceHolds reports whether a source still lists a message: its mailbox for
 * a mailbox source, an inbox for All Inboxes, and anything else for a source
 * that is not one mailbox (docs/specs/ui.md, Follow Up).
 */
export function sourceHolds(source: Source, summary: MessageSummary, mailboxes: Mailbox[]): boolean {
  switch (source.kind) {
    case "mailbox":
      return summary.mailboxIds.includes(source.mailboxId);
    case "allInboxes":
      return summary.mailboxIds.some((id) => mailboxes.find((mb) => mb.id === id)?.role === "inbox");
    default:
      return true;
  }
}

/** toggleRead chooses the same action as the selection's unread dots. */
export async function toggleRead(client: Client, model: ViewModel | null, ids: number[]): Promise<void> {
  const rows = selectedSummaries(model, ids);
  const seen = rows.length === 0 || rows.some(isUnread);
  await markRead(client, ids, rows, seen, model?.query.threads === true);
}

/** markRead performs an explicit action, independent of later dot changes. */
export async function markRead(
  client: Client,
  ids: number[],
  rows: MessageSummary[],
  seen: boolean,
  conversations: boolean,
): Promise<void> {
  if (!seen || !conversations) {
    await undoableFlags(client, ids, { seen });
    return;
  }
  const mail = rows.filter((row) => !row.flags.draft && row.threadId !== 0);
  const threads = [...new Set(mail.map((row) => row.threadId))];
  const threaded = new Set(mail.map((row) => row.id));
  const unread = new Set(ids.filter((id) => !threaded.has(id)));
  // Bound the parallel lookups when the user selects many conversations.
  for (let i = 0; i < threads.length; i += 10) {
    const members = await Promise.all(threads.slice(i, i + 10).map((id) => client.thread.messages({ id })));
    for (const row of members.flat()) if (!row.flags.draft && !row.flags.seen) unread.add(row.id);
  }
  await undoableFlags(client, [...unread], { seen: true });
}

/** toggleFlag clears the flag when the first message is flagged, else flags red. */
export async function toggleFlag(client: Client, model: ViewModel | null, ids: number[]): Promise<void> {
  if (ids.length === 0) return;
  const first = selectedSummaries(model, ids)[0];
  await undoableFlags(client, ids, { flagColor: first?.flags.flagged ? 0 : 1 });
}

/** setFlagColor sets a flag color; 0 clears the flag. */
export async function setFlagColor(client: Client, ids: number[], color: number): Promise<void> {
  if (ids.length === 0) return;
  await undoableFlags(client, ids, { flagColor: color });
}

/** applyRules runs the enabled rules on the messages now. */
export async function applyRules(client: Client, ids: number[]): Promise<void> {
  if (ids.length === 0) return;
  await client.rule.apply({ ids });
}

/** remindMessages sets a reminder, or clears it when no time is supplied. */
export async function remindMessages(client: Client, ids: number[], at?: Date): Promise<void> {
  if (ids.length === 0) return;
  await client.message.remind(at ? { ids, at: at.toISOString() } : { ids });
}

/** archiveMailbox is where Archive moves the messages (see archiveOf). */
export function archiveMailbox(model: ViewModel | null, ids: number[], mailboxes: Mailbox[]): Mailbox | undefined {
  const first = selectedSummaries(model, ids)[0];
  return first ? archiveOf(first.accountId, mailboxes) : undefined;
}

/**
 * archiveOf is where Archive moves an account's messages: its archive mailbox,
 * or All Mail on an account whose mailboxes are Gmail labels.
 */
export function archiveOf(accountId: number, mailboxes: Mailbox[]): Mailbox | undefined {
  const own = mailboxes.filter((mb) => mb.accountId === accountId);
  const archive = own.find((mb) => mb.role === "archive");
  if (archive || !own.some((mb) => mb.label)) return archive;
  return own.find((mb) => mb.role === "all");
}

/** junkOf finds the account's junk mailbox. */
export function junkOf(accountId: number, mailboxes: Mailbox[]): Mailbox | undefined {
  return mailboxes.find((mb) => mb.accountId === accountId && mb.role === "junk");
}

/** SpamTarget describes whether the selection leaves junk and its destination. */
export interface SpamTarget {
  notSpam: boolean;
  to: Mailbox | undefined;
}

/** spamTarget chooses junk, or the inbox when every loaded row is in junk. */
export function spamTarget(model: ViewModel | null, ids: number[], mailboxes: Mailbox[]): SpamTarget {
  const rows = selectedSummaries(model, ids);
  const first = rows[0];
  if (!first) return { notSpam: false, to: undefined };
  const junk = junkOf(first.accountId, mailboxes);
  const notSpam = junk !== undefined && rows.every((row) => row.mailboxIds.includes(junk.id));
  const to = notSpam ? mailboxes.find((mb) => mb.accountId === first.accountId && mb.role === "inbox") : junk;
  return { notSpam, to };
}

/** toggleSpam moves the selection into junk or back into the inbox. */
export async function toggleSpam(
  client: Client,
  model: ViewModel | null,
  ids: number[],
  source: Source,
  mailboxes: Mailbox[],
): Promise<void> {
  await moveMessages(client, ids, spamTarget(model, ids, mailboxes).to, source, mailboxes);
}

/** moveTargets lists the message's account's mailboxes that do not hold it. */
export function moveTargets(message: MessageSummary | undefined, mailboxes: Mailbox[]): Mailbox[] {
  if (!message) return [];
  return mailboxes.filter((mb) => mb.accountId === message.accountId && !message.mailboxIds.includes(mb.id));
}

/** copyTargets limits Gmail destinations to labels other than Starred. */
export function copyTargets(message: MessageSummary | undefined, mailboxes: Mailbox[]): Mailbox[] {
  const targets = moveTargets(message, mailboxes);
  const labels = mailboxes.some((mb) => mb.accountId === message?.accountId && mb.label);
  return labels ? targets.filter((mb) => mb.label && mb.role !== "flagged") : targets;
}

/** copyMessages copies the selection to a mailbox. */
export async function copyMessages(client: Client, ids: number[], to: Mailbox | undefined): Promise<void> {
  if (!to || ids.length === 0) return;
  await client.message.copy({ ids, mailboxId: to.id });
}

/**
 * moveParams are message.move's params. When the list shows a mailbox of the
 * destination's account (or a unified one, such as All Sent), the messages
 * leave that one: on Gmail, moving out of a label removes only that label.
 */
export function moveParams(ids: number[], to: Mailbox, source: Source, mailboxes: Mailbox[]) {
  const from =
    source.kind === "mailbox"
      ? mailboxes.find((mb) => mb.id === source.mailboxId && mb.accountId === to.accountId)
      : source.kind === "role"
        ? mailboxes.find((mb) => mb.role === source.role && mb.accountId === to.accountId)
        : undefined;
  return from ? { ids, mailboxId: to.id, fromMailboxId: from.id } : { ids, mailboxId: to.id };
}

/** moveMessages moves messages to a mailbox (see moveParams). */
export async function moveMessages(
  client: Client,
  ids: number[],
  to: Mailbox | undefined,
  source: Source,
  mailboxes: Mailbox[],
): Promise<void> {
  if (!to || ids.length === 0) return;
  await undoableMove(client, ids, () => client.message.move(moveParams(ids, to, source, mailboxes)));
}

/** getMail asks maild to sync every account now. */
export async function getMail(client: Client, accountIds: number[]): Promise<void> {
  await Promise.all(accountIds.map((accountId) => client.sync.now({ accountId })));
}

/** step moves a single selection by delta rows, clamped to the list. */
export function step(model: ViewModel, selected: number[], delta: number): number | null {
  if (model.count === 0) return null;
  const current = selected.length > 0 ? model.indexOf(selected[selected.length - 1] ?? -1) : -1;
  const next = current < 0 ? (delta > 0 ? 0 : model.count - 1) : current + delta;
  return Math.max(0, Math.min(model.count - 1, next));
}

/** rangeIds lists the loaded IDs between two indices, inclusive. */
export function rangeIds(model: ViewModel, a: number, b: number): number[] {
  const out: number[] = [];
  for (let i = Math.min(a, b); i <= Math.max(a, b); i++) {
    const row = model.row(i);
    if (row) out.push(row.id);
  }
  return out;
}

/**
 * newMessageAccount is the account a new message is written from: the
 * selected mailbox's, as in Mail, when that account can send. All Inboxes,
 * a smart mailbox and the other sources that span accounts name none, and
 * maild takes the first account. A compose window offers only its draft's
 * account's identities, so this is how another account is chosen for a
 * new message, and why a read-only account is never chosen: maild refuses
 * to send its draft, and From could not leave it. From a read-only
 * account's mailbox the message is the first account's, or, when that one
 * is read-only too, the first account's that can send.
 */
export function newMessageAccount(): number | undefined {
  const { accounts, mailboxes } = useMail.getState();
  const { source } = useUI.getState();
  const selected =
    source.kind === "mailbox" ? mailboxes.find((mb) => mb.id === source.mailboxId)?.accountId : undefined;
  if (accounts.some((a) => a.id === selected && !a.readOnly)) return selected;
  // maild's own choice is the first account, read-only or not.
  return accounts[0]?.readOnly ? accounts.find((a) => !a.readOnly)?.id : undefined;
}

/** ComposeAction starts a draft from the main window. */
export type ComposeAction = "compose" | "reply" | "replyAll" | "forward" | "forwardAttachment";

/**
 * compose opens a new message, or a reply, reply all or forward of the last
 * selected message, in a compose window. Without a selection only compose
 * does anything. A reply with reader text answers the message that holds it.
 */
export async function compose(
  client: Client,
  action: ComposeAction,
  ids: number[],
  quote?: QuoteSelection | null,
): Promise<void> {
  if (action === "compose") {
    await startNewMessage(client, newMessageAccount());
    return;
  }
  const selected = action === "reply" || action === "replyAll" ? quote : null;
  const source = selected?.messageId ?? ids[ids.length - 1];
  if (source === undefined) return;
  const kind =
    action === "reply"
      ? "reply"
      : action === "replyAll"
        ? "replyall"
        : action === "forwardAttachment"
          ? "attached"
          : "forward";
  await startDraft(client, kind, source, selected?.text);
}
