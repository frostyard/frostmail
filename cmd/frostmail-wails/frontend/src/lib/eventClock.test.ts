import { afterAll, describe, expect, it } from "vitest";

import type { CalendarEvent } from "../rpc/gen/api";
import { changedFields, draftOf, newDraft, validate } from "./eventDraft";

const NY = "America/New_York";
const previousTZ = process.env.TZ;

afterAll(() => {
  process.env.TZ = previousTZ;
});

function withTZ<T>(zone: string, run: () => T): T {
  process.env.TZ = zone;
  try {
    return run();
  } finally {
    process.env.TZ = previousTZ ?? "UTC";
  }
}

const meeting: CalendarEvent = {
  id: 711,
  recurrenceId: "",
  calendarId: 201,
  accountId: 1,
  uid: "clock@example.com",
  summary: "Clock change",
  location: "",
  description: "",
  allDay: false,
  start: "2027-03-13T07:30:00.000Z",
  end: "2027-03-13T08:30:00.000Z",
  startDate: "",
  endDate: "",
  timeZone: NY,
  recurring: false,
  recurrence: "",
  status: "confirmed",
  transparent: false,
  attendees: [],
  alarms: [],
  readOnly: false,
};

describe("event drafts at a skipped time", () => {
  it("refuses a skipped time in the computer's zone", () => {
    withTZ(NY, () => {
      const computerZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
      expect(computerZone).toBe(NY);
      const fresh = newDraft(
        {
          allDay: false,
          start: "2027-03-13T07:30:00.000Z",
          end: "2027-03-13T08:30:00.000Z",
          startDate: "",
          endDate: "",
        },
        201,
        computerZone,
      );
      expect(fresh).toMatchObject({
        startDate: "2027-03-13",
        startTime: "02:30",
        endDate: "2027-03-13",
        endTime: "03:30",
        timeZone: NY,
      });
      const edited = { ...fresh, startDate: "2027-03-14", endDate: "2027-03-14", endTime: "04:30" };
      expect(validate(edited)).toEqual({ start: "This time doesn't exist on this day" });
      expect([edited.startDate, edited.startTime]).toEqual(["2027-03-14", "02:30"]);
    });
  });

  it("refuses a skipped start and end in the event's own zone, not the computer's", () => {
    withTZ("UTC", () => {
      expect(Intl.DateTimeFormat().resolvedOptions().timeZone).toBe("UTC");
      const draft = draftOf(meeting, "UTC");
      expect(draft).toMatchObject({ timeZone: NY, startTime: "02:30", endTime: "03:30" });
      const startSkipped = { ...draft, startDate: "2027-03-14", endDate: "2027-03-14", endTime: "04:30" };
      expect(validate(startSkipped)).toEqual({ start: "This time doesn't exist on this day" });
      const endSkipped = {
        ...draft,
        startDate: "2027-03-14",
        endDate: "2027-03-14",
        startTime: "01:30",
        endTime: "02:30",
      };
      expect(validate(endSkipped)).toEqual({ end: "This time doesn't exist on this day" });
    });
  });

  it("accepts an ordinary day and sends its times as before", () => {
    withTZ("UTC", () => {
      const draft = draftOf(meeting, "UTC");
      expect(validate(draft)).toEqual({});
      expect(changedFields(draft, { ...draft, endTime: "05:00" })).toEqual({
        allDay: false,
        start: "2027-03-13T07:30:00.000Z",
        end: "2027-03-13T10:00:00.000Z",
        timeZone: NY,
      });
    });
  });

  it("keeps a repeated time as on main", () => {
    withTZ("UTC", () => {
      const draft = draftOf(meeting, "UTC");
      const repeated = {
        ...draft,
        startDate: "2027-11-07",
        endDate: "2027-11-07",
        startTime: "01:30",
        endTime: "03:00",
      };
      expect(validate(repeated)).toEqual({});
      const fields = changedFields(draft, repeated);
      expect(fields.start).toBe("2027-11-07T05:30:00.000Z");
      expect(fields.end).toBe("2027-11-07T08:00:00.000Z");
    });
  });
});
