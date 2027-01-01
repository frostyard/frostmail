import { describe, expect, it } from "vitest";

import { presetOf, repeatOf, withEnd } from "./repeat";

const lastMonday = "FREQ=MONTHLY;BYDAY=-1MO";

describe("repeat rules with incomplete dates", () => {
  it.each(["", "2026-", "2026-11-", "2026-02-30"])("does not compute from start date %j", (start) => {
    expect(presetOf(lastMonday, start)).toBe("custom");
    expect(repeatOf(lastMonday, start)).toBeUndefined();
  });

  it.each([true, false])("leaves the rule unchanged for an invalid end date when all-day is %s", (allDay) => {
    const rule = "FREQ=DAILY;COUNT=2";
    for (const date of ["", "2026-", "2026-02-30"]) {
      expect(withEnd(rule, { kind: "date", date }, allDay, "UTC")).toBe(rule);
    }
  });
});
