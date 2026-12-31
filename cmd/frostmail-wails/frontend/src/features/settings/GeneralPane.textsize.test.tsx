// The General pane’s desktop text appearance rows (docs/specs/settings-ui.md; P-957).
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

describe("GeneralPane's Reading font", () => {
  it("shows Default and saves System or Serif", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const { rerender } = render(<GeneralPane settings={settings()} onChange={onChange} textSize />);
    const row = screen.getByRole("combobox", { name: "Reading font:" }) as HTMLSelectElement;
    expect([...row.options].map((o) => o.textContent)).toEqual(["Default", "System", "Serif"]);
    expect(row.value).toBe("default");
    await user.selectOptions(row, "serif");
    expect(onChange).toHaveBeenCalledExactlyOnceWith({ readingFont: "serif" });
    rerender(<GeneralPane settings={settings({ readingFont: "system" })} onChange={onChange} textSize />);
    expect(row.value).toBe("system");
  });

  it("is not shown outside the desktop app or while settings are off", () => {
    const { rerender } = render(<GeneralPane settings={settings()} onChange={() => {}} />);
    expect(screen.queryByRole("combobox", { name: "Reading font:" })).toBeNull();
    rerender(<GeneralPane settings={null} onChange={() => {}} textSize />);
    expect((screen.getByRole("combobox", { name: "Reading font:" }) as HTMLSelectElement).disabled).toBe(true);
  });
});

describe("GeneralPane's fixed-width font preference", () => {
  const name = "Use a fixed-width font for plain-text messages";
  const checkbox = () => screen.getByRole<HTMLInputElement>("checkbox", { name });

  it("is not shown outside the desktop app", () => {
    render(<GeneralPane settings={settings()} onChange={() => {}} />);
    expect(screen.queryByRole("checkbox", { name })).toBeNull();
  });

  it("is unchecked for an older daemon that omits the setting and for an explicit false", () => {
    const onChange = vi.fn();
    const { rerender } = render(<GeneralPane settings={settings()} onChange={onChange} textSize />);
    expect(checkbox().checked).toBe(false);
    expect(checkbox().disabled).toBe(false);
    rerender(<GeneralPane settings={settings({ plainTextFixedWidth: false })} onChange={onChange} textSize />);
    expect(checkbox().checked).toBe(false);
    expect(onChange).not.toHaveBeenCalled();
  });

  it("edits only the fixed-width preference and shows the saved choice", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const { rerender } = render(
      <GeneralPane settings={settings({ plainTextFixedWidth: false })} onChange={onChange} textSize />,
    );
    await user.click(checkbox());
    expect(onChange).toHaveBeenNthCalledWith(1, { plainTextFixedWidth: true });
    rerender(<GeneralPane settings={settings({ plainTextFixedWidth: true })} onChange={onChange} textSize />);
    expect(checkbox().checked).toBe(true);
    await user.click(checkbox());
    expect(onChange).toHaveBeenNthCalledWith(2, { plainTextFixedWidth: false });
  });
});
