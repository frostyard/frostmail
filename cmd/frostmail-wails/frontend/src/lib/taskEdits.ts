// The task pane's edits, in order, with what the pane showed (ADR-0081).
import type { Task, TaskShown } from "../rpc/gen/api";

/** TaskField is a task's field the pane edits. */
export type TaskField = "title" | "notes" | "due";

const FIELDS: readonly TaskField[] = ["title", "notes", "due"];

/** SaveTask writes an edit of the fields in change, made over shown. */
export type SaveTask = (id: number, change: TaskShown, shown: TaskShown) => Promise<Task>;

/** TaskEdits sends one task's edits one after another. The pane shows a saved value only once the list has loaded again,
 *  so an edit made before that is over a value the user has replaced already: it goes out as made over what the user
 *  saved last. A change from elsewhere is still refused. */
export class TaskEdits {
  // The values a field had by the user's own edits, from the one the pane
  // showed first to the one saved last.
  private readonly own = new Map<string, string[]>();
  private readonly running = new Map<number, Promise<unknown>>();

  constructor(private readonly save: SaveTask) {}

  /** edit saves change, which the user made over shown, after the task's edits before it. */
  edit(id: number, change: TaskShown, shown: TaskShown): Promise<Task> {
    const before = this.running.get(id);
    const result = before ? before.then(() => this.send(id, change, shown)) : this.send(id, change, shown);
    const settled = result
      .catch(() => undefined)
      .then(() => {
        if (this.running.get(id) === settled) this.running.delete(id);
      });
    this.running.set(id, settled);
    return result;
  }

  /** loaded takes in the tasks the pane shows now: a field that shows the last saved value, or one that is not the
   *  user's, needs its older values no more. */
  loaded(tasks: readonly Task[]): void {
    for (const task of tasks) {
      if (this.running.has(task.id)) continue;
      for (const field of FIELDS) {
        const values = this.own.get(`${task.id}:${field}`);
        if (values && (values.at(-1) === task[field] || !values.includes(task[field]))) {
          this.own.delete(`${task.id}:${field}`);
        }
      }
    }
  }

  private async send(id: number, change: TaskShown, shown: TaskShown): Promise<Task> {
    const fields = FIELDS.filter((field) => change[field] !== undefined);
    const over: TaskShown = {};
    for (const field of fields) {
      const seen = shown[field] ?? "";
      const values = this.own.get(`${id}:${field}`);
      over[field] = values?.includes(seen) ? values.at(-1) : seen;
    }
    try {
      const saved = await this.save(id, change, over);
      for (const field of fields) {
        const seen = shown[field] ?? "";
        const values = this.own.get(`${id}:${field}`);
        this.own.set(`${id}:${field}`, [...(values?.includes(seen) ? values : [seen]), saved[field]]);
      }
      return saved;
    } catch (error) {
      for (const field of fields) this.own.delete(`${id}:${field}`);
      throw error;
    }
  }
}
