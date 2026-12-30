import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import type { OutboxItem } from "../../rpc/gen/api";
import { OutboxStatus } from "./Outbox";

const warning = "This message may have been sent. Check Sent before retrying; retrying can send another copy.";
const unknown: OutboxItem = {
  id: 1,
  accountId: 1,
  subject: "Unconfirmed",
  to: [],
  state: "failed",
  attempts: 1,
  scheduled: false,
  deliveryUnknown: true,
  error: warning,
};

it.each([undefined, 5])("offers retry or dismiss independently, even without a draft (%s)", (draftId) => {
  const onRetry = vi.fn();
  const onDismiss = vi.fn();
  render(
    <OutboxStatus
      items={[{ ...unknown, draftId }]}
      now={new Date()}
      onRetry={onRetry}
      onDismiss={onDismiss}
      onEdit={vi.fn()}
    />,
  );
  expect(screen.getByText(warning)).toBeTruthy();
  expect(screen.queryByText(/Couldn’t send this message/)).toBeNull();
  expect(screen.queryAllByRole("button", { name: "Edit" })).toHaveLength(draftId === undefined ? 0 : 1);
  fireEvent.click(screen.getByRole("button", { name: "Dismiss warning" }));
  expect(onDismiss).toHaveBeenCalledExactlyOnceWith(1);
  expect(onRetry).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Retry send" }));
  expect(onRetry).toHaveBeenCalledExactlyOnceWith(1);
});

it("does not put the failure warning on a queued retry", () => {
  render(
    <OutboxStatus
      items={[{ ...unknown, state: "queued" }]}
      now={new Date()}
      onRetry={vi.fn()}
      onDismiss={vi.fn()}
      onCancel={vi.fn()}
      onEdit={vi.fn()}
    />,
  );
  expect(screen.getByText("Waiting to check Sent before retrying…")).toBeTruthy();
  expect(screen.queryByText(/Retrying in/)).toBeNull();
  expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Cancel sending" })).toBeNull();
  expect(screen.getByRole("button", { name: "Dismiss warning" })).toBeTruthy();
});
