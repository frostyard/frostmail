import { describe, expect, it } from "vitest";

import type { Settings } from "../rpc/gen/api";
import { readingFont, readingFontFamily, textScale, textSize, zoomStyle } from "./textSize";

const settings = (size: unknown) => ({ textSize: size }) as unknown as Settings;

describe("the desktop app's reading font", () => {
  it("defaults to Default and maps the three choices to PlainText CSS families", () => {
    expect(readingFont(null)).toBe("default");
    expect(readingFont(undefined)).toBe("default");
    expect(readingFont({ readingFont: "huge" } as unknown as Settings)).toBe("default");
    expect(readingFont({ readingFont: "system" } as unknown as Settings)).toBe("system");
    expect(readingFont({ readingFont: "serif" } as unknown as Settings)).toBe("serif");
    expect(readingFontFamily("default")).toBe('"Inter Variable",system-ui,sans-serif');
    expect(readingFontFamily("system")).toBe("system-ui,sans-serif");
    expect(readingFontFamily("serif")).toBe('Georgia,"Times New Roman",serif');
  });
});

describe("the desktop app's text size", () => {
  it("draws at 0.9, 1, 1.15 or 1.3 times the usual size", () => {
    expect(textScale(settings("smaller"))).toBe(0.9);
    expect(textScale(settings("default"))).toBe(1);
    expect(textScale(settings("larger"))).toBe(1.15);
    expect(textScale(settings("largest"))).toBe(1.3);
  });

  it("is Default with no choice, no settings, or a choice this app does not know", () => {
    for (const s of [null, undefined, settings(undefined), settings("huge"), settings(2)]) {
      expect(textSize(s)).toBe("default");
      expect(textScale(s)).toBe(1);
    }
  });

  it("zooms the reader's page in a layer of its own, on screen only, and adds nothing at the usual size", () => {
    expect(zoomStyle(1.15)).toBe("@layer text-size{@media screen{:root{zoom:1.15!important}}}");
    expect(zoomStyle(0.9)).toBe("@layer text-size{@media screen{:root{zoom:0.9!important}}}");
    expect(zoomStyle(1)).toBe("");
    expect(zoomStyle(0)).toBe("");
    expect(zoomStyle(Number.NaN)).toBe("");
  });
});
