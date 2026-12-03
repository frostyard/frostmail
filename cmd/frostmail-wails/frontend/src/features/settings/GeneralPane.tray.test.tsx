// The close-to-tray choice in the General pane (ADR-0060): the desktop
// app's alone, shown while a panel hosts the tray icon.
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { GeneralPane } from "./GeneralPane";

const LABEL = "Keep Frostmail in the tray";

describe("GeneralPane's close-to-tray choice", () => {
  it("is not shown outside the desktop app", () => {
    render(<GeneralPane settings={null} onChange={() => {}} />);
    expect(screen.queryByRole("checkbox", { name: LABEL })).toBeNull();
  });

  it("is not shown when no panel hosts the tray icon and the choice is off", () => {
    render(<GeneralPane settings={null} onChange={() => {}} tray={{ on: false, hosted: false, onChange: () => {} }} />);
    expect(screen.queryByRole("checkbox", { name: LABEL })).toBeNull();
  });

  it("shows the choice and passes a change on", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<GeneralPane settings={null} onChange={() => {}} tray={{ on: false, hosted: true, onChange }} />);
    const box = screen.getByRole("checkbox", { name: LABEL }) as HTMLInputElement;
    expect(box.checked).toBe(false);
    await user.click(box);
    expect(onChange).toHaveBeenCalledExactlyOnceWith(true);
  });

  it("stays, to be turned off, when the choice is on and no panel hosts the icon", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<GeneralPane settings={null} onChange={() => {}} tray={{ on: true, hosted: false, onChange }} />);
    const box = screen.getByRole("checkbox", { name: /Keep Frostmail in the tray/ }) as HTMLInputElement;
    expect(box.checked).toBe(true);
    expect(screen.getByText("(no panel shows the tray icon now)")).toBeTruthy();
    await user.click(box);
    expect(onChange).toHaveBeenCalledExactlyOnceWith(false);
  });
});
