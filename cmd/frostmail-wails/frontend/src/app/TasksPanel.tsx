// The Tasks panel owns DOM state across module switches, not across sessions.
import { type RefObject, useLayoutEffect, useRef, useState } from "react";
import { useUI } from "../data/stores";
import { isNarrow, tasksPane } from "./narrow";
import { type TasksHandle, TasksModule } from "./TasksModule";
import type { TasksData } from "./useTasks";

type TextControl = HTMLInputElement | HTMLTextAreaElement;

function textControl(element: HTMLElement): element is TextControl {
  return element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement;
}

function remember(element: HTMLElement) {
  const selection =
    textControl(element) && element.selectionStart !== null && element.selectionEnd !== null
      ? ([element.selectionStart, element.selectionEnd, element.selectionDirection ?? undefined] as const)
      : null;
  return { element, selection };
}

function restore(saved: ReturnType<typeof remember> | null, panel: HTMLElement): boolean {
  if (!saved) return false;
  const { element, selection } = saved;
  if (!panel.contains(element) || element.closest("[hidden], [inert]")) return false;
  element.focus({ preventScroll: true });
  if (element.ownerDocument.activeElement !== element) return false;
  if (selection && textControl(element)) element.setSelectionRange(...selection);
  return true;
}

interface TasksPanelProps {
  active: boolean;
  data: TasksData;
  handle: RefObject<TasksHandle | null>;
  resizeSidebar: (delta: number) => void;
  endDrag: () => void;
}

/** TasksPanel mounts on first visit and keeps the inactive panes hidden and inert. */
export function TasksPanel({ active, handle, ...props }: TasksPanelProps) {
  const [visited, setVisited] = useState(false);
  if (active && !visited) setVisited(true);
  const panel = useRef<HTMLDivElement>(null);
  const saved = useRef<ReturnType<typeof remember> | null>(null);
  useLayoutEffect(
    () =>
      useUI.subscribe((next, previous) => {
        if (previous.module !== "tasks" || next.module === "tasks") return;
        // Capture before React hides the panel and the web view moves focus.
        const root = panel.current;
        const element = root?.ownerDocument.activeElement;
        if (element instanceof HTMLElement && root?.contains(element)) saved.current = remember(element);
      }),
    [],
  );
  useLayoutEffect(() => {
    const root = panel.current;
    if (!active || !root || restore(saved.current, root)) return;
    const ui = useUI.getState();
    const narrowPane = isNarrow() ? tasksPane(ui.taskListsOpen, ui.tasksSelected) : null;
    const pane =
      narrowPane === "taskLists"
        ? "sidebar"
        : narrowPane === "tasks"
          ? "list"
          : narrowPane === "task"
            ? "reader"
            : !ui.sidebarVisible && ui.tasksFocus === "sidebar"
              ? "list"
              : ui.tasksFocus;
    handle.current?.focus(pane, { preventScroll: true });
  }, [active, handle]);

  if (!visited) return null;
  return (
    <div
      ref={panel}
      hidden={!active}
      inert={!active}
      className={active ? "flex min-h-0 flex-1 flex-col" : undefined}
      onBlurCapture={(event) => {
        if (useUI.getState().module === "tasks") saved.current = remember(event.target);
      }}
    >
      <TasksModule ref={handle} active={active} {...props} />
    </div>
  );
}
