// Opening drafts in compose windows (docs/specs/compose-ui.md, Entry
// points). In the app each draft gets its own Tauri window, labeled
// compose-<id>, which learns its draft from an initialization script; in a
// browser (the dev gateway) it opens in a new tab at #/compose/<id>.

import { moveFrameDraft, openFrameWindow } from "../lodge/frameWindow";
import { IN_LODGE } from "../lodge/lodge";
import { type Client, type DraftCreateParams, type DraftKind, ErrorCode } from "../rpc/gen/api";
import { RPCError } from "../rpc/transport";
import { maildKey } from "../rpc/transport/wails";
import { invoke, isDesktop } from "../shell/core";
import { replaceComposeRole } from "../shell/role";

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
export async function openCompose(draftId: number, fresh = false, movedFrom?: number): Promise<void> {
  if (openFrameWindow({ kind: "compose", draftId, fresh })) return;
  if (isDesktop()) {
    // The window compares every connection with the maild that owns the
    // draft, so it closes rather than open the id on another one.
    await invoke("open_compose", {
      draftId,
      fresh,
      maild: maildKey() ?? null,
      ...(movedFrom === undefined ? {} : { movedFrom }),
    });
    return;
  }
  window.open(`${window.location.pathname}#/compose/${draftId}${fresh ? "?fresh" : ""}`, `compose-${draftId}`);
}

/** Keep the mounted editor and give reloads the saved draft's address. */
export async function moveCompose(oldId: number, draftId: number): Promise<void> {
  if (isDesktop()) {
    await invoke("move_compose", { oldId, draftId });
    replaceComposeRole(draftId);
  } else if (IN_LODGE) {
    moveFrameDraft(oldId, draftId);
  } else if (composeTarget()?.draftId === oldId) {
    window.history.replaceState(window.history.state, "", `#/compose/${draftId}`);
    window.name = `compose-${draftId}`;
  }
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

/** openDraftMessage opens a message from a Drafts mailbox as a draft. */
export async function openDraftMessage(client: Client, messageId: number): Promise<void> {
  const d = await client.draft.open({ messageId });
  await openCompose(d.id, false, d.movedFrom);
}
