import { act, render, screen } from "@testing-library/react";
import { beforeEach, expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import type { SyncStatus } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

it("shows the oldest successful check only once all current accounts have checked and gives errors priority", async () => {
  const data = mockData({ inbox: 0 });
  const [first] = data.accounts;
  if (!first) throw new Error("expected an account in the fixture");
  const other = { ...first, id: 42, email: "other@mailtest.test" };
  const mock = new MockTransport({ ...data, accounts: [first, other] });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>Connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const button = await screen.findByRole("button", { name: "Get Mail" });
  const baseTip = "Get Mail (Ctrl+Shift+N)";
  expect(button.title).toBe(baseTip);
  const progress = (status: Omit<SyncStatus, "done" | "total">) =>
    act(async () => mock.emit({ event: "sync.progress", data: { status: { ...status, done: 0, total: 0 } } }));
  const older = "2026-12-29T12:00:00Z";
  const newer = "2026-12-30T12:00:00Z";
  const tip = (time: string) =>
    `${baseTip} · Last synced ${new Intl.DateTimeFormat(undefined, { dateStyle: "long", timeStyle: "short" }).format(new Date(time))}`;
  await progress({ accountId: first.id, phase: "idle", lastSyncAt: newer });
  expect(button.title).toBe(baseTip);
  await progress({ accountId: other.id, phase: "listing" });
  expect(button.title).toBe(baseTip);
  await progress({ accountId: other.id, phase: "idle", lastSyncAt: older });
  expect(button.title).toBe(tip(older));

  await progress({ accountId: other.id, phase: "offline", error: "Connection timed out", lastSyncAt: older });
  const problemTip = `${baseTip} · ${other.email}: Connection timed out`;
  expect(button.title).toBe(problemTip);
  expect(button.querySelector("svg")?.classList.contains("animate-spin")).toBe(false);
  await progress({ accountId: first.id, phase: "listing", lastSyncAt: newer });
  expect(button.title).toBe(problemTip);
  expect(button.querySelector("svg")?.classList.contains("animate-spin")).toBe(true);

  await progress({ accountId: other.id, phase: "idle", lastSyncAt: newer });
  await progress({ accountId: first.id, phase: "idle", lastSyncAt: newer });
  expect(button.title).toBe(tip(newer));
});
