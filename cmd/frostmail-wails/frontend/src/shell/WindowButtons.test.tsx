import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { CloseButton } from "./WindowButtons";

const OWN = "flex size-7 items-center justify-center rounded-md";

describe("CloseButton", () => {
  it("is the window's own button, with its icon's size", () => {
    render(<CloseButton size={14} className={OWN} onClose={() => {}} />);
    const close = screen.getByRole("button", { name: "Close" });
    expect(close.className).toBe(OWN);
    expect(close.querySelector("svg")?.getAttribute("width")).toBe("14");
  });

  it("closes on a click, and not while it is disabled", () => {
    const onClose = vi.fn();
    const view = render(<CloseButton className={OWN} onClose={onClose} />);
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(onClose).toHaveBeenCalledTimes(1);
    view.rerender(<CloseButton className={OWN} onClose={onClose} disabled />);
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
