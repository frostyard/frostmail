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
    expect(screen.getByText("Enter a start")).toBeTruthy();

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
    expect(screen.getByText("Enter a start")).toBeTruthy();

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

  it("waits for a keyboard year to be complete before moving an all-day end", () => {
    const start: EventDraft = { ...timed, allDay: true, endDate: "2026-10-16", timeZone: "UTC" };
    const { last } = editor(start);
    for (const [key, value] of [
      ["2", "0002-10-15"],
      ["0", "0020-10-15"],
      ["2", "0202-10-15"],
    ] as const) {
      fireEvent.keyDown(field("Start date"), { key });
      change("Start date", value);
      expect(last()).toMatchObject({ startDate: value, endDate: "2026-10-16", rrule: timed.rrule });
    }
    fireEvent.keyDown(field("Start date"), { key: "7" });
    change("Start date", "2027-10-15");
    expect(last()).toMatchObject({
      startDate: "2027-10-15",
      endDate: "2027-10-16",
      rrule: "FREQ=WEEKLY;BYDAY=FR;COUNT=8",
    });
  });

  it("does not complete a padded year digit after a clear", () => {
    const start: EventDraft = { ...timed, allDay: true, endDate: "2026-10-16", timeZone: "UTC" };
    const { last } = editor(start);
    change("Start date", "");
    for (const [key, value] of [
      ["2", "0002-10-15"],
      ["0", "0020-10-15"],
      ["2", "0202-10-15"],
    ] as const) {
      fireEvent.keyDown(field("Start date"), { key });
      change("Start date", value);
      expect(last()).toMatchObject({ startDate: value, endDate: "2026-10-16", rrule: timed.rrule });
    }
    fireEvent.keyDown(field("Start date"), { key: "7" });
    change("Start date", "2027-10-15");
    expect(last()).toMatchObject({ startDate: "2027-10-15", endDate: "2027-10-16" });
  });

  it("accepts a whole date from the picker after an unfinished year", () => {
    const { last } = editor({ ...timed, allDay: true });
    fireEvent.keyDown(field("Start date"), { key: "2" });
    change("Start date", "0002-10-15");
    fireEvent.pointerDown(field("Start date"));
    change("Start date", "2027-10-15");
    expect(last()).toMatchObject({ startDate: "2027-10-15", endDate: "2027-10-15" });
    expect(screen.queryByText("Enter a start")).toBeNull();
  });

  it("waits for a keyboard month to be complete before moving a timed end", () => {
    const { last } = editor();
    fireEvent.keyDown(field("Start date"), { key: "1" });
    change("Start date", "2026-01-15");
    expect(last()).toMatchObject({ startDate: "2026-01-15", endDate: "2026-10-15", rrule: timed.rrule });
    fireEvent.keyDown(field("Start date"), { key: "2" });
    change("Start date", "2026-12-15");
    expect(last()).toMatchObject({
      startDate: "2026-12-15",
      endDate: "2026-12-15",
      endTime: "10:30",
      rrule: "FREQ=WEEKLY;BYDAY=TU;COUNT=8",
    });
  });

  it.each([
    ["09:00", "10:30", "01:00", "11:00", "12:30", "2026-10-15"],
    ["17:00", "18:30", "13:00", "23:00", "00:30", "2026-10-16"],
    ["13:00", "14:30", "13:00", "23:00", "00:30", "2026-10-16"],
  ])("holds the end during a keyboard hour edit from %s", (startTime, endTime, first, final, end, endDate) => {
    const { last } = editor({ ...timed, startTime, endTime });
    fireEvent.keyDown(field("Start time"), { key: "1" });
    change("Start time", first);
    expect(field("Start time").value).toBe(first);
    expect(field("End time").value).toBe(endTime);
    fireEvent.keyDown(field("Start time"), { key: "1" });
    change("Start time", final);
    expect(last()).toMatchObject({ startTime: final, endDate, endTime: end });
  });

  it("commits a single-digit PM hour when leaving the field", () => {
    const { last } = editor({ ...timed, startTime: "17:00", endTime: "18:30" });
    fireEvent.keyDown(field("Start time"), { key: "1" });
    change("Start time", "13:00");
    expect(screen.getByText("Enter a start")).toBeTruthy();
    fireEvent.blur(field("Start time"));
    expect(last()).toMatchObject({ startTime: "13:00", endTime: "14:30" });
    expect(screen.queryByText("Enter a start")).toBeNull();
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

  it("keeps cleared end fields as typed and validates them", () => {
    const { last } = editor();
    change("End date", "");
    expect(field("End date").value).toBe("");
    expect(last()).toMatchObject({ startDate: timed.startDate, startTime: timed.startTime, endDate: "" });
    expect(screen.getByText("Enter an end")).toBeTruthy();
    change("End date", "2026-10-16");
    expect(last()).toMatchObject({ endDate: "2026-10-16", endTime: "10:30" });

    change("End time", "");
    expect(field("End time").value).toBe("");
    expect(last()).toMatchObject({ startDate: timed.startDate, startTime: timed.startTime, endTime: "" });
    expect(screen.getByText("Enter an end")).toBeTruthy();
    change("End time", "12:00");
    expect(last()).toMatchObject({ endDate: "2026-10-16", endTime: "12:00" });
  });

  it.each(["", "2026-11-", "2026-02-30"])("renders a last-weekday monthly rule with start date %j", (value) => {
    const start: EventDraft = {
      ...timed,
      startDate: value,
      endDate: "2026-11-30",
      rrule: "FREQ=MONTHLY;BYDAY=-1MO",
    };
    editor(start);
    expect(screen.getByText("Enter a start")).toBeTruthy();
    expect(field("Repeat").value).toBe("custom");
  });

  it.each(["", "2026-11-", "2026-02-30"])("renders a last-weekday monthly rule with end date %j", (value) => {
    const start: EventDraft = {
      ...timed,
      startDate: "2026-11-30",
      endDate: value,
      rrule: "FREQ=MONTHLY;BYDAY=-1MO",
    };
    editor(start);
    expect(screen.getByText("Enter an end")).toBeTruthy();
    expect(field("Repeat").value).toBe("custom");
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

  it("does not use a padded start year as a recurrence end date", () => {
    const { last } = editor({ ...timed, allDay: true });
    fireEvent.keyDown(field("Start date"), { key: "2" });
    change("Start date", "0002-10-15");
    fireEvent.blur(field("Start date"));
    change("End repeat", "date");
    expect(last()?.rrule).toBe(timed.rrule);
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
