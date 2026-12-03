import { describe, expect, it } from "vitest";

import { type ActivityRow, KEEP, merge, shown } from "./activity";

const row = (seq: number, level: ActivityRow["level"] = "info"): ActivityRow => ({
  seq,
  at: "2026-12-02T10:00:00Z",
  level,
  source: "maild",
  text: `entry ${seq}`,
});

describe("the activity window's rows", () => {
  it("holds each entry once, in maild's order, and the newest KEEP of them", () => {
    const held = merge([row(1), row(2)], [row(2), row(3)]);
    expect(held.map((r) => r.seq)).toEqual([1, 2, 3]);
    const many = merge(
      [],
      Array.from({ length: KEEP + 20 }, (_, i) => row(i + 1)),
    );
    expect(many).toHaveLength(KEEP);
    expect(many[0]?.seq).toBe(21);
    expect(many.at(-1)?.seq).toBe(KEEP + 20);
  });

  it("drops an earlier run's entries when maild started again", () => {
    // maild's seq starts again at 1: the old 900s would sort after, and hide, the new run's.
    expect(merge([row(900), row(901)], [row(1), row(2)], true).map((r) => r.seq)).toEqual([1, 2]);
    expect(merge([row(900), row(901)], [row(902)]).map((r) => r.seq)).toEqual([900, 901, 902]);
  });

  it("shows the newest first, and a level's entries alone", () => {
    const rows = [row(1), row(2, "error"), row(3, "warn"), row(4, "error")];
    expect(shown(rows, "all").map((r) => r.seq)).toEqual([4, 3, 2, 1]);
    expect(shown(rows, "error").map((r) => r.seq)).toEqual([4, 2]);
    expect(shown(rows, "warn").map((r) => r.seq)).toEqual([3]);
    expect(shown(rows, "info").map((r) => r.seq)).toEqual([1]);
    expect(rows.map((r) => r.seq)).toEqual([1, 2, 3, 4]);
  });
});
