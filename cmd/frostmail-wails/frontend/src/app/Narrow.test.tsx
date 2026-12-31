// The narrow window's Mail (docs/specs/ui.md, Narrow windows): one pane
// at a time, Back between them, and the message bar.
import { readFileSync } from "node:fs";

import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { NARROW, narrowPane } from "./narrow";

function stubWidth(narrow: boolean) {
  vi.stubGlobal("matchMedia", (media: string) => ({
    matches: narrow && media === NARROW,
    media,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
}

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

async function setup(narrow = true, singleInbox = false) {
  stubWidth(narrow);
  const data = mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") });
  if (singleInbox) {
    const first = data.messages.find((message) => message.summary.mailboxIds.includes(FIXTURE.inbox));
    data.messages = data.messages.filter(
      (message) => message === first || !message.summary.mailboxIds.includes(FIXTURE.inbox),
    );
  }
  const mock = new MockTransport(data);
  const { container } = render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const list = await screen.findByRole("listbox", { name: "Messages" });
  const row = await waitFor(() => {
    const r = within(list).queryAllByRole("option")[0];
    if (!r) throw new Error("no rows yet");
    return r;
  });
  const pane = () => container.querySelector("[data-narrow-pane]")?.getAttribute("data-narrow-pane");
  const calls = (method: string) => mock.calls.filter((c) => c.method === method).map((c) => c.params);
  return { list, row, pane, calls };
}

describe("narrowPane", () => {
  it("shows Mailboxes when asked, else the message when one is selected, else the list", () => {
    expect(narrowPane(true, [4])).toBe("mailboxes");
    expect(narrowPane(false, [4])).toBe("reader");
    expect(narrowPane(false, [])).toBe("list");
    expect(narrowPane(false, [4, 5])).toBe("list");
  });

  it("is the query the imported narrow variant uses", () => {
    const entry = readFileSync("src/styles/app.css", "utf8");
    expect(entry).toContain('@import "../ui/theme.css";');
    const theme = readFileSync("src/ui/theme.css", "utf8");
    expect(theme).toContain(`@custom-variant narrow (@media ${NARROW});`);
  });
});

describe("a narrow window's Mail", () => {
  it("shows a message in place of the list, with the message bar, and Back returns to the list", async () => {
    const { list, row, pane, calls } = await setup();
    expect(pane()).toBe("list");
    expect(screen.queryByRole("toolbar", { name: "Message Actions" })).toBeNull();
    expect(screen.queryByRole("separator", { name: "Resize message list" })).toBeNull();
    fireEvent.click(row);
    await waitFor(() => expect(pane()).toBe("reader"));
    expect(list.closest("[inert]")).not.toBeNull();
    const bar = screen.getByRole("toolbar", { name: "Message Actions" });
    const id = Number(row.getAttribute("data-message-id"));
    fireEvent.click(within(bar).getByRole("button", { name: "Delete" }));
    await waitFor(() =>
      expect(calls("message.delete")).toEqual([
        { ids: [1, id], fromMailboxId: FIXTURE.inbox, expectedTrashId: FIXTURE.trash },
      ]),
    );
    useUI.getState().select([id], id);
    await waitFor(() => expect(pane()).toBe("reader"));
    fireEvent.click(screen.getByRole("button", { name: "Back to All Inboxes" }));
    expect(useUI.getState().selected).toEqual([]);
    expect(pane()).toBe("list");
    expect(list.closest("[inert]")).toBeNull();
  });

  it("returns a pointer action to the visible pane, including when the last message is gone", async () => {
    const { list, row, pane } = await setup(true, true);
    fireEvent.click(row);
    await waitFor(() => expect(pane()).toBe("reader"));
    const reader = screen.getByRole("region", { name: "Message" });
    const bar = within(screen.getByRole("toolbar", { name: "Message Actions" }));
    const mark = bar.getByRole("button", { name: /^Mark as / });
    mark.focus();
    fireEvent.click(mark, { detail: 1 });
    expect(document.activeElement).toBe(reader);
    const trash = bar.getByRole("button", { name: "Delete" });
    trash.focus();
    fireEvent.click(trash, { detail: 1 });
    await waitFor(() => expect(pane()).toBe("list"));
    expect(document.activeElement).toBe(list);
  });

  it("shows Mailboxes, with the module tabs rather than the sidebar's bar, until a mailbox is chosen", async () => {
    const { pane } = await setup();
    fireEvent.click(screen.getByRole("button", { name: "Back to Mailboxes" }));
    expect(pane()).toBe("mailboxes");
    const toolbar = screen.getByRole("toolbar", { name: "Toolbar" });
    expect(within(toolbar).getByText("Mailboxes")).toBeTruthy();
    expect(within(toolbar).getByRole("button", { name: "Get Mail" })).toBeTruthy();
    expect(screen.getAllByRole("toolbar", { name: "Modules" })).toHaveLength(1);
    const inbox = await screen.findAllByRole("treeitem", { name: /^Inbox/ });
    fireEvent.click(inbox[0] as HTMLElement);
    expect(useUI.getState().mailboxesOpen).toBe(false);
    expect(pane()).toBe("list");
    expect(screen.getByRole("button", { name: "Back to Mailboxes" })).toBeTruthy();
  });

  it("moves between the modules with the tabs at its foot, which the message bar replaces", async () => {
    await setup();
    const tabs = () => screen.getByRole("toolbar", { name: "Modules" });
    expect(
      within(tabs())
        .getAllByRole("button")
        .map((b) => b.getAttribute("aria-label")),
    ).toEqual(["Mail", "Calendar", "People", "Tasks"]);
    for (const module of ["Calendar", "People", "Tasks", "Mail"] as const) {
      fireEvent.click(within(tabs()).getByRole("button", { name: module }));
      expect(useUI.getState().module).toBe(module.toLowerCase());
      expect(screen.getAllByRole("toolbar", { name: "Modules" })).toHaveLength(1);
      // Each module opens a level down from its sidebar's pane, which Back reaches.
      expect(screen.getByRole("button", { name: /^Back to/ })).toBeTruthy();
    }
    fireEvent.click(screen.getByRole("button", { name: "Back to Mailboxes" }));
    expect(tabs()).toBeTruthy();
    fireEvent.click((await screen.findAllByRole("treeitem", { name: /^Inbox/ }))[0] as HTMLElement);
    const list = await screen.findByRole("listbox", { name: "Messages" });
    fireEvent.click(await waitFor(() => within(list).getAllByRole("option")[0] as HTMLElement));
    await waitFor(() => expect(screen.getByRole("toolbar", { name: "Message Actions" })).toBeTruthy());
    expect(screen.queryByRole("toolbar", { name: "Modules" })).toBeNull();
  });

  it("keeps the panes side by side in a wide window", async () => {
    const { pane } = await setup(false);
    expect(pane()).toBeUndefined();
    expect(screen.getByRole("separator", { name: "Resize message list" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Back to Mailboxes" })).toBeNull();
  });
});
