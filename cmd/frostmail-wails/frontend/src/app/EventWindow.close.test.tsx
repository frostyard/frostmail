import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { Session } from "../data/session";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { EventWindow } from "./EventWindow";
import type { EditorTarget } from "./openEvent";

const shell = vi.hoisted(() => ({
  listeners: new Map<string, (event: { payload: unknown }) => void>(),
  invoke: vi.fn(async (_command: string, _args?: unknown) => undefined),
  closeState: vi.fn(async (_state: number | string) => undefined),
}));
vi.mock("../shell/core", async (original) => ({
  ...(await original<typeof import("../shell/core")>()),
  isDesktop: () => true,
  invoke: shell.invoke,
}));
vi.mock("../shell/event", async (original) => ({
  ...(await original<typeof import("../shell/event")>()),
  listen: async (name: string, handler: (event: { payload: unknown }) => void) => {
    shell.listeners.set(name, handler);
    return () => shell.listeners.delete(name);
  },
  eventCloseState: shell.closeState,
}));
vi.mock("../shell/window", () => ({ getCurrentWindow: () => ({ setTitle: async () => {} }) }));

const existing: EditorTarget = { kind: "edit", id: 302, recurrenceId: "" };
const fresh: EditorTarget = {
  kind: "new",
  allDay: false,
  start: "2026-10-05T14:00:00Z",
  end: "2026-10-05T15:00:00Z",
  startDate: "",
  endDate: "",
};

beforeEach(() => {
  vi.clearAllMocks();
  shell.listeners.clear();
});

async function setup(target: EditorTarget) {
  const data = mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") });
  for (const col of data.pim?.collections ?? []) col.invites = col.kind === "calendar" && !col.readOnly;
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>Connecting</div>}>
      <EventWindow target={target} />
    </Session>,
  );
  await screen.findByLabelText("Title");
  return mock;
}

function deliver(name: string, payload: unknown) {
  act(() => shell.listeners.get(name)?.({ payload }));
}
const nativeClose = (id: number) => deliver("frostmail:event-close", { id });
const quit = (id: number) => deliver("frostmail:event-quitting", id);
const question = () => within(screen.getByRole("dialog", { name: /^Save changes to/ }));
const input = (name: string) => screen.getByLabelText<HTMLInputElement>(name);
const edit = (name: string, value: string) => fireEvent.change(input(name), { target: { value } });

it("Quit asks with an incomplete end, with Save disabled", async () => {
  const mock = await setup(existing);
  edit("End time", "");
  quit(1);
  expect(question().getByRole<HTMLButtonElement>("button", { name: "Save" }).disabled).toBe(true);
  expect(shell.closeState).not.toHaveBeenCalledWith("finish");
  fireEvent.click(question().getByRole("button", { name: "Cancel" }));
  expect(input("End time").value).toBe("");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(shell.closeState).toHaveBeenCalledWith("keep");
  expect(shell.invoke).toHaveBeenCalledWith("event_quit_state", { id: 1, state: "keep" });
  quit(2);
  fireEvent.click(question().getByRole("button", { name: "Don't Save" }));
  expect(shell.closeState).toHaveBeenCalledWith("finish");
  expect(mock.calls.filter(({ method }) => method === "calendar.update" || method === "calendar.create")).toEqual([]);
});

it.each([
  ["Start date", "Enter a start date"],
  ["Start time", "Enter a start time"],
])("Save in the Quit question reports an incomplete %s without writing", async (name, error) => {
  const mock = await setup(existing);
  edit("Title", "Draft appointment");
  edit(name, "");
  input(name).focus();
  expect(screen.queryByText(error)).toBeNull();
  quit(1);
  const save = question().getByRole<HTMLButtonElement>("button", { name: "Save" });
  expect(save.disabled).toBe(false);
  fireEvent.click(save);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.getByText(error)).toBeTruthy();
  expect(input(name).value).toBe("");
  expect(input("Title").value).toBe("Draft appointment");
  expect(document.activeElement).toBe(input(name));
  expect(shell.closeState).toHaveBeenCalledWith("keep");
  expect(shell.invoke).toHaveBeenCalledWith("event_quit_state", { id: 1, state: "keep" });
  expect(shell.closeState).not.toHaveBeenCalledWith("finish");
  expect(mock.calls.filter(({ method }) => method === "calendar.update" || method === "calendar.create")).toEqual([]);
});

it.each(["Start date", "Start time"])("native Close protects a title edit after trying to clear %s", async (name) => {
  await setup(fresh);
  edit("Title", "Draft appointment");
  expect(input(name).value).not.toBe("");
  edit(name, "");
  nativeClose(1);
  const dialog = within(screen.getByRole("dialog", { name: 'Save changes to "Draft appointment"?' }));
  expect(shell.closeState).not.toHaveBeenCalledWith("finish");
  fireEvent.click(dialog.getByRole("button", { name: "Cancel" }));
  expect(shell.closeState).toHaveBeenCalledWith("keep");
  expect(input("Title").value).toBe("Draft appointment");
  expect(screen.queryByRole("dialog")).toBeNull();
});

it.each(["Cancel", "Escape"] as const)("Escape commits a typed invitee and returns focus after %s", async (answer) => {
  await setup(fresh);
  input("Add Invitee").focus();
  edit("Add Invitee", "guest@example.test");
  fireEvent.keyDown(input("Add Invitee"), { key: "Escape" });
  expect(screen.getByRole("dialog", { name: 'Save changes to "New Event"?' })).toBeTruthy();
  const dialog = screen.getByRole("dialog", { name: 'Save changes to "New Event"?' });
  if (answer === "Cancel") fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
  else fireEvent.keyDown(dialog, { key: "Escape" });
  expect(screen.getByRole("button", { name: "Remove guest@example.test" })).toBeTruthy();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(document.activeElement).toBe(input("Add Invitee"));
});

it("Escape closes only an open Add Invitee suggestion list", async () => {
  await setup(fresh);
  const field = input("Add Invitee");
  field.focus();
  edit("Add Invitee", "elif");
  expect(await screen.findByRole("listbox", { name: "Add Invitee suggestions" })).toBeTruthy();
  // Observe the key after React's handler, before the window listener can cancel it.
  const beforeWindow = vi.fn();
  const observeKey = (key: KeyboardEvent) => beforeWindow(key.defaultPrevented);
  document.addEventListener("keydown", observeKey);
  try {
    fireEvent.keyDown(field, { key: "Escape" });
  } finally {
    document.removeEventListener("keydown", observeKey);
  }
  expect(beforeWindow).toHaveBeenCalledWith(true);
  expect(screen.queryByRole("listbox", { name: "Add Invitee suggestions" })).toBeNull();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(field.value).toBe("elif");
  expect(document.activeElement).toBe(field);
  expect(screen.queryByRole("button", { name: "Remove elif" })).toBeNull();
  expect(shell.closeState).not.toHaveBeenCalledWith("finish");
});

it("Escape preserves invalid typed invitee text and asks without enabling Save", async () => {
  await setup(fresh);
  input("Add Invitee").focus();
  edit("Start date", "");
  edit("Add Invitee", "erin");
  fireEvent.keyDown(input("Add Invitee"), { key: "Escape" });
  if (screen.queryByRole("dialog") === null) fireEvent.keyDown(input("Add Invitee"), { key: "Escape" });
  const dialog = within(screen.getByRole("dialog", { name: 'Save changes to "New Event"?' }));
  expect(dialog.getByRole<HTMLButtonElement>("button", { name: "Save" }).disabled).toBe(true);
  fireEvent.click(dialog.getByRole("button", { name: "Cancel" }));
  expect(screen.getByRole("button", { name: "Remove erin" })).toBeTruthy();
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("Escape closes a clean event without asking", async () => {
  await setup(fresh);
  const field = input("Add Invitee");
  field.focus();
  fireEvent.keyDown(field, { key: "Escape" });
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(shell.closeState).toHaveBeenCalledWith("finish");
});

it.each([
  [existing, quit],
  [{ kind: "edit", id: 304, recurrenceId: "" }, nativeClose],
] as const)("does not ask for a clean or read-only event", async (target, close) => {
  await setup(target);
  close(1);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(shell.closeState).toHaveBeenCalledWith("finish");
});

it("uses the existing save when Close and Quit arrive during a write", async () => {
  const mock = await setup(fresh);
  const call = mock.call.bind(mock);
  let release = () => {};
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  const rpc = vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
    if (method === "calendar.create") await gate;
    return call(method, params);
  });
  try {
    edit("Title", "New appointment");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.keyDown(input("Title"), { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(shell.closeState).not.toHaveBeenCalledWith("finish");
    nativeClose(1);
    quit(2);
    expect(shell.closeState).toHaveBeenCalledWith(1);
    expect(shell.invoke).toHaveBeenCalledWith("event_quit_state", { id: 2, state: "ask" });
    const save = question().getByRole<HTMLButtonElement>("button", { name: "Save" });
    const discard = question().getByRole<HTMLButtonElement>("button", { name: "Don't Save" });
    expect(save.disabled && discard.disabled).toBe(true);
    expect(question().getByRole("status").textContent).toBe("An event change is in progress.");
    fireEvent.click(save);
    fireEvent.click(discard);
    expect(shell.closeState).not.toHaveBeenCalledWith("finish");
    await act(async () => release());
    expect(shell.closeState).toHaveBeenCalledWith("finish");
    expect(rpc.mock.calls.filter(([method]) => method === "calendar.create")).toHaveLength(1);
  } finally {
    release();
  }
});

it("keeps a refused save and asks again on a later Quit or native Close", async () => {
  const mock = await setup(existing);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
    if (method === "calendar.update") throw new Error("Calendar refused the change");
    return call(method, params);
  });
  edit("Title", "Keep this change");
  quit(1);
  fireEvent.click(question().getByRole("button", { name: "Save" }));
  expect((await screen.findByRole("alert")).textContent).toContain("Calendar refused the change");
  expect(shell.invoke).toHaveBeenCalledWith("event_quit_state", { id: 1, state: "keep" });
  expect(shell.closeState).not.toHaveBeenCalledWith("finish");
  expect(input("Title").value).toBe("Keep this change");
  nativeClose(1);
  fireEvent.keyDown(question().getByRole("button", { name: "Cancel" }), { key: "Escape" });
  expect(input("Title").value).toBe("Keep this change");
  quit(2);
  fireEvent.click(question().getByRole("button", { name: "Don't Save" }));
  expect(shell.closeState).toHaveBeenCalledWith("finish");
});
