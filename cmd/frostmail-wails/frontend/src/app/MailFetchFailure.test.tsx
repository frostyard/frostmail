import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import type { SyncStatus } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { type MockData, MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

const invoke = vi.hoisted(() => vi.fn(async () => null));
vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  invoke,
  isDesktop: () => true,
}));
vi.mock("../shell/event", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/event")>()),
  listen: async () => () => {},
}));

const base = { accountId: FIXTURE.accountId, done: 0, total: 0 };
const idle = { ...base, phase: "idle", lastSyncAt: "2026-12-24T12:00:00Z" } satisfies SyncStatus;
const rawError = "private server diagnostic";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  invoke.mockClear();
});

function setup(data: MockData, sync: SyncStatus[]) {
  const mock = new MockTransport(data);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation((method, params) =>
    method === "sync.status" ? Promise.resolve(sync) : call(method, params),
  );
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>Connecting</div>}>
      <MainWindow />
    </Session>,
  );
  return mock;
}

const messages = async () => within(await screen.findByRole("listbox", { name: "Messages" }));
const heading = "Mail could not be fetched";

describe("incoming mail failures in the empty list", () => {
  it.each([
    ["unauthorized", "auth", /couldn’t sign in.*update your password/],
    ["offline", "tls", /couldn’t establish a secure connection.*certificate may not be trusted/],
    ["offline", "network", /couldn’t reach the mail server.*check your internet connection/i],
    [
      "offline",
      "secretstore",
      /couldn’t access your saved sign-in details\. If you use a keyring, make sure it’s running and unlocked, then try again\.$/,
    ],
    [
      "offline",
      "internal",
      /couldn’t finish checking for mail\. Check the account settings and the connection, then try again\.$/,
    ],
    [
      "offline",
      undefined,
      /couldn’t finish checking for mail\. Check the account settings and the connection, then try again\.$/,
    ],
    [
      "failed",
      undefined,
      /couldn’t finish checking for mail\. Check the account settings and the connection, then try again\.$/,
    ],
  ] as const)(
    "explains the first sync failure (%s, %s) even before INBOX exists",
    async (phase, errorClass, reason) => {
      const data = mockData();
      const [account] = data.accounts;
      if (!account) throw new Error("expected an account in the fixture");
      setup({ ...data, mailboxes: [], messages: [] }, [{ ...base, phase, errorClass, error: rawError }]);
      const list = await messages();
      expect(await list.findByRole("heading", { name: heading })).toBeTruthy();
      expect(list.getByText(reason)).toBeTruthy();
      expect(list.getByText(account.email)).toBeTruthy();
      expect(list.queryByText(rawError)).toBeNull();
      expect(list.queryByText("No Messages")).toBeNull();

      const settings = list.getByRole("button", { name: "Open Account Settings" });
      settings.focus();
      await userEvent.setup().keyboard("{Enter}");
      expect(invoke).toHaveBeenCalledWith("open_settings", { pane: "accounts" });
    },
  );

  it("keeps search and filter empty states distinct from mail fetch failures", async () => {
    setup({ ...mockData(), messages: [] }, [{ ...base, phase: "offline", errorClass: "network" }]);
    const list = await messages();
    expect(await list.findByRole("heading", { name: heading })).toBeTruthy();

    act(() => useUI.getState().commitSearch("no such message"));
    expect(await list.findByText("No Messages")).toBeTruthy();
    expect(list.queryByRole("heading", { name: heading })).toBeNull();

    act(() => useUI.getState().clearSearch());
    expect(await list.findByRole("heading", { name: heading })).toBeTruthy();
    act(() => useUI.getState().setListFilter("unread"));
    expect(await list.findByText("No Unread Messages in All Inboxes")).toBeTruthy();
    expect(list.queryByRole("heading", { name: heading })).toBeNull();
  });

  it("explains expired sign-in in a previously synced empty Inbox, then clears on recovery", async () => {
    const data = mockData();
    const accounts = data.accounts.map((account) => ({ ...account, auth: "oauth2" as const }));
    const mock = setup({ ...data, accounts, messages: [] }, [idle]);
    act(() => useUI.getState().setSource({ kind: "mailbox", mailboxId: FIXTURE.inbox }));
    const list = await messages();
    expect(await list.findByText("No Messages")).toBeTruthy();

    // Older maild sets the phase but not errorClass, even for expired OAuth.
    act(() => mock.emit({ event: "sync.progress", data: { status: { ...idle, phase: "unauthorized" } } }));
    expect(await list.findByRole("heading", { name: heading })).toBeTruthy();
    const reason = /couldn’t sign in.*sign in again/i;
    expect(list.getByText(reason)).toBeTruthy();
    expect(list.queryByText("No Messages")).toBeNull();

    // On a newer maild the typed failure persists while sync retries.
    act(() =>
      mock.emit({ event: "sync.progress", data: { status: { ...idle, phase: "connecting", errorClass: "auth" } } }),
    );
    expect(list.getByText(reason)).toBeTruthy();
    act(() => mock.emit({ event: "sync.progress", data: { status: idle } }));
    expect(await list.findByText("No Messages")).toBeTruthy();
    expect(list.queryByRole("heading", { name: heading })).toBeNull();
  });

  it("keeps cached messages visible and does not blame a different account’s empty Inbox", async () => {
    const data = mockData();
    const [account] = data.accounts;
    const inbox = data.mailboxes.find((mailbox) => mailbox.id === FIXTURE.inbox);
    if (!account || !inbox) throw new Error("expected an Inbox in the fixture");
    const other = { ...account, id: 42, email: "other@mailtest.test" };
    const emptyInbox = { ...inbox, id: 42, accountId: other.id };
    const mock = setup({ ...data, accounts: [...data.accounts, other], mailboxes: [...data.mailboxes, emptyInbox] }, [
      { ...base, phase: "offline", errorClass: "network" },
      { ...idle, accountId: other.id },
    ]);
    const list = await messages();
    await waitFor(() => expect(list.getAllByRole("option").length).toBeGreaterThan(0));
    expect(list.queryByRole("heading", { name: heading })).toBeNull();
    const status = document.getElementById(
      screen.getByRole("listbox", { name: "Messages" }).getAttribute("aria-describedby") ?? "",
    );
    expect(status?.textContent).toBe(`${account.email}: Frostmail can’t reach the incoming mail server.`);

    act(() => useUI.getState().setSource({ kind: "mailbox", mailboxId: emptyInbox.id }));
    await waitFor(() =>
      expect(mock.calls).toContainEqual(
        expect.objectContaining({
          method: "view.open",
          params: { query: { mailboxId: emptyInbox.id, threads: true } },
        }),
      ),
    );
    expect(await list.findByText("No Messages")).toBeTruthy();
    expect(list.queryByRole("heading", { name: heading })).toBeNull();
  });
});
