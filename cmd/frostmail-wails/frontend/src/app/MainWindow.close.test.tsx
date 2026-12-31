import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

const shell = vi.hoisted(() => ({
  handlers: new Map<string, Set<(event: { payload: unknown }) => void>>(),
  invoke: vi.fn(async (_command: string, _args?: unknown): Promise<unknown> => null),
  ask: vi.fn<(text: string, options?: unknown) => Promise<boolean>>(),
  states: [] as (string | number)[],
}));

vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  isDesktop: () => true,
  invoke: shell.invoke,
}));
vi.mock("../shell/event", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/event")>()),
  listen: async (name: string, handler: (event: { payload: unknown }) => void) => {
    const handlers = shell.handlers.get(name) ?? new Set<(event: { payload: unknown }) => void>();
    handlers.add(handler);
    shell.handlers.set(name, handlers);
    return () => handlers.delete(handler);
  },
  mainCloseState: async (state: string | number) => {
    shell.states.push(state);
  },
}));
vi.mock("../shell/dialog", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/dialog")>()),
  ask: shell.ask,
}));
vi.mock("../shell/window", () => ({
  getCurrentWindow: () => ({
    close: async () => {},
    isMaximized: async () => false,
    onResized: async () => () => {},
    setTitle: async () => {},
    show: async () => {},
  }),
}));
vi.mock("../lib/photo", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../lib/photo")>()),
  scalePhoto: async () => ({ contentType: "image/jpeg", data: "cGhvdG8=" }),
}));

const now = new Date("2026-10-08T12:00:00Z");
const editor = () => within(screen.getByRole("form", { name: "Contact editor" }));
const field = (name: string) => editor().getByRole("textbox", { name });
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

beforeEach(() => {
  useUI.setState(useUI.getInitialState());
  shell.handlers.clear();
  shell.states.length = 0;
  shell.invoke.mockClear();
  shell.ask.mockReset();
  shell.ask.mockResolvedValue(false);
});

afterEach(() => {
  vi.restoreAllMocks();
});

async function setup() {
  const mock = new MockTransport(mockData({ inbox: 5, now }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>Connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("tree", { name: "Mailboxes" });
  return mock;
}

async function showPeople() {
  fireEvent.keyDown(window, { key: "3", ctrlKey: true });
  await screen.findByRole("tree", { name: "Address Books" });
}

async function editExisting() {
  await showPeople();
  fireEvent.click(await screen.findByRole("option", { name: /Ann Smith/ }));
  await within(screen.getByRole("region", { name: "Contact details" })).findByRole("heading", {
    name: "Ann Smith",
    level: 2,
  });
  click("Edit Contact");
  await screen.findByRole("form", { name: "Contact editor" });
}

async function emit(name: string, payload: unknown) {
  const handlers = [...(shell.handlers.get(name) ?? [])];
  await act(async () => {
    for (const handler of handlers) handler({ payload });
    await Promise.resolve();
  });
}

const close = (id: number) => emit("frostmail:main-close", { id });
const quit = (id: number) => emit("frostmail:main-quitting", id);
const quitStates = () =>
  shell.invoke.mock.calls.filter(([command]) => command === "main_quit_state").map(([, args]) => args);

describe("closing the main window with a contact editor", () => {
  it("asks again after Keep editing and discards only on Discard", async () => {
    await setup();
    await editExisting();
    fireEvent.change(field("Company"), { target: { value: "Draft company" } });

    await close(1);
    await waitFor(() => expect(shell.ask).toHaveBeenCalledTimes(1));
    expect(shell.ask.mock.calls[0]?.[1]).toMatchObject({ okLabel: "Discard", cancelLabel: "Keep editing" });
    expect(field("Company")).toHaveProperty("value", "Draft company");
    await waitFor(() => expect(shell.states).toContain("keep"));

    await close(2);
    await waitFor(() => expect(shell.ask).toHaveBeenCalledTimes(2));
    expect(field("Company")).toHaveProperty("value", "Draft company");

    shell.ask.mockResolvedValue(true);
    await close(3);
    await waitFor(() => expect(shell.states).toContain("finish"));
    await waitFor(() => expect(screen.queryByRole("form", { name: "Contact editor" })).toBeNull());
  });

  it("does not ask for an unchanged editor, but asks for a new contact and a changed photo", async () => {
    await setup();
    await editExisting();
    await close(1);
    await waitFor(() => expect(shell.states).toContain("finish"));
    expect(shell.ask).not.toHaveBeenCalled();

    click("New Contact");
    await screen.findByRole("form", { name: "Contact editor" });
    fireEvent.change(field("First"), { target: { value: "Kai" } });
    await close(2);
    await waitFor(() => expect(shell.ask).toHaveBeenCalledTimes(1));

    shell.ask.mockResolvedValue(true);
    await close(3);
    await waitFor(() => expect(screen.queryByRole("form", { name: "Contact editor" })).toBeNull());
    await editExisting();
    const file = new File(["jpeg"], "photo.jpg", { type: "image/jpeg" });
    fireEvent.change(editor().getByLabelText("Photo file"), { target: { files: [file] } });
    await editor().findByRole("button", { name: "Remove Photo" });
    await close(4);
    await waitFor(() => expect(shell.ask).toHaveBeenCalledTimes(3));
  });

  it("lets Close and Quit proceed without waiting for a stalled contact save", async () => {
    const mock = await setup();
    const call = mock.call.bind(mock);
    let release = () => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const rpc = vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown) => {
      if (method === "people.update") {
        await held;
        throw new Error("Write refused");
      }
      return call<T>(method, params);
    });
    await editExisting();
    fireEvent.change(field("Company"), { target: { value: "Draft company" } });
    click("Done");
    try {
      await waitFor(() => expect(rpc).toHaveBeenCalledWith("people.update", expect.anything()));
      expect(editor().getByRole("button", { name: "Done" })).toHaveProperty("disabled", true);

      await quit(1);
      await close(1);
      expect.soft(quitStates()).toEqual([
        { id: 1, state: "ack" },
        { id: 1, state: "finish" },
      ]);
      expect(shell.states).toContain("finish");
      expect(shell.ask).not.toHaveBeenCalled();
    } finally {
      await act(async () => release());
    }
  });

  it("protects a refused save and an editor held offscreen", async () => {
    const mock = await setup();
    const call = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown) => {
      if (method === "people.update") throw new Error("Write refused");
      return call<T>(method, params);
    });
    await editExisting();
    fireEvent.change(field("Company"), { target: { value: "Draft company" } });
    click("Done");
    expect((await editor().findByRole("alert")).textContent).toBe("Write refused");

    act(() => {
      useUI.getState().setModule("calendar");
    });
    await close(1);
    await waitFor(() => expect(shell.ask).toHaveBeenCalledTimes(1));
    expect(shell.ask.mock.calls[0]?.[0]).toBe("Discard the unsaved changes to this contact?");
    act(() => {
      useUI.getState().setModule("people");
    });
    expect(field("Company")).toHaveProperty("value", "Draft company");
    expect(editor().getByRole("alert").textContent).toBe("Write refused");
  });

  it("protects a new contact after its photo save fails without creating it again", async () => {
    const mock = await setup();
    const call = mock.call.bind(mock);
    let refuse = true;
    vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown) => {
      if (method === "people.setPhoto" && refuse) {
        refuse = false;
        throw new Error("Photo refused");
      }
      return call<T>(method, params);
    });
    await showPeople();
    click("New Contact");
    await screen.findByRole("form", { name: "Contact editor" });
    fireEvent.change(field("First"), { target: { value: "Kai" } });
    const file = new File(["jpeg"], "photo.jpg", { type: "image/jpeg" });
    fireEvent.change(editor().getByLabelText("Photo file"), { target: { files: [file] } });
    await editor().findByRole("button", { name: "Remove Photo" });
    click("Done");
    expect((await editor().findByRole("alert")).textContent).toBe(
      "The contact was saved, but not its photo: Photo refused",
    );

    await close(1);
    await waitFor(() => expect(shell.ask).toHaveBeenCalledTimes(1));
    expect(field("First")).toHaveProperty("value", "Kai");
    expect(editor().getByRole("alert").textContent).toContain("Photo refused");
    shell.ask.mockResolvedValue(true);
    await close(2);
    await waitFor(() => expect(screen.queryByRole("form", { name: "Contact editor" })).toBeNull());
    expect(mock.calls.filter((entry) => entry.method === "people.create")).toHaveLength(1);
  });

  it("acknowledges Quit before its open question and allows a later Quit after Keep editing", async () => {
    await setup();
    await editExisting();
    fireEvent.change(field("Company"), { target: { value: "Draft company" } });

    let keepEditing: (answer: boolean) => void = () => {};
    shell.ask.mockReturnValue(
      new Promise<boolean>((resolve) => {
        keepEditing = resolve;
      }),
    );
    await quit(1);
    await waitFor(() => expect(shell.ask).toHaveBeenCalledTimes(1));
    expect(quitStates()).toEqual([{ id: 1, state: "ack" }]);
    await quit(1);
    expect(quitStates()).toEqual([
      { id: 1, state: "ack" },
      { id: 1, state: "ack" },
    ]);
    expect(shell.ask).toHaveBeenCalledTimes(1);
    await act(async () => {
      keepEditing(false);
      await Promise.resolve();
    });
    await waitFor(() => expect(quitStates().at(-1)).toEqual({ id: 1, state: "keep" }));
    expect(field("Company")).toHaveProperty("value", "Draft company");

    shell.ask.mockResolvedValue(true);
    await quit(2);
    await waitFor(() =>
      expect(quitStates().slice(-2)).toEqual([
        { id: 2, state: "ack" },
        { id: 2, state: "finish" },
      ]),
    );
    await waitFor(() => expect(screen.queryByRole("form", { name: "Contact editor" })).toBeNull());
  });
});
