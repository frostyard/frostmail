import { render, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { mockData } from "../../rpc/mock/fixture";
import { MessageRow } from "./MessageRow";

it("shows a saved Draft row without a sender, contact photo, VIP, unread dot or conversation badge", () => {
  const message = mockData({ inbox: 2 }).messages[0]?.summary;
  if (!message) throw new Error("no fixture message");
  const draft = {
    ...message,
    id: -1,
    subject: "Reply in progress",
    threadCount: 4,
    threadUnread: 3,
    from: { name: "Draft Sender", address: "draft-sender@mailtest.test" },
    flags: { ...message.flags, seen: false, draft: true, answered: true, forwarded: true },
  };
  const props = {
    selected: false,
    focused: false,
    showThreadCount: true,
    vip: true,
    photo: "/portrait.png",
    now: new Date(message.date),
    onSelect: vi.fn(),
    onContextMenu: vi.fn(),
  };
  const { getByRole, rerender } = render(<MessageRow {...props} message={draft} />);
  const row = within(getByRole("option", { name: /Draft.*Reply in progress/ }));
  expect(row.getByText("Draft")).toBeTruthy();
  expect(row.queryByText("Draft Sender")).toBeNull();
  for (const name of ["VIP", "Unread", "4 messages"]) expect(row.queryByRole("img", { name })).toBeNull();
  // The photo is decorative and would not be found by an accessibility query.
  expect(getByRole("option").querySelector("[data-avatar], img")).toBeNull();

  rerender(<MessageRow {...props} message={{ ...draft, flags: { ...draft.flags, draft: false } }} />);
  expect(row.getByText("Draft Sender")).toBeTruthy();
  for (const name of ["VIP", "Unread", "4 messages"]) expect(row.getByRole("img", { name })).toBeTruthy();
  expect(getByRole("option").querySelector("[data-avatar] img")).not.toBeNull();
});
