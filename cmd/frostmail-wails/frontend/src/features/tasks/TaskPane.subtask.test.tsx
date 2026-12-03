// A new subtask from the task pane: for a task that can have one.
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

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
    onChange: vi.fn(),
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
    expect(input.value).toBe("");
    // A blank title adds nothing.
    await user.type(input, "   {Enter}");
    expect(props.onNewSubtask).toHaveBeenCalledTimes(1);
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
