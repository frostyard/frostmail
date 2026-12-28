import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import type { KeptCopy } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { SettingsWindow } from "./SettingsWindow";

async function setup(kept: KeptCopy[] = []) {
  const mock = new MockTransport({ ...mockData({ inbox: 1, now: new Date("2026-10-07T12:00:00Z") }), kept });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <SettingsWindow />
    </Session>,
  );
  await screen.findByRole("navigation", { name: "Accounts" });
  const calls = (method: string) => mock.calls.filter((c) => c.method === method);
  return { mock, calls };
}

const email = () => screen.getByLabelText("Email Address:") as HTMLInputElement;

afterEach(() => {
  vi.unstubAllGlobals();
});

/** addAccount adds a password account through the form. */
async function addAccount(user: ReturnType<typeof userEvent.setup>, address: string) {
  await user.click(screen.getByRole("button", { name: "Add Account" }));
  await user.type(email(), address);
  await user.type(screen.getByLabelText("Password:"), "secret");
  const submit = screen
    .getAllByRole("button", { name: "Add Account" })
    .find((b) => b.getAttribute("type") === "submit");
  if (!submit) throw new Error("no submit button");
  await user.click(submit);
}

const copy: KeptCopy = {
  id: 1,
  accountId: 1,
  collection: "Home",
  kind: "event",
  change: "create",
  waiting: false,
  hasFile: true,
  title: "Lunch",
  date: "",
  reason: "HTTP 503",
  keptAt: "2026-10-07T12:00:00Z",
};

const fromOlderMaild = {
  ...copy,
  id: 2,
  change: undefined,
  waiting: undefined,
  hasFile: undefined,
} as unknown as KeptCopy;

describe("SettingsWindow", () => {
  // account.create returns before the account list reloads on maild's
  // account.changed; the new account must stay selected, not give its
  // place in the form to the first account (which the user then edits).
  it("keeps a new account selected while the account list catches up", async () => {
    const user = userEvent.setup();
    const { calls } = await setup();
    await waitFor(() => expect(email().value).not.toBe(""));
    const first = email().value;
    const listsBefore = calls("account.list").length;
    await addAccount(user, "new@x.test");
    await waitFor(() => expect(calls("account.setPassword")).toHaveLength(1));
    await waitFor(() => expect(calls("account.list").length).toBeGreaterThan(listsBefore));
    const added = await screen.findByRole("button", { name: /new@x\.test/ });
    expect(added.getAttribute("aria-current")).toBe("true");
    expect(email().value).toBe("new@x.test");
    expect(email().value).not.toBe(first);
    const current = within(screen.getByRole("navigation", { name: "Accounts" }))
      .getAllByRole("button")
      .filter((b) => b.getAttribute("aria-current") === "true");
    expect(current).toEqual([added]);
  });

  it("moves to the first account when the selected one is removed", async () => {
    const user = userEvent.setup();
    await setup();
    await waitFor(() => expect(email().value).not.toBe(""));
    const first = email().value;
    await addAccount(user, "gone@x.test");
    await user.click(await screen.findByRole("button", { name: /gone@x\.test/ }));
    vi.stubGlobal("confirm", () => true);
    await user.click(screen.getByRole("button", { name: "Remove Account" }));
    await waitFor(() => expect(screen.queryByRole("button", { name: /gone@x\.test/ })).toBeNull());
    await waitFor(() => expect(email().value).toBe(first));
  });

  // Removing an account deletes its kept copies, the only ones there are.
  it("warns of the account's kept copies before it is removed, and of no other's", async () => {
    const user = userEvent.setup();
    const { mock, calls } = await setup([copy, fromOlderMaild, { ...copy, id: 3, waiting: true, hasFile: false }]);
    const confirm = vi.fn((_text?: string) => false);
    vi.stubGlobal("confirm", confirm);
    await waitFor(() => expect(email().value).not.toBe(""));
    await user.click(screen.getByRole("button", { name: "Remove Account" }));
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));
    expect(confirm.mock.calls[0]?.[0]).toContain(
      "Its kept copies of items that may not be saved (2) are deleted too. To keep them, choose Save as File in the main window first.",
    );
    expect(calls("account.delete")).toHaveLength(0);

    mock.kept = [{ ...copy, accountId: 99 }];
    await user.click(screen.getByRole("button", { name: "Remove Account" }));
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(2));
    expect(confirm.mock.calls[1]?.[0]).toMatch(
      /^Remove \S+\? Its mail is deleted from this computer, not from the server\.$/,
    );
  });

  it("asks again when a copy is kept while the question is open", async () => {
    const user = userEvent.setup();
    const { mock, calls } = await setup();
    // maild keeps a copy before the first question is answered with Remove.
    const confirm = vi.fn((_text?: string) => {
      mock.kept = [copy];
      return confirm.mock.calls.length === 1;
    });
    vi.stubGlobal("confirm", confirm);
    await waitFor(() => expect(email().value).not.toBe(""));
    await user.click(screen.getByRole("button", { name: "Remove Account" }));
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(2));
    expect(confirm.mock.calls[0]?.[0]).not.toContain("kept copies");
    expect(confirm.mock.calls[1]?.[0]).toContain("Its kept copies of items that may not be saved (1) are deleted too.");
    expect(calls("account.delete")).toHaveLength(0);

    // With no new copy since the question, one Remove is enough.
    const sure = vi.fn(() => true);
    vi.stubGlobal("confirm", sure);
    await user.click(screen.getByRole("button", { name: "Remove Account" }));
    await waitFor(() => expect(calls("account.delete")).toHaveLength(1));
    expect(sure).toHaveBeenCalledTimes(1);
  });
});
