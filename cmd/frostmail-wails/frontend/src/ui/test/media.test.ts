import { describe, expect, it } from "vitest";
import { isNarrow, NARROW_QUERY, onNarrowChange } from "../media";

/** fakeWindow is a window whose matchMedia answers NARROW_QUERY and reports changes. */
function fakeWindow(narrow: boolean) {
  const listeners = new Set<(event: MediaQueryListEvent) => void>();
  let matches = narrow;
  const query = {
    get matches() {
      return matches;
    },
    addEventListener: (_type: string, fn: (event: MediaQueryListEvent) => void) => {
      listeners.add(fn);
    },
    removeEventListener: (_type: string, fn: (event: MediaQueryListEvent) => void) => {
      listeners.delete(fn);
    },
    media: NARROW_QUERY,
  };
  return {
    win: {
      matchMedia: (media: string) => {
        expect(media).toBe(NARROW_QUERY);
        return query as unknown as MediaQueryList;
      },
    },
    set(next: boolean) {
      matches = next;
      for (const fn of listeners) fn({ matches: next } as MediaQueryListEvent);
    },
    listeners,
  };
}

describe("the narrow query", () => {
  it("is the one theme.css's variant uses", () => {
    expect(NARROW_QUERY).toBe("(max-width: 599px)");
  });

  it("is read from matchMedia, and followed until the unsubscribe", () => {
    const fake = fakeWindow(false);
    expect(isNarrow(fake.win)).toBe(false);
    const heard: boolean[] = [];
    const stop = onNarrowChange(fake.win, (narrow) => heard.push(narrow));
    fake.set(true);
    expect(isNarrow(fake.win)).toBe(true);
    stop();
    fake.set(false);
    expect(heard).toEqual([true]);
    expect(fake.listeners.size).toBe(0);
  });
});
