import { readFileSync } from "node:fs";

import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { formatHeaderDate } from "../lib/format";
import {
  Client,
  type MessageDeleteParams,
  type MessageMoveParams,
  type MessageSummariesParams,
  type MessageSummary,
} from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { listTargets, runMailAction, useMailAction } from "./mailActions";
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
  await act(async () => {
    fireEvent.click(within(sheet).getByRole("button", { name: "Cancel" }));
  });
  expect(mock.calls.filter((call) => call.method === "message.delete")).toEqual([]);
  fireEvent.keyDown(window, { key: "Delete" });
  fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Delete Permanently" }));
  await screen.findByText("Moved 1 message to Trash. Queued permanent deletion for 2 messages.");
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
  const { data, older, newest, sent, other } = fixture();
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
  return { data, all: all.id, older, newest, sent, other };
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

it("counts only the locally hidden erasure before maild replays the queue", async () => {
  const { data, older, newest } = fixture();
  older.mailboxIds = [FIXTURE.trash];
  newest.mailboxIds = [FIXTURE.trash];
  useUI.setState({ source: { kind: "mailbox", mailboxId: FIXTURE.trash } });
  const mock = open(data);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
    if (method === "message.delete") {
      const p = params as MessageDeleteParams;
      return call(method, { ...p, ids: p.ids.filter((id) => id !== older.id) });
    }
    if (method !== "message.summaries") return call(method, params);
    const rows = await call<MessageSummary[]>(method, params);
    // Before replay both IDs still have Trash membership. Only one was
    // marked deleted; a successful batch RPC can have skipped the other.
    if (
      (params as MessageSummariesParams).ids.includes(newest.id) &&
      mock.calls.some((c) => c.method === "message.delete")
    ) {
      return [...rows, { ...newest, deleted: true }] as never;
    }
    return rows as never;
  });
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "Delete" });
  fireEvent.click(
    within(await screen.findByRole("alertdialog", { name: "Permanently delete 2 messages?" })).getByRole("button", {
      name: "Delete Permanently",
    }),
  );
  const alert = await screen.findByRole("alert");
  expect(within(alert).getByText("Queued permanent deletion for 1 message.")).toBeTruthy();
  expect(within(alert).getByText(/Earlier plan/)).toBeTruthy();
  expect(within(alert).queryByText(/Updated plan/)).toBeNull();
  expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
});

it("undoes a conversation Delete into Gmail Inbox before the All Mail copy is visible", async () => {
  const { data, all, older, newest } = gmailFixture();
  // All Mail sorts first for one message and last for the other: in both
  // cases Undo files it back in Inbox without trying to copy to All Mail.
  older.mailboxIds = [FIXTURE.inbox, all];
  newest.mailboxIds = [all, FIXTURE.inbox];
  const mock = openGmail(data, all);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "Delete" });
  expect((await screen.findByRole("status")).textContent).toBe("Moved 2 messages to Trash.");
  fireEvent.click(screen.getByRole("button", { name: "Undo" }));
  await waitFor(() => {
    expect(useMailAction.getState().notice).toBeNull();
    expect(placement(mock, older.id, newest.id)).toEqual([[FIXTURE.inbox], [FIXTURE.inbox]]);
  });
  expect(mock.calls.filter((c) => c.method === "message.copy")).toEqual([]);
  expect(screen.queryByRole("alert")).toBeNull();
});

function markImportant(data: ReturnType<typeof mockData>) {
  const box = data.mailboxes.find((mb) => mb.id === FIXTURE.frost);
  if (!box) throw new Error("needs fixture label for Gmail Important");
  box.important = true;
  box.name = "Important (localized)";
  return box.id;
}

it.each(["member", "representative"] as const)("does not trash a Gmail Sent-only %s with Important", async (where) => {
  const { data, all, older, newest, sent } = gmailFixture();
  const important = markImportant(data);
  sent.mailboxIds.push(important);
  if (where === "representative") newest.mailboxIds = [all, FIXTURE.sent, important];
  useUI.setState({ source: { kind: "mailbox", mailboxId: all } });
  const mock = open(data);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "Delete" });
  if (where === "member") {
    expect((await screen.findByRole("status")).textContent).toBe("Moved 2 messages to Trash.");
    expect(placement(mock, older.id, newest.id)).toEqual([[FIXTURE.trash], [FIXTURE.trash]]);
  } else {
    expect((await screen.findByRole("alert")).textContent).toContain("Sent-only mail stays in Sent.");
    expect(placement(mock, older.id, newest.id)).toEqual([
      [all, FIXTURE.inbox],
      [all, FIXTURE.sent, important],
    ]);
    expect(mock.calls.filter((c) => c.method === "message.delete")).toEqual([]);
  }
  expect(placement(mock, sent.id)).toEqual([[all, FIXTURE.sent, important]]);
});

it("ignores Important when choosing the source of a Gmail conversation in search", async () => {
  const { data, all, older, newest } = gmailFixture();
  const important = markImportant(data);
  older.mailboxIds = [all, FIXTURE.receipts];
  newest.mailboxIds = [all, FIXTURE.receipts, important];
  useUI.setState({ search: "Updated plan" });
  const mock = openGmail(data, all);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  await screen.findByText("Archived 2 messages.");
  expect(placement(mock, older.id, newest.id)).toEqual([[all], [all, important]]);
});

it("deletes one explicitly named Gmail message from search even when it has two labels", async () => {
  const { data, all, older, newest } = gmailFixture();
  newest.mailboxIds = [all, FIXTURE.receipts, FIXTURE.projects];
  useUI.setState({ search: "Updated plan" });
  const mock = open(data);
  fireEvent.click(await row(newest.id));
  fireEvent.click(
    await within(screen.getByRole("region", { name: "Message" })).findByRole("button", { name: "More Actions" }),
  );
  fireEvent.click(await screen.findByRole("menuitem", { name: "Delete This Message" }));
  expect((await screen.findByRole("status")).textContent).toBe("Moved 1 message to Trash.");
  expect(placement(mock, older.id, newest.id)).toEqual([[all, FIXTURE.inbox], [FIXTURE.trash]]);
});

it.each(["Archive", "Delete", "Move"] as const)("does not %s a draft in a conversation", async (action) => {
  const { data, all, older, newest, other: draft } = gmailFixture();
  // Drafts have their own rows, but thread.messages can still include one.
  // All Mail holds drafts too; an Inbox label is possible on a Gmail draft.
  const draftMessage = data.messages.find(({ summary }) => summary.id === draft.id);
  if (!draftMessage) throw new Error("no draft fixture");
  draftMessage.remote = 0;
  draftMessage.trackers = 0;
  draft.threadId = newest.threadId;
  draft.flags.draft = true;
  draft.mailboxIds = [all, FIXTURE.inbox, FIXTURE.drafts];
  const mock = openGmail(data, all);
  fireEvent.click(await row(newest.id));
  if (action === "Archive") fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  else if (action === "Delete") fireEvent.keyDown(window, { key: "Delete" });
  else {
    fireEvent.contextMenu(await row(newest.id), { clientX: 50, clientY: 50 });
    fireEvent.click(within(await screen.findByRole("menu")).getByRole("menuitem", { name: /Move to/ }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Receipts" }));
  }
  expect((await screen.findByRole("status")).textContent).toBe(
    action === "Archive"
      ? "Archived 2 messages."
      : action === "Delete"
        ? "Moved 2 messages to Trash."
        : "Moved 2 messages.",
  );
  expect(placement(mock, draft.id)).toEqual([[all, FIXTURE.inbox, FIXTURE.drafts]]);
  if (action === "Archive") expect(placement(mock, older.id, newest.id)).toEqual([[all], [all, FIXTURE.sent]]);
});

it("does not submit a confirmed erasure after the message leaves the original mailbox", async () => {
  const { data, newest } = fixture();
  newest.mailboxIds = [FIXTURE.trash];
  useUI.setState({ source: { kind: "mailbox", mailboxId: FIXTURE.trash } });
  const mock = open(data);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "Delete" });
  const sheet = await screen.findByRole("alertdialog", { name: "Permanently delete 1 message?" });
  const message = mock.message(newest.id);
  if (!message) throw new Error("no message in Trash");
  mock.add([{ ...message, summary: { ...message.summary, mailboxIds: [FIXTURE.inbox] } }], false);
  fireEvent.click(within(sheet).getByRole("button", { name: "Delete Permanently" }));
  expect((await screen.findByRole("alert")).textContent).toContain(
    "The message changed mailboxes before confirmation.",
  );
  expect(mock.calls.filter((c) => c.method === "message.delete")).toEqual([]);
  expect(placement(mock, newest.id)).toEqual([[FIXTURE.inbox]]);
});

it("refuses keyboard Archive before sending a mutation for a read-only account", async () => {
  const { data, newest } = fixture();
  for (const account of data.accounts) account.readOnly = true;
  const mock = open(data);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  expect((await screen.findByRole("alert")).textContent).toContain("The account is read-only.");
  expect(mock.calls.filter((c) => c.method === "message.move")).toEqual([]);
});

it("rejects the entire Move when a selection spans accounts", async () => {
  const { data, older, newest, other } = fixture();
  const account = data.accounts[0];
  const inbox = data.mailboxes.find((mb) => mb.id === FIXTURE.inbox);
  if (!account || !inbox) throw new Error("needs a base account with Inbox");
  const secondInbox = 200;
  data.accounts.push({ ...account, id: 2, displayName: "Second account", email: "second@mailtest.test" });
  data.mailboxes.push({ ...inbox, id: secondInbox, accountId: 2 });
  other.accountId = 2;
  other.mailboxIds = [secondInbox];
  const mock = open(data);
  fireEvent.click(await row(newest.id));
  fireEvent.click(await row(other.id), { ctrlKey: true });
  fireEvent.contextMenu(await row(newest.id), { clientX: 50, clientY: 50 });
  fireEvent.click(within(await screen.findByRole("menu")).getByRole("menuitem", { name: /Move to/ }));
  fireEvent.click(await screen.findByRole("menuitem", { name: "Receipts" }));
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Move needs one destination in the selected mail's account.",
  );
  expect(mock.calls.filter((c) => c.method === "message.move")).toEqual([]);
  expect(placement(mock, older.id, newest.id, other.id)).toEqual([[FIXTURE.inbox], [FIXTURE.inbox], [secondInbox]]);
});

it("archives an exact revealed message without expanding its conversation", async () => {
  const { data, older, newest } = fixture();
  const mock = open(data);
  await row(newest.id);
  // Capture the explicitly revealed message while it is pinned, before the
  // list has loaded its row. It is not a representative of the thread.
  useUI.getState().setRevealing(older);
  const selection = listTargets(null, [older.id]);
  await act(() => runMailAction(new Client(mock), selection, { kind: "archive" }));
  expect(screen.getByRole("status").textContent).toBe("Archived 1 message.");
  expect(placement(mock, older.id, newest.id)).toEqual([[FIXTURE.archive], [FIXTURE.inbox]]);
});

it("hover Delete acts on the hovered conversation without changing the separate selection", async () => {
  const { data, older, newest, other } = fixture();
  const mock = open(data);
  fireEvent.click(await row(other.id));
  const action = (await row(newest.id)).querySelector('[data-action="delete"]');
  if (!action) throw new Error("no hover Delete");
  fireEvent.click(action);
  await screen.findByText("Moved 2 messages to Trash.");
  expect(placement(mock, older.id, newest.id, other.id)).toEqual([[FIXTURE.trash], [FIXTURE.trash], [FIXTURE.inbox]]);
  expect(useUI.getState().selected).toEqual([other.id]);
});

it("documents the hover scope where the hover buttons are specified", () => {
  const spec = readFileSync("../../../docs/specs/ui.md", "utf8");
  const hover = spec.split("- **Row actions**")[1]?.split("\n- **")[0]?.replace(/\s+/g, " ");
  expect(hover).toContain(
    "Flag acts on that row's own message. Archive and Delete act on that row's conversation in Conversations mode",
  );
});
