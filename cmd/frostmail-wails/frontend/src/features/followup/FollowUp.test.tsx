import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { Address, Awaiting, AwaitingThread, MessageSummary } from "../../rpc/gen/api";
import { FollowUpSection } from "./FollowUp";

const ann: Address = { name: "Ann Smith", address: "ann.smith@northwind.test" };
const bob: Address = { name: "Bob Okafor", address: "bob.okafor@acme.test" };
const carol: Address = { name: "Carol", address: "carol@vertex.test" };
const dmitri: Address = { name: "Dmitri", address: "dmitri@frostyard.test" };

function summary(id: number, subject: string, over: Partial<MessageSummary> = {}): MessageSummary {
  return {
    id,
    accountId: 1,
    mailboxIds: [3],
    threadId: id,
    subject,
    from: { name: "Test One", address: "test1@mailtest.test" },
    date: "2026-10-04T12:00:00Z",
    preview: "",
    flags: { seen: true, flagged: false, answered: false, forwarded: false, draft: false, flagColor: 0 },
    hasAttachments: false,
    size: 2000,
    threadCount: 1,
    ...over,
  };
}

function awaitingThread(over: Partial<AwaitingThread> = {}): AwaitingThread {
  return {
    threadId: 1,
    accountId: 1,
    message: summary(1, "Offsite plan"),
    recipients: [ann],
    recipientCount: 1,
    vip: false,
    waitingDays: 1,
    ...over,
  };
}

function awaiting(threads: AwaitingThread[], total = threads.length): Awaiting {
  return { total, threads };
}

function show(threads: AwaitingThread[], total = threads.length) {
  const actions = { onOpen: vi.fn(), onDismiss: vi.fn(), onContextMenu: vi.fn(), onLeave: vi.fn() };
  const view = render(<FollowUpSection awaiting={awaiting(threads, total)} {...actions} />);
  const rerender = (next: AwaitingThread[]) =>
    view.rerender(<FollowUpSection awaiting={awaiting(next)} {...actions} />);
  return { ...view, ...actions, rerender };
}

function row(text: string): HTMLElement {
  const el = screen.getByText(text).closest("li")?.querySelector("button");
  if (!el) throw new Error(`no row with ${text}`);
  return el;
}

describe("FollowUpSection", () => {
  it("renders nothing while the threads load, and when none wait", () => {
    const none = { onOpen: () => {}, onDismiss: () => {}, onContextMenu: () => {}, onLeave: () => {} };
    const { container, rerender } = render(<FollowUpSection awaiting={undefined} {...none} />);
    expect(container.innerHTML).toBe("");
    rerender(<FollowUpSection awaiting={awaiting([])} {...none} />);
    expect(container.innerHTML).toBe("");
    expect(screen.queryByRole("region", { name: "Follow Up" })).toBeNull();
  });

  it("is a labeled section with a collapsible header", () => {
    show([awaitingThread()]);
    const section = screen.getByRole("region", { name: "Follow Up" });
    const header = within(section).getByRole("button", { name: "Follow Up" });
    expect(header.className).toContain("h-[26px]");
    expect(header.className).toContain("text-sidebar-section");
    expect(header.className).toContain("text-secondary");
    expect(header.getAttribute("title")).toBe("Sent mail with no reply for 3 days or more");
    expect(header.getAttribute("aria-expanded")).toBe("true");
    expect(within(section).getAllByRole("listitem")).toHaveLength(1);

    fireEvent.click(header);
    expect(header.getAttribute("aria-expanded")).toBe("false");
    expect(within(section).queryAllByRole("listitem")).toHaveLength(0);

    fireEvent.click(header);
    expect(within(section).getAllByRole("listitem")).toHaveLength(1);
  });

  it("shows each thread's subject and its recipients, counting the rest", () => {
    show([
      awaitingThread({ threadId: 1, message: summary(1, "Offsite plan"), recipients: [ann], recipientCount: 1 }),
      awaitingThread({
        threadId: 2,
        message: summary(2, "Signed contract"),
        recipients: [ann, bob, carol, dmitri],
        recipientCount: 6,
      }),
    ]);
    const first = row("Offsite plan");
    expect(within(first).getByText("To: Ann Smith").className).toContain("text-secondary");
    expect(within(row("Signed contract")).getByText("To: Ann Smith, Bob Okafor & 4 more")).toBeTruthy();
  });

  it("says how long each thread has waited, in days", () => {
    show([
      awaitingThread({ threadId: 1, message: summary(1, "One day"), waitingDays: 1 }),
      awaitingThread({ threadId: 2, message: summary(2, "Four days"), waitingDays: 4 }),
    ]);
    expect(within(row("One day")).getByText("Waiting 1 day")).toBeTruthy();
    expect(within(row("Four days")).getByText("Waiting 4 days")).toBeTruthy();
  });

  it("marks a thread with a VIP recipient", () => {
    show([
      awaitingThread({ threadId: 1, message: summary(1, "Plain") }),
      awaitingThread({ threadId: 2, message: summary(2, "Important"), vip: true }),
    ]);
    expect(within(row("Important")).getByLabelText("VIP")).toBeTruthy();
    expect(within(row("Plain")).queryByLabelText("VIP")).toBeNull();
  });

  it("states the count when more wait than it lists", () => {
    const many = Array.from({ length: 25 }, (_, index) =>
      awaitingThread({ threadId: index + 1, message: summary(index + 1, `Thread ${index + 1}`) }),
    );
    const { unmount } = show(many, 40);
    expect(screen.getByText("Showing 25 of 40")).toBeTruthy();
    unmount();

    show([awaitingThread()], 1);
    expect(screen.queryByText(/^Showing /)).toBeNull();
  });

  it("opens a thread when its row is clicked", () => {
    const thread = awaitingThread({ threadId: 7, message: summary(7, "Offsite plan"), waitingDays: 3 });
    const { onOpen } = show([thread]);
    fireEvent.click(row("Offsite plan"));
    expect(onOpen).toHaveBeenCalledWith(thread);
  });

  it("dismisses a thread by a button named after its subject, without opening it", () => {
    const thread = awaitingThread({ threadId: 7, message: summary(7, "Offsite plan") });
    const { onOpen, onDismiss } = show([thread, awaitingThread({ threadId: 8, message: summary(8, " ") })]);
    expect(screen.getByRole("button", { name: "Dismiss “(No Subject)”" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Dismiss “Offsite plan”" }));
    expect(onDismiss.mock.calls).toEqual([[thread]]);
    expect(onOpen).not.toHaveBeenCalled();
  });

  it("asks for a row's menu on right click, the Menu key and Shift+F10", () => {
    const thread = awaitingThread({ threadId: 7, message: summary(7, "Offsite plan") });
    const { onContextMenu } = show([thread]);
    fireEvent.contextMenu(row("Offsite plan"), { clientX: 30, clientY: 40 });
    expect(onContextMenu.mock.calls).toEqual([[thread, 30, 40]]);
    fireEvent.keyDown(row("Offsite plan"), { key: "ContextMenu" });
    fireEvent.keyDown(row("Offsite plan"), { key: "F10", shiftKey: true });
    expect(onContextMenu).toHaveBeenCalledTimes(3);
    fireEvent.keyDown(row("Offsite plan"), { key: "F10" });
    expect(onContextMenu).toHaveBeenCalledTimes(3);
  });

  it("moves by the arrow keys among the rows and to their Dismiss buttons", () => {
    const { onLeave } = show(
      [1, 2].map((id) => awaitingThread({ threadId: id, message: summary(id, `Thread ${id}`) })),
    );
    const press = (key: string) => fireEvent.keyDown(document.activeElement as Element, { key });
    row("Thread 1").focus();
    press("ArrowRight");
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Dismiss “Thread 1”" }));
    press("ArrowLeft");
    expect(document.activeElement).toBe(row("Thread 1"));
    press("ArrowDown");
    press("ArrowDown");
    expect(document.activeElement).toBe(row("Thread 2"));
    press("ArrowUp");
    expect(onLeave).not.toHaveBeenCalled();
    press("ArrowUp");
    expect(onLeave).toHaveBeenCalledTimes(1);
  });

  it("goes from the heading to the first row, once the section is open", () => {
    const { onLeave } = show(
      [1, 2].map((id) => awaitingThread({ threadId: id, message: summary(id, `Thread ${id}`) })),
    );
    const press = (key: string) => fireEvent.keyDown(document.activeElement as Element, { key });
    const header = screen.getByRole("button", { name: "Follow Up" });
    header.focus();
    fireEvent.click(header);
    press("ArrowDown");
    expect(document.activeElement).toBe(header);
    press("ArrowUp");
    expect(onLeave).toHaveBeenCalledTimes(1);
    header.focus();
    fireEvent.click(header);
    press("ArrowDown");
    expect(document.activeElement).toBe(row("Thread 1"));
  });

  it("hands the focus to a neighbor when the focused row goes, and only then", () => {
    const [a, b, c] = [1, 2, 3].map((id) => awaitingThread({ threadId: id, message: summary(id, `Thread ${id}`) }));
    if (!a || !b || !c) throw new Error("no threads");
    const { rerender } = show([a, b, c]);
    rerender([a, b]);
    expect(document.activeElement).toBe(document.body);
    screen.getByRole("button", { name: "Dismiss “Thread 1”" }).focus();
    rerender([b]);
    expect(document.activeElement).toBe(row("Thread 2"));
  });
});
