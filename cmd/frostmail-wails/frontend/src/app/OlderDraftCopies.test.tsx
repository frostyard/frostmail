// A draft edited offline is marked in Drafts (docs/specs/ui.md, Message
// list): the server's copy stays old, and must not pass for the newest text.
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import type { Draft } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { type MockMessage, MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});
afterEach(() => vi.restoreAllMocks());

const BADGE = "Newer on This Computer";
const OLDER = "This is an older copy. A newer version of this draft is on this computer.";

/** setup shows Drafts with three stored drafts; edited ones have an edit from before the app started. */
async function setup({ edited = [] as number[], noMessageId = false } = {}) {
  const data = mockData({ inbox: 2 });
  const seed = data.messages[0];
  if (!seed) throw new Error("no fixture message");
  const copy = (id: number, subject: string, text: string, key: string): MockMessage => ({
    ...seed,
    html: "",
    text,
    summary: {
      ...seed.summary,
      id,
      threadId: 0,
      mailboxIds: [FIXTURE.drafts],
      flags: { ...seed.summary.flags, draft: true, seen: true },
      hasAttachments: false,
      editableDraft: true,
      draftMessageId: noMessageId ? undefined : `${key}@drafts.test`,
      subject,
      preview: text,
    },
  });
  const mock = new MockTransport({
    ...data,
    messages: [copy(10, "Trip", "Meet at noon", "trip"), copy(11, "Budget", "Numbers to follow", "budget")],
  });
  // What a compose window does: open the stored draft, then store the edit.
  const edit = async (messageId: number) => {
    const { id, content } = await mock.call<Draft>("draft.open", { messageId });
    await mock.call("draft.update", { id, content: { ...content, html: "<p>Meet at three</p>" } });
  };
  for (const id of edited) await edit(id);
  useUI.getState().setSource({ kind: "mailbox", mailboxId: FIXTURE.drafts });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await row(10);
  /** answered waits until the app has read the older copies again and shown them. */
  const answered = async (change: () => void) => {
    const reads = () => mock.calls.filter((call) => call.method === "draft.olderCopies").length;
    const before = reads();
    act(change);
    await waitFor(() => expect(reads()).toBeGreaterThan(before));
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
  };
  return { mock, copy, edit: (id: number) => act(() => edit(id)), answered };
}

const row = async (id: number) => {
  const list = await screen.findByRole("listbox", { name: "Messages" });
  return waitFor(() => {
    const found = list.querySelector<HTMLElement>(`[data-message-id="${id}"]`);
    if (!found) throw new Error(`no row ${id}`);
    return found;
  });
};
const badge = async (id: number) => within(await row(id)).queryByText(BADGE);

it.each([false, true])(
  "marks an edited draft's row and reader, and no other (without a Message-ID: %s)",
  async (noMessageId) => {
    const { edit } = await setup({ noMessageId });
    fireEvent.click(await row(10));
    const article = await screen.findByRole("article", { name: "Draft: Trip" });
    await within(article).findByText("Meet at noon");
    expect(await badge(10)).toBeNull();
    expect(within(article).queryByText(OLDER)).toBeNull();

    await edit(10);
    await waitFor(async () => expect(await badge(10)).toBeTruthy());
    expect(within(article).getByRole("status").textContent).toBe(OLDER);
    expect(await badge(11)).toBeNull();

    fireEvent.click(await row(11));
    await screen.findByRole("article", { name: "Draft: Budget" });
    expect(screen.queryByText(OLDER)).toBeNull();
  },
);

it("marks an edit from before the app started as soon as the list shows", async () => {
  const { mock } = await setup({ edited: [10] });
  // No event has asked for it: the row never shows without its mark.
  expect(await badge(10)).toBeTruthy();
  expect(await badge(11)).toBeNull();
  expect(mock.calls.filter((call) => call.method === "draft.olderCopies")).toHaveLength(1);
});

it("keeps the mark through unrelated changes until the new copy replaces the old one", async () => {
  const { mock, copy, answered } = await setup({ edited: [10] });
  fireEvent.click(await row(10));
  await screen.findByText(OLDER);

  // maild lists the old copy until it is gone, also once the server has the new one.
  await answered(() => mock.update([11], (m) => m.summary.preview));
  expect(await badge(10)).toBeTruthy();
  expect(screen.getByText(OLDER)).toBeTruthy();

  // The old copy goes first: the reader still shows it, so it stays marked.
  await answered(() => mock.remove([10]));
  expect(screen.getByText("Meet at noon")).toBeTruthy();
  expect(screen.getByText(OLDER)).toBeTruthy();

  await answered(() => mock.add([copy(20, "Trip", "Meet at three", "trip")]));
  expect((await row(20)).textContent).toContain("Meet at three");
  expect(await badge(20)).toBeNull();
  await waitFor(() => expect(screen.queryByText(OLDER)).toBeNull());
});

it("keeps the marks when they cannot be read again", async () => {
  const { mock, answered } = await setup({ edited: [10] });
  const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
  const call = mock.call.bind(mock);
  let failed = 0;
  vi.spyOn(mock, "call").mockImplementation((method, params) => {
    if (method !== "draft.olderCopies") return call(method, params);
    failed++;
    return call(method, params).then(() => Promise.reject(new Error("maild is busy")));
  });
  await answered(() => mock.update([11], (m) => m.summary.preview));
  expect(failed).toBeGreaterThan(0);
  expect(warn).toHaveBeenCalled();
  expect(await badge(10)).toBeTruthy();
});
