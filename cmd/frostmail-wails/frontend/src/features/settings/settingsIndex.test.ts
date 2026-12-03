import { describe, expect, it } from "vitest";

import { SETTINGS_PANES, type SettingsPane } from "../../app/settingsPane";
import { locateSetting, SETTINGS, searchSettings } from "./settingsIndex";

const labels = (query: string, panes: readonly SettingsPane[] = SETTINGS_PANES) =>
  searchSettings(query, panes).map((e) => e.label);

describe("the settings search", () => {
  it("finds a setting by the start of its words, in any order", () => {
    expect(labels("size")).toEqual(["Text size"]);
    expect(labels("size text")).toEqual(["Text size"]);
    // A word 2 settings have finds both, in the panes' order.
    expect(labels("text")).toEqual(["Text size", "Snippets"]);
    expect(labels("undo")).toEqual(["Undo send delay"]);
    expect(labels("UNDO SE")).toEqual(["Undo send delay"]);
  });

  it("finds a setting by a word that is not on its row, and by its pane's name", () => {
    expect(labels("font")).toEqual(["Text size"]);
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

  it("leaves out the settings of a pane the window does not have", () => {
    const browser = SETTINGS_PANES.filter((pane) => pane !== "server");
    expect(labels("lodge")).toEqual(["Server: this computer or lodge"]);
    expect(labels("lodge", browser)).toEqual([]);
  });

  it("names only panes that exist, and no setting twice", () => {
    for (const entry of SETTINGS) expect(SETTINGS_PANES).toContain(entry.pane);
    const keys = SETTINGS.map((e) => `${e.pane}:${e.label}`);
    expect(new Set(keys).size).toBe(keys.length);
  });

  it("locates a setting's row by its label, with the control to focus", () => {
    document.body.innerHTML = `
      <div id="pane">
        <label for="a">Undo send delay:</label><select id="a"></select>
        <label for="b">Text size:</label><select id="b"></select>
        <h2>Google Client</h2>
        <p>A long paragraph that begins with Text size but is far too long to be the label of a row in the pane.</p>
      </div>`;
    const pane = document.getElementById("pane") as HTMLElement;
    const found = locateSetting(pane, "Text size");
    expect(found?.show.textContent).toBe("Text size:");
    expect(found?.focus?.id).toBe("b");
    expect(locateSetting(pane, "Google Client")?.focus).toBeNull();
    expect(locateSetting(pane, "No such row")).toBeNull();
    document.body.innerHTML = "";
  });
});
