import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { type EventDraft, validate } from "../../lib/eventDraft";
import { type CalendarChoice, EventEditor } from "./EventEditor";

const calendars: CalendarChoice[] = [{ id: 201, name: "Work", color: "#3366cc", account: "ann@example.com" }];

const daylight: EventDraft = {
  summary: "Spring forward",
  location: "",
  allDay: false,
  startDate: "2027-03-14",
  startTime: "09:00",
  endDate: "2027-03-14",
  endTime: "10:30",
  timeZone: "America/New_York",
  rrule: "",
  calendarId: 201,
  alarms: [],
  transparent: false,
  description: "",
};

function Harness() {
  const [draft, setDraft] = useState(daylight);
  return (
    <EventEditor
      draft={draft}
      onChange={setDraft}
      errors={validate(draft)}
      calendars={calendars}
      zones={["UTC", "America/New_York"]}
      locale="en-US"
    />
  );
}

const field = (name: string) => screen.getByLabelText(name) as HTMLInputElement;

describe("EventEditor at a skipped time", () => {
  it("says a skipped start time does not exist and keeps what was typed", () => {
    render(<Harness />);
    fireEvent.change(field("Start time"), { target: { value: "02:30" } });
    expect(field("Start time").value).toBe("02:30");
    expect(field("Start time").getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByText("This time doesn't exist on this day")).toBeTruthy();
  });

  it("says a skipped end time does not exist and keeps what was typed", () => {
    render(<Harness />);
    fireEvent.change(field("End time"), { target: { value: "02:30" } });
    expect(field("End time").value).toBe("02:30");
    expect(field("End time").getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByText("This time doesn't exist on this day")).toBeTruthy();
  });
});
