// The answer given from the mail (docs/specs/pim-ui.md, Invitation card).
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { givenOn } from "../../lib/eventText";
import type { Invitation } from "../../rpc/gen/api";
import { InvitationCard } from "./InvitationCard";

const year = new Date().getUTCFullYear();

const invitation: Invitation = {
  method: "request",
  event: {
    id: 0,
    recurrenceId: "",
    calendarId: 0,
    accountId: 1,
    uid: "lunch@northwind.test",
    summary: "Lunch with Ann",
    location: "",
    description: "",
    allDay: false,
    start: "2026-10-09T12:00:00Z",
    end: "2026-10-09T13:00:00Z",
    startDate: "",
    endDate: "",
    timeZone: "",
    recurring: false,
    recurrence: "",
    status: "confirmed",
    transparent: false,
    attendees: [],
    alarms: [],
    readOnly: false,
  },
  answer: "accepted",
  answered: { answer: "accepted", at: `${year}-06-15T12:00:00Z` },
  canRespond: true,
  canAdd: false,
  outdated: false,
  conflicts: [],
  adjacent: [],
};

const show = (over: Partial<Invitation>) =>
  render(
    <InvitationCard
      invitation={{ ...invitation, ...over }}
      timeZone="UTC"
      locale="en-US"
      busy={false}
      onAnswer={vi.fn()}
      onShowInCalendar={vi.fn()}
    />,
  );

describe("the answer given from the mail", () => {
  it.each([
    ["accepted", "You accepted on June 15"],
    ["declined", "You declined on June 15"],
    ["tentative", "You said maybe on June 15"],
  ] as const)("says when the user %s", (answer, text) => {
    show({ answered: { answer, at: `${year}-06-15T12:00:00Z` } });
    expect(screen.getByText(text)).toBeTruthy();
  });

  it("stays when a later change overtook it, and the buttons answer as before", () => {
    show({ answer: "declined" });
    expect(screen.getByText("You accepted on June 15")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Decline" }).getAttribute("aria-pressed")).toBe("true");
    expect(screen.getByRole("button", { name: "Accept" }).getAttribute("aria-pressed")).toBe("false");
  });

  it("stays on an outdated invitation", () => {
    show({ canRespond: false, outdated: true });
    expect(screen.getByText("You accepted on June 15")).toBeTruthy();
    expect(screen.getByText("This invitation is out of date.")).toBeTruthy();
  });

  it("is said once when the mail cannot be answered", () => {
    show({ canRespond: false });
    expect(screen.getAllByText(/^You /).map((el) => el.textContent)).toEqual(["You accepted on June 15"]);
  });

  it("is absent without one", () => {
    const { answered: _, ...rest } = invitation;
    render(
      <InvitationCard
        invitation={rest}
        timeZone="UTC"
        locale="en-US"
        busy={false}
        onAnswer={vi.fn()}
        onShowInCalendar={vi.fn()}
      />,
    );
    expect(screen.queryByText(/^You /)).toBeNull();
  });
});

describe("givenOn", () => {
  const now = new Date("2027-01-02T12:00:00Z");
  it("names the day in the zone, with the year when it is another one", () => {
    expect(givenOn("2027-01-01T12:00:00Z", "UTC", "en-US", now)).toBe("January 1");
    expect(givenOn("2026-12-29T12:00:00Z", "UTC", "en-US", now)).toBe("December 29, 2026");
    expect(givenOn("2027-01-01T03:00:00Z", "America/New_York", "en-US", now)).toBe("December 31, 2026");
  });
});
