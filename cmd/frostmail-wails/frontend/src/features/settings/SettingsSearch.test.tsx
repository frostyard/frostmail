import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { SETTINGS_PANES } from "../../app/settingsPane";
import { SettingsSearch } from "./SettingsSearch";

function setup() {
  const onChoose = vi.fn();
  render(
    <SettingsSearch panes={SETTINGS_PANES} facts={{ desktop: true, tray: true, accounts: 1 }} onChoose={onChoose} />,
  );
  const field = screen.getByRole("combobox", { name: "Search Settings" }) as HTMLInputElement;
  return { onChoose, field };
}

describe("SettingsSearch", () => {
  it("lists the settings the words find, with each one's pane, and goes to the one chosen with Enter", async () => {
    const user = userEvent.setup();
    const { onChoose, field } = setup();
    expect(screen.queryByRole("listbox")).toBeNull();
    await user.type(field, "blocked");
    const options = screen.getAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Blocked mailGeneral", "Blocked sendersGeneral"]);
    await user.keyboard("{ArrowDown}{Enter}");
    expect(onChoose).toHaveBeenCalledTimes(1);
    expect(onChoose.mock.calls[0]?.[0]).toMatchObject({ label: "Blocked senders", pane: "general" });
    // The field is ready for the next search.
    expect(field.value).toBe("");
    expect(screen.queryByRole("listbox")).toBeNull();
  });

  it("goes to a result on a press of it", async () => {
    const user = userEvent.setup();
    const { onChoose, field } = setup();
    await user.type(field, "microsoft");
    await user.click(screen.getByRole("option", { name: /Microsoft sign-in client/ }));
    expect(onChoose.mock.calls[0]?.[0]).toMatchObject({ pane: "signin", targets: ["oauth-microsoft"] });
  });

  it("says when no setting matches, chooses nothing then, and clears with Escape", async () => {
    const user = userEvent.setup();
    const { onChoose, field } = setup();
    await user.type(field, "quux");
    expect(screen.getByText("No setting matches")).toBeTruthy();
    await user.keyboard("{Enter}");
    expect(onChoose).not.toHaveBeenCalled();
    await user.keyboard("{Escape}");
    expect(field.value).toBe("");
    expect(screen.queryByText("No setting matches")).toBeNull();
  });
});
