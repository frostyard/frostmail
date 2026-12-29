import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { NARROW } from "./narrow";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

afterEach(() => vi.unstubAllGlobals());

function windowWidth() {
  const query = Object.assign(new EventTarget(), { matches: false });
  vi.stubGlobal("matchMedia", (media: string) => (media === NARROW ? query : windowMatchMedia(media)));
  return (matches: boolean) => {
    query.matches = matches;
    act(() => query.dispatchEvent(new Event("change")));
  };
}

const windowMatchMedia = window.matchMedia.bind(window);

async function editTask(name: "Title" | "Notes") {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date() }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("listbox", { name: "Messages" });
  fireEvent.keyDown(window, { key: "4", ctrlKey: true });
  fireEvent.click(await screen.findByRole("option", { name: /Renew the passport/ }));
  const input = screen.getByRole<HTMLInputElement | HTMLTextAreaElement>("textbox", { name });
  const shown = input.value;
  act(() => input.focus());
  expect(document.activeElement).toBe(input);
  fireEvent.change(input, { target: { value: "My edit" } });
  const updates = () => mock.calls.filter((call) => call.method === "tasks.update").map((call) => call.params);
  expect(updates()).toEqual([]);

  return { input, shown, updates, client: new Client(mock) };
}

async function expectSaved(edit: Awaited<ReturnType<typeof editTask>>, field: "title" | "notes") {
  expect(edit.updates()).toEqual([{ id: 403, [field]: "My edit", shown: { [field]: edit.shown } }]);
  await waitFor(async () =>
    expect((await edit.client.tasks.list({})).find((task) => task.id === 403)?.[field]).toBe("My edit"),
  );
}

it.each([
  ["Title", "title", "1", "mail"],
  ["Notes", "notes", "1", "mail"],
  ["Title", "title", "2", "calendar"],
  ["Notes", "notes", "2", "calendar"],
  ["Title", "title", "3", "people"],
  ["Notes", "notes", "3", "people"],
] as const)("saves focused %s (%s) on Ctrl+%s", async (name, field, key, module) => {
  const edit = await editTask(name);
  fireEvent.keyDown(edit.input, { key, ctrlKey: true });
  expect(useUI.getState().module).toBe(module);
  await expectSaved(edit, field);
});

it.each(["wide", "narrow"])("saves focused Notes when Escape closes the task (%s)", async (layout) => {
  windowWidth()(layout === "narrow");
  const edit = await editTask("Notes");
  fireEvent.keyDown(edit.input, { key: "Escape" });
  expect(useUI.getState().tasksSelected).toBeNull();
  expect(edit.input.isConnected).toBe(false);
  await expectSaved(edit, "notes");
});

it("still cancels the focused Title edit on Escape without closing the task", async () => {
  const edit = await editTask("Title");
  fireEvent.keyDown(edit.input, { key: "Escape" });
  expect(useUI.getState().tasksSelected).toBe(403);
  expect(edit.input.value).toBe(edit.shown);
  expect(document.activeElement).not.toBe(edit.input);
  expect(edit.updates()).toEqual([]);
});

it.each([
  ["Title", "title"],
  ["Notes", "notes"],
] as const)("saves focused %s when resizing to the narrow layout replaces the pane", async (name, field) => {
  const narrow = windowWidth();
  const edit = await editTask(name);
  narrow(true);
  expect(screen.getByRole("button", { name: "Back to Today" })).toBeTruthy();
  expect(edit.input.isConnected).toBe(false);
  await expectSaved(edit, field);
  expect(screen.getByRole<HTMLInputElement>("textbox", { name }).value).toBe("My edit");
});

it("saves focused Notes when a task row click replaces the field without a focus change", async () => {
  const edit = await editTask("Notes");
  // A click dispatched without pointer focus transfer does not blur the field first.
  fireEvent.click(screen.getByRole("option", { name: /Pick up the dry cleaning/ }));
  expect(useUI.getState().tasksSelected).toBe(406);
  expect(edit.input.isConnected).toBe(false);
  await expectSaved(edit, "notes");
});
