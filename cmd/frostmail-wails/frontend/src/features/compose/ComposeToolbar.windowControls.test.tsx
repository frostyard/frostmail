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

describe("ComposeToolbar's window buttons", () => {
  it("draws the desktop's layout", () => {
    toolbar();
    expect(screen.queryByRole("group", { name: "Window controls" })).toBeNull();
    expect(names().slice(-3)).toEqual(["Minimize", "Maximize", "Close"]);
  });

  it("keeps Close alone in the browser", () => {
    const props = toolbar({ windowControls: false });
    expect(names().slice(-2)).toEqual(["Delete Draft", "Close"]);
    fireEvent.click(button("Close"));
    expect(props.onCommand).toHaveBeenCalledWith("close");
  });
});
