// The modular main window, shared pane resizing and keyboard dispatch.

import { type RefObject, useEffect, useLayoutEffect, useRef } from "react";
import { useClient } from "../data/session";
import { clearExpungedSelection, type Pane, sourceTitle, useMail, useUI } from "../data/stores";
import { useView } from "../data/useView";
import type { ViewModel } from "../data/view";
import { useNotify } from "../features/calendar/NotifySheet";
import { FilterBar } from "../features/list/FilterBar";
import { SortMenu } from "../features/list/SortMenu";
import { type QuoteSelection, readQuoteSelection } from "../features/reader/quoteSelection";
import { searchCoverage, searchedAccounts } from "../features/search/coverage";
import { ScopeBar } from "../features/search/SearchField";
import { ModuleTabs } from "../features/sidebar/ModuleTabs";
import { messageActionButtons, type ToolbarNarrow } from "../features/toolbar/Toolbar";
import { addDays, appLocale, step } from "../lib/calendarDates";
import { type Command, commandFor } from "../lib/keymap";
import { panePercent } from "../lib/panes";
import type { Client } from "../rpc/gen/api";
import { printPage } from "../shell/print";
import { Splitter } from "../ui/Splitter";
import { activityAvailable, openActivity } from "./activity";
import { watchAnnouncements } from "./announce";
import { type CalendarHandle, CalendarModule } from "./CalendarModule";
import { compose, getMail, toggleFlag, toggleRead } from "./commands";
import { useComposeOpening } from "./compose";
import { watchBadge, watchMainWindowClose, watchShellCommands } from "./desktop";
import { watchDraftSelection } from "./draftSelection";
import { FirstRun, useOpenSettingsOnFirstRun } from "./FirstRun";
import { KeptCopies } from "./KeptCopies";
import { ListContainer, type ListHandle } from "./ListContainer";
import { MailActionFeedback } from "./MailActionFeedback";
import { MailConnectionStatus } from "./MailConnectionStatus";
import { listTargets, runMailAction, runSpamAction, undoMailAction, useMailAction } from "./mailActions";
import { calendarPane, isNarrow, narrowPane, peoplePane, tasksPane, useNarrow } from "./narrow";
import { UndoToasts } from "./OutboxContainer";
import { newEventAt, openEvent } from "./openEvent";
import { watchMailto } from "./openMailto";
import { watchOpenRequests } from "./openMessage";
import { PaletteContainer } from "./PaletteContainer";
import { type PeopleHandle, PeopleModule, peopleCommand } from "./PeopleModule";
import { undoPim, watchRestores } from "./pimUndo";
import { ReaderContainer, type ReaderHandle } from "./ReaderContainer";
import { RefusedNotices } from "./RefusedNotices";
import { openReminders, watchOccurrenceRequests, watchReminders } from "./reminders";
import { SidebarContainer } from "./SidebarContainer";
import { SmartSheetContainer } from "./SmartSheetContainer";
import { openSettings } from "./settings";
import { type TasksHandle, tasksCommand } from "./TasksModule";
import { TasksPanel } from "./TasksPanel";
import { ToDoBarContainer } from "./ToDoBarContainer";
import { ToolbarContainer, useListQuery } from "./ToolbarContainer";
import { checkTaskClose } from "./taskClose";
import { type CalendarData, useCalendar } from "./useCalendar";
import { type PeopleData, usePeople } from "./usePeople";
import { type TasksData, useTasks } from "./useTasks";

/** MODULES are the window's modules, in module order. */
const MODULES = ["mail", "calendar", "people", "tasks"] as const;

const SIDEBAR = { min: 160, max: 320 };
const LIST = { min: 280, max: 560 };
const READER_MIN = 360;
const clamp = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v));

function inTextField(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return target.isContentEditable || target.tagName === "INPUT" || target.tagName === "TEXTAREA";
}

interface PointerMailFocus {
  target: Element;
  pane: Pane;
  protectDelete: boolean;
  deletePress?: { key: string; selection: readonly number[]; repeated: boolean };
}

interface WindowHandles {
  undoCalendar: () => void;
  list: RefObject<ListHandle | null>;
  reader: RefObject<ReaderHandle | null>;
  people: RefObject<PeopleHandle | null>;
  calendar: RefObject<CalendarHandle | null>;
  tasks: RefObject<TasksHandle | null>;
  search: RefObject<HTMLInputElement | null>;
  sidebar: RefObject<HTMLDivElement | null>;
  messageActions: RefObject<HTMLDivElement | null>;
  pointerMailFocus: RefObject<PointerMailFocus | null>;
}

function focusMailPane(handles: WindowHandles, pane: Pane) {
  useUI.getState().setFocus(pane);
  if (pane === "reader") handles.reader.current?.focus();
  else if (pane === "list") handles.list.current?.focus();
  else handles.sidebar.current?.querySelector<HTMLElement>("[tabindex='0'],button")?.focus();
}

function visibleMailPane(): Pane {
  const ui = useUI.getState();
  const pane = narrowPane(ui.mailboxesOpen, ui.selected);
  return pane === "mailboxes" ? "sidebar" : pane;
}

// modulePane is the pane the current module shows that takes the keyboard.
// A narrow window shows one pane at a time, so that is the pane that appears;
// a wide one returns to the pane it last had there, unless its sidebar is hidden.
function modulePane(narrow: boolean): Pane {
  const ui = useUI.getState();
  if (ui.module === "people" && ui.peopleEditing !== null) return "reader";
  if (narrow) {
    if (ui.module === "calendar") {
      const pane = calendarPane(ui.calendarsOpen, ui.calendarSelected);
      return pane === "calendars" ? "sidebar" : pane === "day" ? "list" : "reader";
    }
    if (ui.module === "people") {
      const pane = peoplePane(ui.booksOpen, ui.peopleSelected, ui.peopleEditing);
      return pane === "books" ? "sidebar" : pane === "people" ? "list" : "reader";
    }
    if (ui.module === "tasks") {
      const pane = tasksPane(ui.taskListsOpen, ui.tasksSelected);
      return pane === "taskLists" ? "sidebar" : pane === "tasks" ? "list" : "reader";
    }
    return visibleMailPane();
  }
  const pane =
    ui.module === "tasks"
      ? ui.tasksFocus
      : ui.module === "calendar"
        ? ui.calendarFocus
        : ui.module === "people"
          ? ui.peopleFocus
          : ui.focus;
  return pane === "sidebar" && !ui.sidebarVisible ? "list" : pane;
}

// focusModulePane puts the keyboard in the pane the current module shows.
function focusModulePane(handles: WindowHandles, narrow: boolean) {
  const ui = useUI.getState();
  const pane = modulePane(narrow);
  if (ui.module === "tasks") {
    ui.setTasksFocus(pane);
    handles.tasks.current?.focus(pane);
  } else if (ui.module === "calendar") {
    ui.setCalendarFocus(pane);
    handles.calendar.current?.focus(pane);
  } else if (ui.module === "people") {
    ui.setPeopleFocus(pane);
    handles.people.current?.focus(pane);
  } else {
    focusMailPane(handles, pane);
  }
}

function focusPane(handles: WindowHandles, direction: 1 | -1) {
  const ui = useUI.getState();
  const panes: Pane[] = ui.sidebarVisible ? ["sidebar", "list", "reader"] : ["list", "reader"];
  const focus =
    ui.module === "tasks"
      ? ui.tasksFocus
      : ui.module === "calendar"
        ? ui.calendarFocus
        : ui.module === "people"
          ? ui.peopleFocus
          : ui.focus;
  const index = panes.indexOf(focus);
  let next = panes[(index + direction + panes.length) % panes.length] ?? "list";
  const actions = ui.module === "mail" ? handles.messageActions.current : null;
  if (actions) {
    const narrow = isNarrow();
    const active = document.activeElement;
    const buttons = messageActionButtons(actions);
    const inside = actions.contains(active);
    // WebKit can retain pointer modality when Tab moves focus through script.
    if (inside) {
      const at = active instanceof HTMLButtonElement ? buttons.indexOf(active) : -1;
      const sibling = at === -1 ? undefined : buttons[at + direction];
      if (sibling) {
        sibling.focus({ focusVisible: true });
        return;
      }
      next = narrow ? visibleMailPane() : direction === 1 ? (panes[0] ?? "list") : "reader";
    } else if (narrow || (direction === 1 ? focus === "reader" : focus === panes[0])) {
      const entry = direction === 1 ? buttons[0] : buttons.at(-1);
      if (entry) {
        entry.focus({ focusVisible: true });
        return;
      }
    }
  }
  if (ui.module === "tasks") {
    ui.setTasksFocus(next);
    handles.tasks.current?.focus(next);
  } else if (ui.module === "calendar") {
    ui.setCalendarFocus(next);
    handles.calendar.current?.focus(next);
  } else if (ui.module === "people") {
    ui.setPeopleFocus(next);
    handles.people.current?.focus(next);
  } else {
    focusMailPane(handles, next);
  }
}

// These Mail commands act once for a held key. Delete has its own guard
// below, including the focus restored after a toolbar click.
const ONE_PER_PRESS: ReadonlySet<Command> = new Set(["archive", "junk", "toggleRead", "toggleFlag"]);

const MAIL_SELECTION_ACTIONS = [
  "delete",
  "open",
  "archive",
  "junk",
  "toggleRead",
  "toggleFlag",
  "reply",
  "replyAll",
  "forward",
  "redirect",
] as const satisfies readonly Command[];

// A toolbar control or menu does not lend its keys to the last Mail pane
// or the current selection. Undo isn't selection-based: it uses history.
const MAIL_PANE_COMMANDS: ReadonlySet<Command> = new Set([
  ...MAIL_SELECTION_ACTIONS,
  "previous",
  "next",
  "extendPrevious",
  "extendNext",
  "first",
  "last",
  "selectAll",
  "pageDown",
  "pageUp",
  "contextMenu",
  "print",
  "rawSource",
  "allHeaders",
]);

// Open reader controls suppress writes and Compose, not reader navigation.
const MAIL_HEADER_ACTIONS: ReadonlySet<Command> = new Set([...MAIL_SELECTION_ACTIONS, "compose", "undo"]);

function mailCommand(
  command: Command,
  client: Client,
  model: ViewModel | null,
  handles: WindowHandles,
  quote?: QuoteSelection | null,
) {
  const ui = useUI.getState();
  const { accounts, mailboxes } = useMail.getState();
  const ids = ui.sorting ? [] : ui.selected;
  switch (command) {
    case "undo":
      void undoMailAction(client);
      break;
    case "escape":
      if (ui.search === "" && ui.searchDraft === "") return false;
      ui.clearSearch();
      break;
    case "getMail":
      void getMail(
        client,
        accounts.map((account) => account.id),
      );
      break;
    case "toggleRead":
      void toggleRead(client, model, ids);
      break;
    case "toggleFlag":
      void toggleFlag(client, model, ids);
      break;
    case "archive":
      void runMailAction(client, listTargets(model, ids), { kind: "archive" });
      break;
    case "junk":
      void runSpamAction(client, model, ids, ui.source, mailboxes);
      break;
    case "redirect":
      return handles.list.current?.command("redirect") ?? false;
    case "print":
      if (ids.length !== 1) return false;
      printPage();
      break;
    case "rawSource":
    case "allHeaders":
      if (ids.length !== 1) return false;
      handles.reader.current?.more(command === "rawSource" ? "source" : "headers");
      break;
    case "pageDown":
    case "pageUp":
      if (ui.focus === "sidebar") return false;
      handles.reader.current?.page(command === "pageDown" ? 1 : -1);
      break;
    case "compose":
    case "reply":
    case "replyAll":
    case "forward":
      void compose(client, command, ids, quote === undefined ? readQuoteSelection() : quote).catch((err: unknown) =>
        console.warn("compose", err),
      );
      break;
    default:
      return ui.focus === "list" && (handles.list.current?.command(command) ?? false);
  }
  return true;
}

function moduleCommand(command: Command, client: Client, people: PeopleData) {
  const ui = useUI.getState();
  if (command === "showTasks") ui.setModule("tasks");
  else if (command === "showCalendar") ui.setModule("calendar");
  else if (command === "showPeople") ui.setModule("people");
  else if (command === "allInboxes") {
    ui.setModule("mail");
    ui.setSource({ kind: "allInboxes" });
  } else if (command === "undo") {
    void undoPim(client, "people").catch((err: unknown) => console.warn("undo people", err));
  } else if (command === "escape") ui.clearPeopleSearch();
  else if (command === "compose") {
    // The tray can also dispatch Compose, bypassing the editing keyboard guard.
    if (ui.peopleEditing === null && people.writableBooks.length > 0) ui.editContact("new");
  } else return ui.peopleFocus === "list" && peopleCommand(command, people.people);
  return true;
}

function canCreateEvent(data: CalendarData): boolean {
  return data.sections.some((section) => section.calendars.some((calendar) => !calendar.readOnly));
}

function newCalendarEvent(data: CalendarData) {
  const date = useUI.getState().calendarDate || data.today;
  void openEvent(newEventAt(date, data.today, data.now, data.timeZone)).catch((err: unknown) =>
    console.warn("new event", err),
  );
}

function calendarCommand(command: Command, frame: CalendarData, handles: WindowHandles): boolean {
  const ui = useUI.getState();
  const date = ui.calendarDate || frame.today;
  switch (command) {
    case "undo":
      handles.undoCalendar();
      break;
    case "compose":
      if (!canCreateEvent(frame)) return false;
      newCalendarEvent(frame);
      break;
    case "delete":
      if (!ui.calendarSelected) return false;
      return handles.calendar.current?.remove() ?? false;
    case "dayView":
      ui.setCalendarView("day");
      break;
    case "weekView":
      ui.setCalendarView("week");
      break;
    case "monthView":
      ui.setCalendarView("month");
      break;
    case "today":
      ui.setCalendarDate(frame.today);
      break;
    case "previousPeriod":
    case "nextPeriod":
      ui.setCalendarDate(step(ui.calendarView, date, command === "previousPeriod" ? -1 : 1));
      break;
    case "left":
    case "right":
      if (ui.calendarFocus !== "list" || ui.calendarSearch !== "") return false;
      ui.setCalendarDate(addDays(date, command === "left" ? -1 : 1));
      break;
    case "previous":
    case "next": {
      // The results are a list with its own keys.
      if (ui.calendarFocus !== "list" || ui.calendarSearch !== "") return false;
      const direction = command === "previous" ? -1 : 1;
      if (ui.calendarView === "month") ui.setCalendarDate(addDays(date, direction * 7));
      else handles.calendar.current?.scroll(direction);
      break;
    }
    case "open":
      if (ui.calendarFocus !== "list" || ui.calendarSearch !== "") return false;
      if (ui.calendarSelected && handles.calendar.current?.edit()) return true;
      ui.setCalendarDate(date);
      ui.setCalendarView("day");
      break;
    case "escape":
      // The search first, then the selection.
      if (ui.calendarSearchOpen || ui.calendarSearch !== "" || ui.calendarSearchDraft !== "") ui.clearCalendarSearch();
      else ui.selectOccurrence(null);
      break;
    default:
      return false;
  }
  return true;
}

/**
 * runCommand does what a command does in the module shown, as the keys and
 * the command palette both ask (docs/specs/ui.md, Command palette). It
 * returns whether the window acted: a command that acted stops the key's
 * own effect (preventDefault).
 */
function runCommand(
  command: Command,
  client: Client,
  handles: WindowHandles,
  model: ViewModel | null,
  people: PeopleData,
  calendar: CalendarData,
  tasks: TasksData,
  quote?: QuoteSelection | null,
): boolean {
  const ui = useUI.getState();
  if (command === "palette") {
    ui.openPalette(true, readQuoteSelection());
    return true;
  }
  if (command === "find" && ui.module === "mail") {
    // Ctrl+F finds in the message shown while one shows; the reader says
    // whether it acted (ADR-0052). Without one, Ctrl+F has the search
    // field's meaning, below.
    if (handles.reader.current?.find()) return true;
  }
  if (command === "focusSearch" || command === "find") {
    // Tasks has no search field: the key does nothing there.
    if (ui.module === "tasks") return false;
    // Calendar's opens first, and takes the keyboard as it appears; a
    // narrow window has none.
    if (ui.module === "calendar") {
      if (command === "find" || isNarrow()) return false;
      if (!ui.calendarSearchOpen && ui.calendarSearch === "") {
        ui.openCalendarSearch();
        return true;
      }
    }
    handles.search.current?.focus();
    handles.search.current?.select();
    return true;
  }
  if (command === "toggleSidebar") {
    ui.toggleSidebar();
    return true;
  }
  if (command === "nextPane" || command === "previousPane") {
    focusPane(handles, command === "nextPane" ? 1 : -1);
    return true;
  }
  if (command === "reminders") {
    // The due reminders, on the user's ask: the window also opens by itself when one is due.
    void openReminders().catch((err: unknown) => console.warn("reminders", err));
    return true;
  }
  if (command === "activity") {
    // The activity window is the desktop app's; elsewhere the command does nothing.
    if (!activityAvailable()) return false;
    void openActivity().catch((err: unknown) => console.warn("activity", err));
    return true;
  }
  if (command === "settings") {
    void openSettings().catch((err: unknown) => console.warn("settings", err));
    return true;
  }
  if (
    command === "showTasks" ||
    command === "showCalendar" ||
    command === "showPeople" ||
    command === "allInboxes" ||
    ui.module === "people"
  )
    return moduleCommand(command, client, people);
  if (ui.module === "tasks") return tasksCommand(command, tasks, handles.tasks.current);
  if (ui.module === "calendar") return calendarCommand(command, calendar, handles);
  return mailCommand(command, client, model, handles, quote);
}

function useWindowEvents(
  handles: WindowHandles,
  model: ViewModel | null,
  people: PeopleData,
  calendar: CalendarData,
  tasks: TasksData,
  calendarUndoPending: () => boolean,
) {
  const client = useClient();
  const { calendar: calendarHandle, tasks: taskHandle } = handles;
  useEffect(
    () =>
      watchOpenRequests(client, () => {
        const ui = useUI.getState();
        return (
          ui.module !== "mail" &&
          !(ui.module === "people" && ui.peopleEditing !== null) &&
          // A modal sheet already owns the window's keys, even if the
          // notification took focus away from the sheet's controls.
          !document.querySelector('[aria-modal="true"]') &&
          !(ui.module === "calendar" && (calendarUndoPending() || calendarHandle.current?.hasPendingChange())) &&
          !(ui.module === "tasks" && taskHandle.current?.hasUnsaved())
        );
      }),
    [client, calendarHandle, taskHandle, calendarUndoPending],
  );
  useEffect(() => watchMailto(client), [client]);
  useEffect(() => watchAnnouncements(client), [client]);
  const { people: peopleHandle } = handles;
  const { drafts } = tasks;
  useLayoutEffect(
    () => watchMainWindowClose(() => checkTaskClose(client, drafts, () => peopleHandle.current?.requestClose())),
    [client, drafts, peopleHandle],
  );
  useEffect(() => watchReminders(client), [client]);
  useEffect(() => watchRestores(), []);
  useEffect(() => watchBadge(), []);
  useLayoutEffect(() => watchOccurrenceRequests(), []);
  // Install input handlers at commit: the visible window must already be
  // ready for keys and occurrence requests before passive data effects run.
  useLayoutEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const ui = useUI.getState();
      // A sheet has the window's keys, and so does the palette it opened.
      if (ui.palette || ui.smartSheet || useMailAction.getState().confirm) return;
      const field = inTextField(event.target);
      const command = commandFor(
        event,
        field &&
          !(
            (ui.module === "people" && ["f", "n"].includes(event.key.toLowerCase())) ||
            ((ui.module === "tasks" || ui.module === "calendar") && event.key.toLowerCase() === "n")
          ),
      );
      if (!command) return;
      if (ui.module === "mail" && event.target instanceof Element) {
        const inMenu = event.target.closest('[role="menu"]') !== null;
        const inActions = handles.messageActions.current?.contains(event.target);
        // The page menu already handled its own navigation and activation.
        if (inMenu && event.defaultPrevented) return;
        if (inActions && command === "escape") {
          focusMailPane(handles, isNarrow() ? visibleMailPane() : "reader");
          event.preventDefault();
          return;
        }
        const button = event.target.closest("button");
        const toolbarButton = button?.closest('[role="toolbar"][aria-label="Toolbar"]');
        if (
          (MAIL_PANE_COMMANDS.has(command) && (inMenu || inActions || toolbarButton)) ||
          (MAIL_HEADER_ACTIONS.has(command) && handles.reader.current?.blocksMailActionsAt(event.target))
        ) {
          // Plain Enter and Space still activate a focused button natively.
          if (
            !inMenu &&
            !inActions &&
            button &&
            (command === "open" || command === "pageDown") &&
            !event.ctrlKey &&
            !event.altKey
          )
            return;
          event.preventDefault();
          return;
        }
      }
      if (ui.module === "mail" && command === "delete") {
        const pointer = handles.pointerMailFocus.current;
        if (pointer?.protectDelete && pointer.target === event.target && ui.focus === "list") {
          // Restoring focus from the toolbar must not turn a held key into
          // Delete in the list. Wait for a fresh tap; the first keydown of a
          // hold looks like a tap until the key repeats or is released.
          event.preventDefault();
          if (!event.repeat) pointer.deletePress = { key: event.key, selection: ui.selected, repeated: false };
          else if (pointer.deletePress) pointer.deletePress.repeated = true;
          return;
        }
        if (event.repeat) return;
      }
      if (ui.module === "mail" && event.repeat && ONE_PER_PRESS.has(command)) {
        event.preventDefault();
        return;
      }
      if (ui.module === "people" && ui.peopleEditing !== null) {
        // Keep native editing, form submission and Tab navigation in the editor.
        if (command !== "undo" && (event.ctrlKey || event.metaKey || event.altKey)) event.preventDefault();
        return;
      }
      if (runCommand(command, client, handles, model, people, calendar, tasks)) event.preventDefault();
    };
    const onKeyUp = (event: KeyboardEvent) => {
      const pointer = handles.pointerMailFocus.current;
      const press = pointer?.deletePress;
      if (!pointer || !press || event.key !== press.key) return;
      pointer.deletePress = undefined;
      const ui = useUI.getState();
      if (
        !press.repeated &&
        commandFor(event, false) === "delete" &&
        event.target === pointer.target &&
        ui.module === "mail" &&
        ui.focus === "list" &&
        press.selection === ui.selected &&
        !ui.palette &&
        !ui.smartSheet &&
        !useMailAction.getState().confirm
      ) {
        pointer.protectDelete = false;
        if (mailCommand("delete", client, model, handles)) event.preventDefault();
      }
    };
    const onFocus = (event: FocusEvent) => {
      const pointer = handles.pointerMailFocus.current;
      if (pointer && event.target !== pointer.target && event.target instanceof Element) {
        // The page menu borrows the pane's focus while it's open.
        if (!event.target.closest('[role="menu"]')) handles.pointerMailFocus.current = null;
      }
    };
    const onBlur = () => {
      if (handles.pointerMailFocus.current) handles.pointerMailFocus.current.deletePress = undefined;
    };
    window.addEventListener("blur", onBlur);
    window.addEventListener("keydown", onKey);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("focusin", onFocus);
    return () => {
      window.removeEventListener("blur", onBlur);
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("focusin", onFocus);
    };
  }, [client, handles, model, people, calendar, tasks]);
  // The tray's menu asks for commands as the keys do.
  useEffect(
    () => watchShellCommands((command) => void runCommand(command, client, handles, model, people, calendar, tasks)),
    [client, handles, model, people, calendar, tasks],
  );
  useEffect(() => {
    const block = (event: MouseEvent) => {
      if (!inTextField(event.target)) event.preventDefault();
    };
    window.addEventListener("contextmenu", block);
    return () => window.removeEventListener("contextmenu", block);
  }, []);
}

function usePaneWidths() {
  const ui = useUI();
  const dragStart = useRef({ sidebar: ui.sidebarWidth, list: ui.listWidth });
  const width = typeof window === "undefined" ? 1200 : window.innerWidth;
  const resizeSidebar = (delta: number) =>
    ui.setWidths({ sidebarWidth: clamp(dragStart.current.sidebar + delta, SIDEBAR.min, SIDEBAR.max) });
  const resizeList = (delta: number) =>
    ui.setWidths({
      listWidth: clamp(
        dragStart.current.list + delta,
        LIST.min,
        Math.min(LIST.max, width - READER_MIN - (ui.sidebarVisible ? ui.sidebarWidth : 0)),
      ),
    });
  const endDrag = () => {
    dragStart.current = { sidebar: useUI.getState().sidebarWidth, list: useUI.getState().listWidth };
  };
  return { resizeSidebar, resizeList, endDrag };
}

function MailScope() {
  const client = useClient();
  const ui = useUI();
  const { accounts, mailboxes, vips, settings, smarts } = useMail();
  const source = ui.source;
  const label =
    source.kind === "mailbox"
      ? (mailboxes.find((mailbox) => mailbox.id === source.mailboxId)?.name ?? "Mailbox")
      : sourceTitle(source, { accounts, mailboxes, vips, smarts, flagNames: settings?.flagNames }) || "Flagged";
  if (ui.search === "") return null;
  // The search covers the current mailbox's account when it looks at the
  // current mailbox, else every account (docs/specs/ui.md, Search coverage).
  const searched = searchedAccounts(
    accounts,
    ui.searchScope === "source" && source.kind === "mailbox"
      ? mailboxes.find((mailbox) => mailbox.id === source.mailboxId)?.accountId
      : undefined,
  );
  return (
    <ScopeBar
      scopes={[
        { key: "all", label: "All Mailboxes" },
        { key: "source", label },
      ]}
      selected={ui.searchScope}
      coverage={searchCoverage(searched, new Date(), appLocale(navigator.language))}
      onSave={() => {
        const text = ui.search;
        const restriction =
          ui.searchScope === "source"
            ? source.kind === "mailbox"
              ? { mailboxId: source.mailboxId }
              : source.kind === "allInboxes"
                ? { role: "inbox" as const }
                : source.kind === "role"
                  ? { role: source.role }
                  : {}
            : {};
        void client.smart
          .fromSearch({ text, ...restriction })
          .then((conditions) => {
            ui.openSmartSheet({
              mode: "new",
              initial: { name: text, conditions, includeTrash: true, includeSent: true },
            });
          })
          .catch((err: unknown) => console.warn("save search", err));
      }}
      onSelect={(key) => ui.setSearchScope(key === "source" ? "source" : "all")}
    />
  );
}

function ListHeader({ list }: { list: WindowHandles["list"] }) {
  const ui = useUI();
  return (
    <div className="flex h-[32px] shrink-0 items-center border-b border-separator bg-window pr-3">
      <div className="flex min-w-0 flex-1 [&>div]:border-b-0">
        <FilterBar filter={ui.listFilter} onChange={ui.setListFilter} />
      </div>
      <SortMenu
        sort={ui.sort}
        ascending={ui.ascending}
        conversations={ui.conversations}
        contactPhotos={ui.contactPhotos}
        onSort={ui.setSort}
        onAscending={ui.setAscending}
        onOrderChosen={() => {
          // Don't give the list shortcuts that weren't already scoped to it.
          const { focus, selected } = useUI.getState();
          if (focus === "list" && selected.length === 1) {
            list.current?.focus({ preventScroll: true, focusVisible: true });
          }
        }}
        onConversations={ui.setConversations}
        onContactPhotos={ui.setContactPhotos}
      />
    </div>
  );
}

function MailPanes(props: {
  tasks: TasksData;
  handles: WindowHandles;
  model: ViewModel | null;
  widths: ReturnType<typeof usePaneWidths>;
}) {
  const ui = useUI();
  return (
    <div className="flex min-h-0 flex-1">
      {ui.sidebarVisible && (
        <>
          <div ref={props.handles.sidebar} className="h-full shrink-0" style={{ width: ui.sidebarWidth }}>
            <SidebarContainer />
          </div>
          <Splitter
            orientation="vertical"
            label="Resize sidebar"
            value={panePercent(ui.sidebarWidth)}
            onStart={props.widths.endDrag}
            onMove={props.widths.resizeSidebar}
            onEnd={props.widths.endDrag}
          />
        </>
      )}
      <div className="flex h-full shrink-0 flex-col" style={{ width: ui.listWidth }}>
        <ListHeader list={props.handles.list} />
        <div className="min-h-0 flex-1">
          <ListContainer ref={props.handles.list} model={props.model} />
        </div>
      </div>
      <Splitter
        orientation="vertical"
        label="Resize message list"
        value={panePercent(ui.listWidth)}
        onStart={props.widths.endDrag}
        onMove={props.widths.resizeList}
        onEnd={props.widths.endDrag}
      />
      <div className="h-full min-w-0 flex-1">
        <ReaderContainer ref={props.handles.reader} />
      </div>
      {ui.todoBar && <ToDoBarContainer tasks={props.tasks} />}
    </div>
  );
}

// A narrow window's Mail shows one pane at a time (docs/specs/ui.md,
// Narrow windows): Mailboxes or the message over the list, which stays
// mounted, and inert, under them, so it keeps its place.
function NarrowMailPanes(props: { handles: WindowHandles; model: ViewModel | null }) {
  const ui = useUI();
  const pane = narrowPane(ui.mailboxesOpen, ui.selected);
  return (
    <div className="relative flex min-h-0 flex-1 flex-col" data-narrow-pane={pane}>
      <div className="flex min-h-0 flex-1 flex-col" inert={pane !== "list"}>
        <ListHeader list={props.handles.list} />
        <div className="min-h-0 flex-1">
          <ListContainer ref={props.handles.list} model={props.model} />
        </div>
      </div>
      {pane === "mailboxes" && (
        <div ref={props.handles.sidebar} className="absolute inset-0 z-10 bg-sidebar">
          <SidebarContainer modules={false} />
        </div>
      )}
      <div className={pane === "reader" ? "absolute inset-0 z-10 bg-window" : "hidden"}>
        <ReaderContainer ref={props.handles.reader} />
      </div>
    </div>
  );
}

/** closeMessage takes a narrow window from the message back to its list. */
function closeMessage() {
  useUI.getState().select([], null);
}

/** dayTitle names a calendar date, YYYY-MM-DD: "Monday, October 19", or with short, "Mon, Oct 19". */
function dayTitle(date: string, locale: string, short = false): string {
  const style = short ? "short" : "long";
  return new Intl.DateTimeFormat(locale, { weekday: style, month: style, day: "numeric", timeZone: "UTC" }).format(
    new Date(date),
  );
}

const noBack = () => {};

// A narrow window's toolbar for the module shown (docs/specs/ui.md, Narrow
// windows): each module's pane, what Back returns to, and its title.
function useNarrowToolbar(
  narrow: boolean,
  calendar: CalendarData,
  people: PeopleData,
  tasks: TasksData,
): ToolbarNarrow | undefined {
  const ui = useUI();
  if (!narrow) return undefined;
  switch (ui.module) {
    case "calendar": {
      const pane = calendarPane(ui.calendarsOpen, ui.calendarSelected);
      const day = calendar.date;
      if (pane === "calendars") return { pane, onBack: noBack };
      if (pane === "day")
        return { pane, back: "Calendars", title: dayTitle(day, calendar.locale), onBack: () => ui.openCalendars(true) };
      return { pane, back: dayTitle(day, calendar.locale, true), onBack: () => ui.selectOccurrence(null) };
    }
    case "people": {
      const pane = peoplePane(ui.booksOpen, ui.peopleSelected, ui.peopleEditing);
      // A contact editor closes with its own Done or Cancel.
      if (pane === "books" || ui.peopleEditing !== null) return { pane, onBack: noBack };
      if (pane === "people") return { pane, back: "Address Books", onBack: () => ui.openBooks(true) };
      const list = ui.peopleBook === "all" ? "All Contacts" : (people.books[ui.peopleBook]?.name ?? "Contacts");
      return { pane, back: list, onBack: () => ui.selectPerson(null) };
    }
    case "tasks": {
      const pane = tasksPane(ui.taskListsOpen, ui.tasksSelected);
      if (pane === "taskLists") return { pane, onBack: noBack };
      if (pane === "tasks") return { pane, back: "Lists", onBack: () => ui.openTaskLists(true) };
      return { pane, back: tasks.title, onBack: () => ui.selectTask(null) };
    }
  }
  const pane = narrowPane(ui.mailboxesOpen, ui.selected);
  const onBack = pane === "reader" ? closeMessage : () => ui.openMailboxes(true);
  return { pane, onBack };
}

// Keep a newly revealed selection until its matching Mail view has opened.
function useMailModel(client: Client) {
  const query = useListQuery();
  const model = useView(query);
  useEffect(() => model?.ensure(0, 50), [model]);
  // Follow the store synchronously: a delta can arrive before the list
  // renders the user's new selection.
  useEffect(() => {
    if (!model) return;
    const watch = ({ selected, revealing }: ReturnType<typeof useUI.getState>) =>
      model.watchSelection(selected.length === 1 && revealing === null ? selected[0] : undefined);
    watch(useUI.getState());
    const unwatch = useUI.subscribe(watch);
    // Handle structural deltas before the list falls back to a neighbour.
    const unsubscribe = model.subscribe(clearExpungedSelection);
    return () => {
      unsubscribe();
      unwatch();
    };
  }, [model]);
  // A revealed older message may not be a row of the view at all.
  useEffect(
    () =>
      client.transport.onEvent((event) => {
        if (event.event === "message.removed") clearExpungedSelection(event.data.ids);
      }),
    [client],
  );

  const matches = model && JSON.stringify(model.query) === JSON.stringify(query);
  return matches && (model.ready || model.error !== null) ? model : null;
}

function ComposeOpeningFeedback() {
  const { pending, failed } = useComposeOpening();
  if (pending === 0 && !failed) return null;
  const notice = "rounded-lg border border-separator bg-toolbar px-3 py-2 text-sm shadow-popover";
  return (
    <div className="pointer-events-none fixed top-16 left-1/2 z-20 flex w-max max-w-[90vw] -translate-x-1/2 flex-col items-center gap-2">
      {pending > 0 && <output className={`${notice} text-secondary`}>Opening compose window…</output>}
      {failed && (
        <div className={`${notice} pointer-events-auto flex items-center gap-3`}>
          <p role="alert">Could not open the compose window.</p>
          <button
            type="button"
            aria-label="Dismiss compose error"
            className="text-accent"
            onClick={() => useComposeOpening.setState({ failed: false })}
          >
            Dismiss
          </button>
        </div>
      )}
    </div>
  );
}

/** MainWindow lays out the active module and owns Mail's view and People's data. */
export function MainWindow() {
  const client = useClient();
  const { track: trackUndo, isBusy: undoPending, sheet } = useNotify();
  const module = useUI((state) => state.module);
  const people = usePeople();
  const calendar = useCalendar();
  const tasks = useTasks();
  const model = useMailModel(client);
  useEffect(() => watchDraftSelection(client, model), [client, model]);
  const handles: WindowHandles = {
    undoCalendar: () => {
      void trackUndo((ask) => undoPim(client, "calendar", ask)).catch((err: unknown) =>
        console.warn("undo calendar", err),
      );
    },
    list: useRef<ListHandle>(null),
    reader: useRef<ReaderHandle>(null),
    people: useRef<PeopleHandle>(null),
    calendar: useRef<CalendarHandle>(null),
    tasks: useRef<TasksHandle>(null),
    search: useRef<HTMLInputElement>(null),
    sidebar: useRef<HTMLDivElement>(null),
    messageActions: useRef<HTMLDivElement>(null),
    pointerMailFocus: useRef<PointerMailFocus>(null),
  };
  const restoreMailFocus = (protectDelete: boolean) => {
    const { focus } = useUI.getState();
    const pane = isNarrow() ? visibleMailPane() : focus === "sidebar" && !handles.sidebar.current ? "list" : focus;
    focusMailPane(handles, pane);
    const target = document.activeElement;
    handles.pointerMailFocus.current = target && target !== document.body ? { target, pane, protectDelete } : null;
  };
  const widths = usePaneWidths();
  const narrow = useNarrow();
  const narrowToolbar = useNarrowToolbar(narrow, calendar, people, tasks);
  // A module switch lands the keyboard on the pane that appears, even
  // when the old control is gone. An open modal still owns its focus.
  const lastModule = useRef(module);
  useLayoutEffect(() => {
    if (lastModule.current === module) return;
    lastModule.current = module;
    if (document.querySelector('[aria-modal="true"]') !== null) return;
    focusModulePane(handles, narrow);
  });
  useLayoutEffect(() => {
    const pointer = handles.pointerMailFocus.current;
    if (module !== "mail" || !pointer) return;
    const paneGone = narrow
      ? pointer.pane !== visibleMailPane()
      : pointer.pane === "sidebar" && !handles.sidebar.current;
    if (!paneGone) return;
    // A toolbar click can hide the pane it returned to. Follow it to a
    // visible pane, unless the user has already moved focus elsewhere.
    const active = document.activeElement;
    if (active === pointer.target || active === document.body) restoreMailFocus(pointer.protectDelete);
  });
  const editingContact = useUI((state) => state.peopleEditing !== null);
  // The message bar acts on the selection: the message shown, or the list's.
  const selectedCount = useUI((state) => state.selected.length);
  const messageBar = (narrowToolbar?.pane === "reader" || narrowToolbar?.pane === "list") && selectedCount > 0;
  // A store with no account opens on account setup (docs/specs/ui.md, First
  // run): the welcome takes the modules' place, and the window opens the
  // settings window on Accounts itself, once.
  const firstRun = useMail((state) => state.accounts).length === 0;
  useOpenSettingsOnFirstRun(firstRun);
  useWindowEvents(handles, model, people, calendar, tasks, undoPending);
  return (
    <div className="flex h-full flex-col">
      <ToolbarContainer
        key={module}
        tasks={tasks}
        onNewTask={() => handles.tasks.current?.focusNewTask()}
        onNewEvent={canCreateEvent(calendar) ? () => newCalendarEvent(calendar) : undefined}
        people={people}
        calendarSearch={calendar.search}
        model={model}
        searchRef={handles.search}
        messageActionsRef={handles.messageActions}
        restoreMailFocus={restoreMailFocus}
        narrow={narrowToolbar}
      />
      {firstRun ? (
        <FirstRun />
      ) : (
        <>
          {module === "mail" && <MailConnectionStatus />}
          {module === "mail" && (!narrowToolbar || narrowToolbar.pane === "list") && <MailScope />}
          <TasksPanel active={module === "tasks"} handle={handles.tasks} data={tasks} {...widths} />
          {/* Keep the whole edit session, including the photo and any pending save, offscreen. */}
          {(module === "people" || editingContact) && (
            <div
              hidden={module !== "people"}
              inert={module !== "people"}
              className={module === "people" ? "flex min-h-0 flex-1 flex-col" : undefined}
            >
              <PeopleModule ref={handles.people} data={people} {...widths} />
            </div>
          )}
          {module === "calendar" ? (
            <CalendarModule ref={handles.calendar} data={calendar} {...widths} />
          ) : module !== "mail" ? null : narrow ? (
            <NarrowMailPanes handles={handles} model={model} />
          ) : (
            <MailPanes tasks={tasks} handles={handles} model={model} widths={widths} />
          )}
          {messageBar && (
            <ToolbarContainer
              part="bar"
              model={model}
              searchRef={handles.search}
              messageActionsRef={handles.messageActions}
              restoreMailFocus={restoreMailFocus}
            />
          )}
          {/* A narrow window's modules: tabs at its foot, where no message bar is. */}
          {narrow && !messageBar && !(module === "people" && editingContact) && (
            <ModuleTabs modules={MODULES} current={module} onSelect={(m) => useUI.getState().setModule(m)} />
          )}
        </>
      )}
      <KeptCopies />
      <ComposeOpeningFeedback />
      <UndoToasts />
      <MailActionFeedback />
      <RefusedNotices />
      <SmartSheetContainer />
      <PaletteContainer
        run={(command, quote) => {
          runCommand(command, client, handles, model, people, calendar, tasks, quote);
        }}
      />
      {sheet}
    </div>
  );
}
