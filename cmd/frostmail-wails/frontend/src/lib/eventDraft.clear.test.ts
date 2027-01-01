import { describe, expect, it } from "vitest";

import { type EventDraft, instants, moveStart, validate } from "./eventDraft";

const timed: EventDraft = {
  summary: "Design review",
  location: "",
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

const allDay: EventDraft = {
  ...timed,
  allDay: true,
  startDate: "2026-10-14",
  endDate: "2026-10-16",
  rrule: "FREQ=MONTHLY;BYMONTHDAY=14;COUNT=3",
  timeZone: "UTC",
};

describe("moving a start through an incomplete value", () => {
  it("keeps a cleared or partial timed start without moving the end or rule", () => {
    expect(moveStart(timed, "")).toEqual({ ...timed, startDate: "" });
    expect(moveStart(timed, "2026-10-")).toEqual({ ...timed, startDate: "2026-10-" });
    expect(moveStart(timed, timed.startDate, "")).toEqual({ ...timed, startTime: "" });
    expect(moveStart(timed, timed.startDate, "09:")).toEqual({ ...timed, startTime: "09:" });
  });

  it("keeps a cleared all-day start without moving the end or rule", () => {
    expect(moveStart(allDay, "")).toEqual({ ...allDay, startDate: "" });
  });

  it("uses the last complete draft when a valid start follows", () => {
    const clearedDate = moveStart(timed, "");
    expect(moveStart(clearedDate, "2026-10-16", "09:00", timed)).toMatchObject({
      startDate: "2026-10-16",
      startTime: "09:00",
      endDate: "2026-10-16",
      endTime: "10:30",
      rrule: "FREQ=WEEKLY;BYDAY=FR;COUNT=8",
    });

    const clearedTime = moveStart(timed, timed.startDate, "");
    expect(moveStart(clearedTime, timed.startDate, "11:00", timed)).toMatchObject({
      startDate: "2026-10-15",
      startTime: "11:00",
      endDate: "2026-10-15",
      endTime: "12:30",
      rrule: timed.rrule,
    });

    const clearedDay = moveStart(allDay, "");
    expect(moveStart(clearedDay, "2026-10-20", allDay.startTime, allDay)).toMatchObject({
      startDate: "2026-10-20",
      endDate: "2026-10-22",
      rrule: "FREQ=MONTHLY;BYMONTHDAY=20;COUNT=3",
    });
  });

  it("keeps the length when a zone offset crosses from year 1 into year 0", () => {
    const earlier = moveStart(timed, "0001-01-01");
    expect(earlier).toMatchObject({ startDate: "0001-01-01", endDate: "0001-01-01", endTime: "10:30" });
    const { start, end } = instants(earlier);
    expect(start.toISOString().slice(0, 10)).toBe("0001-01-01");
    expect(end.getTime() - start.getTime()).toBe(90 * 60_000);
    expect(validate(earlier)).toEqual({});
  });

  it("moves a zero-length timed event without making it saveable", () => {
    const sameTime = { ...timed, endTime: timed.startTime };
    const moved = moveStart(sameTime, "2026-10-14");
    expect(moved).toMatchObject({ startDate: "2026-10-14", endDate: "2026-10-14", endTime: timed.startTime });
    expect(validate(moved)).toEqual({ end: "The end is before the start" });
  });

  it("does not move the end to a start time that does not exist", () => {
    const daylight = { ...timed, startDate: "2027-03-14", endDate: "2027-03-14", rrule: "" };
    expect(moveStart(daylight, daylight.startDate, "02:30")).toEqual({ ...daylight, startTime: "02:30" });
  });

  it("leaves impossible dates in the draft without doing date math", () => {
    expect(moveStart(timed, "2026-02-30")).toEqual({ ...timed, startDate: "2026-02-30" });
    expect(moveStart(allDay, "2026-02-30")).toEqual({ ...allDay, startDate: "2026-02-30" });
  });
});

describe("validating complete calendar dates", () => {
  it("refuses impossible start and end dates", () => {
    expect(validate({ ...timed, startDate: "2026-02-30" })).toEqual({ start: "Enter a start date" });
    expect(validate({ ...timed, endDate: "2026-02-30" })).toEqual({ end: "Enter an end" });
    expect(validate({ ...allDay, startDate: "2026-02-30" })).toEqual({ start: "Enter a start date" });
    expect(validate({ ...allDay, endDate: "2026-02-30" })).toEqual({ end: "Enter an end" });
  });
});
