import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { NARROW } from "./narrow";

async function setup() {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  const mock = new MockTransport(mockData({ inbox: 3, now: new Date() }));
  const { container } = render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("listbox", { name: "Messages" });
  const tab = (name: string) => within(screen.getByRole("toolbar", { name: "Modules" })).getByRole("button", { name });
  const taskCalls = () => mock.calls.filter((call) => call.method.startsWith("tasks."));
  return { container, mock, tab, taskCalls };
}

const switchKey = (target: HTMLElement, key: string) => fireEvent.keyDown(target, { key, ctrlKey: true });

async function selectTask() {
  const list = await screen.findByRole("listbox", { name: "Today" });
  const row = await within(list).findByRole("option", { name: /Renew the passport/ });
  fireEvent.click(row);
  return { list, row };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it("keeps the Tasks list, its selection and its scroll position between visits", async () => {
  const { container, tab, taskCalls } = await setup();
  expect(container.querySelector('[aria-label="Task list"]')).toBeNull();
  fireEvent.click(tab("Tasks"));
  const { list, row } = await selectTask();
  const scroller = list.parentElement as HTMLElement;
  scroller.scrollTop = 128;
  const input = screen.getByRole("textbox", { name: "New Task" });
  fireEvent.change(input, { target: { value: "Pick up a gift" } });

  fireEvent.click(tab("Mail"));
  await screen.findByRole("listbox", { name: "Messages" });
  expect(screen.queryByRole("listbox", { name: "Today" })).toBeNull();
  expect(screen.queryByRole("textbox", { name: "New Task" })).toBeNull();
  expect(list.isConnected).toBe(true);
  expect(list.closest("[inert]")).not.toBeNull();
  fireEvent.keyDown(document.body, { key: "Delete" });
  expect(taskCalls().some((call) => call.method === "tasks.delete")).toBe(false);

  fireEvent.click(tab("Tasks"));
  expect(screen.getByRole("listbox", { name: "Today" })).toBe(list);
  expect(scroller.scrollTop).toBe(128);
  expect(within(list).getByRole("option", { selected: true })).toBe(row);
  expect(screen.getByRole("textbox", { name: "New Task" })).toBe(input);
  expect(input).toHaveProperty("value", "Pick up a gift");
  expect(taskCalls().some((call) => call.method === "tasks.create")).toBe(false);
});

const updates = (mock: MockTransport) =>
  mock.calls.filter((call) => call.method === "tasks.update").map((call) => call.params);

it.each(["Mail", "Calendar", "People"])("saves an edited note when the pointer switches to %s", async (module) => {
  const user = userEvent.setup();
  const { container, mock, tab } = await setup();
  await user.click(tab("Tasks"));
  await selectTask();
  await user.type(screen.getByRole("textbox", { name: "Notes" }), "Bring both copies");
  await user.click(tab(module));
  expect(updates(mock)).toEqual([expect.objectContaining({ notes: expect.stringContaining("Bring both copies") })]);
  // No field stays behind to hold, or to save later, what was typed.
  expect(container.querySelector('[aria-label="Notes"], [aria-label="Title"]')).toBeNull();

  await user.click(tab("Tasks"));
  expect(screen.getByRole<HTMLTextAreaElement>("textbox", { name: "Notes" }).value).toContain("Bring both copies");
  expect(updates(mock)).toHaveLength(1);
});

it("saves an edited title when the command palette switches modules", async () => {
  const user = userEvent.setup();
  const { mock, tab } = await setup();
  await user.click(tab("Tasks"));
  await selectTask();
  const title = screen.getByRole("textbox", { name: "Title" });
  await user.clear(title);
  await user.type(title, "Renew both passports");
  await user.keyboard("{Control>}{Shift>}p{/Shift}{/Control}");
  await user.type(await screen.findByRole("combobox", { name: "Command" }), "All Inboxes{Enter}");
  await screen.findByRole("listbox", { name: "Messages" });
  expect(updates(mock)).toEqual([expect.objectContaining({ title: "Renew both passports" })]);
});

it("saves a narrow task's notes on a tab, and leaves inactive Tasks unfetched", async () => {
  vi.stubGlobal("matchMedia", (media: string) => ({
    matches: media === NARROW,
    media,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  const user = userEvent.setup();
  const { mock, tab, taskCalls } = await setup();
  await user.click(tab("Tasks"));
  await selectTask();
  await user.type(screen.getByRole("textbox", { name: "Notes" }), "Bring both copies");
  await user.click(tab("Mail"));
  await screen.findByRole("listbox", { name: "Messages" });
  expect(updates(mock)).toEqual([expect.objectContaining({ notes: expect.stringContaining("Bring both copies") })]);
  await act(async () => {});

  const calls = taskCalls();
  vi.useFakeTimers();
  await act(async () => {
    mock.emit({ event: "tasks.changed", data: { accountId: 1 } });
    await vi.advanceTimersByTimeAsync(200);
  });
  expect(taskCalls()).toEqual(calls);
});

it("takes the keyboard from the hidden New Task field", async () => {
  const { tab } = await setup();
  fireEvent.click(tab("Tasks"));
  await selectTask();
  const input = screen.getByRole("textbox", { name: "New Task" });
  act(() => input.focus());
  switchKey(input, "1");
  await screen.findByRole("listbox", { name: "Messages" });
  expect(document.activeElement).toBe(document.body);
});

it("keeps the scroll position on return, and scrolls to a task the To-Do bar opens again", async () => {
  const scrolled = vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(() => {});
  const taskScrolls = () =>
    scrolled.mock.contexts.filter((row) => /Renew the passport/.test((row as Element).textContent ?? "")).length;
  const { tab } = await setup();
  act(() => useUI.setState({ todoBar: true }));
  fireEvent.click(tab("Tasks"));
  await selectTask();
  fireEvent.click(tab("Mail"));
  const open = async () => {
    const bar = await screen.findByRole("complementary", { name: "To-Do Bar" });
    fireEvent.click(await within(bar).findByRole("button", { name: /Renew the passport/ }));
    expect(await screen.findByRole("option", { name: /Renew the passport/, selected: true })).toBeTruthy();
  };
  await open(); // Now the source is the task's list.
  fireEvent.click(tab("Mail"));
  let before = taskScrolls();
  fireEvent.click(tab("Tasks"));
  expect(taskScrolls()).toBe(before);
  fireEvent.click(tab("Mail"));
  before = taskScrolls();
  await open(); // The same list and task as before, which may be scrolled out of sight.
  expect(taskScrolls()).toBe(before + 1);
});

it("keeps the selected Flagged Mail row while pausing and reopening its view", async () => {
  const { mock, tab } = await setup();
  fireEvent.click(tab("Tasks"));
  fireEvent.click(await screen.findByRole("treeitem", { name: /^Flagged Mail/ }));
  const list = screen.getByRole("listbox", { name: "Flagged Mail" });
  const row = await waitFor(() => within(list).getAllByRole("option")[0] as HTMLElement);
  fireEvent.click(row);
  fireEvent.click(tab("Mail"));
  await waitFor(() => expect(mock.calls).toContainEqual(expect.objectContaining({ method: "view.close" })));
  expect(row.isConnected).toBe(true);

  fireEvent.click(tab("Tasks"));
  await waitFor(() => {
    const views = mock.calls.filter((call) => call.method === "view.open");
    expect(views.filter((call) => JSON.stringify(call.params).includes('"flagged":true'))).toHaveLength(2);
  });
  expect(within(list).getByRole("option", { selected: true })).toBe(row);
});
