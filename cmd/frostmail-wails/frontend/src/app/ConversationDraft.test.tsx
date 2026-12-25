import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client, type Draft } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MAX_CONVERSATION, ReaderContainer } from "./ReaderContainer";

beforeEach(() => useUI.setState(useUI.getInitialState()));
afterEach(() => vi.restoreAllMocks());

it("keeps saved drafts outside the message window and resumes the copy that was chosen", async () => {
  const data = mockData({ inbox: 2 });
  const original = data.messages[0];
  if (!original) throw new Error("no fixture message");
  const copy = (id: number, subject: string, mailbox: number, draft: boolean) => ({
    ...original,
    summary: {
      ...original.summary,
      id,
      subject,
      mailboxIds: [mailbox],
      ...(draft || mailbox === FIXTURE.drafts ? { editableDraft: true } : {}),
      threadId: 501,
      date: new Date(Date.UTC(2026, 10, 1, id)).toISOString(),
      flags: { ...original.summary.flags, seen: id <= MAX_CONVERSATION, draft },
    },
  });
  data.messages = Array.from({ length: MAX_CONVERSATION + 1 }, (_, i) =>
    copy(i + 1, `Delivered ${i + 1}`, FIXTURE.inbox, false),
  );
  // The news of the genuine reply (unseen) must not be crowded out by
  // drafts. Exercise both the wire Draft flag and the older-maild fallback.
  const newest = MAX_CONVERSATION + 1;
  const roleCopy = newest + 1;
  data.messages.push(
    copy(roleCopy, "Reply in Drafts", FIXTURE.drafts, false),
    copy(newest + 2, "Flagged as draft", FIXTURE.inbox, true),
  );
  const mock = new MockTransport(data);
  const opened = vi.spyOn(window, "open").mockReturnValue(null);
  const call = mock.call.bind(mock);
  let resumed: Draft | undefined;
  vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown): Promise<T> => {
    const result = await call<T>(method, params);
    if (method === "draft.open") resumed = result as Draft;
    return result;
  });
  useUI.getState().select([newest], newest);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ReaderContainer />
    </Session>,
  );

  const draft = await screen.findByRole("article", { name: "Draft: Reply in Drafts" });
  expect(within(draft).getByText("Draft")).toBeTruthy();
  expect(screen.getByRole("article", { name: "Draft: Flagged as draft" })).toBeTruthy();
  expect(await screen.findByRole("article", { name: `Delivered ${newest}` })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Show 1 Earlier Messages" })).toBeTruthy();
  await waitFor(() => expect(mock.message(newest)?.summary.flags.seen).toBe(true));
  expect(mock.message(roleCopy)?.summary.flags.seen).toBe(false);
  expect(mock.message(newest + 2)?.summary.flags.seen).toBe(false);
  expect(opened).not.toHaveBeenCalled();
  fireEvent.click(within(draft).getByRole("button", { name: "Continue Writing" }));
  await waitFor(() => expect(opened).toHaveBeenCalledOnce());
  expect(mock.calls.filter((c) => c.method === "draft.open")).toEqual([
    { method: "draft.open", params: { messageId: roleCopy } },
  ]);
  expect(resumed).toBeDefined();
  expect(opened.mock.calls[0]?.[0]).toMatch(new RegExp(`#/compose/${resumed?.id}$`));
});

function savedConversation() {
  const data = mockData({ inbox: 2 });
  const seed = data.messages[0];
  if (!seed) throw new Error("no fixture message");
  const copy = (id: number, subject: string, text: string, draft = true) => ({
    ...seed,
    text,
    html: "",
    summary: {
      ...seed.summary,
      id,
      threadId: 999,
      subject,
      preview: text,
      date: new Date(Date.UTC(2026, 10, 1, id)).toISOString(),
      mailboxIds: [draft ? FIXTURE.drafts : FIXTURE.sent],
      editableDraft: draft || undefined,
      flags: { ...seed.summary.flags, draft, seen: true },
    },
  });
  const original = copy(10, "Saturday plans", "How about Saturday?", false);
  const saved = copy(11, "Planned reply", "First draft text");
  data.messages = [original, saved];
  const mock = new MockTransport(data, { undoMs: 0 });
  const opened = vi.spyOn(window, "open").mockReturnValue(null);
  useUI.getState().select([original.summary.id], original.summary.id);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ReaderContainer />
    </Session>,
  );
  return { copy, saved, mock, opened };
}

it("reopens the replacement copy and refreshes the open conversation after sending or removing a draft", async () => {
  const { copy, saved, mock, opened } = savedConversation();
  const start = await screen.findByRole("button", { name: "Continue Writing" });
  expect(screen.getByText("First draft text")).toBeTruthy();
  fireEvent.click(start);
  await waitFor(() => expect(opened).toHaveBeenCalledTimes(1));
  const savedAgain = copy(12, "Planned reply", "Edited draft text");
  act(() => {
    mock.add([savedAgain]);
    mock.remove([saved.summary.id]);
  });
  await screen.findByText("Edited draft text");
  expect(screen.queryByText("First draft text")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Continue Writing" }));
  await waitFor(() => expect(opened).toHaveBeenCalledTimes(2));
  expect(mock.calls.filter((c) => c.method === "draft.open").map((c) => c.params)).toEqual([
    { messageId: saved.summary.id },
    { messageId: savedAgain.summary.id },
  ]);

  // Send from the draft just opened. The mock outbox does not simulate
  // sync; deliver the two stored-message changes separately as maild can.
  const target = String(opened.mock.calls[1]?.[0]).match(/#\/compose\/(\d+)$/)?.[1];
  if (!target) throw new Error("the resumed draft did not open in Compose");
  const c = new Client(mock);
  await act(async () => c.draft.send({ id: Number(target) }));
  await waitFor(async () => expect(await c.outbox.list({})).toEqual([]));
  act(() => mock.remove([savedAgain.summary.id]));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Continue Writing" })).toBeNull());
  act(() => mock.add([copy(13, "Sent reply", "Delivered reply text", false)]));
  await screen.findByText("Delivered reply text");
  expect(screen.queryByRole("article", { name: /^Draft:/ })).toBeNull();
  expect(screen.getByRole("article", { name: "Saturday plans" })).toBeTruthy();
});

it("labels a queued copy as unsent and offers editing again when the send fails or is cancelled", async () => {
  const { mock, saved, opened } = savedConversation();
  const draftButton = () => screen.queryByRole("button", { name: "Continue Writing" });
  await screen.findByRole("button", { name: "Continue Writing" });
  // The server reclassifies the copy when the outbox changes, without a
  // message.changed event for that unchanged copy.
  const outbox = (state: "queued" | "failed", deleted = false) => {
    const stored = mock.message(saved.summary.id);
    if (!stored) throw new Error("saved copy is missing");
    stored.summary.editableDraft = state === "failed" || deleted;
    mock.emit({
      event: "outbox.changed",
      data: { accountId: stored.summary.accountId, id: 100, state, deleted },
    });
  };
  act(() => outbox("queued"));
  const unsent = screen.getByRole("article", { name: "Draft: Planned reply" });
  expect(within(unsent).getByText("Draft")).toBeTruthy();
  await within(unsent).findByText(/choose Edit in Send Later or Outbox/);
  expect(screen.queryByRole("article", { name: "Planned reply" })).toBeNull();
  expect(draftButton()).toBeNull();
  expect(opened).not.toHaveBeenCalled();
  expect(mock.calls.some((c) => c.method === "draft.open")).toBe(false);
  act(() => outbox("failed"));
  fireEvent.click(await screen.findByRole("button", { name: "Continue Writing" }));
  await waitFor(() => expect(opened).toHaveBeenCalledOnce());
  act(() => outbox("queued"));
  await within(screen.getByRole("article", { name: "Draft: Planned reply" })).findByText(
    /choose Edit in Send Later or Outbox/,
  );
  act(() => outbox("queued", true));
  expect(await screen.findByRole("button", { name: "Continue Writing" })).toBeTruthy();
});

it("checks a stale Continue Writing action when the copy is queued before the reader refreshes", async () => {
  const { mock, saved, opened } = savedConversation();
  const button = await screen.findByRole("button", { name: "Continue Writing" });
  const stored = mock.message(saved.summary.id);
  if (!stored) throw new Error("saved copy is missing");
  // No event yet: the summary requested on activation sees the new state first.
  stored.summary.editableDraft = false;
  fireEvent.click(button);
  expect((await screen.findByRole("alert")).textContent).toMatch(/choose Edit in Send Later or Outbox/);
  expect(opened).not.toHaveBeenCalled();
  expect(mock.calls.some((c) => c.method === "draft.open")).toBe(false);
});
