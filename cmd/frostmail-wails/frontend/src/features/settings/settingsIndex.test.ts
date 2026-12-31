import { describe, expect, it } from "vitest";

import { SETTINGS_PANES, type SettingsPane } from "../../app/settingsPane";
import { locateSetting, SETTINGS, type SettingsFacts, searchSettings } from "./settingsIndex";

/** A desktop app with an account and a hosted tray shows every setting. */
const ALL: SettingsFacts = { desktop: true, tray: true, accounts: 1 };

const labels = (query: string, panes: readonly SettingsPane[] = SETTINGS_PANES, facts: SettingsFacts = ALL) =>
  searchSettings(query, panes, facts).map((e) => e.label);

// Every pane's source, to hold each entry's marks to the rows that carry them.
const SOURCES = Object.values(import.meta.glob("./*.tsx", { query: "?raw", import: "default", eager: true })).join(
  "\n",
);

describe("the settings search", () => {
  it("finds a setting by the start of its words, in any order", () => {
    expect(labels("size")).toEqual(["Text size"]);
    expect(labels("size text")).toEqual(["Text size"]);
    // A word shared by settings finds them in the panes' order.
    expect(labels("text")).toEqual(["Text size", "Use a fixed-width font for plain-text messages", "Snippets"]);
    expect(labels("undo")).toEqual(["Undo send delay"]);
    expect(labels("UNDO SE")).toEqual(["Undo send delay"]);
  });

  it("finds a setting by a word that is not on its row, and by its pane's name", () => {
    expect(labels("font")).toEqual(["Text size", "Reading font", "Use a fixed-width font for plain-text messages"]);
    expect(labels("monospace")).toEqual(["Use a fixed-width font for plain-text messages"]);
    expect(labels("tray")).toEqual(["Keep Frostmail in the tray"]);
    expect(labels("microsoft client")).toEqual(["Microsoft sign-in client"]);
    expect(labels("sign-in").sort()).toEqual(
      ["Google sign-in client", "Microsoft sign-in client", "Password and sign-in"].sort(),
    );
  });

  it("finds nothing for no words, for words in the middle of a word, and for a word no setting has", () => {
    expect(labels("")).toEqual([]);
    expect(labels("  ")).toEqual([]);
    expect(labels("ize")).toEqual([]);
    expect(labels("quux")).toEqual([]);
    expect(labels("size quux")).toEqual([]);
  });

  it("has no setting for a remote Frostmail server", () => {
    expect(labels("lodge")).toEqual([]);
  });

  it("names only panes that exist, and no setting twice", () => {
    for (const entry of SETTINGS) expect(SETTINGS_PANES).toContain(entry.pane);
    const keys = SETTINGS.map((e) => `${e.pane}:${e.label}`);
    expect(new Set(keys).size).toBe(keys.length);
  });

  it("leaves out a setting the window does not show now", () => {
    // The text size is the desktop app's, the tray row needs a tray, and an
    // account's sync window, erasing and signature need an account.
    expect(labels("text size", SETTINGS_PANES, { ...ALL, desktop: false })).toEqual([]);
    expect(labels("monospace", SETTINGS_PANES, { ...ALL, desktop: false })).toEqual([]);
    expect(labels("tray", SETTINGS_PANES, { ...ALL, tray: false })).toEqual([]);
    const none = { ...ALL, accounts: 0 };
    expect(labels("keep mail", SETTINGS_PANES, none)).toEqual([]);
    expect(labels("erase", SETTINGS_PANES, none)).toEqual([]);
    expect(labels("reply-to", SETTINGS_PANES, none)).toEqual([]);
    expect(labels("signatures", SETTINGS_PANES, none)).toEqual([]);
    // The add form still has its rows.
    expect(labels("email", SETTINGS_PANES, none)).toEqual(["Email address"]);
    expect(labels("password", SETTINGS_PANES, none)).toEqual(["Password and sign-in"]);
  });

  it("gives every setting a row to go to, and every mark is on a row of a pane", () => {
    for (const entry of SETTINGS) {
      expect(entry.targets.length, entry.label).toBeGreaterThan(0);
      for (const target of entry.targets) {
        // The sign-in clients' forms write their mark from the provider's name.
        const written = target.startsWith("oauth-")
          ? "data-setting={`oauth-$".concat("{provider}`}")
          : `data-setting="${target}"`;
        expect(SOURCES.includes(written), `${entry.label}: ${target}`).toBe(true);
      }
    }
  });

  it("locates a setting's row by its mark, in the order given, with the control to focus", () => {
    document.body.innerHTML = `
      <div id="pane">
        <label for="a" data-setting="undo-delay">Undo send delay:</label><select id="a"></select>
        <label for="b" data-setting="text-size">Text size:</label><select id="b"></select>
        <label for="k" data-setting="account-kind">Account Type:</label><select id="k" disabled></select>
        <div data-setting="flag-names"><span>Red</span><input id="c"></div>
        <button id="d" data-setting="identity-add">Add</button>
        <span data-setting="blocked-senders">Blocked senders:</span>
        <div data-setting="account-sign-in"><button id="e">Sign In…</button></div>
        <p>Text size is also a word of this paragraph, which marks no row.</p>
      </div>`;
    const pane = document.getElementById("pane") as HTMLElement;
    const found = locateSetting(pane, ["text-size"]);
    expect(found?.show.textContent).toBe("Text size:");
    expect(found?.focus?.id).toBe("b");
    // A mark on a group goes to its first control, and one on a control to it.
    expect(locateSetting(pane, ["flag-names"])?.focus?.id).toBe("c");
    expect(locateSetting(pane, ["identity-add"])?.focus?.id).toBe("d");
    // A row with no control is shown, with nothing to focus, and so is one whose control is disabled.
    expect(locateSetting(pane, ["blocked-senders"])).toMatchObject({ focus: null });
    expect(locateSetting(pane, ["account-kind"])).toMatchObject({ focus: null });
    // The first mark the pane has is the row: this account signs in with its provider.
    expect(locateSetting(pane, ["account-password", "account-sign-in"])?.focus?.id).toBe("e");
    expect(locateSetting(pane, ["no-such-row"])).toBeNull();
    document.body.innerHTML = "";
  });
});
