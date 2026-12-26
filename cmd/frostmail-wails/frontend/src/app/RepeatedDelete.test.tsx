import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { useMailAction } from "./mailActions";
import { useUndo } from "./undo";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  useMailAction.setState(useMailAction.getInitialState());
  useUndo.setState({ entries: [] });
});

async function setup(mailbox: number) {
  useUI.setState({ source: { kind: "mailbox", mailboxId: mailbox } });
  const data = mockData({ inbox: 5 });
  data.messages = data.messages.slice(0, 1);
  const message = data.messages[0];
  if (!message) throw new Error("needs one message");
  message.summary.mailboxIds = [mailbox];
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const list = await screen.findByRole("listbox", { name: "Messages" });
  fireEvent.click(await within(list).findByRole("option"));
  const deletes = () => mock.calls.filter((c) => c.method === "message.delete").length;
  return { mock, id: message.summary.id, deletes };
}

it("keeps the first Trash notice and Undo on a rapid stale second Delete", async () => {
  const { mock, id, deletes } = await setup(FIXTURE.inbox);
  await act(async () => {
    fireEvent.keyDown(window, { key: "Delete" });
    fireEvent.keyDown(window, { key: "Delete" });
  });
  expect(screen.getByRole("status").textContent).toBe("Moved 1 message to Trash.");
  expect(screen.getByRole("button", { name: "Undo" })).toBeTruthy();
  expect(deletes()).toBe(1);
  expect(mock.message(id)?.summary.mailboxIds).toEqual([FIXTURE.trash]);
  expect(screen.queryByRole("alertdialog")).toBeNull();
});

it("requires a fresh key press and a confirmation before erasing", async () => {
  const { mock, id, deletes } = await setup(FIXTURE.trash);
  expect(fireEvent.keyDown(window, { key: "Delete", repeat: true })).toBe(true);
  fireEvent.keyDown(window, { key: "Delete" });
  const prompt = await screen.findByRole("alertdialog", { name: "Permanently delete 1 message?" });
  expect(document.activeElement).toBe(within(prompt).getByRole("button", { name: "Cancel" }));
  expect(deletes()).toBe(0);
  fireEvent.click(within(prompt).getByRole("button", { name: "Delete Permanently" }));
  await screen.findByText("Queued permanent deletion for 1 message.");
  expect(deletes()).toBe(1);
  expect(mock.message(id)).toBeUndefined();
});
