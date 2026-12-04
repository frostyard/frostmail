// The Close of a window that has no other window button, on each platform
// (plan 0022, Phase 3, row 2c): Windows' caption button at the window's
// edge on Windows, and the window's own button elsewhere.
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { CloseButton, WINDOW_PLATFORM } from "./WindowButtons";

const OWN = "flex size-7 items-center justify-center rounded-md";

describe("CloseButton", () => {
  it("is Windows' caption button on Windows: 46 wide, the row's height, at the window's edge", () => {
    render(<CloseButton platform="windows" edge="3" className={OWN} onClose={() => {}} />);
    const close = screen.getByRole("button", { name: "Close" });
    for (const name of [
      "w-[46px]",
      "self-stretch",
      "rounded-none",
      "hover:bg-[#c42b1c]",
      "hover:text-white",
      "-mr-3",
    ]) {
      expect(close.className.split(" "), name).toContain(name);
    }
    // None of the window's own classes: 2 sizes in one list would depend on CSS order.
    expect(close.className).not.toContain("size-7");
    expect(close.className).not.toContain("rounded-md");
    expect(close.querySelector("svg")?.getAttribute("width")).toBe("16");
  });

  it("goes over the row's own padding, whichever it is", () => {
    render(<CloseButton platform="windows" edge="2" className={OWN} onClose={() => {}} />);
    const classes = screen.getByRole("button", { name: "Close" }).className.split(" ");
    expect(classes).toContain("-mr-2");
    expect(classes).not.toContain("-mr-3");
  });

  it("is the window's own button elsewhere, with its icon's size", () => {
    render(<CloseButton platform="linux" edge="3" size={14} className={OWN} onClose={() => {}} />);
    const close = screen.getByRole("button", { name: "Close" });
    expect(close.className).toBe(OWN);
    expect(close.querySelector("svg")?.getAttribute("width")).toBe("14");
  });

  it("closes on a click, and not while it is disabled", () => {
    for (const platform of ["windows", "linux"] as const) {
      const onClose = vi.fn();
      const view = render(<CloseButton platform={platform} edge="3" className={OWN} onClose={onClose} />);
      fireEvent.click(screen.getByRole("button", { name: "Close" }));
      expect(onClose).toHaveBeenCalledTimes(1);
      view.rerender(<CloseButton platform={platform} edge="3" className={OWN} onClose={onClose} disabled />);
      fireEvent.click(screen.getByRole("button", { name: "Close" }));
      expect(onClose).toHaveBeenCalledTimes(1);
      view.unmount();
    }
  });

  it("draws the window's own button with no platform prop, since a test's page is not the desktop app", () => {
    expect(WINDOW_PLATFORM).toBe("linux");
    render(<CloseButton edge="3" className={OWN} onClose={() => {}} />);
    expect(screen.getByRole("button", { name: "Close" }).className).toBe(OWN);
  });
});
