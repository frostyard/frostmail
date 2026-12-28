// The first run of a store with no account (docs/specs/ui.md, First run; plan
// 0013's Phase 6): the welcome in place of the modules, its two actions, the
// settings window the main window opens on Accounts itself, once, and the move
// note with its four commands (plan 0013, Phase 7).
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { mockData } from "../rpc/mock/fixture";
import { type MockData, MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

const env = vi.hoisted(() => ({ tauri: true, flatpak: true, invoke: vi.fn(), listen: vi.fn() }));

vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  invoke: env.invoke,
  isDesktop: () => env.tauri,
}));
vi.mock("../shell/window", () => ({
  getCurrentWindow: () => ({
    close: async () => {},
    isMaximized: async () => false,
    onResized: async () => () => {},
    setTitle: async () => {},
    show: async () => {},
  }),
}));
vi.mock("../shell/event", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/event")>()),
  emitTo: env.listen,
  listen: env.listen,
}));
vi.mock("../rpc/transport/wails", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../rpc/transport/wails")>()),
  inFlatpak: () => env.flatpak,
}));

/** EMPTY is a maild with no account at all. */
const EMPTY: MockData = { accounts: [], mailboxes: [], messages: [] };

const welcome = () => screen.queryByRole("region", { name: "Welcome" });

async function setup(data: MockData = EMPTY) {
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  return { mock };
}

const opens = () => env.invoke.mock.calls.filter((call) => call[0] === "open_settings");

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  env.tauri = true;
  env.flatpak = true;
  env.invoke.mockReset();
  env.invoke.mockImplementation(async () => null);
  env.listen.mockReset();
  env.listen.mockImplementation(async () => () => {});
});

describe("first run", () => {
  it("shows the welcome with Add Account on this computer's maild", async () => {
    await setup();
    const section = await screen.findByRole("region", { name: "Welcome" });
    expect(within(section).getByRole("heading", { name: "Welcome to Frostmail" })).toBeTruthy();
    expect(
      within(section).getByText("Add a mail account to start. Frostmail keeps its mail on this computer."),
    ).toBeTruthy();
    expect(within(section).getByRole("button", { name: "Add Account…" })).toBeTruthy();
    expect(within(section).queryByRole("button", { name: /Connect to/ })).toBeNull();
  });

  it("opens the settings window on Accounts", async () => {
    const user = userEvent.setup();
    await setup();
    const section = await screen.findByRole("region", { name: "Welcome" });
    await waitFor(() => expect(opens()).toContainEqual(["open_settings", { pane: "accounts" }]));
    await user.click(within(section).getByRole("button", { name: "Add Account…" }));
    expect(opens()).toContainEqual(["open_settings", { pane: "accounts" }]);
  });

  it("opens the settings window on Accounts once, and not again after its account goes", async () => {
    const { mock } = await setup();
    await screen.findByRole("region", { name: "Welcome" });
    await waitFor(() => expect(opens()).toHaveLength(1));
    const created = { kind: "imap", email: "ann@x.test", displayName: "Ann", auth: "password" };
    await act(() => mock.call("account.create", created));
    await waitFor(() => expect(welcome()).toBeNull());
    await act(() => mock.call("account.delete", { id: 1 }));
    await screen.findByRole("region", { name: "Welcome" });
    expect(opens()).toHaveLength(1);
  });

  it("opens nothing by itself when the last account of a store that had one goes", async () => {
    const { mock } = await setup(mockData({ inbox: 1, now: new Date("2026-10-08T12:00:00Z") }));
    await screen.findByRole("tree", { name: "Mailboxes" });
    const accounts = await mock.call<{ id: number }[]>("account.list", {});
    for (const account of accounts) await act(() => mock.call("account.delete", { id: account.id }));
    await screen.findByRole("region", { name: "Welcome" });
    expect(opens()).toHaveLength(0);
  });

  it("shows the modules and no welcome with an account", async () => {
    await setup(mockData({ inbox: 1, now: new Date("2026-10-08T12:00:00Z") }));
    await screen.findByRole("tree", { name: "Mailboxes" });
    expect(welcome()).toBeNull();
    expect(opens()).toHaveLength(0);
  });

  it("offers no retired connection action and opens nothing by itself", async () => {
    env.tauri = false;
    await setup();
    const section = await screen.findByRole("region", { name: "Welcome" });
    expect(within(section).getByText("Add a mail account to start.")).toBeTruthy();
    expect(within(section).getByRole("button", { name: "Add Account…" })).toBeTruthy();
    expect(within(section).queryByRole("button", { name: "Connect to lodge…" })).toBeNull();
    expect(opens()).toHaveLength(0);
  });
});

/** MOVE_INTRO and MOVE_SECRETS are the move note's words (docs/specs/ui.md, First run, the move note). */
const MOVE_INTRO =
  "If you have mail from a Frostmail installed outside Flatpak, you can move it here. Nothing moves automatically. Run these commands in a host terminal:";
const MOVE_SECRETS =
  "The last command starts Frostmail’s mail service without the export grant. The folder ~/frostmail-export holds your passwords in plain text: delete it once your accounts sync.";

/** The move note's top element (docs/specs/ui.md, First run, the move note). */
const moveNote = () => screen.queryByRole("note", { name: "Mail from another install" });

const asked = () => env.invoke.mock.calls.filter((call) => call[0] === "host_import_available").length;

function answerHostImport(available: boolean) {
  env.invoke.mockImplementation(async (command: string) => (command === "host_import_available" ? available : null));
}

describe("the move note", () => {
  it("offers the move in the release Flatpak without asking whether host mail exists", async () => {
    answerHostImport(true);
    await setup();
    const note = await screen.findByRole("note", { name: "Mail from another install" });
    expect(within(note).getByText(MOVE_INTRO)).toBeTruthy();
    const steps = within(note).getAllByRole("listitem");
    expect(steps.map((step) => step.textContent)).toEqual([
      "systemctl --user disable --now maild.service",
      "mailctl export ~/frostmail-export",
      'flatpak run --filesystem="$HOME/frostmail-export:ro" --command=mailctl org.frostyard.Frostmail import "$HOME/frostmail-export"',
      "flatpak run org.frostyard.Frostmail --start-maild",
    ]);
    for (const step of steps) expect(step.querySelector("code")?.className).toContain("font-mono");
    expect(within(note).getByText(MOVE_SECRETS)).toBeTruthy();
    expect(within(note).getByRole("button", { name: "Dismiss" })).toBeTruthy();
    expect(asked()).toBe(1);
    expect(env.invoke.mock.calls.map(([command]) => command)).not.toContain("host_mail_found");
  });

  it("shows no note in the development bundle", async () => {
    answerHostImport(false);
    await setup();
    await screen.findByRole("region", { name: "Welcome" });
    await waitFor(() => expect(asked()).toBe(1));
    expect(moveNote()).toBeNull();
  });

  it("asks nothing outside the Flatpak", async () => {
    env.flatpak = false;
    answerHostImport(true);
    await setup();
    const section = await screen.findByRole("region", { name: "Welcome" });
    expect(within(section).getByRole("button", { name: "Add Account…" })).toBeTruthy();
    expect(asked()).toBe(0);
    expect(moveNote()).toBeNull();
  });

  it("keeps the note away on this computer after Dismiss", async () => {
    const user = userEvent.setup();
    answerHostImport(true);
    await setup();
    const note = await screen.findByRole("note", { name: "Mail from another install" });
    await user.click(within(note).getByRole("button", { name: "Dismiss" }));
    expect(moveNote()).toBeNull();
    expect(localStorage.getItem("frostmail.moveNote")).toBe("dismissed");
  });

  it("shows no note on a computer that dismissed it", async () => {
    localStorage.setItem("frostmail.moveNote", "dismissed");
    answerHostImport(true);
    await setup();
    await screen.findByRole("region", { name: "Welcome" });
    expect(asked()).toBe(0);
    expect(moveNote()).toBeNull();
  });

  it("shows no note when the shell cannot answer", async () => {
    env.invoke.mockImplementation(async (command: string) => {
      if (command === "host_import_available") throw new Error("no shell");
      return null;
    });
    await setup();
    await screen.findByRole("region", { name: "Welcome" });
    await waitFor(() => expect(asked()).toBe(1));
    expect(moveNote()).toBeNull();
  });
});
