import { describe, expect, it } from "vitest";

import type { Settings } from "../rpc/gen/api";
import { textScale, textSize, zoomStyle } from "./textSize";

const settings = (size: unknown) => ({ textSize: size }) as unknown as Settings;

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
    // The same text internal/desktop/mail's ZoomStyle writes.
    expect(zoomStyle(1.15)).toBe("@layer text-size{@media screen{:root{zoom:1.15!important}}}");
    expect(zoomStyle(0.9)).toBe("@layer text-size{@media screen{:root{zoom:0.9!important}}}");
    expect(zoomStyle(1)).toBe("");
    expect(zoomStyle(0)).toBe("");
    expect(zoomStyle(Number.NaN)).toBe("");
  });
});
