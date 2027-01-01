import { expect, it } from "vitest";
import { moveStart, newDraft } from "./eventDraft";

it("moves a weekly rule naming the old start's weekday when a cleared date is retyped", () => {
  const draft = newDraft(
    { allDay: false, start: "2026-10-05T14:00:00Z", end: "2026-10-05T15:00:00Z", startDate: "", endDate: "" },
    201,
    "UTC",
  );
  const cleared = moveStart({ ...draft, rrule: "FREQ=WEEKLY;BYDAY=MO;COUNT=8" }, "");
  expect(moveStart(cleared, "2026-11-05").rrule).toBe("FREQ=WEEKLY;BYDAY=TH;COUNT=8");
});
