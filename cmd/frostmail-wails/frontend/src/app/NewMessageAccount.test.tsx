// A new message's account, through the sidebar and the toolbar's New
// Message (frostyard/frostmail#495): the row a person selects reaches the
// command, an account's own row and the row of every account apart.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import type { Draft, DraftCreateParams } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

/** TWO is a second account, with an Inbox and a Sent mailbox. */
const TWO = { accountId: 2, inbox: 20, sent: 21 };

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  // The draft's window is a browser window here.
  vi.spyOn(window, "open").mockReturnValue(null);
});

afterEach(() => {
  vi.restoreAllMocks();
});

async function setup({ secondReadOnly = false } = {}) {
  const data = mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") });
  const first = data.accounts[0];
  if (!first) throw new Error("the fixture has no account");
  data.accounts.push({
    ...first,
    id: TWO.accountId,
    email: "two@mailtest.test",
    displayName: "Two",
    readOnly: secondReadOnly,
  });
  for (const [id, path, role] of [
    [TWO.inbox, "INBOX", "inbox"],
    [TWO.sent, "Sent", "sent"],
  ] as const)
    data.mailboxes.push({ id, accountId: TWO.accountId, path, name: path, delimiter: "/", role, label: false });
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const tree = await screen.findByRole("tree", { name: "Mailboxes" });
  /** newMessageFrom selects a sidebar row, presses New Message, and gives draft.create's call and the draft's account. */
  const newMessageFrom = async (key: string) => {
    const row = await waitFor(() => {
      const el = tree.querySelector<HTMLElement>(`[data-key="${key}"]`);
      if (!el) throw new Error(`no sidebar row ${key}`);
      return el;
    });
    fireEvent.click(row);
    await waitFor(() => expect(row.getAttribute("aria-selected")).toBe("true"));
    const before = mock.calls.length;
    fireEvent.click(screen.getByRole("button", { name: "New Message" }));
    const call = await waitFor(() => {
      const made = mock.calls.slice(before).find((c) => c.method === "draft.create");
      if (!made) throw new Error("no draft.create yet");
      return made;
    });
    const drafts = await mock.call<Draft[]>("draft.list", {});
    return { asked: call.params as DraftCreateParams, accountId: drafts[drafts.length - 1]?.accountId };
  };
  return { newMessageFrom };
}

describe("New Message from the sidebar's rows", () => {
  it("writes from the second account at its Sent row, and names no account at All Sent", async () => {
    const { newMessageFrom } = await setup();
    expect(await newMessageFrom(`mailbox:${TWO.sent}`)).toEqual({
      asked: { kind: "new", accountId: TWO.accountId },
      accountId: TWO.accountId,
    });
    expect(await newMessageFrom("role:sent")).toEqual({ asked: { kind: "new" }, accountId: FIXTURE.accountId });
    expect(await newMessageFrom(`mailbox:${FIXTURE.sent}`)).toEqual({
      asked: { kind: "new", accountId: FIXTURE.accountId },
      accountId: FIXTURE.accountId,
    });
  });

  it("writes from the first account at a read-only second account's Inbox", async () => {
    const { newMessageFrom } = await setup({ secondReadOnly: true });
    expect(await newMessageFrom(`mailbox:${TWO.inbox}`)).toEqual({
      asked: { kind: "new" },
      accountId: FIXTURE.accountId,
    });
  });
});
