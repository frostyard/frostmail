import { describe, expect, it } from "vitest";

import { wallTimeExists } from "./calendarDates";

const NY = "America/New_York";

describe("wall times at clock changes", () => {
  it("notices a skipped time", () => {
    expect(wallTimeExists("2027-03-14", 2 * 60 + 30, NY)).toBe(false);
    expect(wallTimeExists("2027-03-28", 2 * 60 + 30, "Europe/Berlin")).toBe(false);
  });

  it("accepts an ordinary or repeated time", () => {
    expect(wallTimeExists("2027-03-13", 2 * 60 + 30, NY)).toBe(true);
    expect(wallTimeExists("2027-07-01", 2 * 60 + 30, NY)).toBe(true);
    expect(wallTimeExists("2027-07-01", 2 * 60 + 30, "UTC")).toBe(true);
    expect(wallTimeExists("2027-11-07", 1 * 60 + 30, NY)).toBe(true);
    expect(wallTimeExists("2027-10-31", 2 * 60 + 30, "Europe/Berlin")).toBe(true);
  });
});
