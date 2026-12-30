import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { Session } from "../data/session";
import { useMail } from "../data/stores";
import type { OutboxItem } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { OutboxSection } from "./OutboxContainer";

it("dismisses a draftless warning through the outbox RPC and reloads the sidebar", async () => {
  useMail.setState({ outbox: [] });
  const mock = new MockTransport(mockData({ inbox: 1 }));
  const original = mock.call.bind(mock);
  const item: OutboxItem = {
    id: 10,
    accountId: FIXTURE.accountId,
    subject: "Forwarded without a draft",
    to: [],
    state: "failed",
    deliveryUnknown: true,
    attempts: 1,
    scheduled: false,
  };
  let rows = [item];
  const call = vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown): Promise<T> => {
    if (method === "outbox.list") return Promise.resolve(rows as T);
    if (method === "outbox.dismiss") {
      expect(params).toEqual({ id: item.id });
      rows = [];
      mock.emit({
        event: "outbox.changed",
        data: { id: item.id, accountId: item.accountId, state: "failed", deleted: true },
      });
      return Promise.resolve(undefined as T);
    }
    return original(method, params);
  });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={null}>
      <OutboxSection />
    </Session>,
  );
  fireEvent.click(await screen.findByRole("button", { name: "Dismiss warning" }));
  await waitFor(() => expect(screen.queryByRole("region", { name: "Outbox" })).toBeNull());
  expect(call).toHaveBeenCalledWith("outbox.dismiss", { id: item.id });
  expect(call).not.toHaveBeenCalledWith("outbox.retry", expect.anything());
});

it("cancels a queued draftless send from the sidebar after its undo window", async () => {
  useMail.setState({ outbox: [] });
  const mock = new MockTransport(mockData({ inbox: 1 }));
  const original = mock.call.bind(mock);
  const item: OutboxItem = {
    id: 11,
    accountId: FIXTURE.accountId,
    subject: "Redirect waiting to retry",
    to: [],
    state: "queued",
    attempts: 1,
    sendAt: new Date(Date.now() + 60_000).toISOString(),
    scheduled: false,
    error: "connection refused",
    serverUnreachable: true,
  };
  let rows = [item];
  const call = vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown): Promise<T> => {
    if (method === "outbox.list") return Promise.resolve(rows as T);
    if (method === "outbox.cancel") {
      expect(params).toEqual({ id: item.id });
      rows = [];
      mock.emit({
        event: "outbox.changed",
        data: { id: item.id, accountId: item.accountId, state: "queued", deleted: true },
      });
      return Promise.resolve({ id: 0 } as T);
    }
    return original(method, params);
  });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={null}>
      <OutboxSection />
    </Session>,
  );
  expect(await screen.findByText("Frostmail couldn’t reach the outgoing mail server. Retrying in 1 min.")).toBeTruthy();
  expect(screen.getByText("connection refused")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Cancel sending" }));
  await waitFor(() => expect(screen.queryByRole("region", { name: "Outbox" })).toBeNull());
  expect(call).toHaveBeenCalledWith("outbox.cancel", { id: item.id });
  expect(call).not.toHaveBeenCalledWith("outbox.dismiss", expect.anything());
});
