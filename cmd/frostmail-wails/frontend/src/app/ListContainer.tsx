// The message list: a virtualized view with selection, keyboard commands
// and the row context menu (docs/specs/ui.md, Message list and Behavior).

import { useVirtualizer } from "@tanstack/react-virtual";
import {
  type DragEvent,
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import { useClient } from "../data/session";
import { clearExpungedSelection, sourceTitle, useMail, useUI } from "../data/stores";
import { isUnread } from "../data/unread";
import type { ViewModel } from "../data/view";
import { RedirectSheet } from "../features/compose/RedirectSheet";
import { TimeSheet } from "../features/later/TimeSheet";
import { emptyTextIn } from "../features/list/FilterBar";
import { MessageRow, messageRowId, type RowAction, type SelectMode } from "../features/list/MessageRow";
import { UnsavedDraftsSection, unsavedHeight } from "../features/list/UnsavedDraftRow";
import { FLAG_NAMES, flagLabel } from "../lib/flags";
import type { Command } from "../lib/keymap";
import { remindChoices } from "../lib/later";
import { previewLines, rowHeight } from "../lib/listPreview";
import { mailboxMenuEntries } from "../lib/mailboxTree";
import { isVip, vipSet } from "../lib/vips";
import type { Client } from "../rpc/gen/api";
import { ContextMenu, type MenuItem } from "../shell/ContextMenu";
import { Sheet } from "../ui/Sheet";
import {
  applyRules,
  archiveMailbox,
  archiveOf,
  compose,
  copyTargets,
  DRAG_TYPE,
  loadSpamTarget,
  markRead,
  moveTargets,
  rangeIds,
  remindMessages,
  type SpamTarget,
  selectedSummaries,
  setFlagColor,
  sourceHolds,
  spamTarget,
  step,
  toggleFlag,
} from "./commands";
import { DRAFT_OUTBOX_HELP, openCompose, openDraftMessage } from "./compose";
import { mailConnectionStatusId } from "./MailConnectionStatus";
import { MailFetchFailure, mailFetchFailures } from "./MailFetchFailure";
import { endMailDrag, listTargets, runCopy, runMailAction, runSpamAction, startMailDrag } from "./mailActions";
import { useTextScale } from "./useTextScale";
import { draftsScope, useUnsavedDrafts } from "./useUnsavedDrafts";

/** ListHandle lets the window send keyboard commands to the list. */
export interface ListHandle {
  command: (c: Command) => boolean;
  focus: (options?: FocusOptions) => void;
}

interface Menu {
  readSeen: boolean;
  spam: SpamTarget | null;
  targets: ReturnType<typeof listTargets>;
  x: number;
  y: number;
  ids: number[];
}

// Cache by session client so switching modules (which unmounts the list)
// keeps both completed lookups and in-flight requests for this window.
const contactPhotoCaches = new WeakMap<
  Client,
  { senders: Map<string, Promise<string | null>>; people: Map<number, Promise<string | null>> }
>();

function useContactPhotos(client: Client, enabled: boolean, addresses: string[]) {
  const [photos, setPhotos] = useState(new Map<string, string | null>());
  useEffect(() => {
    if (!enabled) return;
    let active = true;
    let cache = contactPhotoCaches.get(client);
    if (!cache) {
      cache = { senders: new Map(), people: new Map() };
      contactPhotoCaches.set(client, cache);
    }
    const { senders, people } = cache;
    const missing = addresses.filter((address) => !senders.has(address));
    for (let start = 0; start < missing.length; start += 500) {
      const batch = missing.slice(start, start + 500);
      const lookup = client.people.senders({ addresses: batch }).catch(() => []);
      for (const address of batch) {
        senders.set(
          address,
          lookup.then((matches) => {
            const person = matches.find((match) => match.address === address);
            if (!person) return null;
            let photo = people.get(person.personId);
            if (!photo) {
              photo = client.people
                .photo({ id: person.personId })
                .then((result) => `data:${result.contentType};base64,${result.data}`)
                .catch(() => null);
              people.set(person.personId, photo);
            }
            return photo;
          }),
        );
      }
    }
    for (const address of addresses) {
      void senders.get(address)?.then((photo) => {
        if (active)
          setPhotos((previous) => {
            if (previous.has(address) && previous.get(address) === photo) return previous;
            return new Map(previous).set(address, photo);
          });
      });
    }
    return () => {
      active = false;
    };
  }, [client, enabled, addresses]);
  return photos;
}

// A list not laid out yet (or in a test DOM) measures 0 high: assume 800 so
// the first rows render, as People's list does.
const observeListRect: NonNullable<
  Parameters<typeof useVirtualizer<HTMLDivElement, HTMLDivElement>>[0]["observeElementRect"]
> = (instance, callback) => {
  const element = instance.scrollElement;
  const measure = () => callback({ width: element?.clientWidth ?? 0, height: element?.clientHeight || 800 });
  measure();
  if (!element) return;
  const observer = new ResizeObserver(measure);
  observer.observe(element);
  return () => observer.disconnect();
};

/** ListContainer shows the list's view model. */
export const ListContainer = forwardRef<ListHandle, { model: ViewModel | null }>(
  // The main window sends list-scoped shortcuts through this handle.
  function ListContainer({ model }, ref) {
    const client = useClient();
    const mailboxes = useMail((s) => s.mailboxes);
    const accounts = useMail((s) => s.accounts);
    const sync = useMail((s) => s.sync);
    const rules = useMail((s) => s.rules);
    const flagNames = useMail((s) => s.settings?.flagNames);
    const vips = useMail((s) => s.vips);
    const smarts = useMail((s) => s.smarts);
    const vipAddresses = useMemo(() => vipSet(vips), [vips]);
    const {
      selected,
      anchor,
      sorting,
      finishSort,
      focus,
      conversations,
      contactPhotos,
      source,
      search,
      listFilter,
      revealing,
      select,
      setFocus,
      setSource,
      setListFilter,
      setRevealing,
    } = useUI();
    const scroller = useRef<HTMLDivElement>(null);
    const [menu, setMenu] = useState<Menu | null>(null);
    const [draftNotice, setDraftNotice] = useState<string | null>(null);
    const [redirectSheet, setRedirectSheet] = useState<{ id: number; subject: string } | null>(null);
    const [reminderSheet, setReminderSheet] = useState<{ ids: number[]; initial: Date } | null>(null);
    const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const reminderChoices = useMemo(() => (menu ? remindChoices(new Date(), timeZone) : []), [menu, timeZone]);
    const [now, setNow] = useState(() => new Date());
    const lastIndex = useRef(0);
    const count = model?.count ?? 0;
    // An empty filtered list names the source it narrows, so a flagged
    // message elsewhere does not look lost; a search spans more than the
    // source, and Flagged needs no "in Flagged".
    const emptyScope = useMemo(
      () =>
        search !== "" || (listFilter === "flagged" && source.kind === "flagged")
          ? ""
          : sourceTitle(source, { accounts, mailboxes, vips, smarts, flagNames }),
      [search, listFilter, source, accounts, mailboxes, vips, smarts, flagNames],
    );

    useEffect(() => {
      const t = setInterval(() => setNow(new Date()), 60_000);
      return () => clearInterval(t);
    }, []);

    // Drafts maild holds whose copies have not reached the Drafts mailbox
    // head the list of a Drafts source, unfiltered and unsearched, so no
    // draft is out of sight (docs/specs/ui.md, Message list).
    const unsavedScope = useMemo(
      () => (search === "" && listFilter === "all" ? draftsScope(source, mailboxes) : null),
      [search, listFilter, source, mailboxes],
    );
    const unsaved = useUnsavedDrafts(client, unsavedScope, count);
    const olderDrafts = useMail((s) => s.olderDrafts);
    const openUnsaved = useCallback((id: number) => {
      void openCompose(id).catch((err: unknown) => console.warn("open draft", err));
    }, []);
    const unsavedShown = unsaved.drafts.length > 0 || unsaved.error !== null;
    const fetchFailures =
      model?.ready && count === 0 && !unsavedShown && search === "" && listFilter === "all"
        ? mailFetchFailures(source, mailboxes, accounts, sync)
        : [];
    // The toolbar's subtitle counts them; none once the list is gone.
    const unsavedCount = unsaved.drafts.length;
    useEffect(() => {
      useUI.getState().setUnsavedDrafts(unsavedCount);
    }, [unsavedCount]);
    useEffect(() => () => useUI.getState().setUnsavedDrafts(0), []);
    const unsavedTop = unsavedHeight(unsaved.drafts.length, unsaved.error !== null);

    // Every row is as high as the preview lines the user chose (P-211).
    const lines = previewLines(useMail((s) => s.settings));
    // In the desktop app a row draws at the user's text size, and takes that much room (P-957).
    const scale = useTextScale();
    const virtualizer = useVirtualizer({
      count,
      getScrollElement: () => scroller.current,
      estimateSize: () => rowHeight(lines) * scale,
      observeElementRect: observeListRect,
      overscan: 8,
      scrollMargin: unsavedTop,
    });
    // The sizes the virtualizer measured are for the lines before a change.
    // biome-ignore lint/correctness/useExhaustiveDependencies: lines and scale are the triggers; measure reads the new estimate.
    useEffect(() => {
      virtualizer.measure();
    }, [virtualizer, lines, scale]);
    const items = virtualizer.getVirtualItems();
    const activeId = !sorting && selected.length === 1 ? selected[0] : undefined;
    const activeIndex = activeId === undefined ? -1 : (model?.indexOf(activeId) ?? -1);
    const activeRow = activeId !== undefined && items.some(({ index }) => index === activeIndex) ? activeId : undefined;
    const first = items[0]?.index ?? 0;
    const last = items[items.length - 1]?.index ?? 0;
    useEffect(() => {
      model?.ensure(Math.max(0, first - 50), last + 50);
    }, [model, first, last]);

    // Keep the selection on its rows, falling back to their old position
    // when a move takes them out of this list.
    const version = model?.getVersion() ?? 0;
    // biome-ignore lint/correctness/useExhaustiveDependencies: version changes when loaded rows change.
    const senderAddresses = useMemo(() => {
      const addresses = new Set<string>();
      for (let index = first; index <= last; index++) {
        const row = model?.row(index);
        if (row) addresses.add(row.from.address.toLowerCase());
      }
      return [...addresses];
    }, [model, version, first, last]);
    const photos = useContactPhotos(client, contactPhotos, senderAddresses);
    // biome-ignore lint/correctness/useExhaustiveDependencies: version re-runs this after every view change.
    useEffect(() => {
      // A notification may already have cleared this rendered selection.
      if (!model || useUI.getState().selected !== selected) return;
      if (sorting) {
        // Wait for the requested rows, then keep only original IDs. The old
        // position can belong to unrelated mail and is never a sort fallback.
        if (selected.length > 0 && model.loadingRows) return;
        const retained = selected.filter((id) => model.indexOf(id) >= 0);
        const nextAnchor = anchor !== null && retained.includes(anchor) ? anchor : (retained.at(-1) ?? null);
        if (retained.length !== selected.length || nextAnchor !== anchor || revealing !== null) {
          select(retained, nextAnchor);
        }
        finishSort();
        return;
      }
      const found = selected.map((id) => model.indexOf(id)).filter((i) => i >= 0);
      const pinned = revealing !== null && selected.includes(revealing.id);
      if (selected.length === 0) return;
      if (found.length > 0) {
        lastIndex.current = Math.min(...found);
        if (selected.length === 1 && revealing === null) model.watchSelection(selected[0]);
        return;
      }
      // A revealed message stays selected while the list has not loaded its row.
      if (pinned) return;
      const id = selected.length === 1 ? selected[0] : undefined;
      const replacement = id === undefined ? undefined : model.replacementFor(id);
      // The old representative can vanish before the reply's summary arrives.
      if (replacement === null) return;
      if (replacement !== undefined) {
        select([replacement], replacement);
        return;
      }
      if (model.count === 0) {
        select([], null);
        return;
      }
      const row = model.row(Math.min(lastIndex.current, model.count - 1));
      if (row) select([row.id], row.id);
    }, [model, version, selected, anchor, select, sorting, finishSort, revealing]);

    // Put a revealed message in sight when its row is loaded: a message the
    // list has not loaded stays selected without one (docs/specs/ui.md, Follow Up).
    const revealed = useRef<{ model: ViewModel; id: number } | null>(null);
    // biome-ignore lint/correctness/useExhaustiveDependencies: version re-runs this after every view change.
    useEffect(() => {
      if (!model || sorting || revealing === null || !selected.includes(revealing.id)) return;
      const index = model.indexOf(revealing.id);
      // The first page has not come yet: the reveal has not been evaluated.
      if (index < 0 && model.count > 0 && model.row(0) === undefined) return;
      const held = revealed.current;
      const first = held === null || held.model !== model || held.id !== revealing.id;
      if (first) revealed.current = { model, id: revealing.id };
      if (index < 0) return; // pinned: the row may never come into view
      lastIndex.current = index;
      // A row that was there when the reveal began is the one to scroll to;
      // one that loads later is not, so the list does not jump.
      if (first) virtualizer.scrollToIndex(index, { align: "center" });
      setRevealing(null);
    }, [model, version, selected, sorting, revealing, setRevealing, virtualizer]);

    // The next reveal is a first evaluation again, and no old model is kept.
    useEffect(() => {
      if (revealing === null) revealed.current = null;
    }, [revealing]);

    // An expunged pin clears the selection; a move out of this source hands
    // the selection back to the list's rules (docs/specs/ui.md, Follow Up).
    useEffect(() => {
      let stopped = false;
      let refreshes = 0;
      const off = client.transport.onEvent((event) => {
        const pinned = useUI.getState().revealing;
        if (pinned === null) return;
        if (event.event !== "message.changed" || !event.data.ids.includes(pinned.id)) return;
        // Only the newest refresh of this same pin may change it.
        const version = ++refreshes;
        void client.message
          .summaries({ ids: [pinned.id] })
          .then((found) => {
            const ui = useUI.getState();
            if (stopped || version !== refreshes || ui.revealing !== pinned) return;
            const fresh = found[0];
            if (!fresh) clearExpungedSelection([pinned.id]);
            else if (!sourceHolds(ui.source, fresh, useMail.getState().mailboxes)) ui.setRevealing(null);
            else ui.setRevealing(fresh);
          })
          .catch((err: unknown) => console.warn("refresh revealed message", err));
      });
      return () => {
        stopped = true;
        off();
      };
    }, [client]);

    const selectIndex = useCallback(
      (i: number, extend: boolean) => {
        if (!model) return;
        const row = model.row(i);
        if (!row) return;
        if (extend && anchor !== null) {
          const a = model.indexOf(anchor);
          select(a >= 0 ? rangeIds(model, a, i) : [row.id]);
        } else {
          select([row.id], row.id);
        }
        virtualizer.scrollToIndex(i, { align: "auto" });
      },
      [model, anchor, select, virtualizer],
    );

    const onSelect = useCallback(
      (id: number, mode: SelectMode) => {
        if (!model) return;
        setFocus("list");
        if (mode === "toggle") {
          select(selected.includes(id) ? selected.filter((x) => x !== id) : [...selected, id], id);
        } else if (mode === "range" && anchor !== null) {
          const a = model.indexOf(anchor);
          const b = model.indexOf(id);
          select(a >= 0 && b >= 0 ? rangeIds(model, a, b) : [id]);
        } else {
          select([id], id);
        }
      },
      [model, selected, anchor, select, setFocus],
    );

    const onDragStart = (id: number, event: DragEvent<HTMLDivElement>) => {
      const ids = selected.includes(id) ? selected : [id];
      const first = selectedSummaries(model, ids)[0];
      if (!first) return;
      const data = JSON.stringify({ accountId: first.accountId, ids });
      startMailDrag(data, listTargets(model, ids));
      event.dataTransfer.setData(DRAG_TYPE, data);
      event.dataTransfer.effectAllowed = "copyMove";
    };

    // A message in a Drafts mailbox opens in a compose window.
    const openIfDraft = useCallback(
      (id: number) => {
        const row = model?.row(model.indexOf(id));
        const drafts = new Set(mailboxes.filter((mb) => mb.role === "drafts").map((mb) => mb.id));
        if (!row?.mailboxIds.some((mb) => drafts.has(mb))) return;
        void openDraftMessage(client, id)
          .then((opened) => {
            if (!opened) setDraftNotice(DRAFT_OUTBOX_HELP);
          })
          .catch(() =>
            setDraftNotice("The saved copy could not be opened. Select the current copy in Drafts and try again."),
          );
      },
      [model, mailboxes, client],
    );

    const openMenu = useCallback(
      (id: number, x: number, y: number) => {
        const ids = selected.includes(id) ? selected : [id];
        const rows = selectedSummaries(model, ids);
        // Selecting a row opens the reader, which can clear the dot before
        // the click. Keep the offered action and the original message IDs.
        const readSeen = rows.length === 0 || rows.some(isUnread);
        if (!selected.includes(id)) select([id], id);
        const spam = spamTarget(model, ids, mailboxes);
        const pending = {
          x,
          y,
          ids,
          readSeen,
          targets: listTargets(model, ids),
          spam: rows.length === ids.length ? spam : null,
        };
        setMenu(pending);
        if (pending.spam === null) {
          // Native menus take just one snapshot of their items on open.
          void loadSpamTarget(client, ids, rows, mailboxes)
            .catch(() => spam)
            .then((target) => setMenu((current) => (current === pending ? { ...pending, spam: target } : current)));
        }
      },
      [client, selected, select, model, mailboxes],
    );

    // A click can focus a virtual row's DOM node. Move focus to the stable
    // listbox before an existing keyboard command moves or removes that row.
    const keepListFocus = useCallback(() => {
      const list = scroller.current;
      const active = document.activeElement;
      if (active?.matches("[data-message-id]") && list?.contains(active)) {
        // WebKit can retain the click's focus modality during this transfer.
        list.focus({ preventScroll: true, focusVisible: true });
      }
    }, []);

    useImperativeHandle(
      ref,
      () => ({
        focus: (options) => scroller.current?.focus(options),
        command: (c) => {
          if (!model || useUI.getState().sorting) return false;
          const last = selected[selected.length - 1];
          const current = last === undefined ? -1 : model.indexOf(last);
          // A pinned message the list has not loaded: the arrow keys go to the first row.
          const pinnedUnloaded = current < 0 && last !== undefined && revealing?.id === last;
          switch (c) {
            case "previous":
            case "next": {
              keepListFocus();
              if (pinnedUnloaded) {
                selectIndex(0, false);
                return true;
              }
              const i = step(model, selected, c === "next" ? 1 : -1);
              if (i !== null) selectIndex(i, false);
              return true;
            }
            case "extendPrevious":
            case "extendNext": {
              if (pinnedUnloaded) {
                selectIndex(0, false);
                return true;
              }
              if (current < 0) return true;
              selectIndex(Math.max(0, Math.min(model.count - 1, current + (c === "extendNext" ? 1 : -1))), true);
              return true;
            }
            case "first":
            case "last":
              keepListFocus();
              selectIndex(c === "first" ? 0 : model.count - 1, false);
              return true;
            case "selectAll":
              select(rangeIds(model, 0, model.count - 1));
              return true;
            case "delete":
              if (selected.length === 1) keepListFocus();
              void runMailAction(client, listTargets(model, selected), { kind: "delete" });
              return true;
            case "open": {
              const id = selected[selected.length - 1];
              if (id !== undefined) openIfDraft(id);
              return true;
            }
            case "redirect": {
              const row = last === undefined ? undefined : selectedSummaries(model, [last])[0];
              if (!row || accounts.find((account) => account.id === row.accountId)?.readOnly) return false;
              setRedirectSheet({ id: row.id, subject: row.subject });
              return true;
            }
            case "contextMenu": {
              const id = selected[0];
              const rect = scroller.current?.getBoundingClientRect();
              if (id !== undefined && rect) openMenu(id, rect.left + 40, rect.top + 40);
              return true;
            }
            default:
              return false;
          }
        },
      }),
      [model, selected, selectIndex, select, client, openMenu, openIfDraft, accounts, revealing?.id, keepListFocus],
    );

    const menuItems = useMemo((): MenuItem[] => {
      if (!menu?.spam || !model) return [];
      const rows = selectedSummaries(model, menu.ids);
      const allMuted = rows.length > 0 && rows.every((r) => r.muted);
      const accountId = rows[0]?.accountId;
      const readOnly = accounts.find((account) => account.id === accountId)?.readOnly === true;
      const targets = mailboxMenuEntries(accounts, mailboxes, moveTargets(rows[0], mailboxes));
      const copies = mailboxMenuEntries(accounts, mailboxes, copyTargets(rows[0], mailboxes));
      const spam = menu.spam;
      const items: MenuItem[] = [
        { kind: "item", id: "reply", label: "Reply", keys: "Ctrl+R" },
        { kind: "item", id: "replyAll", label: "Reply All", keys: "Ctrl+Shift+R" },
        { kind: "item", id: "forward", label: "Forward", keys: "Ctrl+Shift+F" },
        { kind: "item", id: "forwardAttachment", label: "Forward as Attachment" },
        { kind: "item", id: "redirect", label: "Redirect…", keys: "Ctrl+Shift+E", disabled: readOnly },
        { kind: "separator" },
      ];
      if (archiveMailbox(model, menu.ids, mailboxes)) {
        items.push({ kind: "item", id: "archive", label: "Archive", keys: "Ctrl+Alt+A", disabled: readOnly });
      }
      items.push(
        { kind: "item", id: "delete", label: "Delete", keys: "Delete", disabled: readOnly },
        {
          kind: "item",
          id: "spam",
          label: spam.notSpam ? "Not Spam" : "Mark as Spam",
          keys: "Ctrl+Shift+J",
          disabled: readOnly || !spam.to,
        },
        { kind: "separator" },
        {
          kind: "submenu",
          id: "move",
          label: "Move to",
          disabled: readOnly || targets.length === 0,
          items: targets.map(
            ({ mailbox: mb, label }): MenuItem => ({
              kind: "item",
              id: `move:${mb.id}`,
              label,
              disabled: readOnly,
            }),
          ),
        },
        {
          kind: "submenu",
          id: "copy",
          label: "Copy to",
          disabled: readOnly || copies.length === 0,
          items: copies.map(
            ({ mailbox: mb, label }): MenuItem => ({
              kind: "item",
              id: `copy:${mb.id}`,
              label,
              disabled: readOnly,
            }),
          ),
        },
        { kind: "separator" },
        {
          kind: "item",
          id: "toggleFlag",
          label: rows[0]?.flags.flagged ? "Unflag" : "Flag",
          keys: "Ctrl+Shift+L",
          disabled: readOnly,
        },
        {
          kind: "submenu",
          id: "flagColor",
          label: "Flag Color",
          disabled: readOnly,
          items: [
            ...FLAG_NAMES.map(
              (_, i): MenuItem => ({
                kind: "item",
                id: `flag:${i + 1}`,
                label: flagLabel(i + 1, flagNames),
                checked: rows[0]?.flags.flagColor === i + 1,
                disabled: readOnly,
              }),
            ),
            { kind: "separator" },
            {
              kind: "item",
              id: "flag:0",
              label: "Clear Flag",
              disabled: readOnly || !rows.some((r) => r.flags.flagged),
            },
          ],
        },
        {
          kind: "item",
          id: "read",
          label: menu.readSeen ? "Mark as Read" : "Mark as Unread",
          keys: "Ctrl+Shift+U",
          disabled: readOnly,
        },
        {
          kind: "item",
          id: allMuted ? "unmute" : "mute",
          label: allMuted ? "Unmute" : "Mute",
          disabled: readOnly,
        },
        {
          kind: "submenu",
          id: "remind",
          label: "Remind Me",
          disabled: readOnly,
          items: [
            ...reminderChoices.map(
              (choice, index): MenuItem => ({
                kind: "item",
                id: `remind:${index}`,
                label: choice.label,
                disabled: readOnly,
              }),
            ),
            { kind: "separator" },
            { kind: "item", id: "remindLater", label: "Remind Me Later…", disabled: readOnly },
            ...(rows.some((row) => row.remindAt)
              ? [{ kind: "item", id: "remindClear", label: "Clear Reminder", disabled: readOnly } as MenuItem]
              : []),
          ],
        },
      );
      if (rules.some((rule) => rule.enabled)) {
        items.push({ kind: "separator" }, { kind: "item", id: "applyRules", label: "Apply Rules", disabled: readOnly });
      }
      return items;
    }, [menu, model, mailboxes, accounts, flagNames, rules, reminderChoices]);

    const onMenuSelect = useCallback(
      (id: string) => {
        if (!menu || useUI.getState().sorting) return;
        const ids = menu.ids;
        if (id === "reply" || id === "replyAll" || id === "forward" || id === "forwardAttachment") {
          void compose(client, id, ids).catch((err: unknown) => console.warn("compose", err));
        } else if (id === "redirect") {
          const lastId = ids.at(-1);
          const row = lastId === undefined ? undefined : selectedSummaries(model, [lastId])[0];
          if (row) setRedirectSheet({ id: row.id, subject: row.subject });
        } else if (id === "applyRules") {
          void applyRules(client, ids).catch((err: unknown) => console.warn("apply rules", err));
        } else if (id === "mute" || id === "unmute") {
          void client.message
            .mute({ ids, muted: id === "mute" })
            .catch((err: unknown) => console.warn("mute messages", err));
        } else if (id === "remindLater") {
          const initial = reminderChoices.at(-1)?.at;
          if (initial) setReminderSheet({ ids, initial });
        } else if (id === "remindClear" || id.startsWith("remind:")) {
          const at = id === "remindClear" ? undefined : reminderChoices[Number(id.slice(7))]?.at;
          void remindMessages(client, ids, at).catch((err: unknown) => console.warn("remind messages", err));
        } else if (id === "read") {
          // A native menu can outlive its rows, and the view may not yet
          // know about an expunge. Resolve its original targets before
          // expanding any of them into a conversation.
          void client.message
            .summaries({ ids })
            .then((rows) => {
              if (rows.length === ids.length)
                return markRead(client, ids, rows, menu.readSeen, model?.query.threads === true);
            })
            .catch((err: unknown) => console.warn("mark read", err));
        } else if (id === "spam") {
          if (menu.spam?.to) void runSpamAction(client, model, ids, source, mailboxes, menu.spam.notSpam);
        } else if (id === "toggleFlag") void toggleFlag(client, model, ids);
        else if (id === "delete") void runMailAction(client, menu.targets, { kind: "delete" });
        else if (id === "archive") void runMailAction(client, menu.targets, { kind: "archive" });
        else if (id.startsWith("flag:")) void setFlagColor(client, ids, Number(id.slice(5)));
        else if (id.startsWith("move:")) {
          void runMailAction(client, menu.targets, { kind: "move", to: Number(id.slice(5)) });
        } else if (id.startsWith("copy:")) {
          const to = mailboxes.find((mb) => mb.id === Number(id.slice(5)));
          const rows = menu.targets.targets.flatMap(({ row }) => (row ? [row] : []));
          void runCopy(client, ids, to, rows);
        }
      },
      [menu, client, model, mailboxes, source, reminderChoices],
    );

    const onRowAction = useCallback(
      (id: number, action: RowAction) => {
        if (action === "flag") void toggleFlag(client, model, [id]);
        else void runMailAction(client, listTargets(model, [id]), { kind: action });
      },
      [client, model],
    );

    const focused = focus === "list";
    return (
      <div
        ref={scroller}
        role="listbox"
        aria-label="Messages"
        aria-describedby={mailConnectionStatusId}
        aria-multiselectable="true"
        aria-activedescendant={activeRow === undefined ? undefined : messageRowId(activeRow)}
        tabIndex={0}
        onFocus={() => setFocus("list")}
        onDragEnd={endMailDrag}
        className="message-list h-full overflow-y-auto bg-window outline-none"
      >
        {draftNotice && (
          <Sheet
            title="Could not open draft"
            description={draftNotice}
            role="alertdialog"
            portal
            onClose={() => setDraftNotice(null)}
          >
            <button
              type="button"
              className="rounded border border-separator px-4 py-1.5 text-accent"
              onClick={() => setDraftNotice(null)}
            >
              OK
            </button>
          </Sheet>
        )}
        <UnsavedDraftsSection drafts={unsaved.drafts} error={unsaved.error} now={now} onOpen={openUnsaved} />
        {model?.error ? (
          <div className="flex h-full flex-col items-center justify-center gap-1 px-6 text-center text-secondary">
            <span className="text-empty">Messages could not be loaded</span>
            <span className="text-[12px]">{model.error}</span>
          </div>
        ) : fetchFailures.length > 0 ? (
          <MailFetchFailure failures={fetchFailures} />
        ) : model?.ready && count === 0 ? (
          unsavedShown ? null : (
            <div className="flex h-full flex-col items-center justify-center gap-1 text-empty text-secondary">
              <span>{emptyTextIn(listFilter, emptyScope)}</span>
              {listFilter !== "all" && (
                <div className="flex gap-3">
                  <button
                    type="button"
                    className="border-0 bg-transparent p-0 text-[12px] leading-4 text-accent"
                    onClick={() => setListFilter("all")}
                  >
                    Show All
                  </button>
                  {listFilter === "flagged" && source.kind !== "flagged" && (
                    <button
                      type="button"
                      className="border-0 bg-transparent p-0 text-[12px] leading-4 text-accent"
                      onClick={() => {
                        setSource({ kind: "flagged" });
                        setListFilter("all");
                      }}
                    >
                      Show All Flagged
                    </button>
                  )}
                </div>
              )}
            </div>
          )
        ) : (
          <div inert={sorting} style={{ height: virtualizer.getTotalSize(), position: "relative" }}>
            {items.map((v) => {
              const row = model?.row(v.index);
              return (
                // biome-ignore lint/a11y/noStaticElementInteractions: double-click opens a draft; Enter does the same from the keyboard (keymap "open").
                <div
                  key={v.key}
                  style={{
                    position: "absolute",
                    top: 0,
                    left: 0,
                    right: 0,
                    transform: `translateY(${v.start - unsavedTop}px)`,
                  }}
                  onDoubleClick={() => row && openIfDraft(row.id)}
                >
                  <div className="text-scale">
                    {row ? (
                      <MessageRow
                        message={row}
                        older={olderDrafts.has(row.id)}
                        photo={contactPhotos ? (photos.get(row.from.address.toLowerCase()) ?? null) : undefined}
                        vip={isVip(row.from.address, vipAddresses)}
                        selected={!sorting && selected.includes(row.id)}
                        focused={focused}
                        showThreadCount={conversations}
                        now={now}
                        onSelect={onSelect}
                        onContextMenu={openMenu}
                        onDragStart={onDragStart}
                        onAction={
                          accounts.find((account) => account.id === row.accountId)?.readOnly ? undefined : onRowAction
                        }
                        canArchive={archiveOf(row.accountId, mailboxes) !== undefined}
                        previewLines={lines}
                      />
                    ) : (
                      <div style={{ height: rowHeight(lines) }} />
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
        {redirectSheet && (
          <RedirectSheet
            subject={redirectSheet.subject}
            suggest={(prefix) => client.address.suggest({ prefix, limit: 8 })}
            onCancel={() => setRedirectSheet(null)}
            onRedirect={async (to) => {
              await client.message.redirect({ id: redirectSheet.id, to });
              setRedirectSheet(null);
            }}
          />
        )}
        {reminderSheet && (
          <TimeSheet
            title="Remind Me"
            initial={reminderSheet.initial}
            now={now}
            timeZone={timeZone}
            onCancel={() => setReminderSheet(null)}
            onChoose={(at) => {
              void remindMessages(client, reminderSheet.ids, at).catch((err: unknown) =>
                console.warn("remind messages", err),
              );
              setReminderSheet(null);
            }}
          />
        )}
        {menu?.spam && (
          <ContextMenu
            items={menuItems}
            x={menu.x}
            y={menu.y}
            onSelect={onMenuSelect}
            onClose={() => {
              setMenu(null);
              scroller.current?.focus();
            }}
          />
        )}
      </div>
    );
  },
);
