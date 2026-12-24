import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { Toolbar, type ToolbarProps } from "./Toolbar";

function toolbar(over: Partial<ToolbarProps> = {}) {
  const props: ToolbarProps = {
    sidebarWidth: 220,
    listWidth: 360,
    title: "Inbox",
    subtitle: "1,234 messages, 12 unread",
    syncing: false,
    selection: { count: 1, seen: true, flagColor: 0 },
    canArchive: true,
    moveTargets: [{ mailboxId: 1, label: "Inbox", depth: 0 }],
    maximized: false,
    search: <input aria-label="Search" />,
    onCommand: vi.fn(),
    ...over,
  };
  render(<Toolbar {...props} />);
  return props;
}

const button = (name: string) => screen.getByRole("button", { name });

describe("the search's least width beside the window controls", () => {
  // The search gives way to the To-Do Bar button, Settings and the window
  // controls, with the 4 gaps of 4 between the row's 5 parts: no width
  // pushes the window controls out of the window. No layout runs in a
  // test, so this holds the arithmetic, and a desktop run holds the result.
  const reserve = (buttons: number[], gapsInGroup: number) =>
    28 + (28 + buttons.reduce((sum, width) => sum + width, 0) + 4 * gapsInGroup) + 4 * 4;
  const slot = () => document.querySelector<HTMLElement>("[data-search-slot]")?.className.split(" ") ?? [];

  it("leaves room for the desktop's 3 buttons of 28", () => {
    toolbar();
    expect(reserve([28, 28, 28], 3)).toBe(168);
    expect(slot()).toContain("min-w-[min(120px,calc(100%_-_168px))]");
  });
});

describe("Toolbar's window controls", () => {
  it("keeps the classes it drew before, and the strip's padding", () => {
    toolbar();
    const controls = screen.getByRole("group", { name: "Window controls" });
    expect(controls.className).toBe("flex shrink-0 items-center gap-1");
    for (const name of ["Minimize", "Maximize", "Close"]) {
      const el = button(name);
      expect(el.className).toContain("size-7");
      expect(el.className).toContain("rounded-md");
      expect(controls.contains(el)).toBe(true);
    }
    const group = document.querySelector<HTMLElement>("[data-window-controls]");
    expect(group?.className).toBe("flex shrink-0 items-center gap-1");
    expect(group?.hasAttribute("data-drag-region")).toBe(true);
    const segment = document.querySelector<HTMLElement>('[data-segment="reader"]');
    expect(segment?.className).toContain("px-2");
    expect(segment?.className).not.toContain("pl-2");
  });
});
