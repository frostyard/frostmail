import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { formatHeaderDate } from "../lib/format";
import type { MessageMoveParams } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { useMailAction } from "./mailActions";
import { useUndo } from "./undo";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  useUndo.setState({ entries: [] });
  useMailAction.setState(useMailAction.getInitialState());
});

function fixture() {
  const data = mockData({ inbox: 3, now: new Date("2026-12-26T12:00:00Z") });
  const [older, sent, newest, other] = data.messages;
  if (!older || !sent || !newest || !other) throw new Error("needs a thread and unrelated mail");
  data.messages = [older, sent, newest, other];
  older.summary.subject = "Earlier plan";
  older.summary.flags.seen = true;
  newest.summary.subject = "Updated plan";
  sent.summary.subject = "Sent copy";
  other.summary.subject = "Unrelated mail";
  return { data, older: older.summary, sent: sent.summary, newest: newest.summary, other: other.summary };
}

function open(data: ReturnType<typeof mockData>) {
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  return mock;
}

async function row(id: number) {
  const list = await screen.findByRole("listbox", { name: "Messages" });
  return waitFor(() => {
    const option = within(list)
      .queryAllByRole("option")
      .find((el) => Number(el.dataset.messageId) === id);
    if (!option) throw new Error(`Message row ${id} is not visible`);
    return option;
  });
}

const placement = (mock: MockTransport, ...ids: number[]) => ids.map((id) => mock.message(id)?.summary.mailboxIds);

it("archives the filtered conversation's Inbox members and restores both with one toast Undo", async () => {
  const { data, older, sent, newest, other } = fixture();
  const mock = open(data);
  const filters = await screen.findByRole("toolbar", { name: "Filter messages" });
  fireEvent.click(within(filters).getByRole("button", { name: "Unread" }));
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  expect((await screen.findByRole("status")).textContent).toBe("Archived 2 messages.");
  expect(placement(mock, older.id, newest.id, sent.id, other.id)).toEqual([
    [FIXTURE.archive],
    [FIXTURE.archive],
    [FIXTURE.sent],
    [FIXTURE.inbox],
  ]);
  fireEvent.click(screen.getByRole("button", { name: "Undo" }));
  await waitFor(() => expect(placement(mock, older.id, newest.id)).toEqual([[FIXTURE.inbox], [FIXTURE.inbox]]));
  expect(useUndo.getState().entries).toEqual([]);
});

it("uses the source of the match in global search instead of the selected sidebar mailbox", async () => {
  const { data, older, sent, newest } = fixture();
  useUI.setState({ source: { kind: "mailbox", mailboxId: FIXTURE.sent }, search: "Updated plan" });
  const mock = open(data);
  const result = await row(newest.id);
  fireEvent.contextMenu(result, { clientX: 50, clientY: 50 });
  fireEvent.click(within(await screen.findByRole("menu")).getByRole("menuitem", { name: /Move to/ }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "Receipts" }));
  expect((await screen.findByRole("status")).textContent).toBe("Moved 2 messages.");
  expect(placement(mock, older.id, newest.id, sent.id)).toEqual([
    [FIXTURE.receipts],
    [FIXTURE.receipts],
    [FIXTURE.sent],
  ]);
});

it("archives just the named message when the reader menu acts on a thread member", async () => {
  const { data, older, sent, newest } = fixture();
  const mock = open(data);
  fireEvent.click(await row(newest.id));
  const reader = screen.getByRole("region", { name: "Message" });
  fireEvent.click(
    await within(reader).findByRole("button", {
      name: `${older.from.name}, ${formatHeaderDate(new Date(older.date))}`,
      expanded: false,
    }),
  );
  const article = within(reader).getByRole("article", { name: older.subject });
  fireEvent.click(await within(article).findByRole("button", { name: "More Actions" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "Archive This Message" }));
  expect((await screen.findByRole("status")).textContent).toBe("Archived 1 message.");
  expect(placement(mock, older.id, newest.id, sent.id)).toEqual([[FIXTURE.archive], [FIXTURE.inbox], [FIXTURE.sent]]);
});

it("asks once for the permanent-delete count and cancels without moving the reversible targets", async () => {
  const { data, older, newest, other } = fixture();
  older.mailboxIds = [FIXTURE.trash];
  newest.mailboxIds = [FIXTURE.trash];
  // Global search spans both Inbox and Trash; use a smart-like virtual view
  // based on the messages' shared text, without conflating their threads.
  newest.subject = "Shared search term";
  other.subject = "Shared search term";
  useUI.setState({ search: "Shared search term" });
  const mock = open(data);
  fireEvent.click(await row(newest.id));
  fireEvent.click(await row(other.id), { ctrlKey: true });
  fireEvent.keyDown(window, { key: "Delete" });
  const sheet = await screen.findByRole("alertdialog");
  expect(screen.getByRole("alertdialog", { name: "Permanently delete 2 messages?" })).toBe(sheet);
  expect(placement(mock, older.id, newest.id, other.id)).toEqual([[FIXTURE.trash], [FIXTURE.trash], [FIXTURE.inbox]]);
  fireEvent.click(within(sheet).getByRole("button", { name: "Cancel" }));
  expect(mock.calls.filter((call) => call.method === "message.delete")).toEqual([]);
  fireEvent.keyDown(window, { key: "Delete" });
  fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Delete Permanently" }));
  await screen.findByText("Moved 1 message to Trash. Permanently deleted 2 messages.");
  expect(placement(mock, older.id, newest.id, other.id)).toEqual([undefined, undefined, [FIXTURE.trash]]);
  fireEvent.keyDown(window, { key: "z", ctrlKey: true });
  await waitFor(() =>
    expect(placement(mock, older.id, newest.id, other.id)).toEqual([undefined, undefined, [FIXTURE.inbox]]),
  );
});

it("names a refused message, counts the one actually moved, and undoes only that one", async () => {
  const { data, older, newest } = fixture();
  const mock = open(data);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation((method, params) => {
    if (method === "message.move" && (params as MessageMoveParams).mailboxId === FIXTURE.archive) {
      const move = params as MessageMoveParams;
      return call(method, { ...move, ids: move.ids.filter((id) => id !== older.id) });
    }
    return call(method, params);
  });
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  await screen.findByText("Archived 1 message.");
  expect(
    within(screen.getByRole("list", { name: "Messages not changed or verified" })).getByText(/Earlier plan/),
  ).toBeTruthy();
  expect(placement(mock, older.id, newest.id)).toEqual([[FIXTURE.inbox], [FIXTURE.archive]]);
  fireEvent.click(screen.getByRole("button", { name: "Undo" }));
  await waitFor(() => expect(placement(mock, older.id, newest.id)).toEqual([[FIXTURE.inbox], [FIXTURE.inbox]]));
});

function gmailFixture() {
  const { data, older, newest, sent } = fixture();
  const account = data.accounts[0];
  const all = data.mailboxes.find((box) => box.id === FIXTURE.archive);
  if (!account || !all) throw new Error("needs a Gmail account and All Mail");
  account.kind = "gmail";
  all.role = "all";
  all.path = "All Mail";
  all.name = "All Mail";
  for (const box of data.mailboxes) box.label = box !== all && box.role !== "trash" && box.role !== "junk";
  older.mailboxIds = [all.id, FIXTURE.inbox];
  newest.mailboxIds = [all.id, FIXTURE.inbox, FIXTURE.sent];
  sent.mailboxIds = [all.id, FIXTURE.sent];
  return { data, all: all.id, older, newest, sent };
}

// The fake folder server in MockTransport cannot edit Gmail labels. Model
// label-to-label moves and Archive here; the daemon's Gmail tests cover the
// corresponding sync operations on its fake Gmail server.
function openGmail(data: ReturnType<typeof mockData>, all: number) {
  const mock = open(data);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation((method, params) => {
    if (method !== "message.move") return call(method, params);
    const { ids, fromMailboxId, mailboxId } = params as MessageMoveParams;
    for (const id of ids) {
      const message = mock.message(id);
      if (fromMailboxId === undefined || !message?.summary.mailboxIds.includes(fromMailboxId)) continue;
      const labels = message.summary.mailboxIds.filter((box) => box === all || box !== fromMailboxId);
      if (!labels.includes(mailboxId)) labels.push(mailboxId);
      message.summary = { ...message.summary, mailboxIds: labels };
    }
    return Promise.resolve(null as never);
  });
  return mock;
}

it("undoes an add-only Gmail Move from All Mail and leaves the Sent-only member alone", async () => {
  const { data, all, older, newest, sent } = gmailFixture();
  useUI.setState({ source: { kind: "mailbox", mailboxId: all } });
  const mock = openGmail(data, all);
  fireEvent.contextMenu(await row(newest.id), { clientX: 50, clientY: 50 });
  fireEvent.click(within(await screen.findByRole("menu")).getByRole("menuitem", { name: /Move to/ }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "Receipts" }));
  expect((await screen.findByRole("status")).textContent).toBe("Moved 2 messages.");
  expect(placement(mock, older.id, newest.id, sent.id)).toEqual([
    [all, FIXTURE.inbox, FIXTURE.receipts],
    [all, FIXTURE.inbox, FIXTURE.sent, FIXTURE.receipts],
    [all, FIXTURE.sent],
  ]);
  fireEvent.click(screen.getByRole("button", { name: "Undo" }));
  await waitFor(() =>
    expect(placement(mock, older.id, newest.id, sent.id)).toEqual([
      [all, FIXTURE.inbox],
      [all, FIXTURE.inbox, FIXTURE.sent],
      [all, FIXTURE.sent],
    ]),
  );
});

it("keeps Archive single-message when it starts in Gmail Sent", async () => {
  const { data, all, older, newest, sent } = gmailFixture();
  sent.mailboxIds.push(FIXTURE.receipts);
  useUI.setState({ source: { kind: "role", role: "sent" } });
  const mock = openGmail(data, all);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  expect((await screen.findByRole("status")).textContent).toBe("Archived 1 message.");
  expect(placement(mock, older.id, newest.id, sent.id)).toEqual([
    [all, FIXTURE.inbox],
    [all, FIXTURE.inbox],
    [all, FIXTURE.sent, FIXTURE.receipts],
  ]);
});

it("reports which messages a nominally successful Undo left in the destination", async () => {
  const { data, older, newest } = fixture();
  const mock = open(data);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation((method, params) => {
    if (method === "message.move" && (params as MessageMoveParams).mailboxId === FIXTURE.inbox) {
      const move = params as MessageMoveParams;
      return call(method, { ...move, ids: move.ids.filter((id) => id !== older.id) });
    }
    return call(method, params);
  });
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  expect((await screen.findByRole("status")).textContent).toBe("Archived 2 messages.");
  fireEvent.keyDown(window, { key: "z", ctrlKey: true });
  const alert = await screen.findByRole("alert");
  expect(within(alert).getByText("Undo could not restore all messages.")).toBeTruthy();
  expect(within(alert).getByText(/Earlier plan/)).toBeTruthy();
  expect(within(alert).queryByText(/Updated plan/)).toBeNull();
  expect(placement(mock, older.id, newest.id)).toEqual([[FIXTURE.archive], [FIXTURE.inbox]]);
});
