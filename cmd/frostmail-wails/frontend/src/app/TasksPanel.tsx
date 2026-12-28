// The Tasks panel keeps the task list, and its scroll position, between visits.
import { type RefObject, useLayoutEffect, useRef, useState } from "react";
import { type TasksHandle, TasksModule } from "./TasksModule";
import type { TasksData } from "./useTasks";

interface TasksPanelProps {
  active: boolean;
  data: TasksData;
  handle: RefObject<TasksHandle | null>;
  resizeSidebar: (delta: number) => void;
  endDrag: () => void;
}

/** TasksPanel mounts on first visit and stays, hidden and inert, while another module shows. */
export function TasksPanel({ active, handle, ...props }: TasksPanelProps) {
  const [visited, setVisited] = useState(false);
  if (active && !visited) setVisited(true);
  const panel = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    // The web view may leave the keyboard with a hidden control for a while.
    const focused = panel.current?.ownerDocument.activeElement;
    if (!active && focused instanceof HTMLElement && panel.current?.contains(focused)) focused.blur();
  }, [active]);

  if (!visited) return null;
  return (
    <div ref={panel} hidden={!active} inert={!active} className={active ? "flex min-h-0 flex-1 flex-col" : undefined}>
      <TasksModule ref={handle} active={active} {...props} />
    </div>
  );
}
