// Tasks panes and keyboard actions.

import { forwardRef, useImperativeHandle, useRef } from "react";
import { type Pane, useUI } from "../data/stores";
import { ModuleBar } from "../features/sidebar/ModuleBar";
import { TaskList } from "../features/tasks/TaskList";
import { TaskPane } from "../features/tasks/TaskPane";
import { TasksSidebar } from "../features/tasks/TasksSidebar";
import type { Command } from "../lib/keymap";
import { panePercent } from "../lib/panes";
import { useTaskDrafts } from "../lib/taskDrafts";
import { taskLines } from "../lib/taskText";
import type { Task } from "../rpc/gen/api";
import { Splitter } from "../ui/Splitter";
import { tasksPane, useNarrow } from "./narrow";
import type { TasksData } from "./useTasks";

/** TasksHandle focuses panes and editing fields. */
export interface TasksHandle {
  focus: (pane: Pane) => void;
  focusNewTask: () => void;
  focusTitle: () => void;
  hasUnsaved: () => boolean;
}

/** tasksCommand handles task navigation and writes. */
export function tasksCommand(command: Command, data: TasksData, handle: TasksHandle | null): boolean {
  const ui = useUI.getState();
  if (command === "escape") ui.selectTask(null);
  else if (command === "compose") handle?.focusNewTask();
  else {
    if (ui.tasksFocus !== "list") return false;
    const flagged = ui.tasksSource === "flagged";
    const rows = flagged ? data.messages : data.shown;
    const current = rows.findIndex((row) => row.id === ui.tasksSelected);
    let index: number;
    switch (command) {
      case "previous":
        index = Math.max(0, current - 1);
        break;
      case "next":
        index = Math.min(rows.length - 1, current + 1);
        break;
      case "first":
        index = 0;
        break;
      case "last":
        index = rows.length - 1;
        break;
      case "pageDown": {
        const task = data.shown.find((task) => task.id === ui.tasksSelected);
        if (flagged && ui.tasksSelected !== null) data.clearFlag(ui.tasksSelected);
        else if (task) data.toggle(task.id, !task.completed);
        return true;
      }
      case "delete":
        if (!flagged && ui.tasksSelected !== null) data.remove(ui.tasksSelected);
        return true;
      case "open":
        if (flagged && ui.tasksSelected !== null) data.openMessage(ui.tasksSelected);
        else handle?.focusTitle();
        return true;
      default:
        return false;
    }
    const row = rows[index];
    if (row) ui.selectTask(row.id);
  }
  return true;
}

interface TasksModuleProps {
  /** The current module is Tasks. */
  active: boolean;
  data: TasksData;
  resizeSidebar: (delta: number) => void;
  endDrag: () => void;
}

/** TasksModule connects the sidebar, list and task pane. */
export const TasksModule = forwardRef<TasksHandle, TasksModuleProps>(function TasksModule(
  { active, data, resizeSidebar, endDrag },
  ref,
) {
  const ui = useUI();
  const narrow = useNarrow();
  const sidebar = useRef<HTMLFieldSetElement>(null);
  const list = useRef<HTMLElement>(null);
  const reader = useRef<HTMLElement>(null);
  const newTask = useRef<HTMLInputElement>(null);
  const newSubtask = useRef<HTMLInputElement>(null);
  const title = useRef<HTMLInputElement>(null);
  useImperativeHandle(
    ref,
    () => ({
      focus: (pane) => {
        if (pane === "sidebar") sidebar.current?.focus();
        else if (pane === "list") list.current?.focus();
        else reader.current?.focus();
      },
      focusNewTask: () => newTask.current?.focus(),
      focusTitle: () => title.current?.focus(),
      hasUnsaved: () => !!(newTask.current?.value || newSubtask.current?.value || data.drafts.hasUnsaved()),
    }),
    [data.drafts],
  );
  const focus = (pane: Pane) => ({
    onFocus: () => ui.setTasksFocus(pane),
    onClick: () => ui.setTasksFocus(pane),
    onKeyDown: () => ui.setTasksFocus(pane),
  });
  const flagged = ui.tasksSource === "flagged";
  const task = flagged ? null : (data.shown.find((task) => task.id === ui.tasksSelected) ?? null);
  const message = flagged ? (data.messages.find((message) => message.id === ui.tasksSelected) ?? null) : null;
  const names = new Map(data.lists.map((list) => [list.id, list.name]));
  const sidebarList = (
    <TasksSidebar
      sections={data.sections}
      counts={data.counts}
      selected={ui.tasksSource}
      focused={ui.tasksFocus === "sidebar"}
      onSelect={ui.setTasksSource}
    />
  );
  const taskList = (
    <TaskList
      key={ui.tasksOpened}
      title={data.title}
      lines={taskLines(data.shown, typeof ui.tasksSource === "number" ? undefined : names)}
      messages={flagged ? data.messages : null}
      selected={ui.tasksSelected}
      focused={ui.tasksFocus === "list"}
      canCreate={!flagged && !data.lists.find((list) => list.id === ui.tasksSource)?.readOnly}
      createDisabled={!data.canCreate}
      noList={data.noLists}
      today={data.today}
      now={data.now}
      locale={data.locale}
      newTaskRef={newTask}
      onSelect={ui.selectTask}
      onToggle={flagged ? data.clearFlag : data.toggle}
      onCreate={data.create}
    />
  );
  // A draft refused after the user went on to another task.
  const drafts = useTaskDrafts(data.drafts);
  const left = data.tasks.find((other) => other.id !== task?.id && drafts.refused(other.id));
  const showLeft = (other: Task) => {
    if (!data.shown.some((row) => row.id === other.id)) {
      ui.setTasksSource(other.listId);
      if (other.completed && !ui.tasksShowCompleted) ui.toggleShowCompleted();
    }
    ui.selectTask(other.id);
    ui.openTaskLists(false);
  };
  // The task pane closes with the module.
  const taskPane = active && (
    <TaskPane
      task={task}
      message={message}
      list={data.lists.find((list) => list.id === task?.listId) ?? null}
      timeZone={data.timeZone}
      locale={data.locale}
      now={data.now}
      titleRef={title}
      newSubtaskRef={newSubtask}
      drafts={drafts}
      onNewSubtask={data.createSubtask}
      onDelete={data.remove}
      onOpenMessage={data.openMessage}
      onClearFlag={data.clearFlag}
    />
  );
  const leftNotice = left && (
    <p role="alert" className="m-3 mb-0 text-[12px] leading-4 text-flag-1">
      Your change to “{left.title}” was not saved.{" "}
      <button type="button" className="underline" onClick={() => showLeft(left)}>
        Show My Change
      </button>
    </p>
  );
  if (narrow) {
    // One pane at a time (docs/specs/ui.md, Narrow windows): the lists or
    // the task over the tasks, which stay mounted, and inert, under them.
    // The notice stands above whichever pane shows.
    const pane = tasksPane(ui.taskListsOpen, ui.tasksSelected);
    return (
      <div className="flex min-h-0 flex-1 flex-col" data-narrow-pane={pane}>
        {leftNotice}
        <div className="relative flex min-h-0 flex-1 flex-col">
          <section
            ref={list}
            aria-label="Task list"
            tabIndex={-1}
            inert={pane !== "tasks"}
            {...focus("list")}
            className="min-h-0 flex-1 outline-none"
          >
            {taskList}
          </section>
          {pane === "taskLists" && (
            <fieldset
              ref={sidebar}
              aria-label="Task Lists"
              tabIndex={-1}
              {...focus("sidebar")}
              className="absolute inset-0 z-10 m-0 overflow-y-auto border-0 bg-sidebar p-0 outline-none"
            >
              {sidebarList}
            </fieldset>
          )}
          {pane === "task" && (
            <section
              ref={reader}
              aria-label="Task details"
              tabIndex={-1}
              {...focus("reader")}
              className="absolute inset-0 z-10 overflow-y-auto bg-window outline-none"
            >
              {taskPane}
            </section>
          )}
        </div>
      </div>
    );
  }
  return (
    <div className="flex min-h-0 flex-1">
      {ui.sidebarVisible && (
        <>
          <fieldset
            ref={sidebar}
            aria-label="Task Lists"
            tabIndex={-1}
            {...focus("sidebar")}
            className="m-0 flex h-full shrink-0 flex-col border-0 bg-sidebar p-0 outline-none"
            style={{ width: ui.sidebarWidth }}
          >
            <div className="min-h-0 flex-1 overflow-y-auto">{sidebarList}</div>
            <ModuleBar modules={["mail", "calendar", "people", "tasks"]} current={ui.module} onSelect={ui.setModule} />
          </fieldset>
          {active && (
            <Splitter
              orientation="vertical"
              label="Resize sidebar"
              value={panePercent(ui.sidebarWidth)}
              onStart={endDrag}
              onMove={resizeSidebar}
              onEnd={endDrag}
            />
          )}
        </>
      )}
      <section
        ref={list}
        aria-label="Task list"
        tabIndex={-1}
        {...focus("list")}
        className="h-full min-w-0 flex-1 outline-none"
      >
        {taskList}
      </section>
      <section
        ref={reader}
        aria-label="Task details"
        tabIndex={-1}
        {...focus("reader")}
        className="flex h-full w-[320px] shrink-0 flex-col border-l border-separator outline-none"
      >
        {leftNotice}
        <div className="min-h-0 flex-1">{taskPane}</div>
      </section>
    </div>
  );
});
