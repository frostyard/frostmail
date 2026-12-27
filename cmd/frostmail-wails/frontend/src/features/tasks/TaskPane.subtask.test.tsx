// A new subtask from the task pane: for a task that can have one.
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { TaskDrafts } from "../../lib/taskDrafts";
import { NOW, task } from "./fixtures";
import { TaskPane, type TaskPaneProps } from "./TaskPane";

function pane(over: Partial<TaskPaneProps> = {}) {
  const props: TaskPaneProps = {
    task: task({ id: 7, title: "Report" }),
    message: null,
    list: { name: "Work", account: "user@gmail.test" },
    timeZone: "UTC",
    locale: "en-US",
    now: NOW,
    drafts: new TaskDrafts(vi.fn()),
    onNewSubtask: vi.fn(),
    onDelete: vi.fn(),
    onOpenMessage: vi.fn(),
    onClearFlag: vi.fn(),
    ...over,
  };
  render(<TaskPane {...props} />);
  return props;
}

const field = () => screen.queryByRole("textbox", { name: "New Subtask" }) as HTMLInputElement | null;

describe("TaskPane's New Subtask", () => {
  it("adds a subtask of the task shown on Enter, and is ready for the next", async () => {
    const user = userEvent.setup();
    const props = pane();
    const input = field();
    if (!input) throw new Error("no New Subtask field");
    await user.type(input, "  Draft the summary {Enter}");
    expect(props.onNewSubtask).toHaveBeenCalledExactlyOnceWith(7, "Draft the summary");
    await waitFor(() => expect(input.value).toBe(""));
    // A blank title adds nothing.
    await user.type(input, "   {Enter}");
    expect(props.onNewSubtask).toHaveBeenCalledTimes(1);
  });

  it("keeps the title and says why when the subtask is not made", async () => {
    const user = userEvent.setup();
    const onNewSubtask = vi
      .fn<(parentId: number, title: string) => Promise<void>>()
      .mockRejectedValueOnce(new Error("the server refused the task"))
      .mockResolvedValue(undefined);
    pane({ onNewSubtask });
    const input = field();
    if (!input) throw new Error("no New Subtask field");
    await user.type(input, "Draft the summary{Enter}");
    expect((await screen.findByRole("alert")).textContent).toBe(
      "The subtask was not added: the server refused the task",
    );
    // The title is still there to send again.
    expect(input.value).toBe("Draft the summary");
    await user.type(input, "{Enter}");
    await waitFor(() => expect(input.value).toBe(""));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(onNewSubtask).toHaveBeenCalledTimes(2);
    expect(onNewSubtask).toHaveBeenLastCalledWith(7, "Draft the summary");
  });

  it("holds the title until the subtask is made, and adds one for 2 presses of Enter", async () => {
    const user = userEvent.setup();
    let made: () => void = () => {};
    const onNewSubtask = vi.fn(() => new Promise<void>((resolve) => (made = resolve)));
    pane({ onNewSubtask });
    const input = field();
    if (!input) throw new Error("no New Subtask field");
    await user.type(input, "Draft the summary{Enter}{Enter}");
    expect(input.value).toBe("Draft the summary");
    expect(onNewSubtask).toHaveBeenCalledTimes(1);
    made();
    await waitFor(() => expect(input.value).toBe(""));
  });

  it("clears with Escape and adds nothing", async () => {
    const user = userEvent.setup();
    const props = pane();
    const input = field();
    if (!input) throw new Error("no New Subtask field");
    await user.type(input, "Nope{Escape}");
    expect(input.value).toBe("");
    expect(props.onNewSubtask).not.toHaveBeenCalled();
  });

  it("is not offered for a subtask, for a read-only task, or where subtasks cannot be made", () => {
    pane({ task: task({ id: 8, title: "Child", parentId: 7 }) });
    expect(field()).toBeNull();
  });

  it("is not offered for a read-only task", () => {
    pane({ task: task({ id: 9, title: "Shared", readOnly: true }) });
    expect(field()).toBeNull();
  });

  it("is not offered without a way to make one", () => {
    pane({ onNewSubtask: undefined });
    expect(field()).toBeNull();
  });
});
