// The toolbar, fed by the stores and the list (docs/specs/ui.md, Toolbar).

import { type Ref, type RefObject, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useClient } from "../data/session";
import { listQuery, sourceTitle, useMail, useUI } from "../data/stores";
import { isUnread } from "../data/unread";
import type { ViewModel } from "../data/view";
import { readQuoteSelection } from "../features/reader/quoteSelection";
import { SearchField } from "../features/search/SearchField";
import {
  MessageBar,
  type MoveTarget,
  Toolbar,
  type ToolbarCommand,
  type ToolbarNarrow,
} from "../features/toolbar/Toolbar";
import { step, viewTitle } from "../lib/calendarDates";
import { searchSubtitle } from "../lib/calendarSearch";
import { formatCount } from "../lib/format";
import { buildSidebar } from "../lib/mailboxTree";
import type { Account, SyncStatus } from "../rpc/gen/api";
import { isDesktop } from "../shell/core";
import { getCurrentWindow } from "../shell/window";
import { archiveMailbox, compose, getMail, selectedSummaries, setFlagColor, toggleRead } from "./commands";
import { listTargets, runMailAction } from "./mailActions";
import { openReminders } from "./reminders";
import { openSettings } from "./settings";
import { type CalendarSearchData, useCalendarFrame } from "./useCalendar";
import { type PeopleData, personEmail, writeToPerson } from "./usePeople";

import type { TasksData } from "./useTasks";

interface ToolbarContainerProps {
  /** Calendar's search, for the line under "Search Results". */
  calendarSearch?: CalendarSearchData;
  tasks?: TasksData;
  onNewTask?: () => void;
  onNewEvent?: () => void;
  people?: PeopleData;
  model: ViewModel | null;
  searchRef: Ref<HTMLInputElement>;
  messageActionsRef?: RefObject<HTMLDivElement | null>;
  restoreMailFocus?: (protectDelete: boolean) => void;
  /** A narrow window's toolbar (docs/specs/ui.md, Narrow windows). */
  narrow?: ToolbarNarrow;
  /** "bar" is the narrow window's message bar at the foot of Mail, in place of the toolbar. */
  part?: "toolbar" | "bar";
}

function useMaximized() {
  const [maximized, setMaximized] = useState(false);
  useEffect(() => {
    if (!isDesktop()) return;
    const win = getCurrentWindow();
    const update = () => void win.isMaximized().then(setMaximized);
    update();
    const off = win.onResized(update);
    return () => void off.then((stop) => stop());
  }, []);
  return maximized;
}

function resultCount(count: number) {
  return `${formatCount(count)} ${count === 1 ? "result" : "results"}`;
}

function mailTitle(model: ViewModel | null) {
  const ui = useUI.getState();
  const mail = useMail.getState();
  const { accounts, mailboxes } = mail;
  const searching = ui.search !== "";
  const count = model?.ready ? model.count : null;
  if (searching) {
    return { title: "Search", subtitle: count === null ? "Searching…" : resultCount(count) };
  }
  const src = ui.source;
  const title = sourceTitle(src, { ...mail, flagNames: mail.settings?.flagNames });
  // Drafts not yet saved, which a Drafts list shows above its messages,
  // count too: alone when the list holds no message, else after them.
  const counts = (list: typeof mailboxes) => {
    const total = list.reduce((n, mb) => n + mb.total, 0);
    const unread = list.reduce((n, mb) => n + mb.unread, 0);
    const messages = `${formatCount(total)} messages, ${formatCount(unread)} unread`;
    const n = ui.unsavedDrafts;
    if (n === 0) return messages;
    const unsaved = `${formatCount(n)} ${n === 1 ? "draft" : "drafts"} not yet saved`;
    return total === 0 ? unsaved : `${messages} · ${unsaved}`;
  };
  switch (src.kind) {
    case "allInboxes":
      return { title, subtitle: counts(mailboxes.filter((mb) => mb.role === "inbox")) };
    case "role":
      return { title, subtitle: counts(mailboxes.filter((mb) => mb.role === src.role)) };
    case "mailbox": {
      const mb = mailboxes.find((m) => m.id === src.mailboxId);
      const readOnly = accounts.some((a) => a.id === mb?.accountId && a.readOnly);
      return { title, subtitle: mb ? `${counts([mb])}${readOnly ? " · Read-only" : ""}` : "" };
    }
    default:
      return { title, subtitle: count === null ? "" : `${formatCount(count)} messages` };
  }
}

function getMailStatus(accounts: Account[], sync: Record<number, SyncStatus>) {
  let syncing = false;
  let oldest = Infinity;
  let allChecked = accounts.length > 0;
  const problems: string[] = [];
  for (const account of accounts) {
    const status = sync[account.id];
    const last = Date.parse(status?.lastSyncAt ?? "");
    if (Number.isFinite(last)) oldest = Math.min(oldest, last);
    else allChecked = false;
    if (!status) continue;
    switch (status.phase) {
      case "connecting":
      case "listing":
      case "syncing":
        syncing = true;
        break;
      case "offline":
      case "unauthorized":
      case "failed":
        problems.push(`${account.email}: ${status.error || status.phase}`);
        break;
    }
  }
  return { syncing, getMailDetails: { problems, lastSyncAt: allChecked ? new Date(oldest) : undefined } };
}

function useToolbarData(model: ViewModel | null, people?: PeopleData) {
  const { accounts, mailboxes, sync } = useMail();
  const ui = useUI();
  const ids = ui.sorting ? [] : ui.selected;
  const rows = selectedSummaries(model, ids);
  const selection = {
    ids,
    count: ids.length,
    seen: rows.length > 0 && !rows.some(isUnread),
    flagColor: rows[0]?.flags.flagColor ?? 0,
  };
  const archive = archiveMailbox(model, ids, mailboxes);
  const accountId = rows[0]?.accountId;
  const moveTargets = useMemo((): MoveTarget[] => {
    const section = buildSidebar(accounts, mailboxes).find((section) => section.accountId === accountId);
    return (section?.items ?? []).flatMap((item) =>
      item.mailboxId !== undefined && item.selectable
        ? [{ mailboxId: item.mailboxId, label: item.label, depth: item.depth }]
        : [],
    );
  }, [accounts, mailboxes, accountId]);
  const mailStatus = getMailStatus(accounts, sync);
  if (ui.module !== "people") return { ...mailTitle(model), selection, archive, moveTargets, ...mailStatus };
  const count = people?.people.length ?? 0;
  const title = ui.peopleBook === "all" ? "All Contacts" : (people?.books[ui.peopleBook]?.name ?? "");
  const subtitle = ui.peopleSearch
    ? resultCount(count)
    : `${formatCount(count)} ${count === 1 ? "contact" : "contacts"}`;
  return { title, subtitle, selection, archive, moveTargets, ...mailStatus };
}

function windowCommand(command: ToolbarCommand, active: Element | null | undefined): boolean {
  const ui = useUI.getState();
  switch (command.kind) {
    case "toggleSidebar":
      ui.toggleSidebar();
      break;
    case "palette":
      // A contact being edited keeps the window's keys: it has no palette.
      if (ui.module !== "people" || ui.peopleEditing === null) ui.openPalette(true, readQuoteSelection({ active }));
      break;
    case "settings":
      void openSettings().catch((err: unknown) => console.warn("settings", err));
      break;
    case "minimize":
      if (isDesktop()) void getCurrentWindow().minimize();
      break;
    case "toggleMaximize":
      if (isDesktop()) void getCurrentWindow().toggleMaximize();
      break;
    case "close":
      if (isDesktop()) void getCurrentWindow().close();
      break;
    default:
      return false;
  }
  return true;
}

function useToolbarCommand(props: ToolbarContainerProps, pressedActive: RefObject<Element | null | undefined>) {
  const client = useClient();
  const frame = useCalendarFrame();
  const selection = useUI((state) => state.selected);
  const module = useUI((state) => state.module);
  return useCallback(
    (command: ToolbarCommand) => {
      const active = pressedActive.current;
      pressedActive.current = undefined;
      const ui = useUI.getState();
      if (ui.module !== module || windowCommand(command, active)) return;
      if (command.kind === "toggleTodoBar") {
        ui.toggleTodoBar();
        return;
      }
      if (ui.module === "tasks") {
        if (command.kind === "newTask") props.onNewTask?.();
        else if (command.kind === "toggleCompleted") ui.toggleShowCompleted();
        return;
      }
      if (ui.module === "calendar") {
        if (command.kind === "newEvent") props.onNewEvent?.();
        else if (command.kind === "today") ui.setCalendarDate(frame.today);
        else if (command.kind === "reminders")
          void openReminders().catch((err: unknown) => console.warn("reminders", err));
        else if (command.kind === "calendarView") ui.setCalendarView(command.view);
        else if (command.kind === "calendarSearch") ui.openCalendarSearch();
        else if (command.kind === "previousPeriod" || command.kind === "nextPeriod")
          ui.setCalendarDate(
            step(ui.calendarView, ui.calendarDate || frame.today, command.kind === "previousPeriod" ? -1 : 1),
          );
        return;
      }
      if (ui.module === "people") {
        if (ui.peopleEditing !== null) return;
        if (command.kind === "newContact" && props.people?.writableBooks.length) ui.editContact("new");
        if (command.kind === "compose") writeToPerson(client, personEmail(props.people?.person ?? null));
        return;
      }
      const { accounts } = useMail.getState();
      // A menu answers the selection that opened it, never the selection now on screen.
      if (command.kind !== "compose" && command.kind !== "getMail" && (ui.sorting || ui.selected !== selection)) return;
      const ids = ui.sorting ? [] : selection;
      switch (command.kind) {
        case "getMail":
          void getMail(
            client,
            accounts.map((account) => account.id),
          );
          break;
        case "delete":
          void runMailAction(client, listTargets(props.model, ids), { kind: "delete" });
          break;
        case "archive":
          void runMailAction(client, listTargets(props.model, ids), { kind: "archive" });
          break;
        case "flag":
          void setFlagColor(client, ids, command.color);
          break;
        case "toggleRead":
          void toggleRead(client, props.model, ids);
          break;
        case "move":
          void runMailAction(client, listTargets(props.model, ids), { kind: "move", to: command.mailboxId });
          break;
        case "compose":
        case "reply":
        case "replyAll":
        case "forward":
          void compose(client, command.kind, ids, readQuoteSelection({ active })).catch((err: unknown) =>
            console.warn("compose", err),
          );
          break;
      }
    },
    [client, props, frame.today, pressedActive, selection, module],
  );
}

// Calendar's field shows only while its search is open, and takes the
// keyboard as it appears. Left empty, it closes.
function CalendarSearch({ searchRef }: Pick<ToolbarContainerProps, "searchRef">) {
  const ui = useUI();
  return (
    <div className="w-full">
      <SearchField
        value={ui.calendarSearchDraft}
        placeholder="Search Events"
        onChange={ui.setCalendarSearchDraft}
        onSearch={ui.commitCalendarSearch}
        onClear={ui.clearCalendarSearch}
        inputRef={searchRef}
        autoFocus
        onBlur={() => {
          const now = useUI.getState();
          if (now.calendarSearchDraft === "" && now.calendarSearch === "") now.clearCalendarSearch();
        }}
      />
    </div>
  );
}

function ToolbarSearch({ searchRef }: Pick<ToolbarContainerProps, "searchRef">) {
  const ui = useUI();
  const inPeople = ui.module === "people";
  const onSearch = (text: string) => {
    if (inPeople) {
      if (useUI.getState().peopleEditing !== null) return;
      if (text === "") ui.clearPeopleSearch();
      else ui.commitPeopleSearch(text);
    } else if (text === "") ui.clearSearch();
    else ui.commitSearch(text);
  };
  return (
    <div inert={inPeople && ui.peopleEditing !== null} className="w-full">
      <SearchField
        value={inPeople ? ui.peopleSearchDraft : ui.searchDraft}
        placeholder={inPeople ? "Search Contacts" : "Search"}
        onChange={inPeople ? ui.setPeopleSearchDraft : ui.setSearchDraft}
        onSearch={onSearch}
        onClear={inPeople ? ui.clearPeopleSearch : ui.clearSearch}
        inputRef={searchRef}
      />
    </div>
  );
}

/** ToolbarContainer connects Toolbar to the active module and the window. */
export function ToolbarContainer(props: ToolbarContainerProps) {
  const ui = useUI();
  const flagNames = useMail((s) => s.settings?.flagNames);
  const data = useToolbarData(props.model, props.people);
  const frame = useCalendarFrame();
  const maximized = useMaximized();
  const pressedActive = useRef<Element | null | undefined>(undefined);
  const onCommand = useToolbarCommand(props, pressedActive);
  const capture: Pick<Parameters<typeof Toolbar>[0], "onPointerDownCapture" | "onKeyDownCapture"> = {
    onPointerDownCapture: (event) => {
      // A portalled menu must keep the focus captured when its opener was pressed.
      if (event.currentTarget.contains(event.target as Node)) pressedActive.current = document.activeElement;
    },
    onKeyDownCapture: () => {
      pressedActive.current = undefined;
    },
  };
  if (props.part === "bar")
    return (
      <MessageBar
        {...capture}
        messageActionsRef={props.messageActionsRef}
        restoreMailFocus={props.restoreMailFocus}
        selection={data.selection}
        flagNames={flagNames}
        canArchive={data.archive !== undefined}
        moveTargets={data.moveTargets}
        onCommand={onCommand}
      />
    );
  return (
    <Toolbar
      {...capture}
      messageActionsRef={props.messageActionsRef}
      restoreMailFocus={props.restoreMailFocus}
      narrow={props.narrow}
      windowControls={isDesktop()}
      mode={ui.module}
      people={{ canCreate: Boolean(props.people?.writableBooks.length) && ui.peopleEditing === null }}
      tasks={
        ui.module === "tasks"
          ? {
              title: props.tasks?.title ?? "",
              canCreate:
                ui.tasksSource !== "flagged" &&
                !props.tasks?.sections.some((section) =>
                  section.lists.some((list) => list.id === ui.tasksSource && list.readOnly),
                ),
              showCompleted: ui.tasksSource === "today" || ui.tasksSource === "flagged" ? null : ui.tasksShowCompleted,
              paneWidth: 320,
            }
          : undefined
      }
      todoBar={ui.module === "mail" ? ui.todoBar : undefined}
      calendar={
        ui.module === "calendar"
          ? {
              view: ui.calendarView,
              canCreate: props.onNewEvent !== undefined,
              title: viewTitle(ui.calendarView, frame.date, frame.weekStart, frame.locale),
              paneWidth: 320,
              ...(ui.calendarSearchOpen || ui.calendarSearch !== ""
                ? {
                    search: {
                      results:
                        ui.calendarSearch === ""
                          ? null
                          : searchSubtitle(
                              props.calendarSearch?.occurrences ?? null,
                              props.calendarSearch?.failed ?? false,
                            ),
                    },
                  }
                : {}),
            }
          : undefined
      }
      sidebarWidth={ui.sidebarVisible ? ui.sidebarWidth : 0}
      listWidth={ui.listWidth}
      title={data.title}
      subtitle={data.subtitle}
      syncing={data.syncing}
      getMailDetails={data.getMailDetails}
      selection={data.selection}
      flagNames={flagNames}
      canArchive={data.archive !== undefined}
      moveTargets={data.moveTargets}
      maximized={maximized}
      onCommand={onCommand}
      search={
        ui.module === "calendar" ? (
          <CalendarSearch searchRef={props.searchRef} />
        ) : (
          <ToolbarSearch searchRef={props.searchRef} />
        )
      }
    />
  );
}

/** useListQuery is the list's view query for the UI state. */
export function useListQuery() {
  const source = useUI((state) => state.source);
  const search = useUI((state) => state.search);
  const searchScope = useUI((state) => state.searchScope);
  const conversations = useUI((state) => state.conversations);
  const listFilter = useUI((state) => state.listFilter);
  const sort = useUI((state) => state.sort);
  const ascending = useUI((state) => state.ascending);
  return useMemo(
    () => listQuery({ source, search, searchScope, conversations, listFilter, sort, ascending }),
    [source, search, searchScope, conversations, listFilter, sort, ascending],
  );
}
