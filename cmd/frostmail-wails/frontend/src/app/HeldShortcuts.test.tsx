import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useMail, useUI } from "../data/stores";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { useMailAction } from "./mailActions";
import { useUndo } from "./undo";

const actions = vi.hoisted(() => ({
  archive: vi.fn(),
  junk: vi.fn(),
  toggleRead: vi.fn(),
  toggleFlag: vi.fn(),
}));

vi.mock("./commands", async (importOriginal) => ({
  ...(await importOriginal<typeof import("./commands")>()),
  toggleRead: actions.toggleRead,
  toggleFlag: actions.toggleFlag,
}));

vi.mock("./mailActions", async (importOriginal) => ({
  ...(await importOriginal<typeof import("./mailActions")>()),
  runMailAction: actions.archive,
  runSpamAction: actions.junk,
}));

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  useMail.setState(useMail.getInitialState());
  useMailAction.setState(useMailAction.getInitialState());
  useUndo.setState(useUndo.getInitialState());
  for (const action of Object.values(actions)) action.mockReset().mockResolvedValue(undefined);
});

async function setup() {
  const mock = new MockTransport(mockData({ inbox: 5 }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  const list = await screen.findByRole("listbox", { name: "Messages" });
  const rows = await within(list).findAllByRole("option");
  const first = rows[0];
  if (!first) throw new Error("Expected a message row");
  fireEvent.click(first);
  await within(screen.getByRole("region", { name: "Message" })).findByRole("article");
  for (const action of Object.values(actions)) action.mockClear();
  return { list, rows };
}

const cases = [
  { name: "Archive", action: "archive", key: "a", modifiers: { ctrlKey: true, altKey: true }, pane: "list" },
  {
    name: "Junk",
    action: "junk",
    key: "j",
    modifiers: { ctrlKey: true, shiftKey: true },
    pane: "reader",
  },
  {
    name: "Read/Unread",
    action: "toggleRead",
    key: "u",
    modifiers: { ctrlKey: true, shiftKey: true },
    pane: "sidebar",
  },
  {
    name: "Flag",
    action: "toggleFlag",
    key: "l",
    modifiers: { ctrlKey: true, shiftKey: true },
    pane: "list",
  },
] as const;

it.each(cases)("$name acts once per press from the $pane and swallows repeats", async (testCase) => {
  const { list } = await setup();
  const target =
    testCase.pane === "list"
      ? list
      : testCase.pane === "reader"
        ? screen.getByRole("region", { name: "Message" })
        : screen.getByRole("tree", { name: "Mailboxes" });
  target.focus();
  expect(document.activeElement).toBe(target);
  const keyDown = (repeat: boolean) => {
    const event = new KeyboardEvent("keydown", {
      key: testCase.key,
      ...testCase.modifiers,
      repeat,
      bubbles: true,
      cancelable: true,
    });
    act(() => {
      target.dispatchEvent(event);
    });
    return event;
  };

  expect(keyDown(false).defaultPrevented).toBe(true);
  for (let repeat = 0; repeat < 3; repeat++) expect(keyDown(true).defaultPrevented).toBe(true);
  expect(actions[testCase.action]).toHaveBeenCalledTimes(1);

  fireEvent.keyUp(target, { key: testCase.key, ...testCase.modifiers });
  expect(keyDown(false).defaultPrevented).toBe(true);
  expect(keyDown(true).defaultPrevented).toBe(true);
  expect(actions[testCase.action]).toHaveBeenCalledTimes(2);
});

it("keeps repeated arrows moving through the list", async () => {
  const { list, rows } = await setup();
  const third = rows[2];
  if (!third) throw new Error("Expected three message rows");
  list.focus();
  fireEvent.keyDown(list, { key: "ArrowDown" });
  fireEvent.keyDown(list, { key: "ArrowDown", repeat: true });
  await waitFor(() => expect(useUI.getState().selected).toEqual([Number(third.dataset.messageId)]));
});
