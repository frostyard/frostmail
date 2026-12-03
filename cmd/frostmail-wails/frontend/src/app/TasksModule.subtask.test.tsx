// A new subtask from the Tasks module: a creation maild refuses keeps the
// typed title and says why; the next try makes the subtask.
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

afterEach(() => vi.restoreAllMocks());

describe("a new subtask, in the Tasks module", () => {
  it("keeps the title when maild refuses it, and makes the subtask on the next Enter", async () => {
    const user = userEvent.setup();
    const mock = new MockTransport(mockData({ inbox: 5, now: new Date() }));
    render(
      <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
        <MainWindow />
      </Session>,
    );
    await screen.findByRole("tree", { name: "Mailboxes" });
    fireEvent.keyDown(window, { key: "4", ctrlKey: true });
    const today = await screen.findByRole("listbox", { name: "Today" });
    await waitFor(() => expect(within(today).queryAllByRole("option").length).toBeGreaterThan(0));
    // The first task of Today that can have a subtask shows the field.
    let input: HTMLInputElement | null = null;
    for (const option of within(today).getAllByRole("option")) {
      await user.click(option);
      input = screen.queryByRole("textbox", { name: "New Subtask" });
      if (input) break;
    }
    if (!input) throw new Error("no task of Today takes a subtask");

    // maild refuses the first creation.
    const call = mock.call.bind(mock);
    let refuse = true;
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) => {
      if (method === "tasks.create" && refuse) {
        mock.calls.push({ method, params });
        return Promise.reject(new Error("the task list is read-only on the server"));
      }
      return call(method, params);
    });
    await user.type(input, "Book the room{Enter}");
    expect((await screen.findByRole("alert")).textContent).toBe(
      "The subtask was not added: the task list is read-only on the server",
    );
    expect(input.value).toBe("Book the room");

    refuse = false;
    await user.type(input, "{Enter}");
    await waitFor(() => expect(input?.value).toBe(""));
    expect(screen.queryByRole("alert")).toBeNull();
    const created = mock.calls.filter((c) => c.method === "tasks.create").map((c) => c.params);
    expect(created).toHaveLength(2);
    expect(created[1]).toMatchObject({ title: "Book the room" });
    expect((created[1] as { parentId?: number }).parentId).toBeTypeOf("number");
  });
});
