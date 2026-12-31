import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { type MockMessage, MockTransport } from "../rpc/mock/mock";
import { ReaderContainer } from "./ReaderContainer";

beforeEach(() => useUI.setState(useUI.getInitialState()));
afterEach(() => vi.restoreAllMocks());

function message(base: MockMessage, id: number, threadId: number, body: string, html = false): MockMessage {
  return {
    ...base,
    text: html ? "" : body,
    html: html ? `<p>${body}</p>` : "",
    summary: {
      ...base.summary,
      id,
      threadId,
      subject: `Message ${id}`,
      preview: `Preview ${id}`,
      mailboxIds: [FIXTURE.inbox],
      date: new Date(Date.UTC(2026, 11, 1, 0, id)).toISOString(),
      flags: { ...base.summary.flags, seen: false, draft: false },
    },
  };
}

function show(mock: MockTransport, id: number) {
  useUI.getState().select([id], id);
  return render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ReaderContainer />
    </Session>,
  );
}

it.each(["plain text", "HTML"])("marks a successfully rendered %s message read", async (kind) => {
  const data = mockData({ inbox: 1 });
  const base = data.messages[0];
  if (!base) throw new Error("no fixture message");
  const item = message(base, 10, 0, "The body opened.", kind === "HTML");
  data.messages = [item];
  const mock = new MockTransport(data);
  show(mock, item.summary.id);

  await waitFor(() => expect(mock.calls.some((call) => call.method === "message.render")).toBe(true));
  await waitFor(() => expect(mock.message(item.summary.id)?.summary.flags.seen).toBe(true));
  if (kind === "HTML") expect(document.querySelector("iframe")).not.toBeNull();
  else expect(await screen.findByText(item.text)).toBeTruthy();
});

it("leaves a message unread when rendering refuses", async () => {
  const data = mockData({ inbox: 1 });
  const base = data.messages[0];
  if (!base) throw new Error("no fixture message");
  const item = message(base, 10, 0, "The body that did not open");
  data.messages = [item];
  const mock = new MockTransport(data);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown): Promise<T> => {
    if (method === "message.render") return Promise.reject(new Error("the body is unavailable")) as Promise<T>;
    return call<T>(method, params);
  });
  show(mock, item.summary.id);

  await screen.findByText("the body is unavailable");
  expect(mock.message(item.summary.id)?.summary.flags.seen).toBe(false);
  expect(mock.calls.filter((c) => c.method === "message.setFlags")).toEqual([]);
});

it("marks successful conversation messages read when one render fails", async () => {
  const data = mockData({ inbox: 1 });
  const base = data.messages[0];
  if (!base) throw new Error("no fixture message");
  const items = [
    message(base, 10, 77, "Oldest body"),
    message(base, 11, 77, "Middle body"),
    message(base, 12, 77, "Newest body"),
  ];
  data.messages = items;
  const mock = new MockTransport(data);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown): Promise<T> => {
    if (method === "message.render" && (params as { id: number }).id === 11)
      return Promise.reject(new Error("middle body unavailable")) as Promise<T>;
    return call<T>(method, params);
  });
  show(mock, items[0]?.summary.id ?? 0);

  expect(await screen.findByText("Oldest body")).toBeTruthy();
  expect(await screen.findByText("Newest body")).toBeTruthy();
  await screen.findByText("middle body unavailable");
  await waitFor(() => {
    expect(items.map((item) => mock.message(item.summary.id)?.summary.flags.seen)).toEqual([true, false, true]);
  });
});

it("marks a failed message after it is reopened and rendered", async () => {
  const data = mockData({ inbox: 1 });
  const base = data.messages[0];
  if (!base) throw new Error("no fixture message");
  const first = message(base, 10, 77, "First body");
  const second = message(base, 11, 77, "Second body");
  second.summary.flags.seen = true;
  data.messages = [first, second];
  const mock = new MockTransport(data);
  const call = mock.call.bind(mock);
  let refuse = true;
  vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown): Promise<T> => {
    if (method === "message.render" && (params as { id: number }).id === first.summary.id && refuse)
      return Promise.reject(new Error("first body unavailable")) as Promise<T>;
    return call<T>(method, params);
  });
  show(mock, first.summary.id);
  await screen.findByText("first body unavailable");
  expect(mock.message(first.summary.id)?.summary.flags.seen).toBe(false);

  const article = screen.getByRole("article", { name: first.summary.subject });
  fireEvent.click(within(article).getByText(first.summary.subject, { selector: "header *" }));
  await waitFor(() => expect(screen.queryByRole("article", { name: first.summary.subject })).toBeNull());
  refuse = false;
  const collapsed = screen
    .getAllByRole("button", { name: /^Ann Smith,/ })
    .find((row) => row.textContent?.includes(first.summary.preview));
  if (!collapsed) throw new Error("failed message did not collapse to a row");
  fireEvent.click(collapsed);
  await screen.findByText(first.text);
  await waitFor(() => expect(mock.message(first.summary.id)?.summary.flags.seen).toBe(true));
});

it("does not mark a body that arrives after another message is selected", async () => {
  const data = mockData({ inbox: 1 });
  const base = data.messages[0];
  if (!base) throw new Error("no fixture message");
  const first = message(base, 10, 0, "Slow first body");
  const second = message(base, 11, 0, "Fast second body");
  data.messages = [first, second];
  const mock = new MockTransport(data);
  const call = mock.call.bind(mock);
  let release: (() => void) | undefined;
  vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown): Promise<T> => {
    if (method === "message.render" && (params as { id: number }).id === first.summary.id)
      return new Promise<T>((resolve) => {
        release = () =>
          resolve({
            html: "",
            text: first.text,
            remote: false,
            trackers: 0,
            remoteImagePolicy: "default",
            attachmentSizes: {},
          } as T);
      });
    return call<T>(method, params);
  });
  show(mock, first.summary.id);
  try {
    await waitFor(() => expect(release).toBeDefined());

    act(() => useUI.getState().select([second.summary.id], second.summary.id));
    await screen.findByText(second.text);
    await waitFor(() => expect(mock.message(second.summary.id)?.summary.flags.seen).toBe(true));
    await act(async () => release?.());
    expect(mock.message(first.summary.id)?.summary.flags.seen).toBe(false);
  } finally {
    release?.();
  }
});

function longConversation() {
  const data = mockData({ inbox: 1 });
  const base = data.messages[0];
  if (!base) throw new Error("no fixture message");
  const older = message(base, 1, 77, "Older body");
  const selected = message(base, 2, 77, "Selected body");
  const newest = message(base, 21, 77, "Newest body");
  const shown = [selected, ...Array.from({ length: 18 }, (_, n) => message(base, n + 3, 77, `Body ${n + 3}`)), newest];
  data.messages = [older, ...shown];
  const mock = new MockTransport(data);
  show(mock, selected.summary.id);
  return { mock, older, shown, newest };
}

const readWrites = (mock: MockTransport) => mock.calls.filter((call) => call.method === "message.setFlags");

it.each(["expunge", "Show Earlier Messages"])("keeps older mail unread when revealed by %s", async (reveal) => {
  const { mock, older, shown, newest } = longConversation();
  const earlier = await screen.findByRole("button", { name: "Show 1 Earlier Messages" });
  await waitFor(() => expect(shown.every((item) => mock.message(item.summary.id)?.summary.flags.seen)).toBe(true));
  expect(screen.queryByText(older.text)).toBeNull();
  expect(mock.message(older.summary.id)?.summary.flags.seen).toBe(false);
  const before = readWrites(mock);

  if (reveal === "expunge") act(() => mock.remove([newest.summary.id]));
  else fireEvent.click(earlier);

  await screen.findByText(older.text);
  expect(mock.message(older.summary.id)?.summary.flags.seen).toBe(false);
  expect(readWrites(mock)).toEqual(before);
});

it("keeps a manually unread message unread when expunge reopens its collapsed body", async () => {
  const data = mockData({ inbox: 1 });
  const base = data.messages[0];
  if (!base) throw new Error("no fixture message");
  const selected = message(base, 10, 77, "Selected body");
  const other = message(base, 11, 77, "Other body");
  data.messages = [selected, other];
  const mock = new MockTransport(data);
  show(mock, selected.summary.id);
  await screen.findByText(selected.text);
  await waitFor(() => expect(mock.message(selected.summary.id)?.summary.flags.seen).toBe(true));

  const article = screen.getByRole("article", { name: selected.summary.subject });
  fireEvent.click(within(article).getByText(selected.summary.subject, { selector: "header *" }));
  expect(screen.queryByText(selected.text)).toBeNull();
  await act(async () => mock.call("message.setFlags", { ids: [selected.summary.id], changes: { seen: false } }));
  expect(mock.message(selected.summary.id)?.summary.flags.seen).toBe(false);
  const before = readWrites(mock);

  act(() => mock.remove([other.summary.id]));
  await screen.findByText(selected.text);
  expect(mock.message(selected.summary.id)?.summary.flags.seen).toBe(false);
  expect(readWrites(mock)).toEqual(before);
});

it.each([false, true])(
  "marks a slow body on visibility only if opened visibly (starts hidden: %s)",
  async (startsHidden) => {
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(startsHidden);
    const data = mockData({ inbox: 1 });
    const base = data.messages[0];
    if (!base) throw new Error("no fixture message");
    const item = message(base, 10, 0, "Slow body");
    data.messages = [item];
    const mock = new MockTransport(data);
    const call = mock.call.bind(mock);
    let release: () => void = () => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown): Promise<T> => {
      if (method === "message.render") await held;
      return call<T>(method, params);
    });
    show(mock, item.summary.id);
    try {
      await screen.findByRole("article", { name: item.summary.subject });
      hidden.mockReturnValue(true);
      await act(async () => release());
      await screen.findByText(item.text);
      expect(mock.message(item.summary.id)?.summary.flags.seen).toBe(false);
      expect(readWrites(mock)).toEqual([]);

      hidden.mockReturnValue(false);
      await act(async () => document.dispatchEvent(new Event("visibilitychange")));
      expect(mock.message(item.summary.id)?.summary.flags.seen).toBe(!startsHidden);
      expect(readWrites(mock)).toHaveLength(startsHidden ? 0 : 1);
    } finally {
      release();
    }
  },
);
