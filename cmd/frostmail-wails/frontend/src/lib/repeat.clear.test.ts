import { describe, expect, it } from "vitest";

import { followStart, presetOf, repeatOf, withEnd } from "./repeat";

const lastMonday = "FREQ=MONTHLY;BYDAY=-1MO";

describe("repeat rules with incomplete dates", () => {
  it.each(["", "2026-", "2026-11-", "2026-02-30"])("does not compute from start date %j", (start) => {
    expect(presetOf(lastMonday, start)).toBe("custom");
    expect(repeatOf(lastMonday, start)).toBeUndefined();
    expect(followStart(lastMonday, start, "2026-12-31")).toBe(lastMonday);
    expect(followStart(lastMonday, "2026-11-30", start)).toBe(lastMonday);
  });

  it.each([true, false])("leaves the rule unchanged for an invalid end date when all-day is %s", (allDay) => {
    const rule = "FREQ=DAILY;COUNT=2";
    for (const date of ["", "2026-", "2026-02-30"]) {
      expect(withEnd(rule, { kind: "date", date }, allDay, "UTC")).toBe(rule);
    }
  });
});
