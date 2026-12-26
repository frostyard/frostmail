import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { OutboxStatus } from "./Outbox";

it("warns of possible delivery and leaves the retry to the user", () => {
  const onRetry = vi.fn();
  const warning = "This message may have been sent. Check Sent before retrying; retrying can send another copy.";
  render(
    <OutboxStatus
      items={[
        {
          id: 1,
          accountId: 1,
          draftId: 5,
          subject: "Unconfirmed",
          to: [],
          state: "failed",
          attempts: 1,
          scheduled: false,
          deliveryUnknown: true,
          error: warning,
        },
      ]}
      now={new Date()}
      onRetry={onRetry}
      onEdit={vi.fn()}
    />,
  );
  expect(screen.getByText(warning)).toBeTruthy();
  expect(screen.queryByText(/Not sent/)).toBeNull();
  expect(onRetry).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  expect(onRetry).toHaveBeenCalledExactlyOnceWith(1);
});
