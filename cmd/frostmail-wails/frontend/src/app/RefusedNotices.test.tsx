import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { expect, it } from "vitest";

import { Session } from "../data/session";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { RefusedNotices } from "./RefusedNotices";

it("shows and dismisses a refused queued mail change", async () => {
  const mock = new MockTransport(mockData({ inbox: 5 }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <div>Mail ready</div>
      <RefusedNotices />
    </Session>,
  );
  await screen.findByText("Mail ready");
  await act(async () => {
    mock.emit({ event: "message.refused", data: { accountId: 1 } });
  });
  const notice = await screen.findByText(/mail change could not be safely applied or confirmed/);
  fireEvent.click(within(notice.closest("output") as HTMLElement).getByRole("button", { name: "Dismiss" }));
  expect(screen.queryByText(/mail change could not be safely applied or confirmed/)).toBeNull();
});
