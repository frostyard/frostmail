// The Text size row of the General pane (docs/specs/settings-ui.md; P-957):
// the desktop app's alone, after List preview.
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { Settings } from "../../rpc/gen/api";
import { GeneralPane } from "./GeneralPane";

const settings = (over: Partial<Settings> = {}) =>
  ({ flagNames: ["", "", "", "", "", "", ""], blockAction: "mark", ...over }) as unknown as Settings;

describe("GeneralPane's Text size", () => {
  it("is not shown outside the desktop app", () => {
    render(<GeneralPane settings={settings()} onChange={() => {}} />);
    expect(screen.queryByRole("combobox", { name: "Text size:" })).toBeNull();
  });

  it("shows the user's choice, Default when there is none, and saves a change", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const { rerender } = render(<GeneralPane settings={settings()} onChange={onChange} textSize />);
    const row = screen.getByRole("combobox", { name: "Text size:" }) as HTMLSelectElement;
    expect(row.value).toBe("default");
    expect([...row.options].map((o) => o.textContent)).toEqual(["Smaller", "Default", "Larger", "Largest"]);
    await user.selectOptions(row, "Largest");
    expect(onChange).toHaveBeenCalledExactlyOnceWith({ textSize: "largest" });
    rerender(<GeneralPane settings={settings({ textSize: "larger" })} onChange={onChange} textSize />);
    expect(row.value).toBe("larger");
  });

  it("is off while the window has no settings", () => {
    render(<GeneralPane settings={null} onChange={() => {}} textSize />);
    expect((screen.getByRole("combobox", { name: "Text size:" }) as HTMLSelectElement).disabled).toBe(true);
  });
});
