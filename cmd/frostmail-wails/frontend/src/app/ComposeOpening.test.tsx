import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

afterEach(() => vi.restoreAllMocks());

async function setup(mock: MockTransport) {
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const list = await screen.findByRole("listbox", { name: "Messages" });
  const row = await waitFor(() => {
    const row = within(list).queryAllByRole("option")[0];
    if (!row) throw new Error("no rows yet");
    return row;
  });
  fireEvent.click(row);
  return Number(row.dataset.messageId);
}

const fixture = () => new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") }));

it.each([
  ["Reply", "reply"],
  ["Reply All", "replyall"],
  ["Forward", "forward"],
])("shows that %s is opening while the draft is still being created", async (label, kind) => {
  const open = vi.spyOn(window, "open").mockReturnValue(null);
  const mock = fixture();
  const call = mock.call.bind(mock);
  let release!: () => void;
  const created = new Promise<void>((resolve) => {
    release = resolve;
  });
  vi.spyOn(mock, "call").mockImplementation((method, params) =>
    method === "draft.create" ? created.then(() => call(method, params)) : call(method, params),
  );
  const sourceId = await setup(mock);
  try {
    fireEvent.click(screen.getByRole("button", { name: label }));
    const status = screen.getByText("Opening compose window…");
    expect(screen.getAllByRole("status")).toContain(status);
    expect(status.closest(".fixed")).not.toBeNull();
    expect(open).not.toHaveBeenCalled();
  } finally {
    release();
  }
  await waitFor(() => expect(open).toHaveBeenCalledOnce());
  expect(mock.calls).toContainEqual({ method: "draft.create", params: { kind, sourceId } });
  expect(screen.queryByText("Opening compose window…")).toBeNull();
});

it.each(["draft creation", "window opening"])("reports a failure during %s from the Reply shortcut", async (step) => {
  const open = vi.spyOn(window, "open").mockImplementation(() => {
    throw new Error("window refused");
  });
  vi.spyOn(console, "warn").mockImplementation(() => {});
  const mock = fixture();
  if (step === "draft creation") {
    const call = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation((method, params) =>
      method === "draft.create" ? Promise.reject(new Error("draft refused")) : call(method, params),
    );
  }
  await setup(mock);
  fireEvent.keyDown(window, { key: "r", ctrlKey: true });
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toBe("Could not open the compose window.");
  expect(alert.closest(".fixed")).not.toBeNull();
  expect(screen.queryByText("Opening compose window…")).toBeNull();
  expect(open).toHaveBeenCalledTimes(step === "draft creation" ? 0 : 1);
  fireEvent.click(screen.getByRole("button", { name: "Dismiss compose error" }));
  expect(screen.queryByRole("alert")).toBeNull();
});
