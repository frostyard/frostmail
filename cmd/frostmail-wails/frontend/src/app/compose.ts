// Opening drafts in compose windows (docs/specs/compose-ui.md, Entry
// points). The Wails window labeled compose-<id> learns its draft from
// an initialization script.

import { create } from "zustand";
import { type Client, type DraftCreateParams, type DraftKind, ErrorCode } from "../rpc/gen/api";
import { RPCError } from "../rpc/transport";
import { maildKey } from "../rpc/transport/wails";
import { invoke, isDesktop } from "../shell/core";

declare global {
  interface Window {
    /** Set by the compose window's initialization script. */
    __frostmailCompose?: number;
    /** True when the draft was created for this window. */
    __frostmailComposeFresh?: boolean;
    /** The key of the maild that owns this window's draft, from the opener
     *  (rpc/transport.ts): the window compares every connection with it. */
    __frostmailMaild?: string;
  }
}

/** ComposeTarget is the draft a compose window shows. */
export interface ComposeTarget {
  draftId: number;
  /** The draft was created to open this window, so closing it untouched discards it. */
  fresh: boolean;
}

/** composeTarget returns the draft this window composes, or null in the main window. */
export function composeTarget(): ComposeTarget | null {
  if (typeof window.__frostmailCompose === "number") {
    return { draftId: window.__frostmailCompose, fresh: window.__frostmailComposeFresh === true };
  }
  const m = /^#\/compose\/(\d+)(\?fresh)?$/.exec(window.location.hash);
  return m?.[1] ? { draftId: Number(m[1]), fresh: m[2] !== undefined } : null;
}

/** openCompose shows a draft in its compose window, focusing it when it is already open. */
export async function openCompose(draftId: number, fresh = false): Promise<void> {
  if (isDesktop()) {
    // The window compares every connection with the maild that owns the
    // draft, so it closes rather than open the id on another one.
    await invoke("open_compose", { draftId, fresh, maild: maildKey() ?? null });
    return;
  }
  window.open(`${window.location.pathname}#/compose/${draftId}${fresh ? "?fresh" : ""}`, `compose-${draftId}`);
}

/** startDraft creates a draft (a new message, or a reply or forward of sourceId) and opens it. */
export async function startDraft(client: Client, kind: DraftKind, sourceId?: number, quote?: string): Promise<void> {
  const params: DraftCreateParams =
    sourceId === undefined ? { kind } : { kind, sourceId, ...(quote === undefined ? {} : { quote }) };
  const d = await client.draft.create(params).catch((err: unknown) => {
    if (params.quote === undefined || !(err instanceof RPCError) || err.code !== ErrorCode.invalidParams) throw err;
    // Older maild versions reject the unknown member. Keep Reply usable with the whole quote.
    return client.draft.create({ kind, sourceId });
  });
  await openCompose(d.id, true);
}

export const useComposeOpening = create(() => ({ pending: 0, failed: false }));

/** Open a reply or forward and report progress in the originating window. */
export async function openResponse(
  client: Client,
  kind: Exclude<DraftKind, "new">,
  sourceId: number,
  quote?: string,
): Promise<void> {
  useComposeOpening.setState(({ pending }) => ({ pending: pending + 1, failed: false }));
  try {
    await startDraft(client, kind, sourceId, quote);
  } catch (err) {
    console.warn("open compose window", err);
    useComposeOpening.setState({ failed: true });
  } finally {
    useComposeOpening.setState(({ pending }) => ({ pending: pending - 1 }));
  }
}

/**
 * startNewMessage creates a new message and opens it. It is written from
 * accountId when one is given; without one maild takes the first account.
 */
export async function startNewMessage(client: Client, accountId?: number): Promise<void> {
  const d = await client.draft.create(accountId === undefined ? { kind: "new" } : { kind: "new", accountId });
  await openCompose(d.id, true);
}

/** composeTo opens a new message to an address (the People module, contact cards). */
export async function composeTo(client: Client, address: string, name = ""): Promise<void> {
  const d = await client.draft.create({ kind: "new", to: [{ name, address }] });
  await openCompose(d.id, true);
}

/** How to edit a copy whose send is already queued. */
export const DRAFT_OUTBOX_HELP =
  "This draft has a queued, in-progress, or completed send. To change a queued message, choose Edit in Send Later or Outbox first.";

/** Open the copy as on maild. Return false without opening if its send is pending. */
export async function openDraftMessage(client: Client, messageId: number): Promise<boolean> {
  // Outbox state changes independently of message-list rows. Check at the
  // point of opening, including when a stale card still has its button.
  const [current] = await client.message.summaries({ ids: [messageId] });
  if (!current) throw new Error("the saved copy is no longer available");
  if (current.editableDraft === false) return false;
  const d = await client.draft.open({ messageId });
  await openCompose(d.id);
  return true;
}
