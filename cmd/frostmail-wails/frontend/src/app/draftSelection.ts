import { onSelectionExpunged, useUI } from "../data/stores";
import type { ViewModel } from "../data/view";
import type { Client, MessageSummary } from "../rpc/gen/api";

/** Preserve a singly selected draft through the removal and arrival of its saved copy. */
export function watchDraftSelection(client: Client, model: ViewModel | null): () => void {
  let selected: number[] | undefined;
  let saved: MessageSummary | undefined;
  let pending: MessageSummary | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const remember = () => {
    const ui = useUI.getState();
    if (selected !== ui.selected) {
      selected = ui.selected;
      saved = pending = undefined;
      clearTimeout(timer);
    }
    const id = ui.selected.length === 1 ? ui.selected[0] : undefined;
    if (id === undefined || pending) return;
    const row = ui.revealing?.id === id ? ui.revealing : model?.row(model.indexOf(id));
    if (row) saved = row.flags.draft && row.draftMessageId ? row : undefined;
  };

  const selectCopy = (before: MessageSummary, copy: MessageSummary | null) => {
    const ui = useUI.getState();
    const key = ui.draftReader?.selection === ui.selected ? ui.draftReader.key : before.id;
    const selection = copy ? [copy.id] : [];
    useUI.setState({
      selected: selection,
      anchor: copy?.id ?? null,
      revealing: copy,
      draftReader: { key, copyId: copy?.id ?? before.id, selection },
    });
  };

  const follow = (before: MessageSummary, copies: MessageSummary[]) => {
    if (pending !== before) return; // the user changed selection, or another lookup already followed it
    const copy = copies.find(
      (row) =>
        row.id !== before.id &&
        row.flags.draft &&
        row.accountId === before.accountId &&
        row.draftMessageId === before.draftMessageId &&
        row.mailboxIds.some((mailbox) => before.mailboxIds.includes(mailbox)),
    );
    if (!copy) return;
    // Pin the replacement until the view has caught up, as for a reveal.
    selectCopy(before, copy);
  };

  const offUI = useUI.subscribe(remember);
  const offView = model?.subscribe(remember);
  const offExpunged = onSelectionExpunged((ids) => {
    remember();
    const before = saved;
    if (!before?.draftMessageId || !ids.includes(before.id)) return false;
    if (pending === before) return true;
    pending = before;
    // Keep the old position from becoming the selection while the saved
    // copy is replaced. Stop displaying a removed row after a short grace
    // period, but still follow late sync if the user hasn't moved on.
    useUI.getState().setRevealing(before);
    timer = setTimeout(() => {
      if (pending !== before) return;
      // The missing row is no longer selected, but keep its reader mounted
      // out of sight in case the next sync delivers the new copy.
      selectCopy(before, null);
      pending = before;
    }, 1000);
    // The new copy can also reach the store before the old one is removed.
    void client.message
      .byMessageId({ messageId: before.draftMessageId })
      .then((copy) => follow(before, [copy]))
      .catch(() => {});
    return true;
  });
  const offRPC = client.transport.onEvent((event) => {
    const before = pending;
    if (event.event !== "message.changed" || !before || event.data.accountId !== before.accountId) return;
    void client.message
      .summaries({ ids: event.data.ids })
      .then((copies) => follow(before, copies))
      .catch(() => {});
  });
  remember();
  return () => {
    offUI();
    offView?.();
    offExpunged();
    offRPC();
    clearTimeout(timer);
    const ui = useUI.getState();
    if (
      pending &&
      (ui.selected.includes(pending.id) ||
        (ui.draftReader?.selection === ui.selected && ui.draftReader.copyId === pending.id))
    )
      ui.select([], null);
    pending = undefined;
  };
}
