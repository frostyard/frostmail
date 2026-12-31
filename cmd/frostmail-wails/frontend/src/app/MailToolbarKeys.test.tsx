import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";
import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { useUndo } from "./undo";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  useUndo.setState(useUndo.getInitialState());
});

async function setup() {
  const mock = new MockTransport(mockData({ inbox: 15 }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const list = await screen.findByRole("listbox", { name: "Messages" });
  const [first, second] = await within(list).findAllByRole("option");
  if (!first || !second) throw new Error("Expected at least two message rows");
  const ids = [Number(first.dataset.messageId), Number(second.dataset.messageId)] as const;
  fireEvent.click(first);
  const toolbar = within(screen.getByRole("group", { name: "Message Actions" }));
  const button = (name: string) => toolbar.getByRole<HTMLButtonElement>("button", { name });
  const writes = () => mock.calls.filter((c) => c.method === "message.move" || c.method === "message.delete");
  const trashed = (id: number) => mock.message(id)?.summary.mailboxIds.includes(FIXTURE.trash);
  return { ids, button, writes, trashed, list, mock };
}

const activate = (target: HTMLElement, key: string) => {
  fireEvent.keyDown(target, { key });
  fireEvent.keyUp(target, { key });
};

describe("Mail toolbar keyboard scope", () => {
  it("does not turn an Enter release into a press on a newly selected message", async () => {
    const { ids, button, writes, trashed } = await setup();
    const trash = button("Delete");
    trash.focus();
    fireEvent.keyDown(trash, { key: "Enter" });
    act(() => useUI.getState().select([ids[1]], ids[1]));
    await act(async () => fireEvent.keyUp(trash, { key: "Enter" }));
    expect(writes()).toEqual([]);
    expect(trashed(ids[0])).toBe(false);
    expect(trashed(ids[1])).toBe(false);
    activate(trash, "Enter");
    await waitFor(() => expect(trashed(ids[1])).toBe(true));
    expect(trashed(ids[0])).toBe(false);
  });

  it("does not let Ctrl+A or Delete in a page menu reach the mailbox", async () => {
    const { button, ids, list, writes, trashed } = await setup();
    // Keep the list as the last pane. This also exercises the menu event
    // itself, not just events the menu already handles and cancels.
    list.focus();
    fireEvent.click(button("Move"));
    const menu = await screen.findByRole("menu");
    await act(async () => {
      fireEvent.keyDown(menu, { key: "a", ctrlKey: true });
      fireEvent.keyDown(menu, { key: "Delete" });
    });
    expect(useUI.getState().selected).toEqual([ids[0]]);
    expect(writes()).toEqual([]);
    fireEvent.keyDown(menu, { key: "Escape" });
    expect(screen.queryByRole("menu")).toBeNull();
    fireEvent.keyDown(list, { key: "Delete" });
    await waitFor(() => expect(trashed(ids[0])).toBe(true));
    expect(trashed(ids[1])).toBe(false);
  });

  it("returns pointer Delete to the list without arming the next message", async () => {
    const { ids, button, trashed, list } = await setup();
    const trash = button("Delete");
    trash.focus();
    fireEvent.click(trash, { detail: 1 });
    await waitFor(() => expect(useUI.getState().selected).toEqual([ids[1]]));
    await act(async () => {
      const target = document.activeElement as HTMLElement;
      for (const key of [" ", "Enter", "Delete"]) {
        fireEvent.keyDown(target, { key });
        fireEvent.keyDown(target, { key, repeat: true });
        fireEvent.keyUp(target, { key });
      }
    });
    expect(trashed(ids[0])).toBe(true);
    expect(trashed(ids[1])).toBe(false);
    expect(document.activeElement).toBe(list);
    fireEvent.keyDown(list, { key: "Delete" });
    expect(trashed(ids[1])).toBe(false);
    fireEvent.keyUp(list, { key: "Delete" });
    await waitFor(() => expect(trashed(ids[1])).toBe(true));
  });

  it("undoes pointer Delete with Ctrl+Z from the reader it returned to", async () => {
    const { ids, button, trashed, mock } = await setup();
    const reader = screen.getByRole("region", { name: "Message" });
    reader.focus();
    const trash = button("Delete");
    trash.focus();
    fireEvent.click(trash, { detail: 1 });
    await waitFor(() => expect(useUndo.getState().entries).toHaveLength(1));
    expect(trashed(ids[0])).toBe(true);
    expect(document.activeElement).toBe(reader);
    fireEvent.keyDown(reader, { key: "z", ctrlKey: true });
    await waitFor(() => expect(mock.message(ids[0])?.summary.mailboxIds).toEqual([FIXTURE.inbox]));
    expect(mock.message(ids[1])?.summary.mailboxIds).toEqual([FIXTURE.inbox]);
  });

  it("lets ordinary toolbar buttons take Enter and Space but not list shortcuts", async () => {
    const { ids, writes } = await setup();
    const scope = new AbortController();
    onTestFinished(() => scope.abort());
    const windowKeyDown = vi.fn();
    window.addEventListener("keydown", windowKeyDown, { signal: scope.signal });
    for (const name of ["Get Mail", "To-Do Bar"]) {
      const control = screen.getByRole("button", { name });
      control.focus();
      // happy-dom doesn't generate button clicks from real keyboard input.
      expect(fireEvent.keyDown(control, { key: "Enter" })).toBe(true);
      expect(fireEvent.keyDown(control, { key: " " })).toBe(true);
      windowKeyDown.mockClear();
      // Get Mail keeps native activation without reaching the window's
      // page-up handler; for To-Do Bar the window cancels Shift+Space.
      const getMail = name === "Get Mail";
      expect(fireEvent.keyDown(control, { key: " ", shiftKey: true })).toBe(getMail);
      expect(windowKeyDown).toHaveBeenCalledTimes(getMail ? 0 : 1);
      expect(fireEvent.keyDown(control, { key: "Delete" })).toBe(false);
      expect(fireEvent.keyDown(control, { key: "a", ctrlKey: true })).toBe(false);
      expect(useUI.getState().selected).toEqual([ids[0]]);
      expect(writes()).toEqual([]);
    }
  });

  it("returns a clicked Move menu to the sidebar when it closes", async () => {
    const { button, ids, mock } = await setup();
    const sidebar = screen.getByRole("tree", { name: "Mailboxes" });
    sidebar.focus();
    const move = button("Move");
    move.focus();
    fireEvent.click(move, { detail: 1 });
    const menu = await screen.findByRole("menu");
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Archive" }));
    await waitFor(() => expect(mock.message(ids[0])?.summary.mailboxIds).toEqual([FIXTURE.archive]));
    expect(document.activeElement).toBe(sidebar);
  });

  it("returns a pointer sidebar toggle to the list if it hides the last-used pane", async () => {
    const { ids, list, writes } = await setup();
    screen.getByRole("tree", { name: "Mailboxes" }).focus();
    const toggle = screen.getByRole("button", { name: "Toggle Sidebar" });
    toggle.focus();
    fireEvent.click(toggle, { detail: 1 });
    expect(screen.queryByRole("tree", { name: "Mailboxes" })).toBeNull();
    expect(document.activeElement).toBe(list);
    fireEvent.keyDown(list, { key: "Delete" });
    fireEvent.keyDown(list, { key: "Delete", repeat: true });
    await act(async () => fireEvent.keyUp(list, { key: "Delete" }));
    expect(writes()).toEqual([]);
    expect(useUI.getState().selected).toEqual([ids[0]]);
  });

  it("falls back to the list if the last-used sidebar was hidden", async () => {
    const { list, button, ids, mock } = await setup();
    screen.getByRole("tree", { name: "Mailboxes" }).focus();
    fireEvent.click(screen.getByRole("button", { name: "Toggle Sidebar" }));
    expect(screen.queryByRole("tree", { name: "Mailboxes" })).toBeNull();
    const archive = button("Archive");
    archive.focus();
    fireEvent.click(archive, { detail: 1 });
    await waitFor(() => expect(mock.message(ids[0])?.summary.mailboxIds).toEqual([FIXTURE.archive]));
    expect(document.activeElement).toBe(list);
  });

  it("focuses search with Ctrl+Alt+F from the focused Get Mail button", async () => {
    await setup();
    const getMail = screen.getByRole("button", { name: "Get Mail" });
    getMail.focus();
    fireEvent.click(getMail);
    expect(document.activeElement).toBe(getMail);
    fireEvent.keyDown(getMail, { key: "f", ctrlKey: true, altKey: true });
    expect(document.activeElement).toBe(screen.getByRole("searchbox", { name: "Search" }));
  });

  it("discards a Move menu answer after the selection has changed", async () => {
    const { ids, button, writes } = await setup();
    fireEvent.click(button("Move"));
    const menu = await screen.findByRole("menu");
    act(() => useUI.getState().select([ids[1]], ids[1]));
    await act(async () => fireEvent.click(within(menu).getByRole("menuitem", { name: "Archive" })));
    expect(writes()).toEqual([]);
    fireEvent.click(button("Move"));
    fireEvent.click(within(await screen.findByRole("menu")).getByRole("menuitem", { name: "Archive" }));
    await waitFor(() => expect(writes()).toHaveLength(1));
  });
});
