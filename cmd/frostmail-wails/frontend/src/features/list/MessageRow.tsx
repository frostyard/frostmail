// One row of the message list (docs/specs/ui.md, Message list): the sender
// and the date on line 1, the subject and its thread count on line 2, a
// two-line preview, and the unread dot and the flag in the 24px gutter. The
// list container owns focus, selection and virtualization; the row only
// reports what the pointer did to it.
import { AlarmClock, Archive, BellOff, Flag, Paperclip, Star, Trash2 } from "lucide-react";
import type { DragEvent, MouseEvent } from "react";

import { isUnread } from "../../data/unread";
import { appLocale } from "../../lib/calendarDates";
import { flagName } from "../../lib/flags";
import { avatarTone, displayName, formatListDate, initials } from "../../lib/format";
import { whenText } from "../../lib/later";
import { PREVIEW_LINES, rowHeight } from "../../lib/listPreview";
import type { MessageSummary } from "../../rpc/gen/api";
import { AVATAR_CLASSES } from "../reader/MessageHeader";

/** ROW_HEIGHT is the height of a list row with the usual 2 lines of preview, in pixels. */
export const ROW_HEIGHT = 84;

export function messageRowId(id: number): string {
  return `message-list-row-${id}`;
}

/** SelectMode says how a click changes the selection. */
export type SelectMode = "replace" | "toggle" | "range";

/** RowAction is a command on a row's message alone. */
export type RowAction = "flag" | "archive" | "delete";

/** MessageRowProps are a row's inputs. */
export interface MessageRowProps {
  message: MessageSummary;
  vip?: boolean;
  photo?: string | null;
  selected: boolean;
  /** The list has keyboard focus: selected rows use the accent color. */
  focused: boolean;
  /** Conversation mode: show the thread count badge when above 1. */
  showThreadCount: boolean;
  /** The clock dates are formatted against. */
  now: Date;
  onSelect: (id: number, mode: SelectMode) => void;
  onContextMenu: (id: number, x: number, y: number) => void;
  onAction?: (id: number, action: RowAction) => void;
  onDragStart?: (id: number, event: DragEvent<HTMLDivElement>) => void;
  canArchive?: boolean;
  /** The message is an older copy of a draft: the row says a newer version is on this computer. */
  older?: boolean;
  /** Lines of preview, 0 to 5; 2 when absent. The row's height follows (rowHeight). */
  previewLines?: number;
}

// Tailwind only generates a class it finds whole in the source, so the seven
// flag colors are listed rather than built from the color number.
const FLAG_CLASSES: Record<number, string> = {
  1: "text-flag-1",
  2: "text-flag-2",
  3: "text-flag-3",
  4: "text-flag-4",
  5: "text-flag-5",
  6: "text-flag-6",
  7: "text-flag-7",
};

// As the flags: Tailwind needs each line-clamp class whole in the source.
const CLAMP_CLASSES: Record<number, string> = {
  1: "line-clamp-1",
  2: "line-clamp-2",
  3: "line-clamp-3",
  4: "line-clamp-4",
  5: "line-clamp-5",
};

/** joinClasses drops the empty parts and joins the rest with single spaces. */
function joinClasses(...parts: Array<string | false | undefined>): string {
  return parts.filter((part) => part !== undefined && part !== false).join(" ");
}

/** clickMode is the selection mode a click on a row asks for. */
function clickMode(event: MouseEvent<HTMLDivElement>): SelectMode {
  if (event.ctrlKey || event.metaKey) {
    return "toggle";
  }
  return event.shiftKey ? "range" : "replace";
}

/** MessageRow renders one message summary as a fixed-height list row. */
export function MessageRow(props: MessageRowProps) {
  const { message, selected, focused, showThreadCount, now, onSelect, onContextMenu, onAction, canArchive } = props;
  // A selected row in a focused list is accent with accent-contrast content;
  // in an unfocused list it is gray. Every secondary, tertiary and accent
  // part inside takes the contrast color with it.
  const contrast = selected && focused;
  const secondary = contrast ? "text-accent-contrast" : "text-secondary";
  const subject = message.subject.trim();
  const draft = message.flags.draft;
  // (No Subject) is tertiary, which has no contrast on the accent row.
  const subjectTone = subject === "" && !contrast && "text-tertiary";
  const lines = props.previewLines ?? PREVIEW_LINES;
  const reminder = message.remindAt
    ? `Reminder ${whenText(new Date(message.remindAt), now, Intl.DateTimeFormat().resolvedOptions().timeZone, appLocale(navigator.language))}`
    : undefined;
  const actions = [
    { action: "flag", label: message.flags.flagged ? "Unflag" : "Flag", shortcut: "Ctrl+Shift+L", Icon: Flag },
    { action: "archive", label: "Archive", shortcut: "Ctrl+Alt+A", Icon: Archive },
    { action: "delete", label: "Delete", shortcut: "Delete", Icon: Trash2 },
  ] as const;

  return (
    // biome-ignore lint/a11y/useKeyWithClickEvents: the list's listbox owns keyboard navigation; the row only reports the pointer.
    <div
      role="option"
      id={messageRowId(message.id)}
      tabIndex={-1}
      aria-selected={selected}
      data-message-id={message.id}
      draggable={props.onDragStart !== undefined}
      onDragStart={(event) => props.onDragStart?.(message.id, event)}
      style={lines === PREVIEW_LINES ? undefined : { height: rowHeight(lines) }}
      className={joinClasses(
        "group relative h-[84px] pt-2 pb-2 pr-3",
        props.photo === undefined || draft ? "pl-6" : "pl-16",
        contrast && "bg-accent text-accent-contrast",
        selected && !contrast && "bg-selection-inactive",
      )}
      onClick={(event) => onSelect(message.id, clickMode(event))}
      onContextMenu={(event) => {
        event.preventDefault();
        onContextMenu(message.id, event.clientX, event.clientY);
      }}
    >
      {!selected && <div className="absolute bottom-0 left-6 right-0 h-px bg-separator" />}
      {!draft && props.photo !== undefined && (
        <div
          data-avatar
          aria-hidden="true"
          className={joinClasses(
            "absolute left-6 top-2 size-8 overflow-hidden rounded-full flex items-center justify-center text-[13px] font-semibold text-white",
            props.photo === null && AVATAR_CLASSES[avatarTone(message.from.address)],
          )}
        >
          {props.photo === null ? (
            initials(message.from)
          ) : (
            <img src={props.photo} alt="" className="size-full object-cover" />
          )}
        </div>
      )}

      <div className="flex items-center gap-1">
        {!draft && props.vip && (
          <Star size={10} role="img" aria-label="VIP" className={joinClasses("shrink-0 fill-current", secondary)} />
        )}
        <span className="text-list-sender truncate flex-1">{draft ? "Draft" : displayName(message.from)}</span>
        <span className={joinClasses("flex shrink-0 items-center gap-1", onAction && "group-hover:hidden")}>
          {message.muted && (
            <span role="img" aria-label="Muted" title="Muted" className={joinClasses("shrink-0", secondary)}>
              <BellOff size={12} aria-hidden="true" />
            </span>
          )}
          {message.hasAttachments && (
            <Paperclip size={12} aria-label="Has attachments" className={joinClasses("shrink-0", secondary)} />
          )}
          {reminder && (
            <span role="img" aria-label={reminder} title={reminder} className={joinClasses("shrink-0", secondary)}>
              <AlarmClock size={12} aria-hidden="true" />
            </span>
          )}
          <span className={joinClasses("text-list-date tabular-nums shrink-0", secondary)}>
            {formatListDate(new Date(message.date), now)}
          </span>
        </span>
        {onAction && (
          // The row's actions under the pointer duplicate its keyboard commands
          // (each title names its own shortcut): they are mouse-only, so they
          // stay out of the accessibility tree and out of the tab order.
          <span aria-hidden="true" data-actions="" className="hidden shrink-0 items-center group-hover:flex">
            {actions
              .filter(({ action }) => action !== "archive" || canArchive)
              .map(({ action, label, shortcut, Icon }) => (
                // biome-ignore lint/a11y/useKeyWithClickEvents: a mouse-only duplicate of the row's keyboard command, hidden from assistive technology.
                // biome-ignore lint/a11y/noStaticElementInteractions: a mouse-only duplicate of the row's keyboard command, hidden from assistive technology.
                <span
                  key={action}
                  data-action={action}
                  title={`${label} (${shortcut})`}
                  className={joinClasses(
                    "flex h-[18px] w-[22px] items-center justify-center rounded border-0 bg-transparent p-0",
                    contrast
                      ? "text-accent-contrast hover:bg-accent-contrast/20"
                      : "text-secondary hover:bg-selection-inactive",
                  )}
                  onMouseDown={(event) => event.preventDefault()}
                  onDoubleClick={(event) => event.stopPropagation()}
                  onClick={(event) => {
                    event.stopPropagation();
                    onAction(message.id, action);
                  }}
                >
                  <Icon size={14} className={action === "flag" && message.flags.flagged ? "fill-current" : undefined} />
                </span>
              ))}
          </span>
        )}
      </div>

      <div className="flex items-center gap-1">
        <span className={joinClasses("text-list-subject truncate flex-1", subjectTone)}>
          {subject === "" ? "(No Subject)" : subject}
        </span>
        {!draft && showThreadCount && message.threadCount > 1 && (
          <span
            role="img"
            aria-label={`${message.threadCount} messages`}
            className="h-4 px-[5px] rounded-lg bg-badge text-badge-text text-[10px] font-semibold leading-4 shrink-0"
          >
            {message.threadCount}
          </span>
        )}
        {props.older && (
          <span
            title="This is an older copy. A newer version of this draft is on this computer."
            className="h-4 shrink-0 rounded-lg bg-badge px-[5px] text-[10px] font-semibold leading-4 text-badge-text"
          >
            Newer on This Computer
          </span>
        )}
      </div>

      {lines > 0 && (
        <div
          className={joinClasses("text-list-preview", CLAMP_CLASSES[lines] ?? CLAMP_CLASSES[PREVIEW_LINES], secondary)}
        >
          {message.preview}
        </div>
      )}

      {!draft && isUnread(message) && (
        <span
          role="img"
          aria-label="Unread"
          className={joinClasses(
            "absolute left-[7.5px] top-[12.5px] size-[9px] rounded-full",
            contrast ? "bg-accent-contrast" : "bg-accent",
          )}
        />
      )}
      {message.flags.flagged && (
        <Flag
          size={12}
          aria-label={`Flagged ${flagName(message.flags.flagColor)}`}
          className={joinClasses(
            "absolute left-[6px] top-[29px] fill-current",
            FLAG_CLASSES[message.flags.flagColor] ?? "",
          )}
        />
      )}
    </div>
  );
}
