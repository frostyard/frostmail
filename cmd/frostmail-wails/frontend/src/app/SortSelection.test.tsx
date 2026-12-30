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
  for (const [index, { summary }] of inbox.entries()) {
    const n = index + 1;
    summary.subject = `Message ${String(n).padStart(3, "0")}`;
    summary.date = new Date(Date.UTC(2026, 9, 7, 0, n === 50 ? 149 : n === 149 ? 50 : n)).toISOString();
    summary.threadId = summary.id;
    summary.threadCount = 1;
    summary.flags.seen = !unread;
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
  const trash = () => inbox.filter((m) => mock.message(m.summary.id)?.summary.mailboxIds.includes(FIXTURE.trash));
  return { mock, connect, open, trash };
}

async function sortBySubject() {
  choose("Subject");
  return row(1);
}

function expectClosed() {
  expect(reader().getByText("No Message Selected")).toBeDefined();
  expect(within(list()).queryAllByRole("option", { selected: true })).toHaveLength(0);
}

describe("selection after sorting", () => {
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
