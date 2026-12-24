import { readFileSync } from "node:fs";
import { afterEach, describe, expect, it, vi } from "vitest";

import { openLink } from "./ReaderContainer";

// Shared with maild's sanitizer; adapted from frostui v0.4.0's mailtoCases.
const cases: { name: string; input: string; want: string }[] = JSON.parse(
  readFileSync("../../../internal/render/testdata/mailto.json", "utf8"),
);

afterEach(() => {
  vi.restoreAllMocks();
});

describe("mailto links opened by the reader", () => {
  function opener() {
    return vi.spyOn(window, "open").mockReturnValue(null);
  }

  it.each(cases)("$name", ({ input, want }) => {
    const opened = opener();
    openLink(input);
    if (want) {
      expect(opened).toHaveBeenCalledExactlyOnceWith(want, "_blank", "noopener,noreferrer");
    } else {
      expect(opened).not.toHaveBeenCalled();
    }
  });

  it.each([
    " mailto:a@e.test?attach=x",
    "\u0000mailto:a@e.test?attach=x",
    "\u001fmailto:a@e.test?attach=x",
    "mail\nto:a@e.test?attach=x",
    "MAIL\tTO:a@e.test?attach=x",
    "mailto:a@e.test?body=a b",
    "mailto:a@e.test?body=a\u007fb",
  ])("refuses whitespace and controls in %j", (input) => {
    const opened = opener();
    openLink(input);
    expect(opened).not.toHaveBeenCalled();
  });

  it.each(["https://example.test/mail/message/a%40b", "http://example.test/?subject=x&attach=y#fragment"])(
    "leaves %s unchanged",
    (url) => {
      const opened = opener();
      openLink(url);
      expect(opened.mock.calls[0]?.[0]).toBe(url);
    },
  );
});
