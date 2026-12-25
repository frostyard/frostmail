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

it.each([false, true])("keeps the open reader when the selected draft is saved (late copy: %s)", async (late) => {
  const { mock, copy, saved } = setup();
  const threadId = 501;
  const delivered = (id: number, subject: string): MockMessage => {
    const item = copy(id, subject, subject);
    return {
      ...item,
      html: "",
      text: `${subject} full body`,
      summary: {
        ...item.summary,
        threadId,
        preview: `${subject} preview`,
        mailboxIds: [FIXTURE.sent],
        flags: { ...item.summary.flags, draft: false },
      },
    };
  };
  const sent = delivered(40, "Delivered message");
  const unread = delivered(41, "Other delivered message");
  act(() => {
    mock.update([saved.summary.id], (m) => {
      m.summary.threadId = threadId;
    });
    mock.add([sent, unread]);
  });
  fireEvent.click(await screen.findByRole("option", { name: /Save the date/ }));
  const draft = within(await screen.findByRole("article", { name: "Draft: Save the date" }));
  await draft.findByRole("button", { name: "More Actions" }); // selected draft starts expanded
  const collapsed = (await screen.findByText(sent.summary.preview)).closest("button");
  if (!collapsed) throw new Error("delivered message should start collapsed");
  fireEvent.click(collapsed);
  const retained = await screen.findByRole("article", { name: sent.summary.subject });
  await within(retained).findByText(sent.text);

  // A separate delivered message was marked unread after the draft opened.
  await act(async () => mock.call("message.setFlags", { ids: [unread.summary.id], changes: { seen: false } }));
  const writes = () => mock.calls.filter((call) => call.method === "message.setFlags").length;
  const before = writes();
  if (late) vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
  await act(async () => mock.remove([saved.summary.id]));
  if (late) {
    await act(async () => vi.advanceTimersByTimeAsync(1000));
    expect(screen.getByText("No Message Selected")).toBeTruthy();
    vi.useRealTimers();
  }
  expect(retained.isConnected).toBe(true);
  const replacement = copy(99, "Save the revised date", "saturday");
  replacement.summary.threadId = threadId;
  replacement.html = "";
  replacement.text = "Updated draft body after saving";
  act(() => mock.add([replacement]));
  const fresh = within(await screen.findByRole("article", { name: "Draft: Save the revised date" }));
  await fresh.findByText(replacement.text);
  expect(writes()).toBe(before);
  expect(mock.message(unread.summary.id)?.summary.flags.seen).toBe(false);
  expect(screen.getByRole("article", { name: sent.summary.subject })).toBe(retained);
  expect(screen.queryByRole("article", { name: unread.summary.subject })).toBeNull();
});
