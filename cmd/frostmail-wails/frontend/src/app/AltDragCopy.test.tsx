// Failed or unconfirmed Alt-drag copies show the mail action toast, as moves do.
import { createEvent, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useMail, useUI } from "../data/stores";
import { ErrorCode, type MessageCopyParams } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { CodeNotConnected, RPCError } from "../rpc/session";
import { MainWindow } from "./MainWindow";
import { useMailAction } from "./mailActions";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  useMail.setState({ vips: [], settings: null, smarts: [], rules: [] });
  useMailAction.setState(useMailAction.getInitialState());
});

/** transfer is a DataTransfer that keeps what dragstart puts in it. */
function transfer() {
  const data = new Map<string, string>();
  return {
    get types() {
      return [...data.keys()];
    },
    setData: vi.fn((type: string, value: string) => void data.set(type, value)),
    getData: (type: string) => data.get(type) ?? "",
    dropEffect: "none",
    effectAllowed: "all",
  };
}

const rows = () => within(screen.getByRole("listbox", { name: "Messages" })).queryAllByRole("option");
const target = (id: number) =>
  screen
    .getByRole("tree", { name: "Mailboxes" })
    .querySelector<HTMLElement>(`[data-key="mailbox:${id}"]`) as HTMLElement;
const idOf = (row: HTMLElement) => Number(row.getAttribute("data-message-id"));

/** dropAlt drops with Alt held, which the test DOM's DragEvent does not take in its init. */
function dropAlt(el: HTMLElement, dataTransfer: unknown) {
  const event = createEvent.drop(el, { dataTransfer });
  Object.defineProperty(event, "altKey", { value: true });
  fireEvent(el, event);
}

/** setup renders the main window; onCopy may replace message.copy's answer. */
async function setup(onCopy?: (params: MessageCopyParams, mock: MockTransport) => unknown) {
  const data = mockData({ inbox: 10, now: new Date("2026-10-08T12:00:00Z") });
  const mock = new MockTransport(data);
  const seen: string[] = [];
  if (onCopy) {
    const call = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
      seen.push(method);
      if (method !== "message.copy") return call(method, params);
      mock.calls.push({ method, params });
      const failure = onCopy(params as MessageCopyParams, mock);
      if (failure !== undefined) throw failure;
      return null as never;
    });
  }
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await waitFor(() => expect(rows().length).toBeGreaterThanOrEqual(2));
  seen.length = 0;
  const calls = (method: string) => mock.calls.filter((c) => c.method === method).map((c) => c.params);
  return { mock, calls, seen };
}

/** dragOne Alt-drags the first message row onto the Archive mailbox. */
function dragOne() {
  const dt = transfer();
  const row = rows()[0] as HTMLElement;
  fireEvent.dragStart(row, { dataTransfer: dt });
  fireEvent.dragOver(target(FIXTURE.archive), { dataTransfer: dt });
  dropAlt(target(FIXTURE.archive), dt);
  return row;
}

it("shows a refused Alt-drag copy", async () => {
  const { mock, calls } = await setup(() => new RPCError(ErrorCode.invalidParams, "only labels can be copied into"));
  const row = dragOne();
  const subject = mock.message(idOf(row))?.summary.subject ?? "";
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toContain("Could not copy 1 message.");
  expect(alert.textContent).toContain(subject);
  expect(alert.textContent).toContain("The action was not applied.");
  expect(calls("message.copy")).toEqual([{ ids: [idOf(row)], mailboxId: FIXTURE.archive }]);
  expect(calls("message.move")).toEqual([]);
  expect(mock.message(idOf(row))?.summary.mailboxIds).toContain(FIXTURE.inbox);
  expect(mock.message(idOf(row))?.summary.mailboxIds).not.toContain(FIXTURE.archive);
});

it("does not word a lost copy answer as a refusal", async () => {
  const { calls } = await setup(() => new RPCError(CodeNotConnected, "the connection closed"));
  dragOne();
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toContain("The copy was not confirmed; check the destination.");
  expect(alert.textContent).toContain("The result could not be verified.");
  expect(alert.textContent).not.toContain("Could not copy");
  expect(alert.textContent).not.toContain("was not applied");
  expect(calls("message.copy")).toHaveLength(1);
});

it("keeps a successful Alt-drag copy silent", async () => {
  const { calls } = await setup();
  const row = dragOne();
  await waitFor(() => expect(calls("message.copy")).toEqual([{ ids: [idOf(row)], mailboxId: FIXTURE.archive }]));
  expect(useMailAction.getState().notice).toBeNull();
  expect(screen.queryByRole("alert")).toBeNull();
});

it("reports an unconfirmed copy when the connection closes before the stored copy can be checked", async () => {
  const { seen } = await setup(({ ids, mailboxId }, mock) => {
    for (const id of ids) {
      const message = mock.message(id);
      if (message) message.summary = { ...message.summary, mailboxIds: [...message.summary.mailboxIds, mailboxId] };
    }
    mock.close("the connection closed after the copy was stored");
    return new RPCError(CodeNotConnected, "the connection closed after the copy was stored");
  });
  dragOne();
  await waitFor(() =>
    expect(useMailAction.getState().notice?.text).toBe("The copy was not confirmed; check the destination."),
  );
  expect(useMailAction.getState().notice?.problems).toEqual([
    { row: expect.objectContaining({ id: expect.any(Number) }), reason: "The result could not be verified." },
  ]);
  expect(seen).toContain("message.summaries");
});

it("shows a refused Copy to from the list menu", async () => {
  const { calls } = await setup(() => new RPCError(ErrorCode.invalidParams, "only labels can be copied into"));
  fireEvent.contextMenu(rows()[0] as HTMLElement, { clientX: 50, clientY: 50 });
  fireEvent.click(within(await screen.findByRole("menu")).getByRole("menuitem", { name: /Copy to/ }));
  const menus = await waitFor(() => {
    const all = screen.getAllByRole("menu");
    expect(all).toHaveLength(2);
    return all;
  });
  fireEvent.click(within(menus[1] as HTMLElement).getByRole("menuitem", { name: "Receipts" }));
  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toContain("Could not copy 1 message.");
  expect(alert.textContent).toContain("The action was not applied.");
  expect(calls("message.copy")).toHaveLength(1);
});
