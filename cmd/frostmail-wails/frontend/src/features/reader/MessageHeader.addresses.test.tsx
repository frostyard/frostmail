// CONTRACT TEST for task card T-0065 (docs/tasks). Do not edit.
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { Message } from "../../rpc/gen/api";
import { MessageHeader } from "./MessageHeader";

const message: Message = {
  summary: {
    id: 1,
    accountId: 1,
    mailboxIds: [1],
    threadId: 1,
    subject: "Plan",
    from: { name: "Ann Smith", address: "ann@northwind.test" },
    date: new Date(2026, 9, 7, 9, 41).toISOString(),
    preview: "",
    flags: { seen: true, flagged: false, answered: false, forwarded: false, draft: false, flagColor: 0 },
    hasAttachments: false,
    size: 1,
    threadCount: 1,
  },
  to: [
    { name: "Bob", address: "bob@x.test" },
    { name: "", address: "carol@x.test" },
    { name: "Dan", address: "dan@x.test" },
    { name: "Eve", address: "eve@x.test" },
    { name: "Fay", address: "fay@x.test" },
  ],
  cc: [{ name: "Gus", address: "gus@x.test" }],
  replyTo: [],
  messageId: "1@x",
  inReplyTo: "",
  references: [],
  listId: "",
  listUnsubscribe: "",
  parts: [],
  remoteContent: 0,
  trackersBlocked: 0,
} as unknown as Message;

describe("MessageHeader names", () => {
  it("makes the sender and recipients buttons that open the contact card", () => {
    const onAddress = vi.fn();
    render(<MessageHeader message={message} onAddress={onAddress} />);
    const sender = screen.getByRole("button", { name: /^Ann Smith, ann@northwind\.test$/ });
    expect(sender.textContent).toBe("Ann Smith");
    expect(sender.className).toContain("text-reader-sender");
    fireEvent.click(sender);
    expect(onAddress).toHaveBeenLastCalledWith({ name: "Ann Smith", address: "ann@northwind.test" }, { x: 0, y: 0 });
    for (const a of ["bob@x.test", "carol@x.test", "dan@x.test", "gus@x.test"]) {
      expect(screen.getByRole("button", { name: new RegExp(`${a}$`) })).toBeTruthy();
    }
    expect(screen.queryByRole("button", { name: /eve@x\.test$/ })).toBeNull();
    expect(screen.getByRole("button", { name: "carol@x.test" }).textContent).toBe("carol@x.test");
    const to = screen.getByRole("button", { name: /bob@x\.test$/ }).closest("div");
    expect(to?.textContent).toBe("To: Bob, carol@x.test, Dan & 2 more");
    fireEvent.click(screen.getByRole("button", { name: /gus@x\.test$/ }));
    expect(onAddress).toHaveBeenLastCalledWith({ name: "Gus", address: "gus@x.test" }, { x: 0, y: 0 });
  });

  it("starts each address button's name with its visible text", () => {
    render(<MessageHeader message={message} onAddress={vi.fn()} />);
    // The visible text must be part of the name (label-content-name-mismatch).
    const sender = screen.getByRole("button", { name: /ann@northwind\.test/ });
    expect(sender.getAttribute("aria-label")).toBe("Ann Smith, ann@northwind.test");
    // With no display name, the address is the visible text and the name.
    const carol = screen.getByRole("button", { name: "carol@x.test" });
    expect(carol.getAttribute("aria-label")).toBe("carol@x.test");
  });

  it("keeps plain text without onAddress", () => {
    render(<MessageHeader message={message} />);
    expect(screen.queryAllByRole("button")).toHaveLength(0);
    expect(screen.getByText("To: Bob, carol@x.test, Dan & 2 more")).toBeTruthy();
  });
});

describe("MessageHeader recipient expansion", () => {
  const addresses = (prefix: string, count: number) =>
    Array.from({ length: count }, (_, index) => ({
      name: `${prefix} ${index + 1}`,
      address: `${prefix.toLowerCase()}${index + 1}@x.test`,
    }));

  it("leaves three or fewer recipients as they are, with no more button", () => {
    const to = addresses("To", 3);
    const { container } = render(<MessageHeader message={{ ...message, to, cc: [] }} onAddress={vi.fn()} />);
    const line = screen.getByRole("button", { name: /to1@x\.test$/ }).parentElement;
    expect(line?.textContent).toBe("To: To 1, To 2, To 3");
    expect(line?.className).toContain("truncate");
    expect(screen.queryByRole("button", { name: /Show .* more|Show less/ })).toBeNull();
    expect(container.querySelectorAll("button")).toHaveLength(4);
  });

  it("opens all recipients of a line and folds them again", () => {
    render(<MessageHeader message={message} onAddress={vi.fn()} />);
    const more = screen.getByRole("button", { name: "Show 2 more in To" });
    expect(more.textContent).toBe("& 2 more");
    expect(more.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByRole("button", { name: /eve@x\.test$/ })).toBeNull();
    expect(screen.getByRole("button", { name: /bob@x\.test$/ })).toBeTruthy();

    fireEvent.click(more);
    const less = screen.getByRole("button", { name: "Show less in To" });
    expect(less).toBe(more);
    expect(less.textContent).toBe("Show less");
    expect(less.getAttribute("aria-expanded")).toBe("true");
    expect(less.className).toContain("print:hidden");
    for (const a of ["eve@x.test", "fay@x.test"]) {
      expect(screen.getByRole("button", { name: new RegExp(`${a}$`) })).toBeTruthy();
    }
    const line = less.parentElement;
    expect(line?.textContent).toBe("To: Bob, carol@x.test, Dan, Eve, Fay Show less");
    expect(line?.className).not.toContain("truncate");
    expect(line?.className).toContain("break-words");
    expect(line?.className).toContain("wrap-anywhere");
    expect(screen.getByRole("button", { name: /eve@x\.test$/ }).textContent).toBe("Eve,");
    expect(screen.getByRole("button", { name: /gus@x\.test$/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: /bob@x\.test$/ })).toBeTruthy();

    fireEvent.click(less);
    expect(screen.getByRole("button", { name: "Show 2 more in To" }).textContent).toBe("& 2 more");
    expect(screen.queryByRole("button", { name: /eve@x\.test$/ })).toBeNull();
  });

  it("opens To and Cc separately", () => {
    const cc = addresses("Cc", 4);
    render(<MessageHeader message={{ ...message, cc }} onAddress={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Show 2 more in To" }));
    expect(screen.getByRole("button", { name: "Show 1 more in Cc" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /cc4@x\.test$/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show 1 more in Cc" }));
    expect(screen.getByRole("button", { name: "Show less in To" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Show less in Cc" })).toBeTruthy();
    expect(screen.getByRole("button", { name: /cc4@x\.test$/ })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show less in To" }));
    expect(screen.getByRole("button", { name: "Show 2 more in To" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Show less in Cc" })).toBeTruthy();
  });

  it("opens with Enter and folds with Space without losing focus in the standalone header", async () => {
    const user = userEvent.setup();
    render(<MessageHeader message={message} onAddress={vi.fn()} />);
    const sender = screen.getByRole("button", { name: /^Ann Smith/ });
    sender.focus();
    await user.tab();
    await user.tab();
    await user.tab();
    await user.tab();
    const more = screen.getByRole("button", { name: "Show 2 more in To" });
    expect(document.activeElement).toBe(more);

    await user.keyboard("{Enter}");
    const less = screen.getByRole("button", { name: "Show less in To" });
    expect(less.getAttribute("aria-expanded")).toBe("true");
    expect(document.activeElement).toBe(less);
    expect(screen.getByRole("button", { name: /eve@x\.test$/ })).toBeTruthy();

    await user.keyboard(" ");
    const folded = screen.getByRole("button", { name: "Show 2 more in To" });
    expect(folded).toBe(more);
    expect(folded.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(folded);
  });

  it("keeps the more button outside the truncated addresses when folded", () => {
    const to = addresses("A very long recipient name", 5);
    render(<MessageHeader message={{ ...message, to, cc: [] }} onAddress={vi.fn()} />);
    const more = screen.getByRole("button", { name: "Show 2 more in To" });
    expect(more.closest(".truncate, .overflow-hidden")).toBeNull();
    expect(more.className).toContain("shrink-0");
    const first = screen.getByRole("button", { name: /a very long recipient name 1/i });
    const clipped = first.closest(".truncate");
    expect(clipped).not.toBeNull();
    expect(clipped?.contains(more)).toBe(false);
    expect(clipped?.textContent).toBe(
      "To: A very long recipient name 1, A very long recipient name 2, A very long recipient name 3",
    );
    const line = more.parentElement;
    expect(line?.textContent).toBe(`${clipped?.textContent} & 2 more`);
    expect(line?.className).toContain("flex");
    expect(line?.className).toContain("min-w-0");
  });

  it("folds and unfolds with Enter and Space after a click, keeping focus and letting no shortcut see them", async () => {
    const user = userEvent.setup();
    const seen: string[] = [];
    const onKey = (event: KeyboardEvent) => seen.push(event.key);
    window.addEventListener("keydown", onKey);
    try {
      render(<MessageHeader message={message} onAddress={vi.fn()} />);
      const more = screen.getByRole("button", { name: "Show 2 more in To" });
      await user.click(more);
      expect(document.activeElement).toBe(more);
      expect(more.getAttribute("aria-expanded")).toBe("true");

      await user.keyboard("{Enter}");
      expect(document.activeElement).toBe(more);
      expect(more.getAttribute("aria-expanded")).toBe("false");
      expect(screen.queryByRole("button", { name: /eve@x\.test$/ })).toBeNull();

      await user.keyboard(" ");
      expect(document.activeElement).toBe(more);
      expect(more.getAttribute("aria-expanded")).toBe("true");
      expect(screen.getByRole("button", { name: /eve@x\.test$/ })).toBeTruthy();
      expect(seen).toEqual([]);
    } finally {
      window.removeEventListener("keydown", onKey);
    }
  });

  it("keeps single-key shortcuts bubbling like the address buttons", () => {
    const seen: string[] = [];
    const onKey = (event: KeyboardEvent) => seen.push(event.key);
    window.addEventListener("keydown", onKey);
    try {
      render(<MessageHeader message={message} onAddress={vi.fn()} />);
      const sender = screen.getByRole("button", { name: /^Ann Smith/ });
      sender.focus();
      fireEvent.keyDown(sender, { key: "a" });
      const more = screen.getByRole("button", { name: "Show 2 more in To" });
      more.focus();
      fireEvent.keyDown(more, { key: "a" });
      expect(seen).toEqual(["a", "a"]);
    } finally {
      window.removeEventListener("keydown", onKey);
    }
  });

  it("starts another message folded but keeps the same message open on update", () => {
    const { rerender } = render(<MessageHeader message={message} onAddress={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Show 2 more in To" }));
    expect(screen.getByRole("button", { name: "Show less in To" })).toBeTruthy();

    rerender(<MessageHeader message={{ ...message, cc: [...message.cc] }} onAddress={vi.fn()} />);
    expect(screen.getByRole("button", { name: "Show less in To" })).toBeTruthy();

    rerender(<MessageHeader message={{ ...message, summary: { ...message.summary, id: 2 } }} onAddress={vi.fn()} />);
    expect(screen.getByRole("button", { name: "Show 2 more in To" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /eve@x\.test$/ })).toBeNull();
  });

  it("shows 200 recipients in a wrapped header with the date and menu", () => {
    const to = addresses("Person", 200);
    const onMore = vi.fn();
    render(<MessageHeader message={{ ...message, to }} onAddress={vi.fn()} onMore={onMore} />);
    const more = screen.getByRole("button", { name: "Show 197 more in To" });
    fireEvent.click(more);
    const line = screen.getByRole("button", { name: "Show less in To" }).parentElement;
    expect(line?.className).toContain("break-words");
    expect(line?.className).not.toContain("truncate");
    expect(within(line as HTMLElement).getAllByRole("button")).toHaveLength(201);
    expect(screen.getByRole("button", { name: /person200@x\.test$/ })).toBeTruthy();
    expect(screen.getByText(/2026/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "More Actions" })).toBeTruthy();
  });

  it("shows a repeated address twice without a key warning", () => {
    const to = [
      { name: "Eve", address: "eve@x.test" },
      { name: "Eve", address: "eve@x.test" },
      ...addresses("Other", 3),
    ];
    const problems = vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      render(<MessageHeader message={{ ...message, to }} onAddress={vi.fn()} />);
      fireEvent.click(screen.getByRole("button", { name: "Show 2 more in To" }));
      expect(screen.getAllByRole("button", { name: "Eve, eve@x.test" })).toHaveLength(2);
      expect(problems.mock.calls.some((args) => String(args[0]).includes("same key"))).toBe(false);
    } finally {
      problems.mockRestore();
    }
  });
});
