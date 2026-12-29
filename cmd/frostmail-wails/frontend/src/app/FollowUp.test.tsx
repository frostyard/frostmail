import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useMail, useUI } from "../data/stores";
import { type Address, Client, ErrorCode, type MessageSummary } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { type MockMessage, MockTransport } from "../rpc/mock/mock";
import { RPCError } from "../rpc/transport";
import { toggleFlag, toggleRead } from "./commands";
import { MainWindow } from "./MainWindow";
import { undoMailAction, useMailAction, usePendingDismissals } from "./mailActions";
import { useUndo } from "./undo";

const ME: Address = { name: "Test One", address: "test1@mailtest.test" };
const ANN: Address = { name: "Ann Smith", address: "ann.smith@northwind.test" };
const BOB: Address = { name: "Bob Okafor", address: "bob.okafor@acme.test" };

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  useMail.setState({ outbox: [] });
  useUndo.setState({ entries: [] });
  useMailAction.setState({ notice: null, confirm: null });
  usePendingDismissals.setState({ pending: [], accepted: null });
});

/** sent is a message in Sent, from the account to someone else, in a thread of its own. */
function sent(id: number, threadId: number, subject: string, to: Address, daysAgo = 4): MockMessage {
  const summary: MessageSummary = {
    id,
    accountId: FIXTURE.accountId,
    mailboxIds: [FIXTURE.sent],
    threadId,
    subject,
    from: ME,
    date: new Date(Date.now() - daysAgo * 86_400_000).toISOString(),
    preview: "",
    flags: { seen: true, flagged: false, answered: false, forwarded: false, draft: false, flagColor: 0 },
    hasAttachments: false,
    size: 2000,
    threadCount: 1,
  };
  return { summary, to: [to], cc: [], parts: [], text: "", html: "", remote: 0, trackers: 0 };
}

function setup(messages: MockMessage[]) {
  const data = mockData({ inbox: 3 });
  // The fixture's own mail is all from someone else, or to the account itself.
  data.messages.push(...messages);
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  return { mock, calls: () => mock.calls.filter((c) => c.method === "thread.awaitingOthers").map((c) => c.params) };
}

/**
 * pinned reveals a message 4 days old that is past the first page of Sent:
 * 150 newer sent messages fill it.
 */
async function pinned() {
  const newer = Array.from({ length: 150 }, (_, i) => sent(7000 + i, 7000 + i, `Newer ${i}`, ANN, (i + 1) / 1440));
  const { mock } = setup([...newer, sent(9001, 9001, "Offsite plan", ANN, 4)]);
  const section = await screen.findByRole("region", { name: "Follow Up" });
  const before = mock.calls.length;
  fireEvent.click(await within(section).findByText("Offsite plan"));
  // The Sent view opens and answers its first page, which holds no row for it.
  await waitFor(() =>
    expect(
      mock.calls.slice(before).some((c) => c.method === "view.range" && (c.params as { start?: number }).start === 0),
    ).toBe(true),
  );
  const list = await screen.findByRole("listbox", { name: "Messages" });
  await waitFor(() => expect(within(list).queryAllByRole("option").length).toBeGreaterThan(0));
  return { mock, client: new Client(mock), list };
}

/** flagCalls are the params of every message.setFlags the mock saw. */
function flagCalls(mock: MockTransport): unknown[] {
  return mock.calls.filter((c) => c.method === "message.setFlags").map((c) => c.params);
}

describe("Follow Up in the main window", () => {
  it("lists sent mail nobody answered, in its own section", async () => {
    const { calls } = setup([sent(9001, 9001, "Offsite plan", ANN, 4), sent(9002, 9002, "Signed contract", BOB, 5)]);
    const section = await screen.findByRole("region", { name: "Follow Up" });
    await waitFor(() => expect(within(section).getAllByRole("listitem")).toHaveLength(2));
    const rows = within(section).getAllByRole("listitem");
    expect(within(rows[0] as HTMLElement).getByText("Offsite plan")).toBeTruthy();
    expect(within(rows[0] as HTMLElement).getByText("To: Ann Smith")).toBeTruthy();
    expect(within(rows[0] as HTMLElement).getByText("Waiting 4 days")).toBeTruthy();
    expect(within(rows[1] as HTMLElement).getByText("To: Bob Okafor")).toBeTruthy();
    expect(within(section).queryByText(/^Showing /)).toBeNull();
    expect(calls()[0]).toEqual({ limit: 25, waitingDays: 3 });
  });

  it("shows nothing when every thread has an answer", async () => {
    setup([]);
    await screen.findByRole("listbox", { name: "Messages" });
    expect(screen.queryByRole("region", { name: "Follow Up" })).toBeNull();
  });

  it("opens a message where it lives, in Sent, and selects it", async () => {
    const { mock } = setup([sent(9001, 9001, "Offsite plan", ANN, 4)]);
    const section = await screen.findByRole("region", { name: "Follow Up" });
    fireEvent.click(await within(section).findByText("Offsite plan"));
    await waitFor(() => expect(useUI.getState().selected).toEqual([9001]));
    expect(useUI.getState().source).toEqual({ kind: "mailbox", mailboxId: FIXTURE.sent });
    expect(mock.calls.filter((c) => c.method === "message.summaries").map((c) => c.params)).toContainEqual({
      ids: [9001],
    });
  });

  it("clears a list filter that would hide the message", async () => {
    setup([sent(9001, 9001, "Offsite plan", ANN, 4)]);
    const section = await screen.findByRole("region", { name: "Follow Up" });
    act(() => useUI.getState().setListFilter("unread"));
    fireEvent.click(await within(section).findByText("Offsite plan"));
    await waitFor(() => expect(useUI.getState().selected).toEqual([9001]));
    expect(useUI.getState().listFilter).toBe("all");
    expect(useUI.getState().source).toEqual({ kind: "mailbox", mailboxId: FIXTURE.sent });
    await waitFor(() => expect(useUI.getState().revealing).toBeNull());
    expect(useUI.getState().selected).toEqual([9001]);
  });

  it("keeps a revealed message whose row is loaded, and clears the reveal", async () => {
    setup([sent(9001, 9001, "Offsite plan", ANN, 4)]);
    const section = await screen.findByRole("region", { name: "Follow Up" });
    fireEvent.click(await within(section).findByText("Offsite plan"));
    await waitFor(() => expect(useUI.getState().revealing).toBeNull());
    expect(useUI.getState().selected).toEqual([9001]);
    expect(useUI.getState().source).toEqual({ kind: "mailbox", mailboxId: FIXTURE.sent });
  });
});

describe("dismissing a Follow Up row", () => {
  const dismissals = (mock: MockTransport) =>
    mock.calls.filter((c) => c.method === "message.dismissFollowUp").map((c) => c.params);
  const region = () => screen.queryByRole("region", { name: "Follow Up" });

  it("takes the row away and leaves the mail as it was; Undo brings the row back", async () => {
    const { mock } = setup([sent(9001, 9001, "Thanks", ANN, 4), sent(9002, 9002, "Signed contract", BOB, 5)]);
    const before = structuredClone(mock.message(9001)?.summary);
    fireEvent.click(await screen.findByRole("button", { name: "Dismiss “Thanks”" }));
    expect(within(region() as HTMLElement).queryByText("Thanks")).toBeNull();
    const notice = await screen.findByText("Dismissed from Follow Up.");
    expect(dismissals(mock)).toEqual([{ ids: [9001], dismissed: true }]);
    expect(within(region() as HTMLElement).getAllByRole("listitem")).toHaveLength(1);
    expect(mock.message(9001)?.summary).toEqual(before);
    expect(useUI.getState().selected).not.toEqual([9001]);

    fireEvent.click(within(notice.closest(".fixed") as HTMLElement).getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(within(region() as HTMLElement).getByText("Thanks")).toBeTruthy());
    expect(dismissals(mock).at(-1)).toEqual({ ids: [9001], dismissed: false });
    expect(screen.queryByText("Dismissed from Follow Up.")).toBeNull();
  });

  it("dismisses the only row, and Ctrl+Z takes it back", async () => {
    setup([sent(9001, 9001, "Thanks", ANN, 4)]);
    fireEvent.click(await screen.findByRole("button", { name: "Dismiss “Thanks”" }));
    await waitFor(() => expect(region()).toBeNull());
    fireEvent.keyDown(window, { key: "z", ctrlKey: true });
    await waitFor(() => expect(region()).not.toBeNull());
    expect(useUndo.getState().entries).toEqual([]);
  });

  it("opens no menu, neither its own nor the message list's", async () => {
    setup([sent(9001, 9001, "Thanks", ANN, 4)]);
    const list = await screen.findByRole("listbox", { name: "Messages" });
    fireEvent.click((await within(list).findAllByRole("option"))[0] as HTMLElement);
    await waitFor(() => expect(useUI.getState().selected).toHaveLength(1));
    const row = within(region() as HTMLElement).getByText("Thanks");
    fireEvent.contextMenu(row, { clientX: 50, clientY: 50 });
    expect(screen.queryByRole("menu")).toBeNull();
    fireEvent.keyDown(row, { key: "ContextMenu" });
    expect(screen.queryByRole("menu")).toBeNull();
    fireEvent.keyDown(row, { key: "F10", shiftKey: true });
    expect(screen.queryByRole("menu")).toBeNull();
    // The same key on the list opens the list's.
    fireEvent.keyDown(list, { key: "ContextMenu" });
    expect(await screen.findByRole("menu")).toBeTruthy();
  });

  it("is reached from the mailboxes by the arrow keys, and Enter dismisses", async () => {
    const { mock } = setup([sent(9001, 9001, "Thanks", ANN, 4), sent(9002, 9002, "Signed contract", BOB, 5)]);
    await screen.findByRole("button", { name: "Dismiss “Thanks”" });
    const user = userEvent.setup();
    const tree = screen.getByRole("tree", { name: "Mailboxes" });
    act(() => tree.focus());
    await user.keyboard("{End}{ArrowDown}");
    expect(document.activeElement?.textContent).toContain("Thanks");
    await user.keyboard("{ArrowRight}{Enter}");
    await screen.findByText("Dismissed from Follow Up.");
    expect(dismissals(mock)).toEqual([{ ids: [9001], dismissed: true }]);
    expect(document.activeElement?.textContent).toContain("Signed contract");
    await user.keyboard("{ArrowUp}");
    expect(document.activeElement).toBe(tree);
  });

  it("is walked by the arrow keys when it was collapsed: to the heading, open, down and back", async () => {
    setup([sent(9001, 9001, "Thanks", ANN, 4), sent(9002, 9002, "Signed contract", BOB, 5)]);
    await screen.findByRole("button", { name: "Dismiss “Thanks”" });
    const user = userEvent.setup();
    const tree = screen.getByRole("tree", { name: "Mailboxes" });
    const heading = within(region() as HTMLElement).getByRole("button", { name: "Follow Up" });
    fireEvent.click(heading);
    act(() => tree.focus());
    await user.keyboard("{End}{ArrowDown}");
    expect(document.activeElement).toBe(heading);
    await user.keyboard("{ArrowDown}");
    expect(document.activeElement).toBe(heading);
    await user.keyboard("{ArrowUp}");
    expect(document.activeElement).toBe(tree);
    await user.keyboard("{ArrowDown}{Enter}{ArrowDown}");
    expect(document.activeElement?.textContent).toContain("Thanks");
    await user.keyboard("{ArrowDown}");
    expect(document.activeElement?.textContent).toContain("Signed contract");
    await user.keyboard("{ArrowUp}{ArrowUp}");
    expect(document.activeElement).toBe(tree);
  });

  it("keeps a row away while its dismissal is pending, so that two Ctrl+Z restore two rows", async () => {
    const { mock, calls } = setup([
      sent(9001, 9001, "Thanks", ANN, 4),
      sent(9002, 9002, "Signed contract", BOB, 5),
      sent(9003, 9003, "Elsewhere", BOB, 6),
      sent(9004, 9004, "Offsite plan", BOB, 7),
    ]);
    const button = await screen.findByRole("button", { name: "Dismiss “Thanks”" });
    const texts = (...subjects: string[]) =>
      subjects.filter((subject) => within(region() as HTMLElement).queryByText(subject));
    let release = () => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const call = mock.call.bind(mock);
    const spy = vi.spyOn(mock, "call").mockImplementation(async (method: string, params: unknown) => {
      if (method === "message.dismissFollowUp" && (params as { ids: number[] }).ids[0] === 9001) await held;
      return call(method, params);
    });
    fireEvent.click(button);
    expect(texts("Thanks")).toEqual([]);

    // Another client's dismissal refreshes the list; maild still has this row in it.
    const asked = calls().length;
    await act(() => call("message.dismissFollowUp", { ids: [9003], dismissed: true }));
    await waitFor(() => expect(texts("Elsewhere")).toEqual([]));
    expect(calls().length).toBeGreaterThan(asked);
    expect(texts("Thanks", "Signed contract", "Offsite plan")).toEqual(["Signed contract", "Offsite plan"]);

    fireEvent.click(screen.getByRole("button", { name: "Dismiss “Signed contract”" }));
    release();
    await waitFor(() => expect(useUndo.getState().entries).toHaveLength(2));
    await waitFor(() => expect(usePendingDismissals.getState().pending).toEqual([]));
    expect(texts("Thanks", "Signed contract", "Offsite plan")).toEqual(["Offsite plan"]);
    fireEvent.keyDown(window, { key: "z", ctrlKey: true });
    fireEvent.keyDown(window, { key: "z", ctrlKey: true });
    await waitFor(() => expect(texts("Thanks", "Signed contract")).toEqual(["Thanks", "Signed contract"]));
    expect(useUndo.getState().entries).toEqual([]);
    spy.mockRestore();
  });

  /** withMessageId is a message with a Message-ID, which a new row keeps. */
  const withMessageId = (m: MockMessage, messageId: string): MockMessage => ({ ...m, messageId });

  // A test that fails leaves no call held: the mail actions run in turn.
  let release = () => {};
  afterEach(() => release());

  /** heldDismissal starts dismissing Thanks and holds maild's answer. */
  async function heldDismissal(thanks: MockMessage) {
    const { mock } = setup([
      thanks,
      sent(9002, 9002, "Signed contract", BOB, 5),
      sent(9003, 9003, "Elsewhere", BOB, 6),
    ]);
    const button = await screen.findByRole("button", { name: "Dismiss “Thanks”" });
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const call = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation(async (method: string, params: unknown) => {
      if (method === "message.dismissFollowUp" && (params as { ids: number[] }).ids[0] === 9001) await held;
      return call(method, params);
    });
    fireEvent.click(button);
    /** refreshed has another client dismiss Elsewhere, and waits for the list after that. */
    const refreshed = async () => {
      await act(() => call("message.dismissFollowUp", { ids: [9003], dismissed: true }));
      await waitFor(() => expect(within(region() as HTMLElement).queryByText("Elsewhere")).toBeNull());
    };
    return { mock, refreshed };
  }
  const shown = (subject: string) => within(region() as HTMLElement).queryByText(subject) !== null;

  it("keeps the message away under a new row ID while its dismissal is pending, and after", async () => {
    const thanks = withMessageId(sent(9001, 9001, "Thanks", ANN, 4), "thanks@mailtest.test");
    const { mock, refreshed } = await heldDismissal(thanks);
    // Another client copied it: the thread's newest row is a new one.
    act(() => mock.add([withMessageId(sent(9101, 9001, "Thanks", ANN, 4), "thanks@mailtest.test")]));
    await refreshed();
    expect(shown("Thanks")).toBe(false);
    release();
    await screen.findByText("Dismissed from Follow Up.");
    await waitFor(() => expect(usePendingDismissals.getState().pending).toEqual([]));
    expect(shown("Thanks")).toBe(false);
    fireEvent.keyDown(window, { key: "z", ctrlKey: true });
    await waitFor(() => expect(shown("Thanks")).toBe(true));
  });

  it("shows the message's new row when the dismissed one went before maild answered", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const thanks = withMessageId(sent(9001, 9001, "Thanks", ANN, 4), "thanks@mailtest.test");
    const { mock, refreshed } = await heldDismissal(thanks);
    act(() => {
      mock.remove([9001]);
      mock.add([withMessageId(sent(9101, 9101, "Thanks", ANN, 4), "thanks@mailtest.test")]);
    });
    await refreshed();
    expect(shown("Thanks")).toBe(false);
    release();
    await screen.findByText("Could not dismiss from Follow Up.");
    await waitFor(() => expect(shown("Thanks")).toBe(true));
    fireEvent.click(screen.getByRole("button", { name: "Dismiss “Thanks”" }));
    await screen.findByText("Dismissed from Follow Up.");
    expect(shown("Thanks")).toBe(false);
    expect(dismissals(mock).at(-1)).toEqual({ ids: [9101], dismissed: true });
    warn.mockRestore();
  });

  it("leaves another client's dismissal alone: one that changed nothing has no Undo", async () => {
    const { mock } = setup([sent(9001, 9001, "Thanks", ANN, 4), sent(9002, 9002, "Signed contract", BOB, 5)]);
    const button = await screen.findByRole("button", { name: "Dismiss “Thanks”" });
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const call = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation(async (method: string, params: unknown) => {
      if (method === "thread.awaitingOthers") await held;
      return call(method, params);
    });
    // The refresh after this is on its way: the list still has the row.
    await act(() => call("message.dismissFollowUp", { ids: [9001], dismissed: true }));
    expect(shown("Thanks")).toBe(true);
    fireEvent.click(button);
    const notice = await screen.findByText("Already dismissed from Follow Up.");
    expect(within(notice.closest(".fixed") as HTMLElement).queryByRole("button", { name: "Undo" })).toBeNull();
    expect(useUndo.getState().entries).toEqual([]);
    await act(() => undoMailAction(new Client(mock)));
    release();
    await waitFor(() => expect(usePendingDismissals.getState().pending).toEqual([]));
    expect(await new Client(mock).thread.awaitingOthers({ waitingDays: 3 })).toMatchObject({ total: 1 });
    expect(shown("Thanks")).toBe(false);
  });

  it("tells messages with one subject apart while a dismissal is pending", async () => {
    const thanks = withMessageId(sent(9001, 9001, "Thanks", ANN, 4), "thanks@mailtest.test");
    const { mock, refreshed } = await heldDismissal(thanks);
    act(() => mock.add([withMessageId(sent(9101, 9101, "Thanks", BOB, 4), "other@mailtest.test")]));
    await refreshed();
    expect(shown("Thanks")).toBe(true);
    expect(within(region() as HTMLElement).getAllByRole("listitem")).toHaveLength(2);
    release();
    await screen.findByText("Dismissed from Follow Up.");
  });

  it.each([
    ["shows the row again when maild refuses", true],
    ["keeps the row away when maild accepts", false],
  ])("%s, also while no refresh succeeds", async (_, refused) => {
    const { mock } = setup([sent(9001, 9001, "Thanks", ANN, 4), sent(9002, 9002, "Signed contract", BOB, 5)]);
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const button = await screen.findByRole("button", { name: "Dismiss “Thanks”" });
    const call = mock.call.bind(mock);
    let failed = 0;
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) => {
      const refresh = method === "thread.awaitingOthers";
      if (refresh) failed++;
      return refresh || (refused && method === "message.dismissFollowUp")
        ? Promise.reject(new RPCError(ErrorCode.unavailable, "maild is restarting"))
        : call(method, params);
    });
    fireEvent.click(button);
    expect(shown("Thanks")).toBe(false);
    await screen.findByText(refused ? "Could not dismiss from Follow Up." : "Dismissed from Follow Up.");
    await waitFor(() => expect(usePendingDismissals.getState().pending).toEqual([]));
    await waitFor(() => expect(failed).toBeGreaterThan(0));
    expect(shown("Thanks")).toBe(refused);
    expect(shown("Signed contract")).toBe(true);
    warn.mockRestore();
  });

  it("says so and shows the row again when maild refuses", async () => {
    const { mock } = setup([sent(9001, 9001, "Thanks", ANN, 4)]);
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const button = await screen.findByRole("button", { name: "Dismiss “Thanks”" });
    const call = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) =>
      method === "message.dismissFollowUp"
        ? Promise.reject(new RPCError(ErrorCode.unavailable, "maild is restarting"))
        : call(method, params),
    );
    fireEvent.click(button);
    expect(await screen.findByText("Could not dismiss from Follow Up.")).toBeTruthy();
    await waitFor(() => expect(within(region() as HTMLElement).getByText("Thanks")).toBeTruthy());
    expect(useUndo.getState().entries).toEqual([]);
    warn.mockRestore();
  });
});

describe("a pinned message the list has not loaded", () => {
  it("keeps it selected with its own summary", async () => {
    await pinned();
    expect(useUI.getState().source).toEqual({ kind: "mailbox", mailboxId: FIXTURE.sent });
    expect(useUI.getState().selected).toEqual([9001]);
    expect(useUI.getState().revealing?.id).toBe(9001);
    expect(useUI.getState().revealing?.subject).toBe("Offsite plan");
  });

  it("releases the pin when a Delete moves the message out of the source", async () => {
    const { client } = await pinned();
    await client.message.move({ ids: [9001], mailboxId: FIXTURE.trash });
    await waitFor(() => expect(useUI.getState().revealing).toBeNull());
    expect(useUI.getState().selected).not.toEqual([9001]);
  });

  it("releases the pin when the message is removed", async () => {
    const { mock } = await pinned();
    mock.remove([9001]);
    await waitFor(() => expect(useUI.getState().revealing).toBeNull());
  });

  it("marks it read, and flags it, as on a loaded row", async () => {
    const { client, mock } = await pinned();
    await toggleRead(client, null, [9001]);
    expect(flagCalls(mock).at(-1)).toEqual({ ids: [9001], changes: { seen: false } });
    await toggleFlag(client, null, [9001]);
    expect(flagCalls(mock).at(-1)).toEqual({ ids: [9001], changes: { flagColor: 1 } });
  });

  it("opens Redirect for it from the keyboard", async () => {
    await pinned();
    act(() => useUI.getState().setFocus("list"));
    fireEvent.keyDown(window, { key: "e", ctrlKey: true, shiftKey: true });
    const dialog = await screen.findByRole("dialog", { name: "Redirect" });
    expect(within(dialog).getByText(/Offsite plan/)).toBeTruthy();
    expect(useUI.getState().revealing?.id).toBe(9001);
  });

  it("goes to the first row on the arrow keys", async () => {
    const { list } = await pinned();
    act(() => useUI.getState().setFocus("list"));
    fireEvent.keyDown(window, { key: "ArrowDown" });
    await waitFor(() => expect(useUI.getState().revealing).toBeNull());
    expect(useUI.getState().selected).toEqual([7000]);
    expect(within(list).getAllByRole("option")[0]?.getAttribute("aria-selected")).toBe("true");
  });
});
