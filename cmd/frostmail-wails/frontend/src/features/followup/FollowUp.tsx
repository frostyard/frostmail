// The sidebar's Follow Up section (docs/specs/ui.md, Sidebar): the
// conversations waiting on other people, sent mail with no reply for 3 days
// or more, as maild's thread.awaitingOthers picks them, VIPs first.
import { ChevronDown, Star, X } from "lucide-react";
import { type KeyboardEvent, useLayoutEffect, useRef, useState } from "react";

import { displayName } from "../../lib/format";
import type { Awaiting, AwaitingThread } from "../../rpc/gen/api";

/** FOLLOW_UP_DAYS is how long a message waits before the section lists it. */
export const FOLLOW_UP_DAYS = 3;

/** FOLLOW_UP_LIMIT is how many conversations the section asks maild for. */
export const FOLLOW_UP_LIMIT = 25;

/** subjectLabel is a subject, or "(No Subject)" when it is blank, as a list row shows it. */
function subjectLabel(subject: string): string {
  return subject.trim() === "" ? "(No Subject)" : subject;
}

/** toLine names the first two recipients, then counts the rest. */
function toLine(thread: AwaitingThread): string {
  const names = thread.recipients.slice(0, 2).map(displayName).join(", ");
  const more = thread.recipientCount > 2 ? ` & ${thread.recipientCount - 2} more` : "";
  return `To: ${names}${more}`;
}

/** waitingLine says how long the thread's newest message has waited. */
function waitingLine(days: number): string {
  return days === 1 ? "Waiting 1 day" : `Waiting ${days} days`;
}

/** FollowUpSectionProps are the Follow Up section's inputs. */
export interface FollowUpSectionProps {
  /** The conversations waiting on other people; none while they load. */
  awaiting: Awaiting | undefined;
  onOpen: (thread: AwaitingThread) => void;
  onDismiss: (thread: AwaitingThread) => void;
  onContextMenu: (thread: AwaitingThread, x: number, y: number) => void;
  /** ArrowUp was pressed on the heading or the first row. */
  onLeave: () => void;
}

/** moveFocus is the section's keyboard: Down on the heading goes to the first
 *  row, Up and Down go from row to row, Up on the heading or the first row
 *  leaves, Right to a row's Dismiss and Left back. Tab goes to the next pane, as
 *  everywhere in the window. */
function moveFocus(event: KeyboardEvent<HTMLElement>, onLeave: () => void) {
  if (event.ctrlKey || event.altKey || event.shiftKey || event.metaKey) return;
  const row = (event.target as Element).closest("li");
  const [open, dismiss] = row?.querySelectorAll("button") ?? [];
  let to: Element | null | undefined;
  if (event.key === "ArrowDown") {
    const next = row ? row.nextElementSibling : event.currentTarget.querySelector("li");
    to = next?.querySelector("button");
  } else if (event.key === "ArrowUp") to = row?.previousElementSibling?.querySelector("button");
  else if (event.key === "ArrowRight") to = dismiss;
  else if (event.key === "ArrowLeft") to = open;
  else return;
  event.preventDefault();
  event.stopPropagation();
  if (to instanceof HTMLElement) to.focus();
  else if (event.key === "ArrowUp") onLeave();
}

/** Row is one conversation: a button that opens it, and one that dismisses
 *  it, shown on hover and while the keyboard is on the row. */
function Row({
  thread,
  onOpen,
  onDismiss,
  onContextMenu,
}: { thread: AwaitingThread } & Omit<FollowUpSectionProps, "awaiting" | "onLeave">) {
  const row = useRef<HTMLLIElement>(null);
  // A row that goes with the focus in it hands the focus to its neighbor.
  // This cleanup runs while the row is still in the document.
  useLayoutEffect(() => {
    const li = row.current;
    return () => {
      if (!li?.contains(document.activeElement)) return;
      (li.nextElementSibling ?? li.previousElementSibling)?.querySelector("button")?.focus();
    };
  }, []);
  const subject = subjectLabel(thread.message.subject);
  return (
    <li
      ref={row}
      className="group relative"
      onContextMenu={(event) => {
        event.preventDefault();
        onContextMenu(thread, event.clientX, event.clientY);
      }}
      onKeyDown={(event) => {
        if (event.key !== "ContextMenu" && !(event.key === "F10" && event.shiftKey)) return;
        event.preventDefault();
        event.stopPropagation();
        const rect = event.currentTarget.getBoundingClientRect();
        onContextMenu(thread, rect.left, rect.bottom);
      }}
    >
      <button
        type="button"
        onClick={() => onOpen(thread)}
        className="flex w-full flex-col px-4 py-1.5 text-left hover:bg-selection-inactive"
      >
        <span className="flex w-full min-w-0 items-center gap-1 group-hover:pr-7 group-has-focus-visible:pr-7 pointer-coarse:pr-8">
          {thread.vip && <Star size={12} className="shrink-0 text-accent" aria-label="VIP" />}
          <span className="truncate text-[13px] leading-[18px]">{subject}</span>
        </span>
        <span className="truncate text-[12px] leading-4 text-secondary">{toLine(thread)}</span>
        <span className="text-[12px] leading-4 text-secondary">{waitingLine(thread.waitingDays)}</span>
      </button>
      {/* Clear of the sidebar's overlay scrollbar, which takes the presses at the edge. */}
      <button
        type="button"
        aria-label={`Dismiss “${subject}”`}
        title="Dismiss"
        onClick={() => onDismiss(thread)}
        className="absolute top-[5px] right-5 flex size-5 items-center justify-center rounded text-secondary opacity-0 hover:bg-selection-sidebar hover:text-primary group-hover:opacity-100 group-has-focus-visible:opacity-100 pointer-coarse:top-0 pointer-coarse:right-0 pointer-coarse:size-11 pointer-coarse:opacity-100"
      >
        <X size={14} aria-hidden="true" />
      </button>
    </li>
  );
}

/** FollowUpSection lists the conversations waiting on other people, and hides itself when none wait. */
export function FollowUpSection({ awaiting, onLeave, ...actions }: FollowUpSectionProps) {
  const [open, setOpen] = useState(true);
  if (awaiting === undefined || awaiting.threads.length === 0) return null;
  return (
    <section aria-label="Follow Up" onKeyDown={(event) => moveFocus(event, onLeave)}>
      <div className="group flex items-center">
        <button
          type="button"
          aria-expanded={open}
          title={`Sent mail with no reply for ${FOLLOW_UP_DAYS} days or more`}
          onClick={() => setOpen(!open)}
          className="flex h-[26px] min-w-0 flex-1 items-center gap-1 border-0 bg-transparent pl-3 text-left text-sidebar-section text-secondary"
        >
          <span className="truncate">Follow Up</span>
          <ChevronDown size={12} className={`shrink-0 opacity-0 group-hover:opacity-100 ${open ? "" : "-rotate-90"}`} />
        </button>
      </div>
      {open && (
        <>
          <ul>
            {awaiting.threads.map((thread) => (
              <Row key={thread.threadId} thread={thread} {...actions} />
            ))}
          </ul>
          {awaiting.total > awaiting.threads.length && (
            <p className="px-4 py-1.5 text-[12px] leading-4 text-secondary">
              {`Showing ${awaiting.threads.length} of ${awaiting.total}`}
            </p>
          )}
        </>
      )}
    </section>
  );
}
