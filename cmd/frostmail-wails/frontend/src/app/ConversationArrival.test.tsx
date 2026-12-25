import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

it("follows a selected conversation's arriving reply in newest-first Unread without reading its neighbours", async () => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  const data = mockData({ inbox: 3, now: new Date("2026-10-08T12:00:00Z") });
  const inbox = data.messages.filter((m) => m.summary.mailboxIds.includes(FIXTURE.inbox));
  data.messages = inbox.slice(0, 3);
  const [above, selected, below] = inbox;
  if (!above || !selected || !below) throw new Error("need three inbox messages");
  inbox.forEach(({ summary }, i) => {
    summary.date = new Date(Date.UTC(2026, 9, 7 - i)).toISOString();
    summary.threadId = 901 + i;
    summary.threadCount = 1;
    summary.flags.seen = false;
  });
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const filters = await screen.findByRole("toolbar", { name: "Filter messages" });
  fireEvent.click(within(filters).getByRole("button", { name: "Unread" }));
  const list = await screen.findByRole("listbox", { name: "Messages" });
  const rows = () => within(list).queryAllByRole("option");
  const ids = () => rows().map((r) => Number(r.dataset.messageId));
  const lastQuery = () => mock.calls.filter((c) => c.method === "view.open").at(-1)?.params;
  const id = selected.summary.id;
  await waitFor(() => {
    expect(lastQuery()).toEqual({ query: { role: "inbox", threads: true, unread: true } });
    expect(ids()).toEqual([above.summary.id, id, below.summary.id]);
  });
  const row = rows().find((r) => Number(r.dataset.messageId) === id);
  if (!row) throw new Error("no selected row");
  fireEvent.click(row);
  await waitFor(() => expect(mock.message(id)?.summary.flags.seen).toBe(true));
  expect(useUI.getState().selected).toEqual([id]);

  const reply = { ...selected, summary: { ...selected.summary, id: 9999, date: "2026-10-08T12:00:00Z" } };
  reply.summary.flags = { ...reply.summary.flags, seen: false };
  const afterOpen = mock.calls.length;
  await act(async () => mock.add([reply]));
  await waitFor(() => expect(ids()).toEqual([reply.summary.id, above.summary.id, below.summary.id]));
  const unrelatedWrites = mock.calls.slice(afterOpen).flatMap((c) => {
    if (c.method !== "message.setFlags") return [];
    return (c.params as { ids: number[] }).ids.filter((id) => id !== reply.summary.id);
  });
  expect({ selected: useUI.getState().selected, unrelatedWrites }).toEqual({
    selected: [reply.summary.id],
    unrelatedWrites: [],
  });
  expect(rows()[0]?.getAttribute("aria-selected")).toBe("true");
  expect([above, below].map(({ summary }) => mock.message(summary.id)?.summary.flags.seen)).toEqual([false, false]);
});
