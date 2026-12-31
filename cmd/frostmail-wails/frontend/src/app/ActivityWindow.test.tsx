// The activity window (ADR-0055) against a scripted maild: the recent
// entries, a live one, the filter, Sync Now, and a maild with no activity
// log. The shell's formatter is stood in for: it is Go's (shell_test.go,
// TestActivityLines).
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import type { ActivityEntry } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { ActivityWindow } from "./ActivityWindow";

/** shell is the desktop as the window sees it: the commands it invokes. */
const shell = vi.hoisted(() => ({
  invoke: vi.fn(async (cmd: string, args?: unknown): Promise<unknown> => {
    if (cmd !== "activity_lines") return null;
    const { entries, accounts } = args as {
      entries: { seq: number; kind: string; accountId?: number }[];
      accounts: Record<number, string>;
    };
    return entries.map((e) => ({
      seq: e.seq,
      source: e.accountId === undefined ? "maild" : (accounts[e.accountId] ?? `Account ${e.accountId}`),
      text: `line ${e.seq} (${e.kind})`,
    }));
  }),
}));

vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  isDesktop: () => true,
  invoke: shell.invoke,
}));
vi.mock("../shell/window", () => ({
  getCurrentWindow: () => ({ setTitle: async () => {}, close: async () => {} }),
}));

afterEach(() => {
  vi.restoreAllMocks();
  shell.invoke.mockClear();
});

const entry = (seq: number, over: Partial<ActivityEntry> = {}): ActivityEntry => ({
  seq,
  at: `2026-12-02T10:00:${String(seq % 60).padStart(2, "0")}Z`,
  level: "info",
  kind: "idle",
  ...over,
});

/** setup shows the window on a maild that has recent, or one with no activity domain. */
async function setup(recent: ActivityEntry[] | null) {
  const data = mockData({ inbox: 1, now: new Date("2026-12-02T12:00:00Z") });
  const mock = new MockTransport(data);
  const original = mock.call.bind(mock);
  const calls: { method: string; params: unknown }[] = [];
  vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) => {
    calls.push({ method, params });
    if (recent !== null) {
      if (method === "activity.subscribe") return Promise.resolve({ seq: 0 });
      if (method === "activity.recent") return Promise.resolve(recent);
      if (method === "activity.unsubscribe") return Promise.resolve(null);
    }
    return original(method, params);
  });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ActivityWindow />
    </Session>,
  );
  await screen.findByRole("heading", { name: "Activity" });
  const account = data.accounts[0];
  if (!account) throw new Error("the mock has no account");
  const texts = () =>
    within(screen.getByRole("list", { name: "Activity entries" }))
      .getAllByRole("listitem")
      .map((li) => li.textContent ?? "");
  return { mock, calls, account, texts };
}

describe("ActivityWindow", () => {
  it("subscribes, then shows the recent entries newest first, with each one's source and line", async () => {
    const { calls, account, texts } = await setup([entry(1), entry(2, { accountId: 1, kind: "connect" })]);
    await waitFor(() => expect(texts()).toHaveLength(2));
    expect(texts()[0]).toContain(account.email);
    expect(texts()[0]).toContain("line 2 (connect)");
    expect(texts()[1]).toContain("maild");
    expect(texts()[1]).toContain("line 1 (idle)");
    // No entry may fall between the recent ones and the live ones.
    const order = calls.map((c) => c.method).filter((m) => m.startsWith("activity."));
    expect(order.indexOf("activity.subscribe")).toBeLessThan(order.indexOf("activity.recent"));
    expect(calls.find((c) => c.method === "activity.recent")?.params).toEqual({ limit: 500 });
  });

  it("gives the formatter mailbox display names by server path", async () => {
    await setup([entry(1)]);
    await waitFor(() => expect(shell.invoke.mock.calls.some(([cmd]) => cmd === "activity_lines")).toBe(true));
    const call = shell.invoke.mock.calls.find(([cmd]) => cmd === "activity_lines");
    const args = call?.[1] as {
      mailboxes: Record<number, string>;
      mailboxPaths: Record<string, string>;
    };
    expect(args.mailboxes[FIXTURE.frost]).toBe("Frost");
    expect(args.mailboxPaths["Projects/Frost"]).toBe("Frost");
  });

  it("adds an entry as maild sends it", async () => {
    const { mock, texts } = await setup([entry(1)]);
    await waitFor(() => expect(texts()).toHaveLength(1));
    mock.emit({ event: "activity.added", data: { entry: entry(2, { level: "error", kind: "failed" }) } });
    await waitFor(() => expect(texts()).toHaveLength(2));
    expect(texts()[0]).toContain("line 2 (failed)");
    // The same entry sent again is 1 line.
    mock.emit({ event: "activity.added", data: { entry: entry(2, { level: "error", kind: "failed" }) } });
    mock.emit({ event: "activity.added", data: { entry: entry(3) } });
    await waitFor(() => expect(texts()).toHaveLength(3));
  });

  it("shows a level's entries alone", async () => {
    const user = userEvent.setup();
    const { texts } = await setup([
      entry(1),
      entry(2, { level: "error", kind: "failed" }),
      entry(3, { level: "warn", kind: "offline" }),
    ]);
    await waitFor(() => expect(texts()).toHaveLength(3));
    await user.selectOptions(screen.getByRole("combobox", { name: "Show" }), "Errors");
    expect(texts()).toHaveLength(1);
    expect(texts()[0]).toContain("line 2 (failed)");
    await user.selectOptions(screen.getByRole("combobox", { name: "Show" }), "All");
    expect(texts()).toHaveLength(3);
  });

  it("asks maild to sync an account now", async () => {
    const user = userEvent.setup();
    const { calls, account } = await setup([]);
    await user.click(await screen.findByRole("button", { name: `Sync ${account.email} now` }));
    await waitFor(() =>
      expect(calls.filter((c) => c.method === "sync.now").map((c) => c.params)).toEqual([{ accountId: account.id }]),
    );
  });

  it("says so when there is nothing yet, and when maild has no activity log", async () => {
    const first = await setup([]);
    expect(await screen.findByText("No Activity")).toBeTruthy();
    first.mock.close("the test is done");
  });

  it("says that an older maild has no activity log", async () => {
    await setup(null);
    expect(await screen.findByText("This maild is older than the activity log.")).toBeTruthy();
    expect(shell.invoke.mock.calls.filter(([cmd]) => cmd === "activity_lines")).toEqual([]);
  });
});
