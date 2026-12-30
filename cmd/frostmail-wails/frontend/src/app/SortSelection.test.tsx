import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { ComposeWindow } from "./ComposeWindow";
import { MainWindow } from "./MainWindow";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

afterEach(() => vi.restoreAllMocks());

const list = () => screen.getByRole("listbox", { name: "Messages" });
const reader = () => within(screen.getByRole("region", { name: "Message" }));
const row = (n: number) =>
  within(list()).findByRole("option", { name: new RegExp(`Message ${String(n).padStart(3, "0")}\\b`) });

function choose(label: string) {
  fireEvent.click(screen.getByRole("button", { name: /^Sort by / }));
  fireEvent.click(within(screen.getByRole("menu")).getByText(label));
}

async function setup(unread = false) {
  const data = mockData({ inbox: 150, now: new Date("2026-10-08T12:00:00Z") });
  const inbox = data.messages.filter((m) => m.summary.mailboxIds.includes(FIXTURE.inbox));
  data.messages = inbox;
  const swaps = new Map([
    [2, 147],
    [147, 2],
    [3, 146],
    [146, 3],
    [50, 149],
    [149, 50],
  ]);
  for (const [index, { summary }] of inbox.entries()) {
    const n = index + 1;
    summary.subject = `Message ${String(n).padStart(3, "0")}`;
    summary.date = new Date(Date.UTC(2026, 9, 7, 0, swaps.get(n) ?? n)).toISOString();
    summary.threadId = summary.id;
    summary.threadCount = 1;
    summary.flags.seen = !unread;
    summary.flags.flagged = false;
    summary.flags.flagColor = 0;
  }
  const mock = new MockTransport(data);
  const connect = () => Promise.resolve(mock);
  render(
    <Session connect={connect} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("listbox", { name: "Messages" });
  if (unread) {
    fireEvent.click(
      within(screen.getByRole("toolbar", { name: "Filter messages" })).getByRole("button", { name: "Unread" }),
    );
  }
  const newest = await row(150);
  const open = async (option = newest) => {
    fireEvent.click(option);
    await reader().findByRole("article", { name: option.querySelector(".text-list-subject")?.textContent ?? "" });
  };
  const filed = (mailbox: number) =>
    inbox.filter((m) => mock.message(m.summary.id)?.summary.mailboxIds.includes(mailbox));
  return { mock, connect, open, filed, trash: () => filed(FIXTURE.trash) };
}

async function sortBySubject() {
  choose("Subject");
  return row(1);
}

function expectClosed() {
  expect(reader().getByText("No Message Selected")).toBeDefined();
  expect(within(list()).queryAllByRole("option", { selected: true })).toHaveLength(0);
}

const selectedRows = () => within(list()).queryAllByRole("option", { selected: true });
const selectedSubjects = () => selectedRows().map((r) => r.querySelector(".text-list-subject")?.textContent);
const writes = (mock: MockTransport) =>
  mock.calls.filter((c) => ["message.delete", "message.move", "message.setFlags"].includes(c.method));
const press = (key: string, mods?: { ctrlKey?: boolean; shiftKey?: boolean; altKey?: boolean }) =>
  fireEvent.keyDown(list(), { key, ...mods });

async function pressMailActions() {
  await act(async () => {
    press("Delete");
    press("u", { ctrlKey: true, shiftKey: true });
    press("l", { ctrlKey: true, shiftKey: true });
    press("a", { ctrlKey: true, altKey: true });
    press("j", { ctrlKey: true, shiftKey: true });
  });
}

async function selectMany(...numbers: number[]) {
  for (const n of numbers) fireEvent.click(await row(n), { ctrlKey: true });
  expect(selectedSubjects()).toHaveLength(numbers.length);
  expect(reader().getByText(`${numbers.length} Messages Selected`)).toBeDefined();
}

describe("selection after sorting", () => {
  it.each([false, true])("drops all unloaded rows (Unread: %s) without moving another message", async (unread) => {
    const { mock, open, trash } = await setup(unread);
    expect(useUI.getState().conversations).toBe(true);
    await selectMany(150, 148);
    expect(selectedSubjects()).toEqual(["Message 150", "Message 148"]);
    mock.calls.length = 0;
    const first = await sortBySubject();
    // Exercise the original bug before asserting on the reader or toolbar.
    await act(async () => press("Delete"));
    expect(trash().map((m) => m.summary.subject)).toEqual([]);
    expectClosed();
    const toolbar = within(screen.getByRole("toolbar", { name: "Toolbar" }));
    for (const name of ["Delete", "Mark as Read", "Flag", "Archive"]) {
      const button = toolbar.getByRole<HTMLButtonElement>("button", { name });
      expect(button.disabled).toBe(true);
      fireEvent.click(button);
    }
    await pressMailActions();
    expect(writes(mock)).toEqual([]);

    await open(first);
    press("Delete");
    await waitFor(() => expect(trash().map((m) => m.summary.subject)).toEqual(["Message 001"]));
  });

  it.each([false, true])("keeps and acts on exactly the surviving rows (Unread: %s)", async (unread) => {
    const { mock, trash } = await setup(unread);
    expect(useUI.getState().conversations).toBe(true);
    await selectMany(150, 2, 3, 148);
    await sortBySubject();
    expect(selectedSubjects()).toEqual(["Message 002", "Message 003"]);
    expect(reader().getByText("2 Messages Selected")).toBeDefined();
    const ids = selectedRows().map((r) => Number(r.dataset.messageId));
    expect(useUI.getState().selected).toEqual(ids);
    expect(ids).toContain(useUI.getState().anchor);
    mock.calls.length = 0;
    await act(async () => press("l", { ctrlKey: true, shiftKey: true }));
    await act(async () => press("u", { ctrlKey: true, shiftKey: true }));
    expect(writes(mock).map((c) => c.params)).toEqual([
      { ids, changes: { flagColor: 1 } },
      { ids, changes: { seen: unread } },
    ]);
    press("Delete");
    await waitFor(() => expect(trash().map((m) => m.summary.subject)).toEqual(["Message 002", "Message 003"]));
  });

  it.each([
    ["Archive", "a", { ctrlKey: true, altKey: true }, FIXTURE.archive],
    ["Spam", "j", { ctrlKey: true, shiftKey: true }, FIXTURE.junk],
  ] as const)("%s moves only the rows that survive the sort under Unread", async (_action, key, mods, mailbox) => {
    const { filed } = await setup(true);
    await selectMany(150, 2, 3, 148);
    await sortBySubject();
    expect(selectedSubjects()).toEqual(["Message 002", "Message 003"]);
    press(key, mods);
    await waitFor(() => expect(filed(mailbox).map((m) => m.summary.subject)).toEqual(["Message 002", "Message 003"]));
  });

  it.each(["view.open", "view.range"])("closes the reader even if the sorted %s fails", async (failedMethod) => {
    const { mock, open } = await setup();
    await open();
    const call = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown) => {
      if (method === failedMethod) return Promise.reject(new Error("could not load sorted messages"));
      return call<T>(method, params);
    });
    choose("Subject");
    await waitFor(expectClosed);
    await pressMailActions();
    expect(writes(mock)).toEqual([]);
  });

  it("does not act on a superseded selection while waiting for sorted rows", async () => {
    const { mock } = await setup(true);
    await selectMany(150, 148);
    const range = mock.call.bind(mock);
    let release: () => void = () => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const gated = vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown) => {
      if (method === "view.range") await held;
      return range<T>(method, params);
    });
    try {
      mock.calls.length = 0;
      choose("Subject");
      await waitFor(() => expect(gated.mock.calls.some(([method]) => method === "view.range")).toBe(true));
      await pressMailActions();
      expect(writes(mock)).toEqual([]);
    } finally {
      release();
    }
    await row(1);
    expectClosed();
  });

  it("Delete does not move an unrelated message after sorting 150 messages", async () => {
    const { open, trash } = await setup();
    await open();
    const first = await sortBySubject();
    // Use Delete before checking the selection, so the old bug moves the
    // first row of the new order and fails on the actual Trash contents.
    await act(async () => fireEvent.keyDown(list(), { key: "Delete" }));
    expect(trash().map((m) => m.summary.subject)).toEqual([]);
    expectClosed();

    await open(first);
    fireEvent.keyDown(list(), { key: "Delete" });
    await waitFor(() => expect(trash().map((m) => m.summary.subject)).toEqual(["Message 001"]));
  });

  it("keeps the same reader and selection if the row is loaded in the new order", async () => {
    const { open } = await setup();
    const option = await row(50);
    await open(option);
    const article = reader().getByRole("article", { name: "Message 050" });
    await sortBySubject();
    // Row 50 is loaded but isn't rendered in the viewport at the top.
    expect(reader().getByRole("article", { name: "Message 050" })).toBe(article);
    expect(useUI.getState().selected).toEqual([Number(option.dataset.messageId)]);
    expect(within(list()).queryByRole("option", { selected: true })).toBeNull();
  });

  it.each([false, true])(
    "leaves the mail actions inert (Unread filter: %s), including across Conversations changes",
    async (unread) => {
      const { open, mock } = await setup(unread);
      await open();
      if (unread) {
        await waitFor(() => {
          const selected = within(list()).getByRole("option", { selected: true });
          expect(within(selected).queryByRole("img", { name: "Unread" })).toBeNull();
        });
      }
      mock.calls.length = 0;
      choose(unread ? "Subject" : "Ascending");
      await row(1);

      const actions = async () => {
        const toolbar = screen.getByRole("toolbar", { name: "Toolbar" });
        for (const name of ["Delete", "Mark as Read", "Flag"]) {
          const button = within(toolbar).getByRole<HTMLButtonElement>("button", { name });
          expect(button.disabled).toBe(true);
          fireEvent.click(button);
        }
        await act(async () => {
          fireEvent.keyDown(list(), { key: "Delete" });
          fireEvent.keyDown(list(), { key: "u", ctrlKey: true, shiftKey: true });
          fireEvent.keyDown(list(), { key: "l", ctrlKey: true, shiftKey: true });
        });
        expect(
          mock.calls.filter((c) => ["message.delete", "message.move", "message.setFlags"].includes(c.method)),
        ).toEqual([]);
      };
      expectClosed();
      await actions();
      for (const conversations of [false, true]) {
        choose("Conversations");
        await row(1);
        expect(useUI.getState().conversations).toBe(conversations);
        expectClosed();
        await actions();
      }
    },
  );

  it("leaves the reply's compose window and the text being written intact", async () => {
    const showCompose = vi.spyOn(window, "open").mockReturnValue(null);
    const { open, connect, mock } = await setup();
    await open();
    fireEvent.keyDown(list(), { key: "r", ctrlKey: true });
    await waitFor(() => expect(showCompose).toHaveBeenCalledTimes(1));
    const [, name] = showCompose.mock.calls[0] ?? [];
    const draftId = Number(name?.replace("compose-", ""));
    const editor = render(
      <Session connect={connect} fallback={<div>connecting</div>}>
        <ComposeWindow draftId={draftId} fresh />
      </Session>,
    );
    const user = userEvent.setup();
    const body = await within(editor.container).findByRole("textbox", { name: "Message body" });
    await user.type(body, "Please read.");
    await sortBySubject();
    expectClosed();
    expect(within(editor.container).getByRole("textbox", { name: "Message body" })).toBe(body);
    expect(body.textContent).toContain("Please read.");
    const client = new Client(mock);
    await waitFor(async () => expect((await client.draft.get({ id: draftId })).content.html).toContain("Please read."));
  });
});
