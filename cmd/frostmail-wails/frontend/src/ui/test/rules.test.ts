// The local theme maps the existing tokens; the app owns the Tailwind entry.
import { describe, expect, it } from "vitest";
import { declarations, read, union } from "./css";

const css = ["accents.css", "fonts.css", "theme.css", "tokens.css"];

describe("the sources", () => {
  it("never import Tailwind, as a whole or in part", () => {
    for (const name of css) {
      for (const m of read(name).matchAll(/@import\s+["']([^"']+)["']/g)) {
        expect(m[1]?.startsWith("tailwindcss"), `${name} imports ${m[1]}`).toBe(false);
      }
    }
  });

  it("makes theme.css map only names tokens.css or accents.css define", () => {
    const defined = union(declarations(read("tokens.css")), declarations(read("accents.css")));
    const used = new Set([...read("theme.css").matchAll(/var\(\s*(--[a-z0-9-]+)/g)].map((m) => m[1] ?? ""));
    expect(used.size).toBeGreaterThan(10);
    for (const name of used) {
      expect(defined.has(name), `theme.css uses ${name}, which no token file defines`).toBe(true);
    }
  });
});
