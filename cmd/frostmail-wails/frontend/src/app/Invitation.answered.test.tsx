// Reopening the mail an invitation was answered in (docs/specs/pim-ui.md).
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

it("shows the answer when the mail is opened again, and drops it after Undo Send", async () => {
  const data = mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z"), invitation: true });
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("tree", { name: "Mailboxes" });
  const idOf = (subject: string) => {
    const found = data.messages.find((m) => m.summary.subject === subject);
    if (!found) throw new Error(`no ${subject}`);
    return found.summary.id;
  };
  const open = (id: number) => act(() => useUI.getState().select([id], id));
  const invitation = idOf("Invitation: Lunch with Ann");
  open(invitation);
  const card = await screen.findByRole("region", { name: "Invitation" });
  expect(within(card).queryByText(/^You accepted on /)).toBeNull();
  fireEvent.click(within(card).getByRole("button", { name: "Accept" }));
  await screen.findByText(/^You accepted on October 8/);

  open(idOf("Re: Offsite plan"));
  await waitFor(() => expect(screen.queryByRole("region", { name: "Invitation" })).toBeNull());
  open(invitation);
  await screen.findByText(/^You accepted on October 8/);

  // maild leaves an undone answer out, and says only that the reply went.
  const kept = data.calendar?.invitations?.find((inv) => inv.messageId === invitation);
  if (!kept) throw new Error("no invitation");
  delete kept.answered;
  act(() =>
    mock.emit({
      event: "outbox.changed",
      data: { id: 1, accountId: FIXTURE.accountId, state: "queued", deleted: true },
    }),
  );
  await waitFor(() => expect(screen.queryByText(/^You accepted on /)).toBeNull());
});
