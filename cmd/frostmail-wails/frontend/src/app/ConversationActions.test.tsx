import { readFileSync } from "node:fs";

import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { formatHeaderDate } from "../lib/format";
import {
  Client,
  ErrorCode,
  type MessageCopyParams,
  type MessageDeleteParams,
  type MessageMoveParams,
  type MessageSetFlagsParams,
  type MessageSummariesParams,
  type MessageSummary,
} from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { RPCError } from "../rpc/transport";
import { MainWindow } from "./MainWindow";
import { listTargets, messageTarget, runMailAction, useMailAction } from "./mailActions";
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

// The folder mock treats copies as new messages. Here Gmail labels share
// one message and copying requires a synced All Mail UID. As in maild,
// COPY to a synced folder or Starred errors; before All Mail sync a copy
// to another label skips the message and emits message.refused.
function openGmail(data: ReturnType<typeof mockData>, all: number, skipLeavingOnMoveTo?: number) {
  const mock = open(data);
  const call = mock.call.bind(mock);
  const folders = new Map(data.mailboxes.map((box) => [box.id, box]));
  const star = data.mailboxes.find((box) => box.role === "flagged");
  const savedLabels = new Map<number, number[]>();
  const pendingRestore = new Set<number>();
  const labels = (ids: number[]) => ids.filter((id) => folders.get(id)?.label);
  const quarantine = (id: number) => id === FIXTURE.trash || id === FIXTURE.junk;
  function saveLabels(ids: number[]) {
    for (const id of ids) {
      const before = mock.message(id)?.summary.mailboxIds;
      if (before?.includes(all)) savedLabels.set(id, labels(before));
    }
  }
  vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
    if (method === "message.delete") saveLabels((params as MessageDeleteParams).ids);
    if (method === "message.setFlags" && star) {
      const result = await call(method, params);
      const { ids, changes } = params as MessageSetFlagsParams;
      if (changes.flagged === undefined && changes.flagColor === undefined) return result;
      for (const id of ids) {
        const message = mock.message(id);
        if (!message?.summary.mailboxIds.includes(all) || pendingRestore.has(id)) continue;
        const mailboxIds = message.summary.mailboxIds.filter((mb) => mb !== star.id);
        if (message.summary.flags.flagged) mailboxIds.push(star.id);
        message.summary = { ...message.summary, mailboxIds };
      }
      return result;
    }
    if (method === "message.copy") {
      mock.calls.push({ method, params });
      const { ids, mailboxId } = params as MessageCopyParams;
      if (!folders.get(mailboxId)?.label || mailboxId === star?.id) {
        throw new RPCError(ErrorCode.invalidParams, "maild refuses this Gmail copy destination");
      }
      for (const id of ids) {
        const message = mock.message(id);
        if (!message || message.summary.mailboxIds.includes(mailboxId)) continue;
        if (!message.summary.mailboxIds.includes(all) || pendingRestore.has(id)) {
          mock.emit({ event: "message.refused", data: { accountId: message.summary.accountId } });
          continue;
        }
        message.summary = { ...message.summary, mailboxIds: [...message.summary.mailboxIds, mailboxId] };
      }
      return null as never;
    }
    if (method !== "message.move") return call(method, params);
    mock.calls.push({ method, params });
    const { ids, fromMailboxId, mailboxId } = params as MessageMoveParams;
    for (const id of ids) {
      const message = mock.message(id);
      if (!message) continue;
      const held = message.summary.mailboxIds;
      const from = fromMailboxId ?? (held.includes(FIXTURE.inbox) ? FIXTURE.inbox : held[0]);
      if (from === undefined || !held.includes(from)) continue;
      let mailboxIds: number[];
      if (quarantine(mailboxId)) {
        saveLabels([id]);
        pendingRestore.delete(id);
        mailboxIds = [mailboxId];
      } else if (quarantine(from)) {
        pendingRestore.add(id);
        mailboxIds = [mailboxId];
      } else {
        mailboxIds = held.filter((box) => box === all || box !== from || mailboxId === skipLeavingOnMoveTo);
        if (!mailboxIds.includes(mailboxId)) mailboxIds.push(mailboxId);
      }
      message.summary = { ...message.summary, mailboxIds };
    }
    return null as never;
  });
  return {
    mock,
    syncRestores() {
      for (const id of pendingRestore) {
        const message = mock.message(id);
        if (!message) continue;
        const mailboxIds = [...new Set([all, ...(savedLabels.get(id) ?? []), ...labels(message.summary.mailboxIds)])];
        mock.add([{ ...message, summary: { ...message.summary, mailboxIds } }], false);
      }
      pendingRestore.clear();
    },
  };
}

it("undoes an add-only Gmail Move from All Mail and leaves the Sent-only member alone", async () => {
  const { data, all, older, newest, sent } = gmailFixture();
  useUI.setState({ source: { kind: "mailbox", mailboxId: all } });
  const { mock } = openGmail(data, all);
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
  const { mock } = openGmail(data, all);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  expect((await screen.findByRole("status")).textContent).toBe("Archived 1 message.");
  expect(placement(mock, older.id, newest.id, sent.id)).toEqual([
    [all, FIXTURE.inbox],
    [all, FIXTURE.inbox],
    [all, FIXTURE.sent, FIXTURE.receipts],
  ]);
});

it.each(["left in the destination", "moved elsewhere"] as const)(
  "counts the message %s that Undo could not restore",
  async (state) => {
    const { data, older, newest } = fixture();
    const mock = open(data);
    if (state === "left in the destination") {
      const call = mock.call.bind(mock);
      vi.spyOn(mock, "call").mockImplementation((method, params) => {
        if (method === "message.move" && (params as MessageMoveParams).mailboxId === FIXTURE.inbox) {
          const move = params as MessageMoveParams;
          return call(method, { ...move, ids: move.ids.filter((id) => id !== older.id) });
        }
        return call(method, params);
      });
    }
    fireEvent.click(await row(newest.id));
    fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
    await screen.findByText("Archived 2 messages.");
    if (state === "moved elsewhere") {
      await act(async () =>
        mock.update([older.id], (msg) => {
          msg.summary = { ...msg.summary, mailboxIds: [FIXTURE.projects] };
        }),
      );
    }
    fireEvent.keyDown(window, { key: "z", ctrlKey: true });
    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText("Undo could not restore 1 message.")).toBeTruthy();
    expect(within(alert).getByText(/Earlier plan/)).toBeTruthy();
    expect(within(alert).queryByText(/Updated plan/)).toBeNull();
    expect(placement(mock, older.id, newest.id)).toEqual([
      [state === "moved elsewhere" ? FIXTURE.projects : FIXTURE.archive],
      [FIXTURE.inbox],
    ]);
  },
);

it.each(["acknowledged", "lost reply"] as const)(
  "counts only the locally hidden erasure before replay (%s)",
  async (reply) => {
    const { data, older, newest } = fixture();
    older.mailboxIds = [FIXTURE.trash];
    newest.mailboxIds = [FIXTURE.trash];
    useUI.setState({ source: { kind: "mailbox", mailboxId: FIXTURE.trash } });
    const mock = open(data);
    const call = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
      if (method === "message.delete") {
        const p = params as MessageDeleteParams;
        const result = await call(method, { ...p, ids: p.ids.filter((id) => id !== older.id) });
        if (reply === "lost reply") throw new Error("reply lost after queue commit");
        return result;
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
  },
);

function labelledGmailFixture() {
  const f = gmailFixture();
  const star = {
    id: 29,
    accountId: FIXTURE.accountId,
    path: "Starred",
    name: "Starred",
    delimiter: "/",
    role: "flagged" as const,
    label: true,
  };
  f.data.mailboxes.push(star);
  const important = markImportant(f.data);
  const extras = [important, star.id, FIXTURE.sent, FIXTURE.projects];
  f.older.mailboxIds = [FIXTURE.inbox, f.all];
  f.newest.mailboxIds = [f.all, ...extras, FIXTURE.inbox];
  f.newest.flags.flagged = true;
  f.newest.flags.flagColor = 3;
  return { ...f, star, extras };
}

async function chooseMove(id: number, destination: string) {
  fireEvent.contextMenu(await row(id), { clientX: 50, clientY: 50 });
  fireEvent.click(within(await screen.findByRole("menu")).getByRole("menuitem", { name: /Move to/ }));
  fireEvent.click(await screen.findByRole("menuitem", { name: destination }));
}

it.each(["Delete", "Spam", "Move"] as const)("undoes Gmail %s without copying labels before sync", async (action) => {
  const { data, all, older, newest, extras } = labelledGmailFixture();
  const { mock, syncRestores } = openGmail(data, all);
  fireEvent.click(await row(newest.id));
  if (action === "Delete") fireEvent.keyDown(window, { key: "Delete" });
  else if (action === "Spam") fireEvent.keyDown(window, { key: "J", ctrlKey: true, shiftKey: true });
  else await chooseMove(newest.id, "Trash");
  const targets = action === "Spam" ? [newest.id] : [older.id, newest.id];
  const destination = action === "Spam" ? FIXTURE.junk : FIXTURE.trash;
  await waitFor(() => {
    expect(useUndo.getState().entries).toHaveLength(1);
    expect(placement(mock, ...targets)).toEqual(targets.map(() => [destination]));
  });
  await act(async () => {
    if (action === "Spam") fireEvent.keyDown(window, { key: "z", ctrlKey: true });
    else fireEvent.click(screen.getByRole("button", { name: "Undo" }));
  });
  expect(placement(mock, ...targets)).toEqual(targets.map(() => [FIXTURE.inbox]));
  expect(mock.calls.filter((c) => c.method === "message.copy")).toEqual([]);
  expect(useMailAction.getState().notice).toBeNull();
  expect(screen.queryByRole("alert")).toBeNull();
  await act(async () => syncRestores());
  expect(new Set(mock.message(newest.id)?.summary.mailboxIds)).toEqual(new Set([all, FIXTURE.inbox, ...extras]));
});

it.each(["inbox", "starred"] as const)(
  "undoes Gmail Archive from %s with the operation maild accepts",
  async (source) => {
    const { data, all, newest, star, extras } = labelledGmailFixture();
    const archivedLabel = source === "inbox" ? FIXTURE.inbox : star.id;
    useUI.setState({ source: { kind: "mailbox", mailboxId: archivedLabel }, conversations: false });
    const { mock } = openGmail(data, all);
    fireEvent.click(await row(newest.id));
    fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
    await screen.findByText(/Archived .*message/);
    expect(mock.message(newest.id)?.summary.mailboxIds).not.toContain(archivedLabel);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Undo" })));
    expect(new Set(mock.message(newest.id)?.summary.mailboxIds)).toEqual(new Set([all, FIXTURE.inbox, ...extras]));
    expect(
      mock.calls.filter((c) => c.method === "message.copy").map((c) => (c.params as MessageCopyParams).mailboxId),
    ).toEqual(source === "inbox" ? [FIXTURE.inbox] : []);
    expect(useMailAction.getState().notice).toBeNull();
  },
);

it("undoes an Archive after Copy to an unrelated Gmail label without removing the copy", async () => {
  const { data, all, newest } = gmailFixture();
  const { mock } = openGmail(data, all);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  await screen.findByText("Archived 2 messages.");
  await act(async () => new Client(mock).message.copy({ ids: [newest.id], mailboxId: FIXTURE.projects }));
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Undo" })));
  expect(new Set(mock.message(newest.id)?.summary.mailboxIds)).toEqual(
    new Set([all, FIXTURE.inbox, FIXTURE.sent, FIXTURE.projects]),
  );
  expect(useMailAction.getState().notice).toBeNull();
});

it.each(["a new", "an existing"] as const)(
  "undoes a Move to %s Gmail label without removing an intervening copy",
  async (destination) => {
    const { data, all, newest } = gmailFixture();
    if (destination === "an existing") newest.mailboxIds.push(FIXTURE.receipts);
    const { mock } = openGmail(data, all);
    const client = new Client(mock);
    await row(newest.id);
    if (destination === "an existing") {
      // The context menu hides labels the message already holds. Exercise
      // the same app action with an explicit target, as a sidebar drop can.
      await act(() => runMailAction(client, messageTarget(newest), { kind: "move", to: FIXTURE.receipts }));
    } else {
      await chooseMove(newest.id, "Receipts");
    }
    await screen.findByText(/Moved .*message/);
    expect(mock.message(newest.id)?.summary.mailboxIds).not.toContain(FIXTURE.inbox);
    await act(async () => client.message.copy({ ids: [newest.id], mailboxId: FIXTURE.projects }));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Undo" })));
    const expected = [all, FIXTURE.inbox, FIXTURE.sent, FIXTURE.projects];
    if (destination === "an existing") expected.push(FIXTURE.receipts);
    expect(new Set(mock.message(newest.id)?.summary.mailboxIds)).toEqual(new Set(expected));
    expect(useMailAction.getState().notice).toBeNull();
  },
);

it("leaves Gmail labels and flag color changed elsewhere as they synced before Undo", async () => {
  const { data, all, newest, star, extras } = labelledGmailFixture();
  const important = extras[0];
  const labelsBefore = newest.mailboxIds.filter((id) => id !== star.id);
  newest.mailboxIds = labelsBefore;
  newest.flags.flagged = false;
  newest.flags.flagColor = 0;
  const { mock } = openGmail(data, all);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  await screen.findByText("Archived 2 messages.");
  const message = mock.message(newest.id);
  if (!message) throw new Error("no archived message");
  await act(async () => {
    mock.add(
      [
        {
          ...message,
          summary: {
            ...message.summary,
            mailboxIds: [...message.summary.mailboxIds.filter((id) => id !== important), star.id, FIXTURE.receipts],
            flags: { ...message.summary.flags, flagged: true, flagColor: 5 },
          },
        },
      ],
      false,
    );
  });
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Undo" })));
  expect(new Set(mock.message(newest.id)?.summary.mailboxIds)).toEqual(
    new Set([all, FIXTURE.inbox, FIXTURE.sent, FIXTURE.projects, star.id, FIXTURE.receipts]),
  );
  expect(mock.message(newest.id)?.summary.flags.flagColor).toBe(5);
  expect(useMailAction.getState().notice).toBeNull();
});

it("reports a Gmail Undo that put mail back in the source but left it in the new destination", async () => {
  const { data, all, newest } = gmailFixture();
  useUI.setState({ conversations: false });
  // Simulate an inverse that restores Inbox but fails to drop Receipts.
  const { mock } = openGmail(data, all, FIXTURE.inbox);
  await chooseMove(newest.id, "Receipts");
  await screen.findByText("Moved 1 message.");
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Undo" })));
  const alert = screen.getByRole("alert");
  expect(within(alert).getByText("Undo could not restore 1 message.")).toBeTruthy();
  expect(within(alert).getByText(/Updated plan/)).toBeTruthy();
  expect(mock.message(newest.id)?.summary.mailboxIds).toEqual(
    expect.arrayContaining([FIXTURE.inbox, FIXTURE.receipts]),
  );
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
  const { mock } = openGmail(data, all);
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
  const { mock } = openGmail(data, all);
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

it("accepts verified local Undo when maild commits but loses its reply", async () => {
  const { data, newest, older } = fixture();
  const mock = open(data);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
    const result = await call(method, params);
    if (method === "message.move" && (params as MessageMoveParams).mailboxId === FIXTURE.inbox) {
      throw new Error("reply lost after queue commit");
    }
    return result;
  });
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  await screen.findByText("Archived 2 messages.");
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Undo" })));
  expect(placement(mock, older.id, newest.id)).toEqual([[FIXTURE.inbox], [FIXTURE.inbox]]);
  expect(useMailAction.getState().notice).toBeNull();
});

it("does not overwrite a flag color set elsewhere when undoing Archive from Starred", async () => {
  const { data, all, newest, star } = labelledGmailFixture();
  useUI.setState({ source: { kind: "mailbox", mailboxId: star.id }, conversations: false });
  const { mock } = openGmail(data, all);
  fireEvent.click(await row(newest.id));
  fireEvent.keyDown(window, { key: "a", altKey: true, ctrlKey: true });
  await screen.findByText("Archived 1 message.");
  expect(mock.message(newest.id)?.summary.mailboxIds).not.toContain(star.id);
  await act(async () => new Client(mock).message.setFlags({ ids: [newest.id], changes: { flagColor: 5 } }));
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Undo" })));
  expect(mock.message(newest.id)?.summary.mailboxIds).toContain(star.id);
  expect(mock.message(newest.id)?.summary.flags.flagColor).toBe(5);
  expect(useMailAction.getState().notice).toBeNull();
});
