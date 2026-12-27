// The drafts of the task pane, and what each save is made over (ADR-0081).
import { describe, expect, it, vi } from "vitest";

import { ErrorCode, type Task, type TaskShown } from "../rpc/gen/api";
import { RPCError } from "../rpc/transport";
import { TaskDrafts } from "./taskDrafts";

const task = (over: Partial<Task> = {}): Task => ({
  id: 1,
  listId: 1,
  accountId: 1,
  title: "Old",
  notes: "",
  due: "",
  completed: false,
  readOnly: false,
  ...over,
});

// setup's saves wait for reply, which answers the oldest one.
function setup() {
  const saves: { change: TaskShown; shown: TaskShown }[] = [];
  const waiting: ((err?: Error) => void)[] = [];
  const saved = vi.fn();
  const drafts = new TaskDrafts(
    (_id, change, shown) =>
      new Promise((resolve, reject) => {
        saves.push({ change, shown });
        waiting.push((err) => (err ? reject(err) : resolve(undefined)));
      }),
    saved,
  );
  const reply = async (err?: Error) => {
    waiting.shift()?.(err);
    await new Promise((resolve) => setTimeout(resolve));
  };
  return { drafts, saves, saved, reply };
}
const conflict = new RPCError(ErrorCode.conflict, "the title changed");

describe("TaskDrafts", () => {
  it("saves a field's next text once the save before ended, over what that one sent", async () => {
    const { drafts, saves, reply } = setup();
    drafts.commit(task(), "title", "One");
    drafts.commit(task(), "title", "Two");
    drafts.commit(task(), "title", "Three");
    drafts.type(task(), "title", "Thre");
    expect(saves).toEqual([{ change: { title: "One" }, shown: { title: "Old" } }]);
    await reply();
    expect(saves.slice(1)).toEqual([{ change: { title: "Three" }, shown: { title: "One" } }]);
    await reply();
    expect(drafts.get(1, "title")).toEqual({ text: "Thre", shown: "Three" });
    expect(saves).toHaveLength(2);
  });

  it("keeps the text typed last when a save is refused, and sends nothing more of it", async () => {
    const { drafts, saves, saved, reply } = setup();
    drafts.commit(task(), "title", "One");
    drafts.commit(task(), "title", "Two");
    await reply(conflict);
    expect(drafts.get(1, "title")).toMatchObject({ text: "Two", error: "the title changed" });
    expect(drafts.refused(1)).toBe(true);
    drafts.commit(task({ title: "Elsewhere" }), "title", "Three");
    drafts.loaded([task({ title: "Elsewhere" })]);
    expect(drafts.get(1, "title")?.text).toBe("Two");
    expect(saves).toHaveLength(1);
    expect(saved).not.toHaveBeenCalled();
    expect(drafts.reset(task({ title: "Elsewhere" }), "title")).toBe("Elsewhere");
    expect(drafts.get(1, "title")).toBeUndefined();
  });

  it("keeps an unsaved text after another failure, to save again, and drops a date", async () => {
    const { drafts, saves, reply } = setup();
    vi.spyOn(console, "warn").mockImplementation(() => {});
    drafts.commit(task(), "title", "One");
    await reply(new Error("connection closed"));
    expect(drafts.refused(1)).toBe(false);
    drafts.commit(task(), "title", "One");
    expect(saves[1]).toEqual({ change: { title: "One" }, shown: { title: "Old" } });
    await reply();
    drafts.commit(task(), "due", "2027-01-01");
    await reply(new Error("connection closed"));
    expect(drafts.get(1, "due")).toBeUndefined();
  });

  it("gives up only what was not sent when the user takes it back during a save", async () => {
    const { drafts, saves, reply } = setup();
    drafts.commit(task(), "title", "One");
    drafts.type(task(), "title", "Two");
    expect(drafts.reset(task(), "title")).toBe("One");
    drafts.commit(task(), "title", "One");
    await reply();
    expect(saves).toHaveLength(1);
  });

  it("does not show unsaved text as the task's after the user left it", async () => {
    const { drafts, saves, reply } = setup();
    vi.spyOn(console, "warn").mockImplementation(() => {});
    drafts.type(task(), "title", "Half");
    drafts.leave(1, "title");
    expect(drafts.get(1, "title")).toBeUndefined();
    drafts.commit(task(), "title", "One");
    drafts.type(task(), "title", "One and a half");
    drafts.leave(1, "title");
    expect(drafts.get(1, "title")?.text).toBe("One");
    await reply(new Error("connection closed"));
    expect(drafts.get(1, "title")).toBeUndefined();
    drafts.commit(task(), "title", "Two");
    drafts.leave(1, "title");
    await reply(conflict);
    drafts.leave(1, "title");
    expect(drafts.get(1, "title")).toMatchObject({ text: "Two", error: "the title changed" });
    expect(saves).toHaveLength(2);
  });

  it("keeps a refused draft whatever the tasks are by then", async () => {
    const { drafts, reply } = setup();
    drafts.commit(task(), "title", "One");
    drafts.commit(task(), "title", "Old");
    drafts.loaded([]); // gone from the list while the save is under way
    await reply();
    await reply(conflict);
    for (const tasks of [[task()], [task({ title: "Elsewhere" })], []]) {
      drafts.loaded(tasks);
      expect(drafts.get(1, "title")).toMatchObject({ text: "Old", error: "the title changed" });
    }
  });

  it("follows the task again once it is saved, reverted or gone", async () => {
    const { drafts, saved, reply } = setup();
    drafts.type(task(), "notes", "a");
    drafts.type(task(), "notes", "");
    expect(drafts.get(1, "notes")).toBeUndefined();
    drafts.commit(task(), "title", "One");
    await reply();
    expect(saved).toHaveBeenCalledWith(1, { title: "One" });
    expect(drafts.get(1, "title")?.text).toBe("One"); // until the task shows it
    drafts.loaded([task({ title: "Elsewhere" })]);
    expect(drafts.get(1, "title")).toBeUndefined();
    drafts.type(task(), "title", "Two");
    drafts.loaded([]);
    expect(drafts.get(1, "title")).toBeUndefined();
  });
});
