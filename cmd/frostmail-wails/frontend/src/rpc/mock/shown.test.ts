// The mock refuses what maild refuses (ADR-0081).
import { describe, expect, it } from "vitest";

import { Client, ErrorCode } from "../gen/api";
import { mockData } from "./fixture";
import { MockTransport } from "./mock";

describe("the mock's shown", () => {
  it("must cover what an event's update sets", async () => {
    const client = new Client(new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") })));
    const created = await client.calendar.create({
      fields: {
        summary: "Review",
        allDay: false,
        start: "2026-10-09T10:00:00Z",
        end: "2026-10-09T11:00:00Z",
        timeZone: "UTC",
      },
    });
    const id = created.event?.id ?? 0;
    const update = (fields: object, shown: object) => client.calendar.update({ id, fields, shown });
    await expect(update({ summary: "Mine" }, {})).rejects.toMatchObject({ code: ErrorCode.invalidParams });
    await expect(update({ summary: "Mine" }, { summary: "Other" })).rejects.toMatchObject({ code: ErrorCode.conflict });
    await expect(update({ summary: "Mine" }, { summary: "Review" })).resolves.toBeTruthy();
  });
});
