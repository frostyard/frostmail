import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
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
});

it("keeps the Tasks list, scroll, and unfinished New Task text between visits", async () => {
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

it("restores the title and caret on keyboard return without saving on switch blur", async () => {
  const { tab, taskCalls } = await setup();
  fireEvent.click(tab("Tasks"));
  await selectTask();
  const input = screen.getByRole<HTMLInputElement>("textbox", { name: "Title" });
  act(() => input.focus());
  fireEvent.change(input, { target: { value: "Renew both passports" } });
  input.setSelectionRange(6, 10, "backward");

  switchKey(input, "1");
  fireEvent.blur(input);
  await screen.findByRole("listbox", { name: "Messages" });
  expect(taskCalls().some((call) => call.method === "tasks.update")).toBe(false);
  switchKey(document.body, "4");
  expect(screen.getByRole("textbox", { name: "Title" })).toBe(input);
  expect(document.activeElement).toBe(input);
  expect(input.value).toBe("Renew both passports");
  expect([input.selectionStart, input.selectionEnd, input.selectionDirection]).toEqual([6, 10, "backward"]);

  fireEvent.blur(input);
  await waitFor(() => expect(taskCalls()).toContainEqual(expect.objectContaining({ method: "tasks.update" })));
});

it("parks a narrow task's notes on a pointer switch and leaves inactive Tasks unfetched", async () => {
  vi.stubGlobal("matchMedia", (media: string) => ({
    matches: media === NARROW,
    media,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  const { mock, tab, taskCalls } = await setup();
  fireEvent.click(tab("Tasks"));
  await selectTask();
  const notes = screen.getByRole<HTMLTextAreaElement>("textbox", { name: "Notes" });
  act(() => notes.focus());
  fireEvent.change(notes, { target: { value: "Bring both copies" } });
  notes.setSelectionRange(5, 9);
  const mail = tab("Mail");
  expect(fireEvent.mouseDown(mail)).toBe(false); // The click may switch; pressing it does not blur-save.
  fireEvent.click(mail);
  fireEvent.blur(notes);
  await screen.findByRole("listbox", { name: "Messages" });

  const calls = taskCalls();
  vi.useFakeTimers();
  await act(async () => {
    mock.emit({ event: "tasks.changed", data: { accountId: 1 } });
    await vi.advanceTimersByTimeAsync(200);
  });
  expect(taskCalls()).toEqual(calls);
  expect(calls.some((call) => call.method === "tasks.update")).toBe(false);
  vi.useRealTimers();

  fireEvent.click(tab("Tasks"));
  expect(screen.getByRole("textbox", { name: "Notes" })).toBe(notes);
  expect(document.activeElement).toBe(notes);
  expect(notes.value).toBe("Bring both copies");
  expect([notes.selectionStart, notes.selectionEnd]).toEqual([5, 9]);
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
