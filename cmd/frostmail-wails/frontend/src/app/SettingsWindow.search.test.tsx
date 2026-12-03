// The settings search against the panes as they are: every setting it finds
// has a row in its pane, and choosing the result shows that row and puts the
// keyboard in its control.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { locateSetting, SETTINGS, type SettingEntry, searchSettings } from "../features/settings/settingsIndex";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { SettingsWindow } from "./SettingsWindow";
import { SETTINGS_PANES, useSettingsPane } from "./settingsPane";

// The rows the window scrolls to, in order.
let shown: Element[] = [];
const scrollIntoView = Element.prototype.scrollIntoView;

beforeEach(() => {
  shown = [];
  Element.prototype.scrollIntoView = function (this: Element) {
    shown.push(this);
  };
  useSettingsPane.getState().setPane("accounts");
});

afterEach(() => {
  Element.prototype.scrollIntoView = scrollIntoView;
  vi.restoreAllMocks();
});

async function setup() {
  const mock = new MockTransport(mockData({ inbox: 1, now: new Date("2026-10-07T12:00:00Z") }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <SettingsWindow />
    </Session>,
  );
  await screen.findByRole("navigation", { name: "Accounts" });
  await waitFor(() => expect((screen.getByLabelText("Email Address:") as HTMLInputElement).value).not.toBe(""));
  return mock;
}

/** choose types a setting's label into the search and presses its result. */
function choose(entry: SettingEntry) {
  const field = screen.getByRole("combobox", { name: "Search Settings" });
  fireEvent.change(field, { target: { value: entry.label } });
  const option = screen.getAllByRole("option").find((o) => o.textContent?.startsWith(entry.label));
  if (!option) throw new Error(`the search does not list ${entry.label}`);
  fireEvent.mouseDown(option);
  fireEvent.click(option);
}

describe("the settings search, in the window", () => {
  it("goes to the row of every setting it finds, in the pane as it is", async () => {
    await setup();
    // A browser's window with accounts: no Server pane, no text size, no tray.
    const facts = { desktop: false, tray: false, accounts: 2 };
    const panes = SETTINGS_PANES.filter((pane) => pane !== "server");
    const found = SETTINGS.filter((entry) => searchSettings(entry.label, panes, facts).includes(entry));
    // The window's own search lists the same settings: it is given the same facts.
    expect(found.length).toBeGreaterThan(15);
    for (const entry of found) {
      const before = shown.length;
      choose(entry);
      await waitFor(() => expect(shown.length, entry.label).toBeGreaterThan(before));
      const row = shown.at(-1) as Element;
      expect(entry.targets, entry.label).toContain(row.getAttribute("data-setting"));
      expect(useSettingsPane.getState().pane, entry.label).toBe(entry.pane);
      // The row is in the pane that shows, and the keyboard is in its control
      // when it has one that takes it.
      expect(document.body.contains(row), entry.label).toBe(true);
      const control = locateSetting(document.body, entry.targets)?.focus ?? null;
      if (control !== null) expect(document.activeElement, entry.label).toBe(control);
    }
  });

  it("does not list what this window does not show", async () => {
    await setup();
    const field = screen.getByRole("combobox", { name: "Search Settings" });
    // A browser's window has no text size row, no tray row and no Server pane.
    for (const words of ["text size", "tray", "lodge"]) {
      fireEvent.change(field, { target: { value: words } });
      expect(screen.getByText("No setting matches"), words).toBeTruthy();
    }
    // The password account's form has a Password row, which the result goes to.
    const password = SETTINGS.find((entry) => entry.label === "Password and sign-in") as SettingEntry;
    choose(password);
    await waitFor(() => expect(shown.at(-1)?.getAttribute("data-setting")).toBe("account-password"));
    expect((document.activeElement as HTMLElement).id).toBe("account-password");
  });
});
