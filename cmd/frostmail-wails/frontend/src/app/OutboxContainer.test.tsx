import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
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

const retryReasons = ["tls: failed to verify certificate", "451 Please try again later", "keyring is locked"];

it.each(retryReasons)("shows %s as the retry reason and can cancel the draftless send", async (error) => {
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
    error,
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
  expect(await screen.findByText(`Retrying in 1 min: ${error}`)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Cancel sending" }));
  await waitFor(() => expect(screen.queryByRole("region", { name: "Outbox" })).toBeNull());
  expect(call).toHaveBeenCalledWith("outbox.cancel", { id: item.id });
  expect(call).not.toHaveBeenCalledWith("outbox.dismiss", expect.anything());
});

it("announces an outgoing connection failure until the message advances", async () => {
  useMail.setState({ outbox: [] });
  const mock = new MockTransport(mockData({ inbox: 1 }));
  const original = mock.call.bind(mock);
  const item: OutboxItem = {
    id: 12,
    accountId: FIXTURE.accountId,
    subject: "Message waiting on the server",
    to: [],
    state: "queued",
    attempts: 1,
    scheduled: false,
    serverUnreachable: true,
    error: "socket error: private diagnostic",
  };
  let rows = [item];
  vi.spyOn(mock, "call").mockImplementation(
    <T,>(method: string, params: unknown): Promise<T> =>
      method === "outbox.list" ? Promise.resolve(rows as T) : original(method, params),
  );
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={null}>
      <OutboxSection />
    </Session>,
  );
  const line = await screen.findByText("Frostmail can’t reach the outgoing mail server. It will try again.");
  expect(line.getAttribute("aria-live")).toBe("polite");
  expect(screen.queryByText(/private diagnostic/)).toBeNull();
  await userEvent.setup().tab();
  expect(document.activeElement).toBe(line);
  rows = [{ ...item, state: "accepted", serverUnreachable: undefined, error: undefined }];
  mock.emit({
    event: "outbox.changed",
    data: { id: item.id, accountId: item.accountId, state: "accepted", deleted: false },
  });
  expect(await screen.findByText("Saving to Sent…")).toBe(line);
  expect(screen.queryByText(/can’t reach/)).toBeNull();
});
