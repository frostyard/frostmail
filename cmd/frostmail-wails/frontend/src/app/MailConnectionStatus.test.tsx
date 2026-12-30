import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { useMail } from "../data/stores";
import type { SyncStatus } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MailConnectionStatus } from "./MailConnectionStatus";

const [one] = mockData().accounts;
if (!one) throw new Error("expected a test account");
const other = { ...one, id: 42, email: "other@mailtest.test" };
const incoming = "Frostmail can’t reach the incoming mail server.";
const slow = "Frostmail is still trying to reach the incoming mail server.";
const status = { accountId: one.id, done: 0, total: 0 };

function sync(next: Omit<SyncStatus, keyof typeof status>) {
  act(() => useMail.setState({ sync: { ...useMail.getState().sync, [status.accountId]: { ...status, ...next } } }));
}

beforeEach(() => {
  useMail.setState({
    accounts: [one, other],
    sync: { [other.id]: { ...status, accountId: other.id, phase: "idle" } },
  });
});
afterEach(() => {
  vi.useRealTimers();
  useMail.setState(useMail.getInitialState());
});

it("reports a refused connection without diagnostics and clears it once maild is connected", async () => {
  const { container } = render(<MailConnectionStatus />);
  const live = container.querySelector("[aria-live=polite]");
  if (!live) throw new Error("expected a live region for the account");
  sync({ phase: "offline", errorClass: "network", error: "private server address: connection refused" });
  expect(live.textContent).toBe(`${one.email}: ${incoming}`);
  expect(screen.queryByText(/private server address/)).toBeNull();
  expect(screen.queryByText(new RegExp(other.email))).toBeNull();
  await userEvent.setup().tab();
  expect(document.activeElement).toBe(live);
  sync({ phase: "connecting", errorClass: "network" });
  expect(live.textContent).toBe(`${one.email}: ${incoming}`);
  // maild keeps the old error class until the whole pass finishes.
  sync({ phase: "listing", errorClass: "network" });
  expect(live.textContent).toBe("");
  sync({ phase: "syncing", errorClass: "network" });
  expect(live.textContent).toBe("");
  sync({ phase: "idle" });
  expect(live.textContent).toBe("");
  sync({ phase: "unauthorized", errorClass: "auth" });
  expect(live.textContent).toBe("");
});

it("explains a stalled attempt without claiming failure until it times out", () => {
  vi.useFakeTimers();
  render(<MailConnectionStatus />);
  sync({ phase: "connecting" });
  act(() => vi.advanceTimersByTime(100));
  expect(screen.queryByText(new RegExp(slow))).toBeNull();
  sync({ phase: "listing" });
  act(() => vi.advanceTimersByTime(4000));
  expect(screen.queryByText(new RegExp(slow))).toBeNull();
  sync({ phase: "connecting" });
  act(() => vi.advanceTimersByTime(4000));
  expect(screen.getByText(`${one.email}: ${slow}`)).toBeTruthy();
  sync({ phase: "offline", errorClass: "timeout", error: "i/o timeout" });
  expect(screen.queryByText(/still trying|i\/o timeout/)).toBeNull();
  expect(screen.getByText(`${one.email}: ${incoming}`)).toBeTruthy();
  sync({ phase: "idle" });
  expect(screen.queryByText(/can’t reach/)).toBeNull();
});
