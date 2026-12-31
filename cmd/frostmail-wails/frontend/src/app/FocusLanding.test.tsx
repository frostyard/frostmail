// Focus lands on a named control (frostyard/frostmail#200): Settings opens on
// its open pane's tab, Shift+Tab from General stays among named controls, and
// a module switch focuses the pane that appears unless a modal is open.
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { NARROW } from "./narrow";
import type { OccurrenceRequest } from "./reminders";
import { SettingsWindow } from "./SettingsWindow";
import { useSettingsPane } from "./settingsPane";

const env = vi.hoisted(() => ({ invoke: vi.fn(), listen: vi.fn() }));

vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  invoke: env.invoke,
  isDesktop: () => true,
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

const now = new Date("2026-10-08T12:00:00Z");

function controlName(element: Element | null): string {
  if (!(element instanceof HTMLElement)) return "";
  const aria = element.getAttribute("aria-label")?.trim();
  if (aria) return aria;
  const labels = "labels" in element ? (element as HTMLInputElement).labels : null;
  if (labels && labels.length > 0) return labels[0]?.textContent?.trim() ?? "";
  return element.textContent?.trim() ?? "";
}

async function mainWindow() {
  const mock = new MockTransport(mockData({ inbox: 5, now }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const messages = await screen.findByRole("listbox", { name: "Messages" });
  return { mock, messages };
}

const PANE_LABEL = { general: "General", accounts: "Accounts", rules: "Rules" } as const;

async function settingsWindow(pane: keyof typeof PANE_LABEL) {
  useSettingsPane.setState({ pane });
  const mock = new MockTransport(mockData({ inbox: 1, now }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <SettingsWindow />
    </Session>,
  );
  const tab = await screen.findByRole("button", { name: PANE_LABEL[pane] });
  await waitFor(() => expect(document.activeElement).toBe(tab));
  return { mock, tab };
}

const press = (target: HTMLElement, key: string, shiftKey = false, code = "") =>
  fireEvent.keyDown(target, { key, code, shiftKey, ctrlKey: false, altKey: false, metaKey: false });

afterEach(() => {
  vi.unstubAllGlobals();
});

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  useSettingsPane.setState(useSettingsPane.getInitialState());
  env.invoke.mockReset();
  env.invoke.mockImplementation(async () => null);
  env.listen.mockReset();
  env.listen.mockImplementation(async () => () => {});
});

describe("Settings focus", () => {
  it.each(["accounts", "general"] as const)("opens with the keyboard on the %s tab", async (pane) => {
    const { tab } = await settingsWindow(pane);
    expect(tab.getAttribute("aria-pressed")).toBe("true");
    expect(document.activeElement).not.toBe(document.body);
    expect(controlName(document.activeElement)).not.toBe("");
  });

  it("wraps Shift+Tab from General to a named control, and Tab back to General", async () => {
    const { tab } = await settingsWindow("general");
    // WebKitGTK sends Shift+Tab with key "Unidentified" and code "Tab".
    press(tab, "Unidentified", true, "Tab");
    const wrapped = document.activeElement;
    expect(wrapped).not.toBe(document.body);
    expect(wrapped).not.toBe(tab);
    expect(wrapped instanceof HTMLElement && wrapped.matches("button, select, input, textarea, a[href]")).toBe(true);
    expect(controlName(wrapped)).not.toBe("");
    press(wrapped as HTMLElement, "Tab");
    expect(document.activeElement).toBe(tab);
  });

  it("does not wrap from the document body, so blank space keeps native Tab order", async () => {
    await settingsWindow("general");
    (document.activeElement as HTMLElement).blur();
    expect(document.activeElement).toBe(document.body);
    expect(press(document.body, "Tab")).toBe(true);
    expect(document.activeElement).toBe(document.body);
  });

  it("keeps Shift+Tab in the rule sheet after a backdrop click", async () => {
    const user = userEvent.setup();
    await settingsWindow("rules");
    await user.click(screen.getByRole("button", { name: "Add Rule" }));
    const dialog = screen.getByRole("dialog", { name: "New Rule" });
    const description = within(dialog).getByRole("textbox", { name: "Description:" });
    expect(document.activeElement).toBe(description);
    await user.click(dialog.parentElement as HTMLElement);
    expect(document.activeElement).toBe(description);
    expect(press(description, "Unidentified", true, "Tab")).toBe(false);
    expect(document.activeElement).toBe(within(dialog).getByRole("button", { name: "Cancel" }));
  });

  it("does not wrap Settings' Shift+Tab if focus is on General behind an open rule sheet", async () => {
    await settingsWindow("rules");
    fireEvent.click(screen.getByRole("button", { name: "Add Rule" }));
    expect(screen.getByRole("dialog", { name: "New Rule" }).getAttribute("aria-modal")).toBe("true");
    // Put focus at the wrap boundary so only the modal guard stops the wrap.
    const general = screen.getByRole("button", { name: "General" });
    general.focus();
    expect(document.activeElement).toBe(general);
    expect(press(general, "Unidentified", true, "Tab")).toBe(true);
    expect(document.activeElement).toBe(general);
  });

  it("is opened by Ctrl+, and by the toolbar's Settings button", async () => {
    await mainWindow();
    fireEvent.keyDown(window, { key: ",", ctrlKey: true });
    await waitFor(() => expect(env.invoke).toHaveBeenCalledWith("open_settings", {}));
    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    await waitFor(() => expect(env.invoke.mock.calls.filter((call) => call[0] === "open_settings")).toHaveLength(2));
  });
});

describe("module switches", () => {
  it("focus the pane that appears with Ctrl+1 to Ctrl+4", async () => {
    const { messages } = await mainWindow();
    messages.focus();
    fireEvent.keyDown(messages, { key: "2", ctrlKey: true });
    const calendar = await screen.findByRole("region", { name: "Calendar view" });
    expect(document.activeElement).toBe(calendar);

    fireEvent.keyDown(calendar, { key: "3", ctrlKey: true });
    const contacts = await screen.findByRole("listbox", { name: "Contacts" });
    expect(document.activeElement).toBe(contacts);

    fireEvent.keyDown(contacts, { key: "4", ctrlKey: true });
    const tasks = await screen.findByRole("region", { name: "Task list" });
    expect(document.activeElement).toBe(tasks);

    fireEvent.keyDown(tasks, { key: "1", ctrlKey: true });
    const mail = await screen.findByRole("listbox", { name: "Messages" });
    await waitFor(() => expect(document.activeElement).toBe(mail));
  });

  it("leave focus in the command palette when Reminders opens an event in Calendar", async () => {
    const { messages } = await mainWindow();
    messages.focus();
    fireEvent.keyDown(messages, { key: "p", ctrlKey: true, shiftKey: true });
    const palette = screen.getByRole("dialog", { name: "Commands" });
    const command = within(palette).getByRole("combobox", { name: "Command" });
    expect(document.activeElement).toBe(command);

    const [, reveal] = env.listen.mock.calls.find(([name]) => name === "open-occurrence") as [
      string,
      (event: { payload: OccurrenceRequest }) => void,
    ];
    act(() => reveal({ payload: { eventId: 302, recurrenceId: "", date: "2026-10-08" } }));
    await screen.findByRole("region", { name: "Calendar view" });
    expect(useUI.getState().calendarSelected).toEqual({ eventId: 302, recurrenceId: "" });
    expect(document.activeElement).toBe(command);

    press(document.activeElement as HTMLElement, "Escape");
    expect(palette.isConnected).toBe(false);
  });

  it("focus the one pane a narrow window shows", async () => {
    vi.stubGlobal("matchMedia", (media: string) => ({
      matches: media === NARROW,
      media,
      addEventListener: () => {},
      removeEventListener: () => {},
    }));
    const { messages } = await mainWindow();
    messages.focus();
    fireEvent.keyDown(messages, { key: "4", ctrlKey: true });
    const tasks = await screen.findByRole("region", { name: "Task list" });
    expect(document.activeElement).toBe(tasks);
    fireEvent.keyDown(tasks, { key: "3", ctrlKey: true });
    const contacts = await screen.findByRole("listbox", { name: "Contacts" });
    expect(document.activeElement).toBe(contacts);
    fireEvent.click(await within(contacts).findByRole("option", { name: /Ann Smith/ }));
    await screen.findByRole("heading", { level: 2, name: "Ann Smith" });
    fireEvent.keyDown(window, { key: "1", ctrlKey: true });
    const mail = await screen.findByRole("listbox", { name: "Messages" });
    await waitFor(() => expect(document.activeElement).toBe(mail));
    fireEvent.keyDown(mail, { key: "3", ctrlKey: true });
    const person = await screen.findByRole("region", { name: "Contact details" });
    expect(document.activeElement).toBe(person);
  });

  it("focus the new pane when focus was on a contact's Message button", async () => {
    const { messages } = await mainWindow();
    messages.focus();
    fireEvent.keyDown(messages, { key: "3", ctrlKey: true });
    const contacts = await screen.findByRole("listbox", { name: "Contacts" });
    fireEvent.click(await within(contacts).findByRole("option", { name: /Ann Smith/ }));
    const pane = screen.getByRole("region", { name: "Contact details" });
    await within(pane).findByRole("heading", { level: 2, name: "Ann Smith" });
    const message = within(pane).getByRole("button", { name: "Message" });
    message.focus();
    expect(document.activeElement).toBe(message);
    fireEvent.keyDown(message, { key: "1", ctrlKey: true });
    const mail = await screen.findByRole("listbox", { name: "Messages" });
    await waitFor(() => expect(document.activeElement).toBe(mail));
  });

  it("save an edited task note when Ctrl+1 switches to Mail, with the keyboard on Mail's list", async () => {
    const user = userEvent.setup();
    const { mock } = await mainWindow();
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "4", ctrlKey: true });
    const list = await screen.findByRole("listbox", { name: "Today" });
    fireEvent.click(await within(list).findByRole("option", { name: /Renew the passport/ }));
    const notes = screen.getByRole("textbox", { name: "Notes" });
    await user.type(notes, "Bring both copies");
    fireEvent.keyDown(notes, { key: "1", ctrlKey: true });
    const mail = await screen.findByRole("listbox", { name: "Messages" });
    await waitFor(() =>
      expect(mock.calls.filter((call) => call.method === "tasks.update").map((call) => call.params)).toEqual([
        expect.objectContaining({ notes: expect.stringContaining("Bring both copies") }),
      ]),
    );
    expect(document.activeElement).toBe(mail);
  });

  it("leave a contact being edited as they are, with Ctrl+1 doing nothing", async () => {
    const { messages } = await mainWindow();
    messages.focus();
    fireEvent.keyDown(messages, { key: "3", ctrlKey: true });
    const contacts = await screen.findByRole("listbox", { name: "Contacts" });
    fireEvent.click(await within(contacts).findByRole("option", { name: /Ann Smith/ }));
    const pane = screen.getByRole("region", { name: "Contact details" });
    await within(pane).findByRole("heading", { level: 2, name: "Ann Smith" });
    fireEvent.click(within(pane).getByRole("button", { name: "Edit Contact" }));
    const company = within(pane).getByRole("textbox", { name: "Company" });
    fireEvent.change(company, { target: { value: "Northwind Traders" } });
    company.focus();
    fireEvent.keyDown(company, { key: "1", ctrlKey: true });
    expect(useUI.getState().module).toBe("people");
    expect(document.activeElement).toBe(company);
    expect(useUI.getState().peopleEditing).not.toBeNull();
    expect(contacts.closest("[inert]")).not.toBeNull();
  });
});
