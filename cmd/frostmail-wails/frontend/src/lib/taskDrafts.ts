// The task pane's drafts: what the user typed over a task's fields, until it
// is saved (ADR-0081).
import { useSyncExternalStore } from "react";
import { emptyNewTaskDraft, hasUnsentTitle, type NewTaskDraft } from "../data/newTaskDrafts";
import { ErrorCode, type Task, type TaskShown } from "../rpc/gen/api";
import { RPCError } from "../rpc/transport";

/** TaskField is a task's field the pane edits. */
export type TaskField = "title" | "notes" | "due";

const FIELDS: readonly TaskField[] = ["title", "notes", "due"];

/** TaskDraft is a field's draft. */
export interface TaskDraft {
  readonly text: string;
  /** What the field showed when the user began, or what the user saved last. */
  readonly shown: string;
  /** The text of the save that is under way. */
  readonly sent?: string;
  /** The text to save after that one. */
  readonly next?: string;
  /** The user went to another task during the save. */
  readonly left?: boolean;
  /** Why maild refused the save. The draft stays as it is until it is discarded. */
  readonly error?: string;
}

/** SaveTask writes a change made over shown. */
export type SaveTask = (id: number, change: TaskShown, shown: TaskShown) => Promise<unknown>;

/** TaskDrafts keeps the drafts of every task, so they outlive the pane that shows them. A field without a draft shows
 *  the task. Each field has one save under way at most, and the next is made over what that one sent: what maild
 *  answers was not shown, and may hold another device's change. */
export class TaskDrafts {
  private readonly drafts = new Map<string, TaskDraft>();
  private readonly subtasks = new Map<number, NewTaskDraft>();
  private readonly closeReaders = new Set<() => void>();
  checkingClose = false;
  private writes = 0;
  private readonly listeners = new Set<() => void>();
  private version = 0;

  /** saved is told of each change that was written. */
  constructor(
    private readonly save: SaveTask,
    private readonly saved: (id: number, change: TaskShown) => void = () => {},
  ) {}

  readonly subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  readonly getVersion = () => this.version;

  /** get is the draft of a field, if it has one. */
  get(id: number, field: TaskField): TaskDraft | undefined {
    return this.drafts.get(`${id}:${field}`);
  }

  /** refused reports whether a save of the task was refused. */
  refused(id: number): boolean {
    return FIELDS.some((field) => this.get(id, field)?.error !== undefined);
  }

  /** hasUnsaved reports edits not yet written, including refused changes. */
  hasUnsaved(): boolean {
    for (const draft of this.drafts.values()) {
      if (draft.text !== draft.shown || draft.sent !== undefined || draft.error !== undefined) return true;
    }
    return false;
  }

  /** watchInput lets Close read the focused text without triggering a save by blurring it. */
  watchInput(read: () => void): () => void {
    this.closeReaders.add(read);
    return () => this.closeReaders.delete(read);
  }

  captureInputs(): void {
    for (const read of this.closeReaders) read();
  }

  /** hasUnwritten excludes edits already sent, but includes the next edit in a save queue. */
  hasUnwritten(): boolean {
    for (const draft of this.drafts.values()) {
      if (draft.error !== undefined || draft.next !== undefined || draft.text !== (draft.sent ?? draft.shown))
        return true;
    }
    return [...this.subtasks.values()].some(hasUnsentTitle);
  }

  get writeVersion(): number {
    return this.writes;
  }

  saving(): boolean {
    for (const draft of this.drafts.values()) if (draft.sent !== undefined) return true;
    return [...this.subtasks.values()].some((draft) => draft.sentRevision !== undefined);
  }

  subtask(id: number): NewTaskDraft {
    return this.subtasks.get(id) ?? emptyNewTaskDraft();
  }

  updateSubtask(id: number, update: (draft: NewTaskDraft) => NewTaskDraft): void {
    const before = this.subtask(id);
    const draft = update(before);
    if (draft.sentRevision !== undefined && before.sentRevision === undefined) this.writes++;
    if (draft.title === "" && draft.error === "" && draft.sentRevision === undefined) this.subtasks.delete(id);
    else this.subtasks.set(id, draft);
    this.notify();
  }

  /** type takes what the user typed in a field of the task shown. */
  type(task: Task, field: TaskField, text: string): void {
    const draft = this.get(task.id, field) ?? { text: task[field], shown: task[field] };
    if (draft.error !== undefined || draft.text === text) return;
    this.put(
      task.id,
      field,
      draft.sent === undefined && text === draft.shown ? undefined : { ...draft, text, left: false },
    );
  }

  /** commit saves the field's text: now, or after the save under way. */
  commit(task: Task, field: TaskField, text: string): void {
    this.type(task, field, text);
    const draft = this.get(task.id, field);
    if (!draft || draft.error !== undefined) return;
    if (draft.sent === undefined) {
      if (text !== draft.shown) this.send(task.id, field, draft, text);
    } else this.put(task.id, field, { ...draft, next: text === draft.sent ? undefined : text });
  }

  /** reset gives up what the user typed and did not save, or the refused draft, and returns the text that stays. */
  reset(task: Task, field: TaskField): string {
    const draft = this.get(task.id, field);
    const sent = draft?.next ?? draft?.sent;
    this.put(task.id, field, draft && sent !== undefined ? { ...draft, text: sent } : undefined);
    return sent ?? task[field];
  }

  /** leave gives up what the user typed and did not save, as the field closes. A refused draft stays. */
  leave(id: number, field: TaskField): void {
    const draft = this.get(id, field);
    if (!draft || draft.error !== undefined) return;
    const text = draft.next ?? draft.sent;
    this.put(id, field, text === undefined ? undefined : { ...draft, text, left: true });
  }

  /** loaded drops the drafts that are saved or that the task has the text of by now, and unsaved ones of tasks that
   *  are gone. A refused draft stays until the user discards it, and one being saved until its answer. */
  loaded(tasks: readonly Task[]): void {
    const byId = new Map(tasks.map((task) => [String(task.id), task]));
    for (const [key, draft] of this.drafts) {
      if (draft.error !== undefined || draft.sent !== undefined) continue;
      const [id = "", field] = key.split(":") as [string, TaskField];
      const task = byId.get(id);
      if (!task || draft.text === task[field] || draft.text === draft.shown) this.put(Number(id), field, undefined);
    }
  }

  private put(id: number, field: TaskField, draft: TaskDraft | undefined): void {
    if (draft === this.get(id, field)) return;
    if (draft) this.drafts.set(`${id}:${field}`, draft);
    else this.drafts.delete(`${id}:${field}`);
    this.notify();
  }

  private notify(): void {
    this.version++;
    for (const listener of this.listeners) listener();
  }

  private send(id: number, field: TaskField, { text, shown, left }: TaskDraft, value: string): void {
    this.writes++;
    this.put(id, field, { text, shown, left, sent: value });
    void this.save(id, { [field]: value }, { [field]: shown }).then(
      () => {
        const draft = this.get(id, field);
        // A saved draft stays until the task shows it (loaded).
        if (draft) this.after(id, field, { ...draft, shown: value });
        this.saved(id, { [field]: value });
      },
      (err: unknown) => {
        console.warn("edit task", err);
        const draft = this.get(id, field);
        if (!draft) return;
        if (err instanceof RPCError && err.code === ErrorCode.conflict)
          this.put(id, field, { text: draft.text, shown, error: err.message });
        // There is no typing to go on with in a field that closed, or in a
        // date, which is saved as it is picked.
        else if ((draft.left || field === "due") && draft.next === undefined) this.put(id, field, undefined);
        else this.after(id, field, draft);
      },
    );
  }

  // after goes on once a save ended: with the next one, or with the text as
  // it is by now.
  private after(id: number, field: TaskField, draft: TaskDraft): void {
    if (draft.next !== undefined) this.send(id, field, draft, draft.next);
    else this.put(id, field, { text: draft.text, shown: draft.shown });
  }
}

/** useTaskDrafts renders again when a draft changes. */
export function useTaskDrafts(drafts: TaskDrafts): TaskDrafts {
  useSyncExternalStore(drafts.subscribe, drafts.getVersion);
  return drafts;
}
