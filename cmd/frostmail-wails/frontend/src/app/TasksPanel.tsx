// The Tasks panel keeps the task list, and its scroll position, between visits.
import { type RefObject, useLayoutEffect, useRef, useState } from "react";
import { useUI } from "../data/stores";
import { useNarrow } from "./narrow";
import { type TasksHandle, TasksModule } from "./TasksModule";
import type { TasksData } from "./useTasks";

interface TasksPanelProps {
  active: boolean;
  data: TasksData;
  handle: RefObject<TasksHandle | null>;
  resizeSidebar: (delta: number) => void;
  endDrag: () => void;
}

/**
 * TasksPanel mounts on first visit and stays, hidden and inert, while another
 * module shows. Two lists open anew on return instead: Flagged Mail, whose view
 * closes meanwhile, and one whose window went between wide and narrow, which
 * has no scroll position in the other layout.
 */
export function TasksPanel({ active, handle, ...props }: TasksPanelProps) {
  const flagged = useUI((state) => state.tasksSource === "flagged");
  const narrow = useNarrow();
  // The layout the panel is kept in; null while there is nothing to keep.
  const [kept, setKept] = useState<boolean | null>(null);
  const layout = active || (kept === narrow && !flagged) ? narrow : null;
  if (layout !== kept) setKept(layout);
  const panel = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    // The web view may leave the keyboard with a hidden control for a while.
    const focused = panel.current?.ownerDocument.activeElement;
    if (!active && focused instanceof HTMLElement && panel.current?.contains(focused)) focused.blur();
  }, [active]);

  if (layout === null) return null;
  return (
    <div ref={panel} hidden={!active} inert={!active} className={active ? "flex min-h-0 flex-1 flex-col" : undefined}>
      <TasksModule ref={handle} active={active} {...props} />
    </div>
  );
}
