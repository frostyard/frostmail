// The reminder window opened on the user's ask, with nothing due.
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { colors } from "./fixtures";
import { ReminderPanel } from "./ReminderPanel";

describe("ReminderPanel with no reminder due", () => {
  it("says so, and offers nothing to dismiss", () => {
    render(
      <ReminderPanel
        reminders={[]}
        colors={colors}
        timeZone="UTC"
        locale="en-US"
        now={new Date("2026-10-08T09:00:00Z")}
        onSnooze={() => {}}
        onDismiss={() => {}}
        onClose={() => {}}
        onOpen={() => {}}
      />,
    );
    expect(screen.getByText("No Reminders")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Dismiss/ })).toBeNull();
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
  });
});
