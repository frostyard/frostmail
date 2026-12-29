import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { usePimUndo } from "./pimUndo";

const shell = vi.hoisted(() => ({
  open: undefined as ((e: { payload: number }) => void) | undefined,
  editorOpen: false,
}));
vi.mock("../shell/core", async (original) => ({
  ...(await original<typeof import("../shell/core")>()),
  isDesktop: () => true,
  invoke: async (name: string) => (name === "editor_open" ? shell.editorOpen : null),
}));
vi.mock("../shell/event", async (original) => ({
  ...(await original<typeof import("../shell/event")>()),
  listen: async (name: string, handler: (e: { payload: number }) => void) => {
    if (name === "open-message") shell.open = handler;
    return () => {};
  },
}));

const now = new Date("2026-10-08T12:00:00Z");
beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  useUI.setState({ calendarDate: "2026-10-08" });
  usePimUndo.setState(usePimUndo.getInitialState());
  shell.editorOpen = false;
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(now);
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

const day = () => within(screen.getByRole("group", { name: "Thursday, October 8, 2026" }));
const eventPane = () => within(screen.getByRole("region", { name: "Event details" }));
const review = /^Design review/;
const repeating = /^Weekly sync/;
const views = { calendar: "Calendars", people: "Address Books", tasks: "Task Lists" } as const;

async function setup(module: keyof typeof views) {
  const data = mockData({ inbox: 5, now });
  const message = data.messages[0]?.summary;
  if (!message) throw new Error("no fixture message");
  for (const col of data.pim?.collections ?? []) col.invites = col.kind === "calendar" && !col.readOnly;
  // Make the recurring fixture the user's own event so the pane offers Delete.
  const series = data.calendar?.events.find(({ event }) => event.id === 307)?.event;
  if (series?.organizer) {
    series.organizer.isUser = true;
    delete series.answer;
  }
  const mock = new MockTransport(data);
  useUI.getState().setModule(module);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>Connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole(module === "calendar" ? "group" : "tree", { name: views[module] });
  await waitFor(() => expect(shell.open).toBeTypeOf("function"));
  const notify = async (expected: "mail" | "stay") => {
    expect(useUI.getState().module).toBe(module);
    await act(async () => {
      if (!shell.open) throw new Error("no open-message listener");
      shell.open({ payload: message.id });
    });
    expect(useUI.getState().module).toBe(expected === "mail" ? "mail" : module);
    // Main already updates Mail's selection behind the active module.
    expect(useUI.getState().selected).toEqual([message.id]);
    if (expected === "mail") await screen.findByRole("article", { name: message.subject });
    else expect(screen.queryByRole("article", { name: message.subject })).toBeNull();
  };
  return { mock, notify };
}

it.each(["calendar", "people", "tasks"] as const)("switches idle %s to the notified message", async (module) => {
  const { notify } = await setup(module);
  await notify("mail");
});

it.each(["New Contact", "Edit Contact"])("stays in People during %s", async (action) => {
  const { notify } = await setup("people");
  const person = await screen.findByRole("option", { name: /Ann Smith/ });
  fireEvent.click(person);
  fireEvent.click(await screen.findByRole("button", { name: action }));
  const input = screen.getByRole("textbox", { name: "Company" });
  fireEvent.change(input, { target: { value: "Northwind Traders" } });

  await notify("stay");
  expect(screen.getByRole("textbox", { name: "Company" })).toBe(input);
  expect(input).toHaveProperty("value", "Northwind Traders");
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  await notify("mail");
});

it.each(["New Task", "New Subtask", "Notes"])("stays in Tasks with unsaved %s text", async (field) => {
  const { mock, notify } = await setup("tasks");
  const task = await screen.findByRole("option", { name: /Renew the passport/ });
  fireEvent.click(task);
  const input = screen.getByRole("textbox", { name: field });
  fireEvent.change(input, { target: { value: "Find the old passport" } });
  // Moving focus out of the window must not make unsubmitted text look saved.
  await notify("stay");
  expect(screen.getByRole("textbox", { name: field })).toBe(input);
  expect(input).toHaveProperty("value", "Find the old passport");
  expect(mock.calls.filter((c) => c.method === "tasks.create" || c.method === "tasks.update")).toEqual([]);
});

async function chooseEvent(name: RegExp) {
  fireEvent.click(await day().findByRole("button", { name }));
  return eventPane().findByRole("button", { name: "Delete Event" });
}

async function dragEvent(name: RegExp) {
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 100, 1152));
  const event = await day().findByRole("button", { name });
  fireEvent.pointerDown(event, { button: 0, clientX: 500, clientY: 700, pointerId: 1 });
  fireEvent.pointerMove(window, { clientX: 500, clientY: 748, pointerId: 1 });
  fireEvent.pointerUp(window, { clientX: 500, clientY: 748, pointerId: 1 });
}

it("stays in Calendar while a move is checked and asks to send updates", async () => {
  const { mock, notify } = await setup("calendar");
  let resume = () => {};
  const gate = new Promise<void>((resolve) => {
    resume = resolve;
  });
  const call = mock.call.bind(mock);
  const spy = vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
    if (method === "calendar.update") await gate;
    return call(method, params);
  });
  await dragEvent(review);
  await waitFor(() => expect(spy).toHaveBeenCalledWith("calendar.update", expect.objectContaining({ id: 302 })));
  await notify("stay");
  expect(screen.queryByRole("dialog", { name: "Send Updates?" })).toBeNull();
  resume();
  const question = { name: "Send Updates?" };
  const dialog = await screen.findByRole("dialog", question);

  await notify("stay");
  expect(screen.getByRole("dialog", question)).toBe(dialog);
  fireEvent.click(within(dialog).getByRole("button", { name: "Send" }));
  await waitFor(() =>
    expect(mock.calls.filter((c) => c.method === "calendar.update").at(-1)?.params).toMatchObject({
      id: 302,
      notify: true,
    }),
  );
  await notify("mail");
});

it("stays in Calendar for the cancellation question and then for the undo question", async () => {
  const { mock, notify } = await setup("calendar");
  fireEvent.click(await chooseEvent(review));
  const cancel = { name: "Send Cancellations?" };
  const cancelling = await screen.findByRole("dialog", cancel);
  await notify("stay");
  expect(screen.getByRole("dialog", cancel)).toBe(cancelling);
  fireEvent.click(within(cancelling).getByRole("button", { name: "Send" }));
  await waitFor(() => expect(usePimUndo.getState().calendar).toHaveLength(1));

  fireEvent.keyDown(window, { key: "z", ctrlKey: true });
  const undo = { name: "Send Invitations?" };
  const undoing = await screen.findByRole("dialog", undo);
  await notify("stay");
  expect(screen.getByRole("dialog", undo)).toBe(undoing);
  fireEvent.click(within(undoing).getByRole("button", { name: "Send" }));
  await waitFor(() =>
    expect(mock.calls.filter((c) => c.method === "calendar.restore").at(-1)?.params).toMatchObject({ notify: true }),
  );
  await notify("mail");
});

it.each(["Change", "Delete"])("stays in Calendar for the %s Repeating Event question", async (action) => {
  const { notify } = await setup("calendar");
  if (action === "Change") await dragEvent(repeating);
  else fireEvent.click(await chooseEvent(repeating));
  const question = { name: `${action} Repeating Event` };
  const dialog = await screen.findByRole("dialog", question);
  await notify("stay");
  expect(screen.getByRole("dialog", question)).toBe(dialog);
  fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
  await notify("mail");
});

it("stays in Calendar while a desktop editor window is open", async () => {
  const { notify } = await setup("calendar");
  shell.editorOpen = true;
  await notify("stay");
  shell.editorOpen = false;
  await notify("mail");
});
