import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { type MockMessage, MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { ReaderContainer } from "./ReaderContainer";

beforeEach(() => useUI.setState(useUI.getInitialState()));
afterEach(() => vi.restoreAllMocks());

function setup(main = false) {
  const data = mockData({ inbox: 2 });
  const seed = data.messages[0];
  if (!seed) throw new Error("no fixture message");
  const message = (id: number, subject: string, preview: string, text: string, mailboxId: number): MockMessage => ({
    ...seed,
    html: "",
    text,
    summary: {
      ...seed.summary,
      id,
      subject,
      preview,
      threadId: 99,
      date: new Date(Date.UTC(2026, 11, 25, 0, id)).toISOString(),
      mailboxIds: [mailboxId],
      flags: { ...seed.summary.flags, seen: false, draft: false },
    },
  });
  const original = message(10, "Saturday plans", "Original preview", "Original message body", FIXTURE.sent);
  const reply = message(
    11,
    "Re: Saturday plans",
    "New unread reply preview",
    "Full text of the new reply",
    FIXTURE.inbox,
  );
  const mock = new MockTransport({ ...data, messages: [original] });
  if (main) useUI.getState().setSource({ kind: "mailbox", mailboxId: FIXTURE.sent });
  else useUI.getState().select([original.summary.id], original.summary.id);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      {main ? <MainWindow /> : <ReaderContainer />}
    </Session>,
  );
  const seen = (item: MockMessage) => mock.message(item.summary.id)?.summary.flags.seen;
  const seenWrites = () => mock.calls.filter((call) => call.method === "message.setFlags");
  return { mock, original, reply, seen, seenWrites };
}

it.each([true, false])("shows a reply on refresh without marking it read (hidden: %s)", async (isHidden) => {
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false);
  const { mock, original, reply, seen, seenWrites } = setup();
  await screen.findByText(original.text);
  await waitFor(() => expect(seen(original)).toBe(true)); // mark on open still works
  const before = seenWrites().length;
  hidden.mockReturnValue(isHidden);
  act(() => mock.add([reply]));
  const arrival = await screen.findByText(/New unread reply preview|Full text of the new reply/);
  expect(seen(reply)).toBe(false);
  expect(seenWrites()).toHaveLength(before);
  expect(screen.getByText(original.text)).toBeTruthy();

  hidden.mockReturnValue(false);
  const row = arrival.closest("button");
  if (!row) throw new Error("the new reply should start collapsed");
  fireEvent.click(row);
  await screen.findByText(reply.text);
  await waitFor(() => expect(seen(reply)).toBe(true));
});

it("does not mark the new selection read when the window is hidden", async () => {
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false);
  const { mock, original, reply, seen, seenWrites } = setup();
  await screen.findByText(original.text);
  await waitFor(() => expect(seen(original)).toBe(true));
  const before = seenWrites().length;
  hidden.mockReturnValue(true);
  act(() => {
    mock.add([reply]);
    // A grouped list may select a newly arrived representative while hidden.
    useUI.getState().select([reply.summary.id], reply.summary.id);
  });
  await screen.findByText(reply.text);
  expect(seen(reply)).toBe(false);
  expect(seenWrites()).toHaveLength(before);
});

it("keeps a conversation open after one failed reload and updates it on the next event", async () => {
  const { mock, original, reply } = setup();
  await screen.findByText(original.text);
  const call = mock.call.bind(mock);
  let rejectReload: ((err: Error) => void) | undefined;
  vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown): Promise<T> => {
    if (method === "thread.messages" && !rejectReload) {
      return new Promise((_, reject) => {
        rejectReload = reject;
      });
    }
    return call<T>(method, params);
  });
  act(() => mock.add([reply]));
  await waitFor(() => expect(rejectReload).toBeDefined());
  await act(async () => rejectReload?.(new Error("one failed conversation reload")));
  expect(screen.getByText(original.text)).toBeTruthy();
  expect(screen.queryByText("one failed conversation reload")).toBeNull();
  expect(screen.queryByText(reply.summary.preview)).toBeNull();
  act(() => mock.update([reply.summary.id], () => {}));
  await screen.findByText(reply.summary.preview);
  expect(screen.getByText(original.text)).toBeTruthy();
});

it("preserves the toolbar's Mark as Unread across a reply-driven refresh", async () => {
  const { mock, original, reply, seen, seenWrites } = setup(true);
  fireEvent.click(await screen.findByRole("option", { name: /Saturday plans/ }));
  await screen.findByText(original.text);
  await waitFor(() => expect(seen(original)).toBe(true));
  fireEvent.click(await screen.findByRole("button", { name: "Mark as Unread" }));
  await waitFor(() => expect(seen(original)).toBe(false));
  const before = seenWrites().length;
  act(() => mock.add([reply]));
  await screen.findByText(/New unread reply preview|Full text of the new reply/);
  expect(screen.getByText(original.text)).toBeTruthy();
  expect(seen(original)).toBe(false);
  expect(seen(reply)).toBe(false);
  expect(seenWrites()).toHaveLength(before);
  expect(screen.getByRole("button", { name: "Mark as Read" })).toBeTruthy();
});
