import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { revealMessage } from "./openMessage";
import { useUndo } from "./undo";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  useUndo.setState({ entries: [] });
});

async function setup() {
  const data = mockData({ inbox: 8, now: new Date("2026-10-08T12:00:00Z") });
  const messages = data.messages.filter((m) => m.summary.mailboxIds.includes(FIXTURE.inbox));
  const picked = messages.slice(0, 5).map((m, i) => {
    const s = m.summary;
    s.threadId = i < 2 ? 901 : i < 4 ? 902 : 903;
    s.threadCount = i < 4 ? 2 : 1;
    s.date = new Date(Date.UTC(2026, 10, 8 - i)).toISOString();
    s.flags.seen = i === 0 || i === 2;
    return s.id;
  });
  const [a = -1, oldA = -1, b = -1, oldB = -1, other = -1] = picked;
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const list = await screen.findByRole("listbox", { name: "Messages" });
  const row = (id: number) =>
    within(list)
      .getAllByRole("option")
      .find((r) => Number(r.dataset.messageId) === id);
  const dot = (id: number) => {
    const r = row(id);
    if (!r) throw new Error(`no row ${id}`);
    return within(r).queryByRole("img", { name: "Unread" });
  };
  await waitFor(() => expect(row(other)).toBeDefined());
  const seen = (id: number) => mock.message(id)?.summary.flags.seen;
  const ranges = () => mock.calls.filter((c) => c.method === "view.range").length;
  return { mock, a, oldA, b, oldB, other, row, dot, seen, ranges };
}

const keys = (key: string, shiftKey = true) => fireEvent.keyDown(window, { key, ctrlKey: true, shiftKey });

describe("conversation unread", () => {
  it("uses the dot for keyboard and toolbar actions across a selection and undoes only their writes", async () => {
    const { a, oldA, b, oldB, other, dot, seen } = await setup();
    act(() => useUI.getState().select([a, b], a));
    expect(dot(a)).not.toBeNull();
    expect(dot(b)).not.toBeNull();
    expect(screen.getByRole("button", { name: "Mark as Read" })).toBeTruthy();
    keys("U");
    await waitFor(() => {
      expect(dot(a)).toBeNull();
      expect(dot(b)).toBeNull();
      expect(screen.getByRole("button", { name: "Mark as Unread" })).toBeTruthy();
    });
    keys("z", false);
    await waitFor(() => {
      expect([a, oldA, b, oldB, other].map(seen)).toEqual([true, false, true, false, false]);
      expect(screen.getByRole("button", { name: "Mark as Read" })).toBeTruthy();
    });
    fireEvent.click(screen.getByRole("button", { name: "Mark as Read" }));
    await waitFor(() => expect([a, oldA, b, oldB].map(seen)).toEqual([true, true, true, true]));
    fireEvent.click(await screen.findByRole("button", { name: "Mark as Unread" }));
    await waitFor(() => expect([a, oldA, b, oldB].map(seen)).toEqual([false, true, false, true]));
  });

  it("clears a read representative's dot when opened and keeps the action the context menu offered", async () => {
    const { a, oldA, row, dot, seen, ranges, mock } = await setup();
    const count = ranges();
    expect(seen(a)).toBe(true);
    expect(dot(a)).not.toBeNull();
    expect(useUI.getState().selected).toEqual([]);
    fireEvent.contextMenu(row(a) as HTMLElement, { clientX: 50, clientY: 50 });
    const menu = await screen.findByRole("menu");
    const read = within(menu).getByRole("menuitem", { name: /^Mark as Read/ });
    await waitFor(
      () => {
        expect(seen(oldA)).toBe(true);
        expect(dot(a)).toBeNull();
      },
      { timeout: 600 },
    );
    expect(ranges()).toBe(count);
    fireEvent.click(read);
    // Wait for the explicit action's membership lookup, then for its handler.
    await waitFor(() => expect(mock.calls.filter((c) => c.method === "thread.messages")).toHaveLength(2));
    await act(async () => {});
    expect(seen(a)).toBe(true);
    expect(seen(oldA)).toBe(true);
    expect(dot(a)).toBeNull();
  });

  it.each(["delivered", "delayed"] as const)(
    "leaves the Trash reply unread when the stale menu is used after expunge (%s notification)",
    async (notification) => {
      const { a, oldA, row, seen, mock } = await setup();
      await act(async () => {
        mock.update([a], (m) => {
          m.summary.flags.seen = false;
        });
        mock.update([oldA], (m) => {
          m.summary.mailboxIds = [FIXTURE.trash];
        });
      });
      fireEvent.contextMenu(row(a) as HTMLElement, { clientX: 50, clientY: 50 });
      const menu = await screen.findByRole("menu");
      await waitFor(() => expect(seen(a)).toBe(true));
      expect(seen(oldA)).toBe(false); // Opening an Inbox row does not read its Trash reply.

      const emit = mock.emit.bind(mock);
      if (notification === "delayed") mock.emit = () => {};
      await act(async () => mock.remove([a]));
      mock.emit = emit;
      expect(seen(a)).toBeUndefined();
      expect(row(a) === undefined).toBe(notification === "delivered");

      const read = within(menu).getByRole("menuitem", { name: /^Mark as Read/ });
      const start = mock.calls.length;
      await act(async () => fireEvent.click(read));
      expect(seen(oldA)).toBe(false);
      expect(mock.calls.slice(start).map((c) => c.method)).not.toContain("message.setFlags");
    },
  );

  it("keeps the dot when the newest is read or flagged while an older message is unread", async () => {
    const { mock, a, oldA, row, dot, seen, ranges } = await setup();
    await act(async () => mock.call("message.setFlags", { ids: [a], changes: { seen: false } }));
    expect(dot(a)).not.toBeNull();
    const before = ranges();
    await act(async () => mock.call("message.setFlags", { ids: [a], changes: { seen: true } }));
    expect(seen(a)).toBe(true);
    expect(seen(oldA)).toBe(false);
    expect(dot(a)).not.toBeNull();
    await act(async () => mock.call("message.setFlags", { ids: [a], changes: { flagColor: 1 } }));
    expect(within(row(a) as HTMLElement).getByLabelText("Flagged Red")).toBeTruthy();
    expect(dot(a)).not.toBeNull();
    expect(ranges()).toBe(before);
  });

  it.each(["above", "selected"] as const)(
    "does not select or read the wrong row when the %s row is expunged",
    async (which) => {
      const { a, oldA, b, oldB, other, row, dot, seen, mock } = await setup();
      fireEvent.click(row(b) as HTMLElement);
      await waitFor(() => expect(dot(b)).toBeNull());
      expect(useUI.getState().selected).toEqual([b]);
      const before = mock.calls.filter((c) => c.method === "message.setFlags").length;
      act(() => mock.remove(which === "above" ? [a, oldA] : [b, oldB]));
      await waitFor(() => expect(row(which === "above" ? a : b)).toBeUndefined());
      expect(useUI.getState().selected).toEqual(which === "above" ? [b] : []);
      expect(seen(other)).toBe(false);
      expect(mock.calls.filter((c) => c.method === "message.setFlags")).toHaveLength(before);
    },
  );

  it("does not open the last selected conversation when the other is expunged", async () => {
    const { a, oldA, b, oldB, row, dot, seen, mock } = await setup();
    fireEvent.click(row(a) as HTMLElement);
    await waitFor(() => expect(dot(a)).toBeNull());
    fireEvent.click(row(b) as HTMLElement, { ctrlKey: true });
    expect(useUI.getState().selected).toEqual([a, b]);
    expect(seen(oldB)).toBe(false);
    const before = mock.calls.length;
    // The structural delta may arrive before the durable notification.
    const emit = mock.emit.bind(mock);
    mock.emit = (event) => {
      if (event.event !== "message.removed") emit(event);
    };

    await act(async () => mock.remove([a, oldA]));

    expect(row(a)).toBeUndefined();
    expect(seen(oldB)).toBe(false);
    expect(useUI.getState().selected).toEqual([]);
    expect(
      mock.calls.slice(before).filter((c) => c.method === "thread.messages" || c.method === "message.setFlags"),
    ).toEqual([]);
  });

  it("clears an expunged revealed older message without opening a row in the list", async () => {
    const { oldA, oldB, mock, row, seen } = await setup();
    await act(async () => revealMessage(new Client(mock), oldB));
    await waitFor(() => expect(seen(oldB)).toBe(true));
    expect(useUI.getState().selected).toEqual([oldB]);
    expect(useUI.getState().revealing?.id).toBe(oldB);
    expect(row(oldB)).toBeUndefined();
    expect(seen(oldA)).toBe(false);
    const before = mock.calls.length;

    await act(async () => mock.remove([oldB]));

    expect(seen(oldA)).toBe(false);
    expect(useUI.getState().selected).toEqual([]);
    expect(useUI.getState().revealing).toBeNull();
    expect(
      mock.calls.slice(before).filter((c) => c.method === "thread.messages" || c.method === "message.setFlags"),
    ).toEqual([]);
  });
});
