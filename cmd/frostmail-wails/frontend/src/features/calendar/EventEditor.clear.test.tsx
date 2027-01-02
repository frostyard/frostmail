import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { type EventDraft, validate } from "../../lib/eventDraft";
import { type CalendarChoice, EventEditor } from "./EventEditor";

const calendars: CalendarChoice[] = [{ id: 201, name: "Work", color: "#3366cc", account: "ann@example.com" }];

const timed: EventDraft = {
  summary: "Design review",
  location: "Studio B",
  allDay: false,
  startDate: "2026-10-15",
  startTime: "09:00",
  endDate: "2026-10-15",
  endTime: "10:30",
  timeZone: "America/New_York",
  rrule: "FREQ=WEEKLY;BYDAY=TH;COUNT=8",
  calendarId: 201,
  alarms: [],
  transparent: false,
  description: "",
};

function Harness({ start, seen }: { start: EventDraft; seen: EventDraft[] }) {
  const [draft, setDraft] = useState(start);
  return (
    <EventEditor
      draft={draft}
      onChange={(next) => {
        seen.push(next);
        setDraft(next);
      }}
      errors={validate(draft)}
      calendars={calendars}
      zones={["UTC", "America/New_York"]}
      locale="en-US"
    />
  );
}

function editor(start: EventDraft = timed) {
  const seen: EventDraft[] = [];
  render(<Harness start={start} seen={seen} />);
  return { last: () => seen.at(-1) };
}

const field = (name: string) => screen.getByLabelText(name) as HTMLInputElement;
const change = (name: string, value: string) => fireEvent.change(field(name), { target: { value } });

describe("EventEditor with incomplete date and time fields", () => {
  it("keeps a cleared start date and recovers the former length and rule", () => {
    const { last } = editor();
    change("Start date", "");
    expect(field("Start date").value).toBe("");
    expect(last()).toMatchObject({
      startDate: "",
      endDate: "2026-10-15",
      endTime: "10:30",
      rrule: timed.rrule,
    });
    expect(screen.getByText("Enter a start date")).toBeTruthy();

    // A native date segment edit can pass through an empty input value.
    change("Start date", "2026-10-16");
    expect(last()).toMatchObject({
      startDate: "2026-10-16",
      endDate: "2026-10-16",
      endTime: "10:30",
      rrule: "FREQ=WEEKLY;BYDAY=FR;COUNT=8",
    });
  });

  it("keeps a cleared start time and recovers the former length", () => {
    const { last } = editor();
    change("Start time", "");
    expect(field("Start time").value).toBe("");
    expect(last()).toMatchObject({ startTime: "", endDate: "2026-10-15", endTime: "10:30", rrule: timed.rrule });
    expect(screen.getByText("Enter a start time")).toBeTruthy();

    change("Start time", "11:00");
    expect(last()).toMatchObject({ startTime: "11:00", endDate: "2026-10-15", endTime: "12:30", rrule: timed.rrule });
  });

  it("recovers an all-day event's former length and rule", () => {
    const start: EventDraft = {
      ...timed,
      allDay: true,
      startDate: "2026-10-14",
      endDate: "2026-10-16",
      rrule: "FREQ=MONTHLY;BYMONTHDAY=14;COUNT=3",
      timeZone: "UTC",
    };
    const { last } = editor(start);
    change("Start date", "");
    expect(last()).toMatchObject({ startDate: "", endDate: "2026-10-16", rrule: start.rrule });
    change("Start date", "2026-10-20");
    expect(last()).toMatchObject({
      startDate: "2026-10-20",
      endDate: "2026-10-22",
      rrule: "FREQ=MONTHLY;BYMONTHDAY=20;COUNT=3",
    });
  });

  it("uses an end edited after the last start change as the recovery baseline", () => {
    const { last } = editor();
    change("End time", "12:00");
    change("Start time", "");
    expect(last()).toMatchObject({ startTime: "", endDate: "2026-10-15", endTime: "12:00" });
    change("Start time", "11:00");
    expect(last()).toMatchObject({ startTime: "11:00", endDate: "2026-10-15", endTime: "14:00" });
  });

  it("uses the displayed start once changing zones makes a skipped time valid", () => {
    const { last } = editor({ ...timed, startDate: "2027-03-14", endDate: "2027-03-14", rrule: "" });
    change("Start time", "02:30");
    expect(screen.getByText("This time doesn't exist on this day")).toBeTruthy();
    change("Time zone", "UTC");
    expect(screen.queryByText("This time doesn't exist on this day")).toBeNull();
    change("Start time", "03:30");
    expect(last()).toMatchObject({ startTime: "03:30", endTime: "11:30" });
  });

  it("keeps other edits made while the start is incomplete", () => {
    const { last } = editor();
    change("Start date", "");
    expect(last()).toMatchObject({ startDate: "", endDate: "2026-10-15", endTime: "10:30" });
    change("Title", "Renamed while editing");
    expect(last()).toMatchObject({ summary: "Renamed while editing", startDate: "", endTime: "10:30" });
    change("Start date", "2026-10-16");
    expect(last()).toMatchObject({
      summary: "Renamed while editing",
      startDate: "2026-10-16",
      endDate: "2026-10-16",
      endTime: "10:30",
    });
  });

  it.each([true, false])("moves the end on each native date input value (all-day: %s)", (allDay) => {
    editor({ ...timed, allDay, endDate: allDay ? "2026-10-16" : "2026-10-15", startTime: "17:00", endTime: "18:30" });
    // The native control produces these values as the year, day and month are typed.
    for (const [key, date, nextDay] of [
      ["2", "0002-10-15", "0002-10-16"],
      ["0", "0020-10-15", "0020-10-16"],
      ["2", "0202-10-15", "0202-10-16"],
      ["7", "2027-10-15", "2027-10-16"],
      ["2", "2027-10-02", "2027-10-03"],
      ["7", "2027-10-27", "2027-10-28"],
      ["1", "2027-01-27", "2027-01-28"],
      ["2", "2027-12-27", "2027-12-28"],
    ] as const) {
      fireEvent.keyDown(field("Start date"), { key });
      change("Start date", date);
      expect(field("Start date").value).toBe(date);
      expect(field("End date").value).toBe(allDay ? nextDay : date);
      if (!allDay) expect(field("End time").value).toBe("18:30");
    }
    if (!allDay) {
      fireEvent.keyDown(field("Start time"), { key: "1" });
      change("Start time", "13:00");
      expect(field("End date").value).toBe("2027-12-27");
      expect(field("End time").value).toBe("14:30");
      fireEvent.keyDown(field("Start time"), { key: "1" });
      change("Start time", "23:00");
      expect(field("End date").value).toBe("2027-12-28");
      expect(field("End time").value).toBe("00:30");
    }
  });

  it("keeps a timed event at zero length even after clearing the start", () => {
    const { last } = editor();
    change("End time", "09:00");
    change("Start date", "");
    change("Start date", "2026-10-14");
    expect(last()).toMatchObject({ startDate: "2026-10-14", endDate: "2026-10-14", endTime: "09:00" });
    expect(screen.getByText("The end is before the start")).toBeTruthy();
  });

  it("does not fill a cleared end date when replacing a cleared start", () => {
    const { last } = editor();
    change("End date", "");
    change("Start date", "");
    change("Start date", "2026-10-14");
    expect(last()).toMatchObject({ startDate: "2026-10-14", endDate: "", rrule: "FREQ=WEEKLY;BYDAY=WE;COUNT=8" });
    expect(screen.getByText("Enter an end")).toBeTruthy();
  });

  it("recovers a last-weekday monthly rule after a cleared start", () => {
    const start: EventDraft = {
      ...timed,
      startDate: "2026-11-30",
      endDate: "2026-11-30",
      rrule: "FREQ=MONTHLY;BYDAY=-1MO",
    };
    const { last } = editor(start);
    change("Start date", "");
    change("Start date", "2026-12-31");
    expect(last()).toMatchObject({
      startDate: "2026-12-31",
      endDate: "2026-12-31",
      rrule: "FREQ=MONTHLY;BYDAY=-1TH",
    });
  });

  it("does not open Custom Repeat while the start date is incomplete", () => {
    const { last } = editor({ ...timed, rrule: "FREQ=WEEKLY" });
    change("Start date", "");
    change("Repeat", "edit");
    expect(screen.queryByRole("dialog", { name: "Custom Repeat" })).toBeNull();
    expect(last()?.rrule).toBe("FREQ=WEEKLY");
  });

  it("lets a date-independent preset be selected before the start date is entered", () => {
    const { last } = editor({ ...timed, rrule: "" });
    change("Start date", "");
    change("Repeat", "monthly");
    expect(last()?.rrule).toBe("FREQ=MONTHLY");
    change("Start date", "2026-10-16");
    expect(field("Repeat").value).toBe("monthly");
  });

  it.each([true, false])("does not write an empty repeat end when all-day is %s", (allDay) => {
    const { last } = editor({ ...timed, allDay, rrule: "FREQ=DAILY", timeZone: "UTC" });
    change("Start date", "");
    change("End repeat", "date");
    expect(last()?.rrule).toBe("FREQ=DAILY");

    change("Start date", "2026-10-16");
    expect(last()?.rrule).toBe("FREQ=DAILY");
    change("End repeat", "date");
    expect(last()?.rrule).toBe(allDay ? "FREQ=DAILY;UNTIL=20261016" : "FREQ=DAILY;UNTIL=20261016T235959Z");
  });
});
