import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useMail } from "../data/stores";
import { MockTransport } from "../rpc/mock/mock";
import { ServerModeError, type Transport } from "../rpc/transport";
import { App } from "./App";

const shell = vi.hoisted(() => ({ invoke: vi.fn() }));
vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  invoke: shell.invoke,
}));

const prior = useMail.getState();
const button = () => screen.queryByRole("button", { name: "Use This Computer" });

beforeEach(() => {
  window.location.hash = "";
  shell.invoke.mockReset();
});
afterEach(() => useMail.setState(prior, true));

/** open renders the app on a shell that refuses until server.selected is false. */
function open() {
  const server = { selected: true, attempts: 0 };
  const connect = async (): Promise<Transport> => {
    server.attempts += 1;
    if (server.selected) throw new ServerModeError("server mode was removed");
    return new MockTransport({ accounts: [], mailboxes: [], messages: [] });
  };
  render(<App connect={connect} />);
  return server;
}

describe("the window of an install still set to a Lodge server", () => {
  it("offers this computer, keeps the offer over retries, and leads to Add Account", async () => {
    const user = userEvent.setup();
    const server = open();
    await waitFor(() => expect(button()).toBeTruthy());
    const offer = button();
    await waitFor(() => expect(server.attempts).toBeGreaterThan(1), { timeout: 5_000 });
    expect(button(), "a retry replaced the button").toBe(offer);
    expect(shell.invoke, "nothing changes before the user chooses").not.toHaveBeenCalledWith("use_this_computer");

    shell.invoke.mockImplementation(async (command: string) => {
      if (command === "use_this_computer") server.selected = false;
      return null;
    });
    await user.click(offer as HTMLElement);
    expect(shell.invoke).toHaveBeenCalledWith("use_this_computer");
    expect(await screen.findByRole("button", { name: "Add Account…" }, { timeout: 5_000 })).toBeTruthy();
    expect(button()).toBeNull();
  });

  it("shows why the choice failed, and offers it again", async () => {
    const user = userEvent.setup();
    open();
    await waitFor(() => expect(button()).toBeTruthy());
    shell.invoke.mockRejectedValue(new Error("rename app.json: read-only file system"));
    await user.click(button() as HTMLElement);
    expect((await screen.findByRole("alert")).textContent).toBe("rename app.json: read-only file system");
    await waitFor(() => expect(button()?.hasAttribute("disabled")).toBe(false));
  });

  it("points the settings window to the main window", async () => {
    window.location.hash = "#/settings";
    open();
    expect(await screen.findByText(/Choose Use This Computer in the main window/)).toBeTruthy();
  });
});
