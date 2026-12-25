import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import type { Draft } from "../rpc/gen/api";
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
