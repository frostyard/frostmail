// An edit of a task field that changed elsewhere since the user began it is
// refused, and the draft stays (docs/design/calendar-write-states.md, PR 3).
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client, type Task } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

const row = (id: number) => {
  const found = document.querySelector<HTMLElement>(`[role="option"][data-id="${id}"]`);
  if (!found) throw new Error(`no row ${id}`);
  return found;
};
const title = () => screen.getByRole("textbox", { name: "Title" }) as HTMLInputElement;
const notes = () => screen.getByRole("textbox", { name: "Notes" }) as HTMLTextAreaElement;
const due = () => screen.getByLabelText("Due") as HTMLInputElement;
const type = (field: HTMLElement, value: string) => fireEvent.change(field, { target: { value } });

async function open() {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date() }));
  const other = new Client(mock);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("tree", { name: "Mailboxes" });
  fireEvent.keyDown(window, { key: "4", ctrlKey: true });
  const errands = await screen.findByRole("treeitem", { name: /^Errands/ });
  fireEvent.click(errands);
  await waitFor(() => row(407));
  fireEvent.click(row(407));
  const task = async () => (await other.tasks.list({ completed: true })).find((t) => t.id === 407) as Task;
  // Another device's change, once the window has loaded it.
  const elsewhere = async (change: { title?: string; notes?: string; due?: string }) => {
    const loads = mock.calls.filter((c) => c.method === "tasks.list").length;
    await act(() => other.tasks.update({ id: 407, ...change }));
    await waitFor(() => expect(mock.calls.filter((c) => c.method === "tasks.list").length).toBeGreaterThan(loads));
    await act(async () => {});
  };
  return { other, task, elsewhere };
}

const refused = async () => expect((await screen.findByRole("alert")).textContent).toContain("nothing was saved");

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

describe("a stale task edit", () => {
  it("is refused for a title and notes changed while the user typed, and keeps the drafts", async () => {
    const { task, elsewhere } = await open();
    type(title(), "My title");
    await elsewhere({ title: "Elsewhere", notes: "Seen" });
    expect(title().value).toBe("My title");
    expect(notes().value).toBe("Seen"); // an untouched field follows
    fireEvent.keyDown(title(), { key: "Enter" });
    await refused();
    expect(title().value).toBe("My title");
    expect((await task()).title).toBe("Elsewhere");
    fireEvent.click(screen.getByRole("button", { name: "Discard My Change" }));
    expect(title().value).toBe("Elsewhere");
    expect(screen.queryByRole("alert")).toBeNull();

    type(notes(), "My notes");
    await elsewhere({ notes: "Notes from elsewhere" });
    fireEvent.blur(notes());
    await refused();
    expect(notes().value).toBe("My notes");
    expect((await task()).notes).toBe("Notes from elsewhere");
  });

  it("is refused for a change the window has not loaded yet, a due date too", async () => {
    const { other, task } = await open();
    void other.tasks.update({ id: 407, due: "2027-01-05" });
    type(due(), "2027-02-01");
    await refused();
    expect(due().value).toBe("2027-02-01");
    expect((await task()).due).toBe("2027-01-05");
  });

  it("keeps the draft for the user who went on to another task", async () => {
    const { other, task } = await open();
    void other.tasks.update({ id: 407, notes: "Notes from elsewhere" });
    type(notes(), "My notes");
    fireEvent.blur(notes());
    fireEvent.click(row(406));
    const show = await screen.findByRole("button", { name: "Show My Change" });
    type(title(), "Half typed"); // the notice does not disturb the task shown
    expect(title().value).toBe("Half typed");
    fireEvent.click(show);
    await waitFor(() => expect(notes().value).toBe("My notes"));
    await refused();
    expect((await task()).notes).toBe("Notes from elsewhere");
  });

  it("stops warning once the task has the draft's value", async () => {
    const { other, elsewhere } = await open();
    void other.tasks.update({ id: 407, title: "Elsewhere" });
    type(title(), "Agreed");
    fireEvent.keyDown(title(), { key: "Enter" });
    await refused();
    await elsewhere({ title: "Agreed" });
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
    expect(title().value).toBe("Agreed");
  });

  it("does not take the user's own edits in a row for a change from elsewhere", async () => {
    const { task, elsewhere } = await open();
    type(due(), "2027-01-01");
    type(due(), "2027-01-02");
    type(due(), "2027-01-03");
    type(title(), "One");
    fireEvent.keyDown(title(), { key: "Enter" });
    type(title(), "Two");
    fireEvent.keyDown(title(), { key: "Enter" });
    type(title(), "Three");
    await waitFor(async () => expect(await task()).toMatchObject({ due: "2027-01-03", title: "Two" }));
    await waitFor(() => expect(within(row(407)).getByText("Two")).toBeTruthy());
    expect(title().value).toBe("Three");
    fireEvent.blur(title());
    await waitFor(async () => expect((await task()).title).toBe("Three"));
    await waitFor(() => expect(within(row(407)).getByText("Three")).toBeTruthy());
    await elsewhere({ title: "Two" }); // a value the user once saved
    type(title(), "Four");
    fireEvent.blur(title());
    await waitFor(async () => expect((await task()).title).toBe("Four"));
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
