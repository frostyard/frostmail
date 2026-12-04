// The compose window's window buttons on each platform (plan 0022, Phase 3,
// row 2c): Windows' 3 caption buttons on Windows, the bar's height at the
// window's edge, in place of the desktop's layout.
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ComposeToolbar, type ComposeToolbarProps } from "./ComposeToolbar";

function toolbar(over: Partial<ComposeToolbarProps> = {}) {
  const props: ComposeToolbarProps = {
    subject: "Lunch",
    canSend: true,
    formatBarShown: false,
    maximized: false,
    onCommand: vi.fn(),
    ...over,
  };
  render(<ComposeToolbar {...props} />);
  return props;
}

const button = (name: string) => screen.getByRole("button", { name });
const names = () => screen.getAllByRole("button").map((b) => b.getAttribute("aria-label"));

describe("ComposeToolbar's window buttons on Windows", () => {
  it("draws Windows' 3 caption buttons, once each, after the draft's actions", () => {
    toolbar({ platform: "windows" });
    expect(names().slice(-4)).toEqual(["Delete Draft", "Minimize", "Maximize", "Close"]);
    const controls = screen.getByRole("group", { name: "Window controls" });
    for (const name of ["Minimize", "Maximize", "Close"]) {
      expect(controls.contains(button(name))).toBe(true);
      expect(button(name).className).toContain("w-[46px]");
    }
    // The bar's full height, to the window's edge over the bar's padding.
    expect(controls.className.split(" ")).toEqual(expect.arrayContaining(["self-stretch", "-mr-2"]));
  });

  it("asks for each window command", () => {
    const props = toolbar({ platform: "windows" });
    fireEvent.click(button("Minimize"));
    fireEvent.click(button("Maximize"));
    fireEvent.click(button("Close"));
    expect(vi.mocked(props.onCommand).mock.calls.map((call) => call[0])).toEqual([
      "minimize",
      "toggleMaximize",
      "close",
    ]);
  });

  it("shows Restore while the window is maximized", () => {
    toolbar({ platform: "windows", maximized: true });
    expect(button("Restore")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Maximize" })).toBeNull();
  });

  it("keeps the page's Close alone where the window is not the desktop app's", () => {
    toolbar({ platform: "windows", windowControls: false });
    expect(screen.queryByRole("group", { name: "Window controls" })).toBeNull();
    expect(names().slice(-2)).toEqual(["Delete Draft", "Close"]);
    expect(button("Close").className).not.toContain("w-[46px]");
  });
});

describe("ComposeToolbar's window buttons elsewhere", () => {
  it("draws the desktop's layout, with no caption buttons", () => {
    toolbar({ platform: "linux" });
    expect(screen.queryByRole("group", { name: "Window controls" })).toBeNull();
    expect(names().slice(-3)).toEqual(["Minimize", "Maximize", "Close"]);
    for (const name of ["Minimize", "Maximize", "Close"]) expect(button(name).className).not.toContain("w-[46px]");
  });

  it("is what no platform prop draws, since a test's page is not the desktop app", () => {
    toolbar();
    expect(screen.queryByRole("group", { name: "Window controls" })).toBeNull();
  });
});
