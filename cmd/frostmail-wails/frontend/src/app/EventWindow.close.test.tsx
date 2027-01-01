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
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") }));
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

it.each([
  ["Start date", fresh, nativeClose],
  ["Start time", existing, quit],
  ["End time", existing, quit],
] as const)("asks with an incomplete %s, with Save disabled", async (name, target, close) => {
  const mock = await setup(target);
  edit(name, "");
  close(1);
  expect(question().getByRole<HTMLButtonElement>("button", { name: "Save" }).disabled).toBe(true);
  expect(shell.closeState).not.toHaveBeenCalledWith("finish");
  fireEvent.click(question().getByRole("button", { name: "Cancel" }));
  expect(input(name).value).toBe("");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(shell.closeState).toHaveBeenCalledWith("keep");
  if (close === quit) expect(shell.invoke).toHaveBeenCalledWith("event_quit_state", { id: 1, state: "keep" });
  close(2);
  fireEvent.click(question().getByRole("button", { name: "Don't Save" }));
  expect(shell.closeState).toHaveBeenCalledWith("finish");
  expect(mock.calls.filter(({ method }) => method === "calendar.update" || method === "calendar.create")).toEqual([]);
});

it("keeps the event length when a cleared start date is retyped", async () => {
  await setup(fresh);
  edit("Start date", "");
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Save" }).disabled).toBe(true);
  edit("Start date", "2026-11-05");
  expect(input("End date").value).toBe("2026-11-05");
  expect(input("End time").value).toBe("15:00");
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Save" }).disabled).toBe(false);
});

it("keeps the event length when a cleared start time is retyped", async () => {
  await setup(fresh);
  edit("Start time", "");
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Save" }).disabled).toBe(true);
  edit("Start time", "09:00");
  expect(input("End time").value).toBe("10:00");
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Save" }).disabled).toBe(false);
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
