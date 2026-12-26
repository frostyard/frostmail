import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { deleteMessages } from "./commands";
import { MainWindow } from "./MainWindow";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

async function setup() {
  const data = mockData({ inbox: 5 });
  const mock = new MockTransport(data);
  const id = data.messages.find((m) => m.summary.mailboxIds.includes(FIXTURE.inbox))?.summary.id ?? 0;
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const list = await screen.findByRole("listbox", { name: "Messages" });
  await waitFor(() => {
    expect(within(list).queryAllByRole("option").length).toBeGreaterThan(0);
  });
  const deletes = () => mock.calls.filter((c) => c.method === "message.delete").length;
  return { mock, id, client: new Client(mock), deletes };
}

it("moves a message to Trash once when Delete repeats before the list updates", async () => {
  const { mock, id, client, deletes } = await setup();
  // Neither call has a row that shows the message in Trash.
  await Promise.all([deleteMessages(client, null, [id]), deleteMessages(client, null, [id])]);
  expect(deletes()).toBe(1);
  expect(mock.message(id)?.summary.mailboxIds).toEqual([FIXTURE.trash]);
});

it("erases from Trash on a new key press, not on a held key", async () => {
  const { mock, id, client, deletes } = await setup();
  await deleteMessages(client, null, [id]);
  useUI.setState({ source: { kind: "mailbox", mailboxId: FIXTURE.trash }, selected: [] });
  act(() => useUI.getState().select([id]));
  await waitFor(() => {
    expect(screen.getAllByRole("option", { selected: true })).toHaveLength(1);
  });
  fireEvent.keyDown(window, { key: "Delete", repeat: true });
  await deleteMessages(client, null, []); // after any delete the key queued
  expect(deletes()).toBe(1);
  fireEvent.keyDown(window, { key: "Delete" });
  await waitFor(() => {
    expect(mock.message(id)).toBeUndefined();
  });
});
