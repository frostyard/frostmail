// The app's stores (docs/design/desktop.md): what maild reports about
// accounts, mailboxes and sync, and the window's UI state.
import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import type { OccurrenceKey } from "../features/calendar/TimeGrid";
import type { ListFilter } from "../features/list/FilterBar";
import type { SmartDraft } from "../features/organize/SmartSheet";
import type { QuoteSelection } from "../features/reader/quoteSelection";
import type { CalendarView } from "../lib/calendarDates";
import { flagLabel } from "../lib/flags";
import { buildSidebar, vipGroups } from "../lib/mailboxTree";
import type { Module } from "../lib/modules";
import type { TasksSource } from "../lib/taskText";
import type {
  Account,
  BlockedSender,
  Mailbox,
  MailboxRole,
  MessageSummary,
  OutboxItem,
  Rule,
  Settings,
  SmartMailbox,
  SyncStatus,
  ViewQuery,
  ViewSort,
  Vip,
} from "../rpc/gen/api";

/** Connection is the state of the link to maild. */
export type Connection =
  | { state: "connecting" }
  | { state: "ready" }
  | { state: "lost"; reason: string }
  | { state: "store-too-new" };

/** MailState mirrors maild's accounts, mailboxes and sync status. */
export interface MailState {
  connection: Connection;
  accounts: Account[];
  mailboxes: Mailbox[];
  sync: Record<number, SyncStatus>;
  /** Messages not yet sent (outbox.list). */
  outbox: OutboxItem[];
  /** Messages that are an older copy of a draft: maild holds a newer version (draft.olderCopies). */
  olderDrafts: ReadonlySet<number>;
  /** VIP addresses (vip.list), in its order. */
  vips: Vip[];
  /** Blocked addresses (block.list). */
  blocked: BlockedSender[];
  /** maild's preferences (settings.get); null until loaded. */
  settings: Settings | null;
  /** Smart mailboxes (smart.list), in sidebar order. */
  smarts: SmartMailbox[];
  /** Rules (rule.list), in the order they run. */
  rules: Rule[];
}

/** useMail is the store of maild data. */
export const useMail = create<MailState>(() => ({
  connection: { state: "connecting" },
  accounts: [],
  mailboxes: [],
  sync: {},
  outbox: [],
  olderDrafts: new Set(),
  vips: [],
  blocked: [],
  settings: null,
  smarts: [],
  rules: [],
}));

/** Source is what the sidebar selected. */
export type Source =
  | { kind: "smart"; id: number }
  | { kind: "mailbox"; mailboxId: number }
  | { kind: "allInboxes" }
  | { kind: "role"; role: MailboxRole }
  | { kind: "flagged" }
  | { kind: "flagColor"; color: number }
  | { kind: "vips" }
  | { kind: "vip"; key: string; addresses: string[] };

/** SmartSheetState identifies the smart mailbox being made or edited. */
export type SmartSheetState = { mode: "new"; initial?: SmartDraft } | { mode: "edit"; id: number };

/** Pane is a focusable area of the window. */
export type Pane = "sidebar" | "list" | "reader";

type CalendarContext = { date: string; view: CalendarView; query: string };

/** UIState is the window's own state. */
export interface UIState {
  smartSheet: SmartSheetState | null;
  /** The command palette is open (docs/specs/ui.md, Command palette). */
  palette: boolean;
  /** Plain text held before the palette takes focus; never persisted. */
  paletteQuote: QuoteSelection | null;
  module: Module;
  calendarView: CalendarView;
  calendarDate: string;
  calendarSelected: OccurrenceKey | null;
  /** View before the user's latest browsing change, until its result is checked. */
  calendarSelectionCheck: CalendarContext | null;
  calendarFocus: Pane;
  /** Calendar's search field shows in the toolbar (docs/specs/pim-ui.md, Calendar search). */
  calendarSearchOpen: boolean;
  calendarSearch: string;
  calendarSearchDraft: string;
  tasksSource: TasksSource;
  tasksSelected: number | null;
  tasksFocus: Pane;
  tasksShowCompleted: boolean;
  /** Counts openTask's calls: each starts the task list afresh, scrolled to its task. */
  tasksOpened: number;
  todoBar: boolean;
  peopleBook: "all" | number;
  peopleSelected: number | null;
  peopleEditing: number | "new" | null;
  peopleSearch: string;
  peopleSearchDraft: string;
  peopleFocus: Pane;
  source: Source;
  /** The committed search ("" when not searching). */
  search: string;
  /** The text in the search field. */
  searchDraft: string;
  /** "all" or "source": where a search looks. */
  searchScope: "all" | "source";
  listFilter: ListFilter;
  /** Selected message IDs; the first is the one the reader shows. */
  selected: number[];
  /** Reader continuity across a selected draft's saved copies, valid only for this selection. */
  draftReader: { key: number; copyId: number; selection: number[] } | null;
  /**
   * The message a reveal must keep selected, with its own summary: the list
   * may never load its row (docs/specs/ui.md, Follow Up).
   */
  revealing: MessageSummary | null;
  /** The row a Shift-click or Shift-arrow extends from. */
  anchor: number | null;
  focus: Pane;
  sidebarVisible: boolean;
  /** A narrow window shows Mailboxes in place of the list (docs/specs/ui.md, Narrow windows). */
  mailboxesOpen: boolean;
  /** A narrow window shows Calendar's month and calendars in place of the day. */
  calendarsOpen: boolean;
  /** A narrow window shows People's address books in place of the list. */
  booksOpen: boolean;
  /** A narrow window shows Tasks' lists in place of the tasks. */
  taskListsOpen: boolean;
  /** How many drafts not yet saved the list shows (docs/specs/ui.md, Message list); the toolbar counts them. */
  unsavedDrafts: number;
  sidebarWidth: number;
  listWidth: number;
  conversations: boolean;
  sort: ViewSort;
  ascending: boolean;
  contactPhotos: boolean;
}

/** UIActions change UIState. */
export interface UIActions {
  openSmartSheet: (state: SmartSheetState) => void;
  openPalette: (open: boolean, quote?: QuoteSelection | null) => void;
  closeSmartSheet: () => void;
  setCalendarView: (view: CalendarView) => void;
  setCalendarDate: (date: string) => void;
  selectOccurrence: (key: OccurrenceKey | null, date?: string) => void;
  finishCalendarSelectionCheck: (check: CalendarContext, missing: boolean) => void;
  setCalendarFocus: (pane: Pane) => void;
  openCalendarSearch: () => void;
  setCalendarSearchDraft: (calendarSearchDraft: string) => void;
  commitCalendarSearch: (calendarSearch: string) => void;
  /** Empties and closes the field. */
  clearCalendarSearch: () => void;
  setModule: (module: Module) => void;
  setTasksSource: (source: TasksSource) => void;
  selectTask: (id: number | null) => void;
  /** Shows a task from elsewhere, in its list. */
  openTask: (listId: number, id: number) => void;
  setTasksFocus: (pane: Pane) => void;
  toggleShowCompleted: () => void;
  toggleTodoBar: () => void;
  setPeopleBook: (peopleBook: "all" | number) => void;
  selectPerson: (peopleSelected: number | null) => void;
  editContact: (peopleEditing: number | "new" | null) => void;
  setPeopleSearchDraft: (peopleSearchDraft: string) => void;
  commitPeopleSearch: (peopleSearch: string) => void;
  clearPeopleSearch: () => void;
  setPeopleFocus: (peopleFocus: Pane) => void;
  setSource: (s: Source) => void;
  setSearchDraft: (text: string) => void;
  commitSearch: (text: string) => void;
  clearSearch: () => void;
  setSearchScope: (scope: "all" | "source") => void;
  setListFilter: (filter: ListFilter) => void;
  setSort: (sort: ViewSort) => void;
  setAscending: (ascending: boolean) => void;
  setConversations: (conversations: boolean) => void;
  setContactPhotos: (contactPhotos: boolean) => void;
  select: (ids: number[], anchor?: number | null) => void;
  setRevealing: (summary: MessageSummary | null) => void;
  setFocus: (p: Pane) => void;
  toggleSidebar: () => void;
  openMailboxes: (open: boolean) => void;
  openCalendars: (open: boolean) => void;
  openBooks: (open: boolean) => void;
  openTaskLists: (open: boolean) => void;
  setUnsavedDrafts: (n: number) => void;
  setWidths: (w: { sidebarWidth?: number; listWidth?: number }) => void;
  /** forgetMaild forgets the ids of the maild the window showed, for a
   *  window whose new connection reaches another maild: its message,
   *  mailbox, contact, task and occurrence ids are not this one's. */
  forgetMaild: () => void;
}

const initialUI: UIState = {
  smartSheet: null,
  palette: false,
  paletteQuote: null,
  module: "mail",
  calendarView: "week",
  calendarDate: "",
  calendarSelected: null,
  calendarSelectionCheck: null,
  calendarFocus: "list",
  calendarSearchOpen: false,
  calendarSearch: "",
  calendarSearchDraft: "",
  tasksSource: "today",
  tasksSelected: null,
  tasksFocus: "list",
  tasksShowCompleted: false,
  tasksOpened: 0,
  todoBar: false,
  peopleBook: "all",
  peopleSelected: null,
  peopleEditing: null,
  peopleSearch: "",
  peopleSearchDraft: "",
  peopleFocus: "list",
  source: { kind: "allInboxes" },
  search: "",
  searchDraft: "",
  searchScope: "all",
  listFilter: "all",
  selected: [],
  draftReader: null,
  revealing: null,
  anchor: null,
  focus: "list",
  sidebarVisible: true,
  mailboxesOpen: false,
  calendarsOpen: false,
  booksOpen: false,
  taskListsOpen: false,
  unsavedDrafts: 0,
  sidebarWidth: 220,
  listWidth: 360,
  conversations: true,
  sort: "date",
  ascending: false,
  contactPhotos: false,
};

function beforeCalendarBrowse(s: UIState, changed: boolean): CalendarContext | null {
  if (!changed || s.module !== "calendar" || s.calendarSelected === null) return s.calendarSelectionCheck;
  return s.calendarSelectionCheck ?? { date: s.calendarDate, view: s.calendarView, query: s.calendarSearch };
}

/** useUI is the window's UI store; layout preferences persist. */
export const useUI = create<UIState & UIActions>()(
  persist(
    (set) => ({
      ...initialUI,
      openSmartSheet: (smartSheet) => set({ smartSheet }),
      openPalette: (palette, quote) => set({ palette, paletteQuote: palette ? (quote ?? null) : null }),
      closeSmartSheet: () => set({ smartSheet: null }),
      setCalendarView: (calendarView) =>
        set((s) => ({
          calendarView,
          calendarSelectionCheck: beforeCalendarBrowse(s, calendarView !== s.calendarView),
        })),
      setCalendarDate: (calendarDate) =>
        set((s) => ({
          calendarDate,
          calendarsOpen: false,
          calendarSelectionCheck: beforeCalendarBrowse(s, calendarDate !== s.calendarDate),
        })),
      selectOccurrence: (calendarSelected, date) =>
        set({ calendarSelected, calendarSelectionCheck: null, ...(date === undefined ? {} : { calendarDate: date }) }),
      finishCalendarSelectionCheck: (check, missing) =>
        set((s) =>
          s.calendarSelectionCheck === check
            ? { calendarSelectionCheck: null, ...(missing ? { calendarSelected: null } : {}) }
            : s,
        ),
      setCalendarFocus: (calendarFocus) => set({ calendarFocus }),
      openCalendarSearch: () => set({ calendarSearchOpen: true }),
      setCalendarSearchDraft: (calendarSearchDraft) => set({ calendarSearchDraft }),
      commitCalendarSearch: (calendarSearch) =>
        set((s) => ({
          calendarSearch,
          calendarSelectionCheck: beforeCalendarBrowse(s, calendarSearch !== s.calendarSearch),
        })),
      clearCalendarSearch: () =>
        set((s) => ({
          calendarSearchOpen: false,
          calendarSearch: "",
          calendarSearchDraft: "",
          calendarSelectionCheck: beforeCalendarBrowse(s, s.calendarSearch !== ""),
        })),
      setModule: (module) => set((s) => (module === s.module ? s : { module, calendarSelectionCheck: null })),
      setTasksSource: (tasksSource) => set({ tasksSource, tasksSelected: null, taskListsOpen: false }),
      selectTask: (tasksSelected) => set({ tasksSelected }),
      openTask: (tasksSource, tasksSelected) =>
        set((s) => ({
          module: "tasks",
          calendarSelectionCheck: null,
          tasksSource,
          tasksSelected,
          taskListsOpen: false,
          tasksOpened: s.tasksOpened + 1,
        })),
      setTasksFocus: (tasksFocus) => set({ tasksFocus }),
      toggleShowCompleted: () => set((s) => ({ tasksShowCompleted: !s.tasksShowCompleted })),
      toggleTodoBar: () => set((s) => ({ todoBar: !s.todoBar })),
      setPeopleBook: (peopleBook) => set({ peopleBook, booksOpen: false }),
      selectPerson: (peopleSelected) => set({ peopleSelected }),
      editContact: (peopleEditing) => set({ peopleEditing }),
      setPeopleSearchDraft: (peopleSearchDraft) => set({ peopleSearchDraft }),
      commitPeopleSearch: (peopleSearch) => set({ peopleSearch }),
      clearPeopleSearch: () => set({ peopleSearch: "", peopleSearchDraft: "" }),
      setPeopleFocus: (peopleFocus) => set({ peopleFocus }),
      setSource: (source) =>
        set({ source, search: "", searchDraft: "", selected: [], anchor: null, revealing: null, mailboxesOpen: false }),
      setSearchDraft: (searchDraft) => set({ searchDraft }),
      commitSearch: (search) => set({ search, selected: [], anchor: null }),
      clearSearch: () => set({ search: "", searchDraft: "", selected: [], anchor: null }),
      setSearchScope: (searchScope) => set({ searchScope, selected: [], anchor: null }),
      setListFilter: (listFilter) => set({ listFilter, selected: [], anchor: null, revealing: null }),
      setSort: (sort) => set({ sort, ascending: sort === "from" || sort === "to" || sort === "subject" }),
      setAscending: (ascending) => set({ ascending }),
      setConversations: (conversations) => set({ conversations }),
      setContactPhotos: (contactPhotos) => set({ contactPhotos }),
      select: (selected, anchor) =>
        set((s) => ({
          selected,
          draftReader:
            s.draftReader?.selection === s.selected && selected.length === 1 && s.selected[0] === selected[0]
              ? { ...s.draftReader, selection: selected }
              : null,
          revealing: null,
          anchor: anchor === undefined ? s.anchor : anchor,
        })),
      setRevealing: (revealing) => set({ revealing }),
      setFocus: (focus) => set({ focus }),
      toggleSidebar: () => set((s) => ({ sidebarVisible: !s.sidebarVisible })),
      openMailboxes: (mailboxesOpen) => set({ mailboxesOpen }),
      openCalendars: (calendarsOpen) => set({ calendarsOpen }),
      openBooks: (booksOpen) => set({ booksOpen }),
      openTaskLists: (taskListsOpen) => set({ taskListsOpen }),
      setUnsavedDrafts: (unsavedDrafts) => set({ unsavedDrafts }),
      setWidths: (w) => set(w),
      // These fields hold ids and keys of one maild's data (source, message
      // ids, a contact, a task, an occurrence); the rest are the window's own.
      forgetMaild: () =>
        set({
          source: initialUI.source,
          search: initialUI.search,
          searchDraft: initialUI.searchDraft,
          selected: initialUI.selected,
          draftReader: null,
          anchor: initialUI.anchor,
          revealing: initialUI.revealing,
          mailboxesOpen: initialUI.mailboxesOpen,
          smartSheet: initialUI.smartSheet,
          palette: initialUI.palette,
          paletteQuote: initialUI.paletteQuote,
          calendarSelected: initialUI.calendarSelected,
          calendarSelectionCheck: initialUI.calendarSelectionCheck,
          tasksSource: initialUI.tasksSource,
          tasksSelected: initialUI.tasksSelected,
          peopleBook: initialUI.peopleBook,
          peopleSelected: initialUI.peopleSelected,
          peopleEditing: initialUI.peopleEditing,
        }),
    }),
    {
      name: "frostmail.ui",
      storage: createJSONStorage(() => localStorage),
      partialize: (s) => ({
        sidebarVisible: s.sidebarVisible,
        sidebarWidth: s.sidebarWidth,
        listWidth: s.listWidth,
        conversations: s.conversations,
        sort: s.sort,
        ascending: s.ascending,
        contactPhotos: s.contactPhotos,
        todoBar: s.todoBar,
      }),
    },
  ),
);

// A saved draft can be expunged before sync reports its replacement.
const expungeHandlers = new Set<(ids: readonly number[]) => boolean>();

/** Hold the current selection if a handler is following a replacement copy. */
export function onSelectionExpunged(handle: (ids: readonly number[]) => boolean): () => void {
  expungeHandlers.add(handle);
  return () => expungeHandlers.delete(handle);
}

/** An expunge must not turn a multi-selection into an open reader. */
export function clearExpungedSelection(ids: readonly number[]): void {
  if (ids.length === 0) return;
  const ui = useUI.getState();
  if (!ui.selected.some((id) => ids.includes(id))) return;
  for (const handle of expungeHandlers) if (handle(ids)) return;
  ui.select([], null);
}

/** sourceKey is the sidebar key of a source (lib/mailboxTree.ts). */
export function sourceKey(s: Source): string {
  switch (s.kind) {
    case "smart":
      return `smart:${s.id}`;
    case "allInboxes":
      return "all-inboxes";
    case "role":
      return `role:${s.role}`;
    case "flagged":
      return "flagged";
    case "flagColor":
      return `flag:${s.color}`;
    case "vips":
      return "vips";
    case "vip":
      return s.key;
    case "mailbox":
      return `mailbox:${s.mailboxId}`;
  }
}

/** sourceTitle names a source as the toolbar titles it: "All Inboxes", a
 *  mailbox's sidebar label, a smart mailbox's name; "" for one not loaded. */
export function sourceTitle(
  s: Source,
  mail: Pick<MailState, "accounts" | "mailboxes" | "vips" | "smarts"> & { flagNames?: readonly string[] },
): string {
  switch (s.kind) {
    case "smart":
      return mail.smarts.find((smart) => smart.id === s.id)?.name ?? "";
    case "allInboxes":
      return "All Inboxes";
    case "role":
      return buildSidebar(mail.accounts, mail.mailboxes)[0]?.items.find((i) => i.key === `role:${s.role}`)?.label ?? "";
    case "flagged":
      return "Flagged";
    case "flagColor":
      return flagLabel(s.color, mail.flagNames);
    case "vips":
      return "VIPs";
    case "vip":
      return vipGroups(mail.vips).find((group) => group.key === s.key)?.label ?? "";
    case "mailbox": {
      const label = buildSidebar(mail.accounts, mail.mailboxes)
        .flatMap((section) => section.items)
        .find((i) => i.mailboxId === s.mailboxId)?.label;
      return label ?? mail.mailboxes.find((mb) => mb.id === s.mailboxId)?.name ?? "";
    }
  }
}

/** UNIFIED_ROLES are the roles a unified source can show (lib/mailboxTree.ts). */
const UNIFIED_ROLES: readonly MailboxRole[] = ["drafts", "sent", "junk", "trash", "archive"];

/** sourceFromKey parses a sidebar key; null for keys that are not sources. */
export function sourceFromKey(key: string, vips: Vip[] = []): Source | null {
  if (key === "all-inboxes") return { kind: "allInboxes" };
  if (key === "flagged") return { kind: "flagged" };
  if (key === "vips") return { kind: "vips" };
  const color = /^flag:([1-7])$/.exec(key);
  if (color) return { kind: "flagColor", color: Number(color[1]) };
  const group = vipGroups(vips).find((group) => group.key === key);
  if (group) return { kind: "vip", key: group.key, addresses: group.addresses };
  const role = UNIFIED_ROLES.find((r) => key === `role:${r}`);
  if (role) return { kind: "role", role };
  const smart = /^smart:(\d+)$/.exec(key);
  if (smart) return { kind: "smart", id: Number(smart[1]) };
  const m = /^(?:mailbox|favorite):(\d+)$/.exec(key);
  return m ? { kind: "mailbox", mailboxId: Number(m[1]) } : null;
}

/** sourceQuery is the view query of a source. */
export function sourceQuery(s: Source, conversations: boolean): ViewQuery {
  const threads = conversations ? { threads: true } : {};
  switch (s.kind) {
    case "smart":
      return { smartMailboxId: s.id, ...threads };
    case "allInboxes":
      return { role: "inbox", ...threads };
    case "role":
      return { role: s.role, ...threads };
    case "flagged":
      return { flagged: true, ...threads };
    case "flagColor":
      return {
        conditions: { match: "all", conditions: [{ field: "color", op: "is", value: String(s.color) }] },
        ...threads,
      };
    case "vips":
      return { conditions: { match: "all", conditions: [{ field: "vip", op: "is", value: "true" }] }, ...threads };
    case "vip":
      return {
        conditions: { match: "any", conditions: s.addresses.map((value) => ({ field: "from", op: "is", value })) },
        ...threads,
      };
    case "mailbox":
      return { mailboxId: s.mailboxId, ...threads };
  }
}

function filterQuery(filter: ListFilter = "all"): ViewQuery {
  switch (filter) {
    case "all":
      return {};
    case "unread":
      return { unread: true };
    case "flagged":
      return { flagged: true };
    case "attachments":
      return { hasAttachments: true };
    case "toMe":
    case "ccMe":
    case "vips": {
      const field = filter === "toMe" ? "tome" : filter === "ccMe" ? "ccme" : "vip";
      return { filter: { match: "all", conditions: [{ field, op: "is", value: "true" }] } };
    }
  }
}

/** listQuery is the view query the list shows for the UI state. */
export function listQuery(
  ui: Pick<UIState, "source" | "search" | "searchScope" | "conversations"> &
    Partial<Pick<UIState, "listFilter" | "sort" | "ascending">>,
): ViewQuery {
  const sort = ui.sort ?? "date";
  const order: ViewQuery =
    sort === "date" && !ui.ascending ? {} : { sort, ...(ui.ascending ? { ascending: true } : {}) };
  const filter = { ...filterQuery(ui.listFilter), ...order };
  const base = { ...sourceQuery(ui.source, ui.conversations), ...filter };
  if (ui.search === "") return base;
  if (ui.searchScope === "all")
    return ui.conversations ? { text: ui.search, threads: true, ...filter } : { text: ui.search, ...filter };
  return { ...base, text: ui.search };
}
