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
