// Shared Tasks and To-Do bar data, with event refreshes and optimistic writes.
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { useClient } from "../data/session";
import { useMail, useUI } from "../data/stores";
import { ViewModel } from "../data/view";
import type { TaskListSection } from "../features/tasks/TasksSidebar";
import { TaskDrafts } from "../lib/taskDrafts";
import { openCount, sourceTasks } from "../lib/taskText";
import type { Client, Collection, Event, MessageSummary, Task } from "../rpc/gen/api";
import { revealMessage } from "./openMessage";
import { useCalendarFrame } from "./useCalendar";

const noSubscribe = () => () => {};
const zero = () => 0;

function useFlagged(client: Client, active: boolean) {
  const [model, setModel] = useState<ViewModel | null>(null);
  useEffect(() => {
    if (!active) {
      setModel(null);
      return;
    }
    const view = new ViewModel(client, { flagged: true });
    setModel(view);
    view.ensure(0, 200);
    return () => view.close();
  }, [client, active]);
  useSyncExternalStore(model?.subscribe ?? noSubscribe, model?.getVersion ?? zero);
  const messages: MessageSummary[] = [];
  if (active && model) {
    for (let i = 0; i < Math.min(200, model.count); i++) {
      const row = model.row(i);
      if (row) messages.push(row);
    }
  }
  return { messages, count: active ? (model?.count ?? 0) : 0 };
}

function useTaskRecords(client: Client, active: boolean) {
  const [tasks, setTasks] = useState<Task[]>([]);
  const [collections, setCollections] = useState<Collection[]>([]);
  const [collectionsStatus, setCollectionsStatus] = useState<"loading" | "ready" | "failed">("loading");
  const generation = useRef({ tasks: 0, collections: 0 });
  const refresh = useCallback(() => {
    const request = ++generation.current.tasks;
    void client.tasks
      .list({ completed: true })
      .then((result) => {
        if (request === generation.current.tasks) setTasks(result);
      })
      .catch((err: unknown) => console.warn("tasks list", err));
  }, [client]);
  const loadCollections = useCallback(() => {
    const request = ++generation.current.collections;
    // A refresh must not make a ready field flash its loading or no-list state.
    setCollectionsStatus((current) => (current === "ready" ? "ready" : "loading"));
    void client.account
      .collections({ kind: "tasklist" })
      .then((result) => {
        if (request !== generation.current.collections) return;
        setCollections(result.filter((list) => list.enabled));
        setCollectionsStatus("ready");
      })
      .catch((err: unknown) => {
        if (request === generation.current.collections) setCollectionsStatus("failed");
        console.warn("task lists", err);
      });
  }, [client]);
  useEffect(() => {
    if (!active) return;
    refresh();
    loadCollections();
    const timers = new Map<Event["event"], ReturnType<typeof setTimeout>>();
    const off = client.transport.onEvent((event) => {
      const load =
        event.event === "tasks.changed" ? refresh : event.event === "account.changed" ? loadCollections : null;
      if (!load) return;
      clearTimeout(timers.get(event.event));
      timers.set(event.event, setTimeout(load, 100));
    });
    return () => {
      for (const timer of timers.values()) clearTimeout(timer);
      generation.current.tasks++;
      generation.current.collections++;
      off();
    };
  }, [client, active, refresh, loadCollections]);
  return { tasks, collections, collectionsStatus, setTasks, refresh, generation };
}

// useDrafts keeps the task pane's drafts, also after the user went to
// another task. A saved value shows at once, and the tasks are read again.
function useDrafts(client: Client, { tasks, setTasks, refresh }: ReturnType<typeof useTaskRecords>) {
  const drafts = useMemo(
    () =>
      new TaskDrafts(
        (id, change, shown) => client.tasks.update({ id, ...change, shown }),
        (id, change) => {
          setTasks((previous) => previous.map((task) => (task.id === id ? { ...task, ...change } : task)));
          refresh();
        },
      ),
    [client, setTasks, refresh],
  );
  useEffect(() => drafts.loaded(tasks), [drafts, tasks]);
  return drafts;
}

/** useTasks supplies the Tasks module and Mail's optional To-Do bar. */
export function useTasks() {
  const client = useClient();
  const ui = useUI();
  const active = ui.module === "tasks" || (ui.module === "mail" && ui.todoBar);
  const frame = useCalendarFrame(active);
  const records = useTaskRecords(client, active);
  const { tasks, collections, setTasks, refresh, generation } = records;
  const accounts = useMail((state) => state.accounts);
  const flagged = useFlagged(client, active);
  const drafts = useDrafts(client, records);
  const [ticks, setTicks] = useState({ source: ui.tasksSource, ids: new Set<number>() });
  const ticked = ticks.source === ui.tasksSource ? ticks.ids : new Set<number>();
  useEffect(() => setTicks({ source: ui.tasksSource, ids: new Set() }), [ui.tasksSource]);
  const sections: TaskListSection[] = accounts
    .map((account) => ({
      accountId: account.id,
      title: account.email,
      lists: collections
        .filter((list) => list.accountId === account.id)
        .map((list) => ({
          id: list.id,
          name: list.name,
          readOnly: list.readOnly || account.readOnly,
          count: openCount(tasks, list.id, frame.today),
        })),
    }))
    .filter((section) => section.lists.length > 0);
  const lists = sections.flatMap((section) => section.lists.map((list) => ({ ...list, account: section.title })));
  const noLists = records.collectionsStatus === "ready" && !lists.some((list) => !list.readOnly);
  const canCreateDefault =
    records.collectionsStatus === "failed" || (records.collectionsStatus === "ready" && !noLists);
  const selectedList = typeof ui.tasksSource === "number" ? lists.find((list) => list.id === ui.tasksSource) : null;
  const canCreate =
    ui.tasksSource !== "flagged" &&
    !selectedList?.readOnly &&
    (typeof ui.tasksSource === "number" ? records.collectionsStatus !== "loading" && !noLists : canCreateDefault);
  const shown = sourceTasks(tasks, ui.tasksSource, {
    today: frame.today,
    showCompleted: ui.tasksShowCompleted,
    ticked,
  });
  const rows = ui.tasksSource === "flagged" ? flagged.messages : shown;
  useEffect(() => {
    if (active && ui.tasksSelected !== null && !rows.some((row) => row.id === ui.tasksSelected)) ui.selectTask(null);
  }, [active, rows, ui.tasksSelected, ui.selectTask]);
  const writable = (id: number) => {
    const task = tasks.find((task) => task.id === id);
    return task && !task.readOnly && !lists.find((list) => list.id === task.listId)?.readOnly;
  };
  const failed = (label: string, err: unknown) => {
    console.warn(label, err);
    refresh();
  };
  const toggle = (id: number, completed: boolean) => {
    if (!writable(id)) return;
    generation.current.tasks++;
    setTasks((previous) => previous.map((task) => (task.id === id ? { ...task, completed } : task)));
    if (completed) setTicks((previous) => ({ source: ui.tasksSource, ids: new Set([...previous.ids, id]) }));
    void client.tasks.update({ id, completed }).catch((err: unknown) => failed("toggle task", err));
  };
  const create = async (title: string): Promise<void> => {
    if (!canCreate) throw new Error(noLists ? "no task list to add to" : "this source cannot accept a task");
    const params =
      typeof ui.tasksSource === "number"
        ? { listId: ui.tasksSource }
        : ui.tasksSource === "today"
          ? { due: frame.today }
          : {};
    await client.tasks.create({ title, ...params });
  };
  // A subtask goes in its parent's list. A subtask has none of its own:
  // the servers keep 1 level.
  // Its promise rejects with why no subtask was made, which the field that
  // asked shows beside the title it keeps.
  const createSubtask = async (parentId: number, title: string): Promise<void> => {
    const parent = tasks.find((task) => task.id === parentId);
    if (!parent || parent.readOnly || parent.parentId !== undefined) throw new Error("this task cannot have a subtask");
    await client.tasks.create({ title, listId: parent.listId, parentId });
  };
  const createDefault = async (title: string): Promise<void> => {
    if (!canCreateDefault) throw new Error(noLists ? "no task list to add to" : "task lists are still loading");
    await client.tasks.create({ title });
  };
  const remove = (id: number) => {
    if (!writable(id)) return;
    const removed = new Set([id, ...tasks.filter((task) => task.parentId === id).map((task) => task.id)]);
    const index = shown.findIndex((task) => task.id === id);
    const remaining = shown.filter((task) => !removed.has(task.id));
    ui.selectTask(remaining[index]?.id ?? remaining[index - 1]?.id ?? null);
    generation.current.tasks++;
    setTasks((previous) => previous.filter((task) => !removed.has(task.id)));
    void client.tasks.delete({ id }).catch((err: unknown) => failed("delete task", err));
  };
  const clearFlag = (id: number) => {
    void client.message
      .setFlags({ ids: [id], changes: { flagColor: 0 } })
      .catch((err: unknown) => console.warn("clear flag", err));
  };
  const openMessage = (id: number) => {
    void revealMessage(client, id)
      .then(() => useUI.getState().setModule("mail"))
      .catch((err: unknown) => console.warn("open message", err));
  };
  const title =
    ui.tasksSource === "today"
      ? "Today"
      : ui.tasksSource === "all"
        ? "All Tasks"
        : ui.tasksSource === "flagged"
          ? "Flagged Mail"
          : (lists.find((list) => list.id === ui.tasksSource)?.name ?? "");
  return {
    ...frame,
    tasks,
    shown,
    messages: flagged.messages,
    ticked,
    sections,
    lists,
    noLists,
    canCreate,
    canCreateDefault,
    title,
    counts: {
      today: openCount(tasks, "today", frame.today),
      all: openCount(tasks, "all", frame.today),
      flagged: flagged.count,
    },
    toggle,
    create,
    createSubtask,
    createDefault,
    drafts,
    remove,
    clearFlag,
    openMessage,
  };
}

/** TasksData is the shared Tasks data and actions. */
export type TasksData = ReturnType<typeof useTasks>;
