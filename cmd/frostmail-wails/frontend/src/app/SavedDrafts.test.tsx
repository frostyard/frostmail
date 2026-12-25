import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { type MockMessage, MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

beforeEach(() => useUI.setState(useUI.getInitialState()));
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

function setup() {
  const data = mockData({ inbox: 2 });
  const seed = data.messages[0];
  if (!seed) throw new Error("no fixture message");
  const copy = (id: number, subject: string, key: string, editable = true): MockMessage => ({
    ...seed,
    summary: {
      ...seed.summary,
      id,
      threadId: 0,
      mailboxIds: [FIXTURE.drafts],
      flags: { ...seed.summary.flags, draft: true, seen: true },
      editableDraft: editable,
      draftMessageId: `${key}@drafts.test`,
      subject,
    },
  });
  const saved = copy(10, "Save the date", "saturday");
  const other = copy(11, "Different draft", "sunday");
  const queued = copy(12, "Tuesday schedule", "tuesday", false);
  const mock = new MockTransport({ ...data, messages: [saved, other, queued] });
  useUI.getState().setSource({ kind: "mailbox", mailboxId: FIXTURE.drafts });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  return { mock, copy, saved, other, queued };
}

it("opens editable Drafts rows by double-click and Enter and explains why queued rows cannot open", async () => {
  const { mock, saved } = setup();
  const open = vi.spyOn(window, "open").mockReturnValue(null);
  const row = await screen.findByRole("option", { name: /Save the date/ });
  const list = screen.getByRole("listbox", { name: "Messages" });
  fireEvent.dblClick(row);
  await waitFor(() => expect(open).toHaveBeenCalledOnce());
  fireEvent.click(row);
  act(() => list.focus());
  fireEvent.keyDown(list, { key: "Enter" });
  await waitFor(() => expect(open).toHaveBeenCalledTimes(2));

  const queued = screen.getByRole("option", { name: /Tuesday schedule/ });
  expect(within(queued).getByText("Draft")).toBeTruthy();
  fireEvent.dblClick(queued);
  const notice = await screen.findByRole("alertdialog", { name: "Could not open draft" });
  expect(within(notice).getByText(/choose Edit in Send Later or Outbox/)).toBeTruthy();
  fireEvent.click(within(notice).getByRole("button", { name: "OK" }));
  fireEvent.click(queued);
  act(() => list.focus());
  fireEvent.keyDown(list, { key: "Enter" });
  await screen.findByRole("alertdialog", { name: "Could not open draft" });
  expect(open).toHaveBeenCalledTimes(2);
  expect(mock.calls.filter((c) => c.method === "draft.open").map((c) => c.params)).toEqual([
    { messageId: saved.summary.id },
    { messageId: saved.summary.id },
  ]);
});

it("keeps the selection on the same draft after its saved copy is replaced", async () => {
  const { mock, copy, saved, other } = setup();
  const row = await screen.findByRole("option", { name: /Save the date/ });
  fireEvent.click(row);
  await screen.findByRole("article", { name: "Draft: Save the date" });
  act(() => mock.remove([saved.summary.id]));
  await waitFor(() => expect(screen.queryByRole("option", { name: /Save the date/ })).toBeNull());
  expect(useUI.getState().selected).not.toContain(other.summary.id);
  expect(screen.queryByText("No Message Selected")).toBeNull();
  const replacement = copy(99, "Save the revised date", "saturday");
  act(() => mock.add([replacement]));
  await screen.findByRole("option", { name: /Save the revised date/, selected: true });
  await screen.findByRole("article", { name: "Draft: Save the revised date" });
  expect(useUI.getState().selected).toEqual([replacement.summary.id]);
});

it("does not take the selection back after the user chooses another row while the copy is missing", async () => {
  const { mock, copy, saved, other } = setup();
  fireEvent.click(await screen.findByRole("option", { name: /Save the date/ }));
  act(() => mock.remove([saved.summary.id]));
  fireEvent.click(await screen.findByRole("option", { name: /Different draft/ }));
  act(() => mock.add([copy(99, "Save the revised date", "saturday")]));
  await screen.findByRole("option", { name: /Save the revised date/, selected: false });
  expect(useUI.getState().selected).toEqual([other.summary.id]);
});

it("ignores a delivered match and can follow a late replacement after clearing the missing row", async () => {
  const { mock, copy, saved } = setup();
  fireEvent.click(await screen.findByRole("option", { name: /Save the date/ }));
  await screen.findByRole("article", { name: "Draft: Save the date" });
  const sent = copy(98, "Already sent", "saturday");
  sent.summary.flags.draft = false;
  sent.summary.mailboxIds = [FIXTURE.sent];
  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
  await act(async () => {
    mock.add([sent]);
    mock.remove([saved.summary.id]);
  });
  await act(async () => vi.advanceTimersByTimeAsync(1000));
  expect(screen.getByText("No Message Selected")).toBeTruthy();
  vi.useRealTimers();
  act(() => mock.add([copy(99, "Save the revised date", "saturday")]));
  await screen.findByRole("option", { name: /Save the revised date/, selected: true });
  await screen.findByRole("article", { name: "Draft: Save the revised date" });
});
