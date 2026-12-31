// The toolbar is the window's title bar: one 52px strip split into three
// segments that follow the panes where room permits, carrying Mail.app's actions,
// the search field and our own window controls (docs/specs/ui.md, Layout:
// Toolbar). The strip and its empty space drag the window; double-clicking
// empty space toggles maximize. A narrow window's toolbar holds its one
// pane's controls instead, with the message actions in a bar at the foot
// (docs/specs/ui.md, Narrow windows). The planner's containers decide what
// each command does. Message actions that do not fit move into a "»" menu
// from their end, as Mail.app does.

import {
  Archive,
  Bell,
  ChevronLeft,
  ChevronRight,
  ChevronsRight,
  CircleAlert,
  Flag,
  FolderInput,
  Forward,
  Keyboard,
  type LucideIcon,
  Mail,
  MailOpen,
  PanelLeft,
  PanelRight,
  Plus,
  RefreshCw,
  Reply,
  ReplyAll,
  Search,
  Settings,
  SquarePen,
  Trash2,
  UserPlus,
} from "lucide-react";
import {
  type DOMAttributes,
  type KeyboardEvent,
  type MouseEvent,
  type ReactNode,
  type RefObject,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import type { CalendarPane, NarrowPane, PeoplePane, TasksPane } from "../../app/narrow";
import type { CalendarView } from "../../lib/calendarDates";
import { FLAG_NAMES, flagLabel } from "../../lib/flags";
import { formatHeaderDate } from "../../lib/format";
import { ContextMenu, type MenuItem } from "../../shell/ContextMenu";
import { WindowButtons } from "../../shell/WindowButtons";
import { IconButton, iconButtonClass } from "../../ui/IconButton";
import { fitItems } from "./fit";

/** ToolbarCommand is what a toolbar control asks for. */
export type ToolbarCommand =
  | { kind: "newContact" }
  | { kind: "newEvent" }
  | { kind: "newTask" }
  | { kind: "toggleCompleted" }
  | { kind: "toggleTodoBar" }
  | { kind: "today" }
  | { kind: "reminders" }
  | { kind: "previousPeriod" }
  | { kind: "nextPeriod" }
  | { kind: "calendarView"; view: CalendarView }
  | { kind: "calendarSearch" }
  | { kind: "toggleSidebar" }
  | { kind: "getMail" }
  | { kind: "delete" }
  | { kind: "archive" }
  /** color 0 clears the flag. */
  | { kind: "flag"; color: number }
  | { kind: "toggleRead" }
  | { kind: "move"; mailboxId: number }
  | { kind: "compose" }
  | { kind: "reply" }
  | { kind: "replyAll" }
  | { kind: "forward" }
  | { kind: "minimize" }
  | { kind: "toggleMaximize" }
  | { kind: "close" }
  /** The command palette (docs/specs/ui.md, Command palette). */
  | { kind: "palette" }
  | { kind: "settings" };

/** MoveTarget is one entry of the Move menu. */
export interface MoveTarget {
  mailboxId: number;
  label: string;
  depth: number;
}

/** ToolbarSelection describes the selected messages. */
export interface ToolbarSelection {
  /** Identity of the selection while an activation key is down. */
  ids?: readonly number[];
  count: number;
  /** Every selected message is seen. */
  seen: boolean;
  /** The first selected message's flag color; 0 when not flagged. */
  flagColor: number;
}

/** ToolbarCalendar describes the calendar view and event pane. */
export interface ToolbarCalendar {
  view: CalendarView;
  title: string;
  canCreate?: boolean;
  paneWidth: number;
  /** The search field is open: it takes the place of Today, the paging
   * buttons and the View control. results is the line under the title
   * "Search Results" while there is a query. */
  search?: { results: string | null };
}

/** ToolbarTasks describes the task source and detail pane. */
export interface ToolbarTasks {
  title: string;
  canCreate?: boolean;
  showCompleted: boolean | null;
  paneWidth: number;
}

/**
 * ToolbarNarrow is a narrow window's toolbar: the pane it is over, and
 * Back. Mail's list goes back to Mailboxes, and a message to its list
 * (named by the toolbar's title); a module's pane names what its Back
 * returns to in back. A module's top pane has no Back: the module tabs at
 * the window's foot move between modules.
 */
export interface ToolbarNarrow {
  pane: NarrowPane | CalendarPane | PeoplePane | TasksPane | "module";
  /** What a module pane's Back returns to; none for a top pane. */
  back?: string;
  /** The title, where the toolbar's own does not fit the pane: a calendar day's. */
  title?: string;
  onBack: () => void;
}

/** ToolbarProps are the toolbar's inputs. */
export interface ToolbarProps {
  /** Set in a narrow window. */
  narrow?: ToolbarNarrow;
  /** Minimize, Maximize and Close; only the desktop app's windows have them (default true). */
  windowControls?: boolean;
  /** Draw the optional Commands button (default false). */
  palette?: boolean;
  flagNames?: readonly string[];
  mode?: "mail" | "people" | "calendar" | "tasks";
  calendar?: ToolbarCalendar;
  tasks?: ToolbarTasks;
  people?: { canCreate: boolean };
  todoBar?: boolean;
  /** The sidebar's width, 0 while it is hidden. */
  sidebarWidth: number;
  listWidth: number;
  title: string;
  subtitle: string;
  syncing: boolean;
  getMailDetails?: { lastSyncAt?: Date; problems: string[] };
  selection: ToolbarSelection;
  canArchive: boolean;
  moveTargets: MoveTarget[];
  maximized: boolean;
  /** The search field, placed before the window controls. */
  search: ReactNode;
  onCommand: (cmd: ToolbarCommand) => void;
  messageActionsRef?: RefObject<HTMLDivElement | null>;
  restoreMailFocus?: (protectDelete: boolean) => void;
  /** Capture input before a control moves focus out of the reader. */
  onPointerDownCapture?: DOMAttributes<HTMLDivElement>["onPointerDownCapture"];
  onKeyDownCapture?: DOMAttributes<HTMLDivElement>["onKeyDownCapture"];
}

type MenuKind = "flag" | "move";

const BUTTON_CLASS =
  "flex size-7 shrink-0 items-center justify-center rounded-md text-secondary hover:bg-selection-inactive disabled:opacity-40";
// A narrow window's buttons are touch targets: 44 high, with 20px icons.
const TOUCH_CLASS =
  "flex size-11 shrink-0 items-center justify-center rounded-md text-secondary hover:bg-selection-inactive disabled:opacity-40";
const BAR_CLASS =
  "flex h-11 min-w-11 flex-1 items-center justify-center rounded-md text-secondary hover:bg-selection-inactive disabled:opacity-40";
// A narrow window's message buttons are 44 wide at least, so they stay touch
// targets even when the bar cannot share out its width.
const BAR_WIDTH = 44;

// The Flag menu: the seven colors as checkable items, then Clear Flag.
function flagItems(selection: ToolbarSelection, flagNames?: readonly string[]): MenuItem[] {
  const items: MenuItem[] = FLAG_NAMES.map((_, i) => ({
    kind: "item",
    id: `flag:${i + 1}`,
    label: flagLabel(i + 1, flagNames),
    checked: selection.flagColor === i + 1,
  }));
  items.push({ kind: "separator" });
  items.push({ kind: "item", id: "flag:0", label: "Clear Flag", disabled: selection.flagColor === 0 });
  return items;
}

// The Move menu: one item per mailbox, indented by its depth.
function moveItems(targets: MoveTarget[]): MenuItem[] {
  return targets.map((target) => ({
    kind: "item",
    id: `move:${target.mailboxId}`,
    label: " ".repeat(target.depth) + target.label,
  }));
}

interface ToolbarButtonProps {
  label: string;
  className?: string;
  shortcut?: string;
  icon: ReactNode;
  disabled?: boolean;
  hasMenu?: boolean;
  /** The menu this button opens is open; only with hasMenu. */
  expanded?: boolean;
  pressed?: boolean;
  tabIndex?: number;
  onClick?: (event: MouseEvent<HTMLButtonElement>) => void;
}

/**
 * ToolbarButton is the toolbar's icon button where the shared IconButton
 * does not fit: a menu button (aria-haspopup), a class of its own (a narrow
 * window's 44px touch bar and its 20px icons), or an icon node that
 * animates. The plain ones use the shared IconButton.
 */
function ToolbarButton(props: ToolbarButtonProps) {
  const { label, shortcut, icon, disabled, hasMenu, onClick, className } = props;
  return (
    <button
      type="button"
      aria-label={label}
      aria-pressed={props.pressed}
      title={shortcut ? `${label} (${shortcut})` : label}
      aria-haspopup={hasMenu ? "menu" : undefined}
      aria-expanded={hasMenu ? props.expanded : undefined}
      tabIndex={props.tabIndex}
      disabled={disabled}
      onClick={onClick}
      className={className ?? BUTTON_CLASS}
    >
      {icon}
    </button>
  );
}

// Keep one native button across all sync phases so its activation and focus
// stay put. The status region announces progress without renaming the command.
function GetMailButton({
  syncing,
  details,
  narrow = false,
  onClick,
}: {
  syncing: boolean;
  details: ToolbarProps["getMailDetails"];
  narrow?: boolean;
  onClick: () => void;
}) {
  const statusId = useId();
  const size = narrow ? 20 : 16;
  const problem = details?.problems.join("; ");
  const last = details?.lastSyncAt;
  const hint = problem || (last ? `Last synced ${formatHeaderDate(last)}` : "");
  return (
    <>
      <button
        type="button"
        aria-label="Get Mail"
        aria-describedby={syncing ? statusId : undefined}
        title={`Get Mail (Ctrl+Shift+N)${hint ? ` · ${hint}` : ""}`}
        className={narrow ? TOUCH_CLASS : BUTTON_CLASS}
        onClick={onClick}
        onKeyDown={(event) => {
          if (event.key !== "Enter" && event.key !== " ") return;
          // Keep native activation for the first keydown, not Mail's pane commands.
          event.stopPropagation();
          if (event.repeat) event.preventDefault();
        }}
      >
        {syncing || !problem ? (
          <RefreshCw size={size} className={syncing ? "animate-spin" : undefined} aria-hidden="true" />
        ) : (
          <CircleAlert size={size} aria-hidden="true" />
        )}
      </button>
      <span id={statusId} aria-live="polite" aria-atomic="true" className="sr-only">
        {syncing ? "Checking for mail…" : ""}
      </span>
    </>
  );
}

// The segment over the sidebar: the sidebar toggle and Get Mail. It keeps
// its buttons, and its width collapses, while the sidebar is hidden.
function SidebarSegment({
  mode,
  sidebarWidth,
  syncing,
  getMailDetails,
  onCommand,
}: {
  mode: "mail" | "people" | "calendar" | "tasks";
  sidebarWidth: number;
  syncing: boolean;
  getMailDetails: ToolbarProps["getMailDetails"];
  onCommand: (cmd: ToolbarCommand) => void;
}) {
  return (
    <div
      data-segment="sidebar"
      data-drag-region
      className={`flex h-full items-center gap-1 px-2 ${mode === "mail" ? "min-w-max shrink" : "shrink-0"}`}
      style={sidebarWidth > 0 ? { width: `${sidebarWidth + 1}px` } : undefined}
    >
      <IconButton
        label="Toggle Sidebar"
        keys="Ctrl+Alt+S"
        icon={PanelLeft}
        onClick={() => onCommand({ kind: "toggleSidebar" })}
      />
      {mode === "mail" && (
        <GetMailButton syncing={syncing} details={getMailDetails} onClick={() => onCommand({ kind: "getMail" })} />
      )}
    </div>
  );
}

// The segment over the list: the source title above its subtitle, and
// New Message.
function ListSegment({
  mode,
  people,
  listWidth,
  title,
  subtitle,
  onCommand,
}: {
  mode: ToolbarProps["mode"];
  people: ToolbarProps["people"];
  listWidth: number;
  title: string;
  subtitle: string;
  onCommand: (cmd: ToolbarCommand) => void;
}) {
  const mail = mode === undefined || mode === "mail";
  return (
    <div
      data-segment="list"
      data-drag-region
      className={`flex h-full items-center px-3 ${mail ? "min-w-min shrink" : "shrink-0"}`}
      style={{ width: `${listWidth + 1}px` }}
    >
      <div data-drag-region className={`flex min-w-0 flex-1 flex-col${mail ? " w-0" : ""}`}>
        {/* The title drags the window, as a native title bar's does. */}
        <span data-drag-region className="text-toolbar-title truncate">
          {title}
        </span>
        <span data-drag-region className="text-toolbar-subtitle truncate text-secondary">
          {subtitle}
        </span>
      </div>
      {mode === "people" && (
        <IconButton
          label="New Contact"
          keys="Ctrl+N"
          icon={UserPlus}
          disabled={!people?.canCreate}
          onClick={() => onCommand({ kind: "newContact" })}
        />
      )}
      <IconButton
        label="New Message"
        {...(mode === "people" ? {} : { keys: "Ctrl+N" })}
        icon={SquarePen}
        onClick={() => onCommand({ kind: "compose" })}
      />
    </div>
  );
}

type MessageActionKind = "delete" | "archive" | "reply" | "replyAll" | "forward" | "flag" | "toggleRead" | "move";
type PlainKind = "delete" | "archive" | "reply" | "replyAll" | "forward" | "toggleRead";
type ImmediateKind = Exclude<PlainKind, "toggleRead">;

// MESSAGE_ACTION_ORDER is the message actions in toolbar order. Actions that
// do not fit go into the » menu from the end, and the menu lists them in
// this same order.
const MESSAGE_ACTION_ORDER: readonly MessageActionKind[] = [
  "delete",
  "archive",
  "reply",
  "replyAll",
  "forward",
  "flag",
  "toggleRead",
  "move",
];

interface MessageAction {
  label: string;
  keys: string;
  icon: LucideIcon;
}

const MESSAGE_ACTIONS: Record<ImmediateKind, MessageAction> = {
  delete: { label: "Delete", keys: "Delete", icon: Trash2 },
  archive: { label: "Archive", keys: "Ctrl+Alt+A", icon: Archive },
  reply: { label: "Reply", keys: "Ctrl+R", icon: Reply },
  replyAll: { label: "Reply All", keys: "Ctrl+Shift+R", icon: ReplyAll },
  forward: { label: "Forward", keys: "Ctrl+Shift+F", icon: Forward },
};

// ACTION_ICONS draws every action in the hidden measuring row.
const ACTION_ICONS: Record<MessageActionKind, LucideIcon> = {
  delete: Trash2,
  archive: Archive,
  reply: Reply,
  replyAll: ReplyAll,
  forward: Forward,
  flag: Flag,
  toggleRead: MailOpen,
  move: FolderInput,
};

/** messageCommand is the command a plain menu id runs. */
function messageCommand(kind: PlainKind): ToolbarCommand {
  switch (kind) {
    case "delete":
      return { kind: "delete" };
    case "archive":
      return { kind: "archive" };
    case "reply":
      return { kind: "reply" };
    case "replyAll":
      return { kind: "replyAll" };
    case "forward":
      return { kind: "forward" };
    case "toggleRead":
      return { kind: "toggleRead" };
  }
}

/** commandFor reads a menu id, or null when the id names no command. */
function commandFor(id: string): ToolbarCommand | null {
  switch (id) {
    case "delete":
    case "archive":
    case "reply":
    case "replyAll":
    case "forward":
    case "toggleRead":
      return messageCommand(id);
  }
  if (id.startsWith("flag:")) return { kind: "flag", color: Number(id.slice(5)) };
  if (id.startsWith("move:")) return { kind: "move", mailboxId: Number(id.slice(5)) };
  return null;
}

interface MessageActionsProps {
  /** The narrow window's bar: touch-sized buttons sharing its width. */
  bar?: boolean;
  shown?: MenuKind | "more";
  selection: ToolbarSelection;
  canArchive: boolean;
  moveTargets: MoveTarget[];
  onCommand: (command: ToolbarCommand) => void;
  leaveButton: (event: MouseEvent<HTMLButtonElement>, protectDelete?: boolean) => void;
  onOpenMenu: (kind: MenuKind) => (event: MouseEvent<HTMLButtonElement>) => void;
}

interface MessageActionsWithCountProps extends MessageActionsProps {
  /** How many actions show, from MESSAGE_ACTION_ORDER's start. */
  count?: number;
}

/** actionDisabled applies a button's disabled rule to its menu row too. */
function actionDisabled(
  kind: MessageActionKind,
  selection: ToolbarSelection,
  canArchive: boolean,
  moveTargets: MoveTarget[],
): boolean {
  if (kind === "archive") return selection.count === 0 || !canArchive;
  if (kind === "move") return selection.count === 0 || moveTargets.length === 0;
  return selection.count === 0;
}

function MessageActionButton(props: MessageActionsWithCountProps & { kind: MessageActionKind }) {
  const { kind, bar, shown, selection, canArchive, moveTargets, onCommand, onOpenMenu, leaveButton } = props;
  const act = (command: ToolbarCommand) => (event: MouseEvent<HTMLButtonElement>) => {
    leaveButton(event, command.kind === "delete");
    onCommand(command);
  };
  const size = bar ? 20 : 16;
  const className = bar ? BAR_CLASS : undefined;
  const disabled = actionDisabled(kind, selection, canArchive, moveTargets);
  switch (kind) {
    case "delete":
    case "archive":
    case "reply":
    case "replyAll":
    case "forward": {
      const action = MESSAGE_ACTIONS[kind];
      const Icon = action.icon;
      return bar ? (
        <ToolbarButton
          label={action.label}
          shortcut={action.keys}
          className={className}
          icon={<Icon size={size} />}
          disabled={disabled}
          onClick={act(messageCommand(kind))}
        />
      ) : (
        <IconButton
          label={action.label}
          keys={action.keys}
          icon={Icon}
          disabled={disabled}
          onClick={act(messageCommand(kind))}
        />
      );
    }
    case "flag":
      return (
        <ToolbarButton
          label="Flag"
          shortcut="Ctrl+Shift+L"
          className={className}
          icon={<Flag size={size} />}
          disabled={disabled}
          hasMenu
          expanded={shown === kind}
          onClick={onOpenMenu("flag")}
        />
      );
    case "toggleRead": {
      const label = selection.seen ? "Mark as Unread" : "Mark as Read";
      const Icon = selection.seen ? Mail : MailOpen;
      return bar ? (
        <ToolbarButton
          label={label}
          shortcut="Ctrl+Shift+U"
          className={className}
          icon={<Icon size={size} />}
          disabled={disabled}
          onClick={act({ kind: "toggleRead" })}
        />
      ) : (
        <IconButton
          label={label}
          keys="Ctrl+Shift+U"
          icon={Icon}
          disabled={disabled}
          onClick={act({ kind: "toggleRead" })}
        />
      );
    }
    case "move":
      return (
        <ToolbarButton
          label="Move"
          className={className}
          icon={<FolderInput size={size} />}
          disabled={disabled}
          hasMenu
          expanded={shown === kind}
          onClick={onOpenMenu("move")}
        />
      );
  }
}

function MessageActions({
  bar,
  shown,
  selection,
  canArchive,
  moveTargets,
  onCommand,
  onOpenMenu,
  leaveButton,
  count = MESSAGE_ACTION_ORDER.length,
}: MessageActionsWithCountProps) {
  return (
    <>
      {MESSAGE_ACTION_ORDER.slice(0, count).map((kind) => (
        <MessageActionButton
          key={kind}
          kind={kind}
          bar={bar}
          shown={shown}
          selection={selection}
          canArchive={canArchive}
          moveTargets={moveTargets}
          onCommand={onCommand}
          onOpenMenu={onOpenMenu}
          leaveButton={leaveButton}
        />
      ))}
    </>
  );
}

/** overflowItems lists hidden actions in toolbar order, as » menu entries. */
function overflowItems(
  hidden: readonly MessageActionKind[],
  selection: ToolbarSelection,
  canArchive: boolean,
  moveTargets: MoveTarget[],
  flagNames?: readonly string[],
): MenuItem[] {
  return hidden.map((kind): MenuItem => {
    const disabled = actionDisabled(kind, selection, canArchive, moveTargets);
    switch (kind) {
      case "flag":
        return { kind: "submenu", id: "flag", label: "Flag", disabled, items: flagItems(selection, flagNames) };
      case "move":
        return { kind: "submenu", id: "move", label: "Move", disabled, items: moveItems(moveTargets) };
      case "toggleRead":
        return {
          kind: "item",
          id: "toggleRead",
          label: selection.seen ? "Mark as Unread" : "Mark as Read",
          keys: "Ctrl+Shift+U",
          disabled,
        };
      default: {
        const action = MESSAGE_ACTIONS[kind];
        return { kind: "item", id: kind, label: action.label, keys: action.keys, disabled };
      }
    }
  });
}

/** messageActionButtons skips the disabled controls and the hidden measuring row. */
export function messageActionButtons(group: HTMLElement) {
  return [...group.querySelectorAll<HTMLButtonElement>("button[aria-label]:enabled")];
}

function activationKey(event: KeyboardEvent) {
  return (
    (event.key === "Enter" || event.key === " ") && !event.altKey && !event.ctrlKey && !event.metaKey && !event.shiftKey
  );
}

// Both layouts move focus off the action before it can change the selection.
// Activate on release so the press that opened a GTK menu (or a permanent-
// delete confirmation) cannot also choose from it. A release over a new
// selection is not a press on that selection.
function useMessageControls(
  selection: ToolbarSelection,
  onCommand: ToolbarProps["onCommand"],
  restoreMailFocus: ToolbarProps["restoreMailFocus"],
  bar = false,
) {
  const press = useRef<{ key: string; button: HTMLButtonElement; ids: ToolbarSelection["ids"] } | null>(null);
  const [menu, setMenu] = useState<{
    kind: MenuKind | "more";
    items: MenuItem[];
    x: number;
    y: number;
    onSelect: (id: string) => void;
  } | null>(null);
  const leaveButton = (event: MouseEvent<HTMLButtonElement>, protectDelete = false) => {
    // The click from key release has no click count. Only pointer clicks
    // give focus back to Mail; keyboard users can choose another action.
    if (event.detail > 0 && restoreMailFocus) restoreMailFocus(protectDelete);
    else event.currentTarget.closest<HTMLElement>("[data-message-actions]")?.focus({ preventScroll: true });
  };
  const openMenu = (kind: MenuKind | "more", items: MenuItem[]) => (event: MouseEvent<HTMLButtonElement>) => {
    const button = event.currentTarget;
    const rect = button.getBoundingClientRect();
    const pointer = event.detail > 0;
    leaveButton(event);
    setMenu({
      kind,
      items,
      x: rect.left,
      y: bar ? rect.top : rect.bottom,
      onSelect: (id) => {
        const command = commandFor(id);
        if (!command || !button.isConnected) return;
        if (pointer && command.kind === "delete") restoreMailFocus?.(true);
        onCommand(command);
      },
    });
  };
  const keys: DOMAttributes<HTMLDivElement> = {
    onBlur: () => {
      press.current = null;
    },
    onKeyDown: (event) => {
      const { target, currentTarget, key } = event;
      if (!(target instanceof HTMLElement) || !currentTarget.contains(target)) return;
      const arrow =
        (key === "ArrowLeft" || key === "ArrowRight" || key === "ArrowUp" || key === "ArrowDown") &&
        !event.altKey &&
        !event.ctrlKey &&
        !event.metaKey &&
        !event.shiftKey;
      // This group owns its arrows and activation, not window shortcuts.
      // Tab and Escape leave the group unless its menu is still open.
      if (!arrow && key !== "Enter" && key !== " " && !(menu && (key === "Tab" || key === "Escape"))) return;
      event.stopPropagation();
      event.preventDefault();
      if (menu) return;
      if (arrow) {
        const buttons = messageActionButtons(currentTarget);
        const index = target instanceof HTMLButtonElement ? buttons.indexOf(target) : -1;
        const forward = key === "ArrowRight" || key === "ArrowDown";
        const next = index === -1 ? (forward ? 0 : buttons.length - 1) : index + (forward ? 1 : -1);
        buttons[(next + buttons.length) % buttons.length]?.focus();
        return;
      }
      if (!event.repeat) {
        press.current =
          activationKey(event) && target instanceof HTMLButtonElement && !target.disabled
            ? { key, button: target, ids: selection.ids }
            : null;
      }
    },
    onKeyUp: (event) => {
      const { key, target, currentTarget } = event;
      if (!(target instanceof HTMLElement) || !currentTarget.contains(target) || (key !== "Enter" && key !== " "))
        return;
      event.preventDefault();
      event.stopPropagation();
      const started = press.current;
      press.current = null;
      if (started && started.key === key && started.button === target && started.ids === selection.ids) {
        started.button.click();
      }
    },
  };
  return {
    keys,
    leaveButton,
    openMenu,
    shown: menu?.kind,
    popup: menu && <ContextMenu {...menu} onClose={() => setMenu(null)} />,
  };
}

// MoreButton is the » that opens the actions that no longer fit. It is the
// last button of the actions, and only shows when at least one is hidden.
function MoreButton({
  bar,
  expanded,
  onClick,
}: {
  bar?: boolean;
  expanded: boolean;
  onClick: (event: MouseEvent<HTMLButtonElement>) => void;
}) {
  return (
    <ToolbarButton
      label="More Toolbar Items"
      className={bar ? BAR_CLASS : undefined}
      icon={<ChevronsRight size={bar ? 20 : 16} />}
      hasMenu
      expanded={expanded}
      onClick={onClick}
    />
  );
}

// MeasuringRow holds one button of every action at its real size, and the »,
// so the toolbar knows what the actions would need. It is invisible and inert.
function MeasuringRow({ row }: { row: RefObject<HTMLDivElement | null> }) {
  return (
    <div aria-hidden="true" inert className="pointer-events-none invisible absolute inset-0 overflow-hidden">
      <div ref={row} className="flex w-max items-center gap-1">
        {MESSAGE_ACTION_ORDER.map((kind) => {
          const Icon = ACTION_ICONS[kind];
          return (
            <button
              key={kind}
              type="button"
              tabIndex={-1}
              className={kind === "flag" || kind === "move" ? BUTTON_CLASS : iconButtonClass()}
            >
              <Icon size={16} />
            </button>
          );
        })}
        <button type="button" tabIndex={-1} className={BUTTON_CLASS}>
          <ChevronsRight size={16} />
        </button>
      </div>
    </div>
  );
}

interface ActionFit {
  available: number;
  widths: number[];
  more: number;
  gap: number;
}

// useActionFit measures the actions in a hidden row at their real size, and
// the room the actions' container has. An unmeasured fit (available 0, as in
// a test without layout) shows every action.
function useActionFit(measured: boolean) {
  const box = useRef<HTMLDivElement>(null);
  const row = useRef<HTMLDivElement>(null);
  const [fit, setFit] = useState<ActionFit | null>(null);
  useLayoutEffect(() => {
    if (!measured) return;
    const container = box.current;
    const measuring = row.current;
    if (!container || !measuring) return;
    const measure = () => {
      const style = getComputedStyle(container);
      const widths = [...measuring.querySelectorAll("button")].map((button) => button.getBoundingClientRect().width);
      setFit({
        available: Math.max(
          0,
          container.getBoundingClientRect().width -
            (Number.parseFloat(style.paddingLeft) || 0) -
            (Number.parseFloat(style.paddingRight) || 0) -
            (Number.parseFloat(style.borderLeftWidth) || 0) -
            (Number.parseFloat(style.borderRightWidth) || 0),
        ),
        widths: widths.slice(0, MESSAGE_ACTION_ORDER.length),
        more: widths[MESSAGE_ACTION_ORDER.length] ?? 0,
        gap: Number.parseFloat(style.columnGap) || 0,
      });
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(container);
    // The row also changes when the font loads, without a container resize.
    observer.observe(measuring);
    return () => observer.disconnect();
  }, [measured]);
  return { box, row, fit };
}

// The segment over the reader: the message actions, then the search field
// and the window controls at the far right.
function ReaderSegment({
  mode,
  selection,
  canArchive,
  moveTargets,
  flagNames,
  maximized,
  search,
  onCommand,
  messageActionsRef,
  restoreMailFocus,
  paneWidth,
  todoBar,
  windowControls,
  palette,
}: {
  paneWidth?: number;
  todoBar?: boolean;
  windowControls: boolean;
  palette?: boolean;
  mode: "mail" | "people" | "calendar" | "tasks";
  selection: ToolbarSelection;
  canArchive: boolean;
  moveTargets: MoveTarget[];
  flagNames?: readonly string[];
  maximized: boolean;
  search: ReactNode;
  onCommand: (cmd: ToolbarCommand) => void;
  messageActionsRef?: RefObject<HTMLDivElement | null>;
  restoreMailFocus?: (protectDelete: boolean) => void;
}) {
  const fixedPane = mode === "calendar" || mode === "tasks";
  const { box, row, fit } = useActionFit(mode === "mail");
  const controls = useMessageControls(selection, onCommand, restoreMailFocus);
  const count = fit ? fitItems(fit.available, fit.widths, fit.more, fit.gap) : MESSAGE_ACTION_ORDER.length;
  const hidden = MESSAGE_ACTION_ORDER.slice(count);
  // The actions' natural width, so the container never takes its width from
  // the buttons it happens to show: a fixed base keeps the fit stable.
  const basis = fit
    ? fit.widths.reduce((sum, width) => sum + width, 0) + fit.gap * Math.max(0, fit.widths.length - 1)
    : null;
  return (
    <div
      data-segment={fixedPane ? "pane" : "reader"}
      data-drag-region
      className={`flex h-full items-center gap-1 px-2 ${mode === "mail" ? "min-w-min flex-1" : fixedPane ? "min-w-0 shrink-0" : "min-w-0 flex-1"}`}
      style={fixedPane ? { width: `${(paneWidth ?? 320) + 1}px` } : undefined}
    >
      {mode === "mail" && (
        // Keep a button's width for » even when no action fits beside it.
        // The zero preferred width leaves only this minimum in the reader
        // segment's intrinsic width, not the width of the complete action row.
        // biome-ignore lint/a11y/useSemanticElements: this is a group of actions, not form fields.
        <div
          ref={(node) => {
            box.current = node;
            if (messageActionsRef) messageActionsRef.current = node;
          }}
          {...controls.keys}
          role="group"
          aria-label="Message Actions"
          tabIndex={-1}
          data-message-actions
          data-drag-region
          className="relative flex w-0 min-w-7 shrink items-center gap-1 overflow-hidden"
          style={basis === null ? undefined : { flexBasis: `${basis}px` }}
        >
          <MeasuringRow row={row} />
          <MessageActions
            shown={controls.shown}
            selection={selection}
            canArchive={canArchive}
            moveTargets={moveTargets}
            onCommand={onCommand}
            leaveButton={controls.leaveButton}
            onOpenMenu={(kind) =>
              controls.openMenu(kind, kind === "flag" ? flagItems(selection, flagNames) : moveItems(moveTargets))
            }
            count={count}
          />
          {hidden.length > 0 && (
            <MoreButton
              expanded={controls.shown === "more"}
              onClick={controls.openMenu("more", overflowItems(hidden, selection, canArchive, moveTargets, flagNames))}
            />
          )}
          {controls.popup}
        </div>
      )}
      <div data-drag-region className="flex-1" />
      {mode === "mail" && (
        <IconButton
          label="To-Do Bar"
          icon={PanelRight}
          pressed={todoBar ?? false}
          onClick={() => onCommand({ kind: "toggleTodoBar" })}
        />
      )}
      {!fixedPane && (
        // In Mail, the reader segment's minimum comes from its controls.
        // The leading segments give up width instead of clipping » or the
        // window buttons.
        <div
          data-search-slot
          className={
            mode === "mail"
              ? "w-0 min-w-[80px] basis-[220px] shrink-[1000]"
              : "w-[220px] shrink-[1000] min-w-[min(120px,calc(100%_-_168px))]"
          }
        >
          {search}
        </div>
      )}
      <div data-window-controls data-drag-region className="flex shrink-0 items-center gap-1">
        {palette && (
          <IconButton
            label="Commands"
            icon={Keyboard}
            keys="Ctrl+Shift+P"
            onClick={() => onCommand({ kind: "palette" })}
          />
        )}
        <IconButton label="Settings" icon={Settings} keys="Ctrl+," onClick={() => onCommand({ kind: "settings" })} />
        {windowControls && <WindowButtons maximized={maximized} onWindow={onCommand} />}
      </div>
    </div>
  );
}

function CalendarSegment({
  calendar,
  search,
  onCommand,
}: {
  calendar: ToolbarCalendar;
  search: ReactNode;
  onCommand: (cmd: ToolbarCommand) => void;
}) {
  const labels: Record<CalendarView, string> = { day: "Day", week: "Week", month: "Month" };
  const views: CalendarView[] = ["day", "week", "month"];
  const newEvent = (
    <IconButton
      label="New Event"
      keys="Ctrl+N"
      icon={Plus}
      disabled={calendar.canCreate === false}
      onClick={() => onCommand({ kind: "newEvent" })}
    />
  );
  if (calendar.search)
    return (
      <div data-segment="calendar" className="flex h-full min-w-0 flex-1 items-center gap-1 px-3">
        {newEvent}
        {calendar.search.results === null ? (
          <span className="min-w-0 flex-1 truncate px-2 text-[15px] leading-5 font-semibold">{calendar.title}</span>
        ) : (
          <span className="flex min-w-0 flex-1 flex-col px-2">
            <span className="truncate text-[13px] leading-[18px] font-semibold">Search Results</span>
            <span className="truncate text-[11px] leading-[14px] text-secondary">{calendar.search.results}</span>
          </span>
        )}
        <div data-search-slot className="w-[220px] min-w-[100px] shrink">
          {search}
        </div>
      </div>
    );
  return (
    <div data-segment="calendar" data-drag-region className="flex h-full min-w-0 flex-1 items-center gap-1 px-3">
      {newEvent}
      <button
        type="button"
        className="h-7 rounded-md px-[10px] text-[13px] hover:bg-selection-inactive"
        onClick={() => onCommand({ kind: "today" })}
      >
        Today
      </button>
      <IconButton
        label={`Previous ${labels[calendar.view]}`}
        icon={ChevronLeft}
        onClick={() => onCommand({ kind: "previousPeriod" })}
      />
      <IconButton
        label={`Next ${labels[calendar.view]}`}
        icon={ChevronRight}
        onClick={() => onCommand({ kind: "nextPeriod" })}
      />
      <span data-drag-region className="min-w-0 flex-1 truncate px-2 text-[15px] leading-5 font-semibold">
        {calendar.title}
      </span>
      <div role="radiogroup" aria-label="View" className="flex h-7 shrink-0 items-center rounded-md bg-badge p-0.5">
        {views.map((view) => (
          // biome-ignore lint/a11y/useSemanticElements: a segmented control: buttons with radio semantics, named by their text.
          <button
            key={view}
            type="button"
            role="radio"
            aria-checked={calendar.view === view}
            title={`${labels[view]} (Ctrl+Alt+${views.indexOf(view) + 1})`}
            className={`h-6 rounded px-[10px] text-[13px] ${calendar.view === view ? "bg-window shadow-sm" : "text-secondary"}`}
            onClick={() => onCommand({ kind: "calendarView", view })}
          >
            {labels[view]}
          </button>
        ))}
      </div>
      <IconButton label="Reminders" icon={Bell} onClick={() => onCommand({ kind: "reminders" })} />
      <IconButton
        label="Search Events"
        keys="Ctrl+Alt+F"
        icon={Search}
        onClick={() => onCommand({ kind: "calendarSearch" })}
      />
    </div>
  );
}

function TasksSegment({ tasks, onCommand }: { tasks: ToolbarTasks; onCommand: ToolbarProps["onCommand"] }) {
  return (
    <div data-segment="tasks" data-drag-region className="flex h-full min-w-0 flex-1 items-center gap-1 px-3">
      <IconButton
        label="New Task"
        keys="Ctrl+N"
        icon={Plus}
        disabled={tasks.canCreate === false}
        onClick={() => onCommand({ kind: "newTask" })}
      />
      <span data-drag-region className="min-w-0 flex-1 truncate px-2 text-[15px] leading-5 font-semibold">
        {tasks.title}
      </span>
      {tasks.showCompleted !== null && (
        <button
          type="button"
          aria-pressed={tasks.showCompleted}
          className="h-7 shrink-0 rounded-md px-[10px] text-[13px] hover:bg-selection-inactive"
          onClick={() => onCommand({ kind: "toggleCompleted" })}
        >
          Show Completed
        </button>
      )}
    </div>
  );
}

function ToolbarSegments({ props }: { props: ToolbarProps }) {
  return (
    <>
      <SidebarSegment
        mode={props.mode ?? "mail"}
        sidebarWidth={props.sidebarWidth}
        syncing={props.syncing}
        getMailDetails={props.getMailDetails}
        onCommand={props.onCommand}
      />
      {props.mode === "calendar" ? (
        <CalendarSegment
          calendar={props.calendar ?? { view: "week", title: props.title, paneWidth: 320 }}
          search={props.search}
          onCommand={props.onCommand}
        />
      ) : props.mode === "tasks" ? (
        <TasksSegment
          tasks={props.tasks ?? { title: props.title, showCompleted: null, paneWidth: 320 }}
          onCommand={props.onCommand}
        />
      ) : (
        <ListSegment
          mode={props.mode}
          people={props.people}
          listWidth={props.listWidth}
          title={props.title}
          subtitle={props.subtitle}
          onCommand={props.onCommand}
        />
      )}
      <ReaderSegment
        paneWidth={props.mode === "tasks" ? props.tasks?.paneWidth : props.calendar?.paneWidth}
        todoBar={props.todoBar}
        mode={props.mode ?? "mail"}
        selection={props.selection}
        canArchive={props.canArchive}
        moveTargets={props.moveTargets}
        flagNames={props.flagNames}
        maximized={props.maximized}
        search={props.search}
        onCommand={props.onCommand}
        messageActionsRef={props.messageActionsRef}
        restoreMailFocus={props.restoreMailFocus}
        windowControls={props.windowControls ?? true}
        palette={props.palette ?? false}
      />
    </>
  );
}

function BackButton({ label, onBack }: { label: string; onBack: () => void }) {
  return (
    <button
      type="button"
      aria-label={`Back to ${label}`}
      onClick={onBack}
      className="flex h-11 min-w-0 max-w-[45%] shrink-0 items-center rounded-md pr-2 text-[15px] leading-5 text-accent hover:bg-selection-inactive"
    >
      <ChevronLeft size={24} className="shrink-0" />
      <span className="truncate">{label}</span>
    </button>
  );
}

// A narrow window's toolbar: Back and the pane's own controls, and in the
// list, the search field on a row of its own under it.
function NarrowToolbar({ props, narrow }: { props: ToolbarProps; narrow: ToolbarNarrow }) {
  const { pane } = narrow;
  const back = pane === "list" ? "Mailboxes" : pane === "reader" ? props.title : narrow.back;
  const titles: Partial<Record<ToolbarNarrow["pane"], string>> = {
    mailboxes: "Mailboxes",
    list: props.title,
    module: props.calendar?.title ?? props.tasks?.title ?? props.title,
    calendars: "Calendars",
    taskLists: "Lists",
    tasks: props.tasks?.title,
    books: "Address Books",
    people: props.title,
  };
  const title = narrow.title ?? titles[pane] ?? "";
  const subtitle = pane === "list" || pane === "people" ? props.subtitle : "";
  const command = (cmd: ToolbarCommand) => () => props.onCommand(cmd);
  return (
    <>
      <div
        role="toolbar"
        onPointerDownCapture={props.onPointerDownCapture}
        onKeyDownCapture={props.onKeyDownCapture}
        onClickCapture={restoreOnToolbarClick(props)}
        aria-label="Toolbar"
        className="flex h-[52px] shrink-0 items-center gap-1 border-b border-separator bg-toolbar px-1"
      >
        {back !== undefined && <BackButton label={back} onBack={narrow.onBack} />}
        <div className={`flex min-w-0 flex-1 flex-col ${back !== undefined ? "pl-1" : "pl-3"}`}>
          <span className="text-toolbar-title truncate">{title}</span>
          {subtitle && <span className="text-toolbar-subtitle truncate text-secondary">{subtitle}</span>}
        </div>
        {pane === "mailboxes" && (
          <>
            <GetMailButton
              narrow
              syncing={props.syncing}
              details={props.getMailDetails}
              onClick={command({ kind: "getMail" })}
            />
            <ToolbarButton
              label="Settings"
              className={TOUCH_CLASS}
              icon={<Settings size={20} />}
              onClick={command({ kind: "settings" })}
            />
          </>
        )}
        {pane === "list" && (
          <ToolbarButton
            label="New Message"
            className={TOUCH_CLASS}
            icon={<SquarePen size={20} />}
            onClick={command({ kind: "compose" })}
          />
        )}
        {pane === "day" && (
          <>
            <button
              type="button"
              className="h-11 shrink-0 rounded-md px-3 text-[15px] leading-5 text-accent hover:bg-selection-inactive"
              onClick={command({ kind: "today" })}
            >
              Today
            </button>
            <ToolbarButton
              label="New Event"
              className={TOUCH_CLASS}
              icon={<Plus size={20} />}
              disabled={props.calendar?.canCreate === false}
              onClick={command({ kind: "newEvent" })}
            />
          </>
        )}
        {pane === "people" && (
          <ToolbarButton
            label="New Contact"
            className={TOUCH_CLASS}
            icon={<UserPlus size={20} />}
            disabled={!props.people?.canCreate}
            onClick={command({ kind: "newContact" })}
          />
        )}
        {pane === "tasks" && (
          <ToolbarButton
            label="New Task"
            className={TOUCH_CLASS}
            icon={<Plus size={20} />}
            disabled={props.tasks?.canCreate === false}
            onClick={command({ kind: "newTask" })}
          />
        )}
      </div>
      {(pane === "list" || pane === "people") && (
        <div className="flex h-11 shrink-0 items-center border-b border-separator bg-toolbar px-3">{props.search}</div>
      )}
    </>
  );
}

/** MessageBarProps are the narrow window's message bar's inputs. */
export type MessageBarProps = Pick<
  ToolbarProps,
  | "selection"
  | "canArchive"
  | "moveTargets"
  | "flagNames"
  | "onCommand"
  | "onPointerDownCapture"
  | "onKeyDownCapture"
  | "messageActionsRef"
  | "restoreMailFocus"
>;

// BAR_WIDTHS are the bar's buttons at their minimum: each is a touch target.
const BAR_WIDTHS: readonly number[] = MESSAGE_ACTION_ORDER.map(() => BAR_WIDTH);

/** MessageBar is a narrow window's message actions, in a bar at the foot of Mail. */
export function MessageBar(props: MessageBarProps) {
  const bar = useRef<HTMLDivElement>(null);
  const [fit, setFit] = useState<{ available: number; gap: number } | null>(null);
  const controls = useMessageControls(props.selection, props.onCommand, props.restoreMailFocus, true);
  // The bar's buttons are all 44 wide, so only its own width has to be
  // measured. available <= 0 (no layout yet) shows every action.
  useLayoutEffect(() => {
    const element = bar.current;
    if (!element) return;
    const measure = () => {
      const style = getComputedStyle(element);
      setFit({
        available: Math.max(
          0,
          element.getBoundingClientRect().width -
            (Number.parseFloat(style.paddingLeft) || 0) -
            (Number.parseFloat(style.paddingRight) || 0) -
            (Number.parseFloat(style.borderLeftWidth) || 0) -
            (Number.parseFloat(style.borderRightWidth) || 0),
        ),
        gap: Number.parseFloat(style.columnGap) || 0,
      });
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  const count = fit ? fitItems(fit.available, BAR_WIDTHS, BAR_WIDTH, fit.gap) : MESSAGE_ACTION_ORDER.length;
  const hidden = MESSAGE_ACTION_ORDER.slice(count);
  return (
    <div
      ref={(node) => {
        bar.current = node;
        if (props.messageActionsRef) props.messageActionsRef.current = node;
      }}
      {...controls.keys}
      data-message-actions
      tabIndex={-1}
      role="toolbar"
      onPointerDownCapture={props.onPointerDownCapture}
      onKeyDownCapture={props.onKeyDownCapture}
      aria-label="Message Actions"
      className="flex shrink-0 items-center gap-1 border-t border-separator bg-toolbar px-1 pt-1 pb-[max(4px,env(safe-area-inset-bottom))]"
    >
      <MessageActions
        bar
        shown={controls.shown}
        selection={props.selection}
        canArchive={props.canArchive}
        moveTargets={props.moveTargets}
        onCommand={props.onCommand}
        leaveButton={controls.leaveButton}
        onOpenMenu={(kind) =>
          controls.openMenu(
            kind,
            kind === "flag" ? flagItems(props.selection, props.flagNames) : moveItems(props.moveTargets),
          )
        }
        count={count}
      />
      {hidden.length > 0 && (
        <MoreButton
          bar
          expanded={controls.shown === "more"}
          onClick={controls.openMenu(
            "more",
            overflowItems(hidden, props.selection, props.canArchive, props.moveTargets, props.flagNames),
          )}
        />
      )}
      {controls.popup}
    </div>
  );
}

function restoreOnToolbarClick(props: ToolbarProps): DOMAttributes<HTMLDivElement>["onClickCapture"] {
  if ((props.mode ?? "mail") !== "mail" || !props.restoreMailFocus) return;
  return (event) => {
    if (event.detail === 0 || !(event.target instanceof Element)) return;
    const button = event.target.closest("button");
    // The message actions already handle focus themselves, including their menus.
    if (!button || !event.currentTarget.contains(button) || button.closest("[data-message-actions]")) return;
    props.restoreMailFocus?.(true);
  };
}

/** Toolbar is the window's top strip, split into segments for the panes. */
export function Toolbar(props: ToolbarProps) {
  if (props.narrow) return <NarrowToolbar props={props} narrow={props.narrow} />;

  return (
    <div
      role="toolbar"
      onPointerDownCapture={props.onPointerDownCapture}
      onKeyDownCapture={props.onKeyDownCapture}
      onClickCapture={restoreOnToolbarClick(props)}
      aria-label="Toolbar"
      data-drag-region
      className="flex h-[52px] shrink-0 items-center border-b border-separator bg-toolbar"
    >
      <ToolbarSegments props={props} />
    </div>
  );
}
