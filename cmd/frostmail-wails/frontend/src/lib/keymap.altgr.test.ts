// A press with AltGr writes a character. Windows sends it as Ctrl+Alt, and
// the map binds Ctrl+Alt with letters and digits and lets them through in a
// text field: without the keymap's check, "@" on a German keyboard
// (AltGr+Q) is safe only because no binding has "@", and a layout whose
// AltGr press gives a bound key runs a command while the user types.
import { describe, expect, it } from "vitest";

import { commandFor, type KeyInput } from "./keymap";

/** press is a key press; altGr is how the event answers getModifierState("AltGraph"). */
function press(key: string, mods: Partial<KeyInput>, altGr: boolean | null): KeyInput {
  const input: KeyInput = { key, ctrlKey: false, altKey: false, shiftKey: false, metaKey: false, ...mods };
  if (altGr !== null) input.getModifierState = (name) => name === "AltGraph" && altGr;
  return input;
}

const CTRL_ALT = { ctrlKey: true, altKey: true };

describe("a press with AltGr", () => {
  it("is not a Ctrl+Alt binding, in a text field and outside one", () => {
    for (const field of [false, true]) {
      for (const key of ["1", "2", "3", "a", "f", "s", "u", "0", "b"]) {
        expect(commandFor(press(key, CTRL_ALT, true), field), `${key}, field ${field}`).toBeNull();
      }
    }
  });

  it("leaves the same press with Ctrl and Alt held a binding", () => {
    // The control: the same input reaches the same code, and AltGr alone differs.
    expect(commandFor(press("a", CTRL_ALT, false), true)).toBe("archive");
    expect(commandFor(press("1", CTRL_ALT, false), true)).toBe("dayView");
    // A press made by hand, as the other tests make it, has no getModifierState.
    expect(commandFor(press("a", CTRL_ALT, null), true)).toBe("archive");
  });

  it("is the press of its key with no Ctrl and no Alt", () => {
    // Linux sends AltGr with neither Ctrl nor Alt; Windows with both. Either
    // way the press is a binding only where the key alone is one.
    expect(commandFor(press("ArrowDown", {}, true), false)).toBe("next");
    expect(commandFor(press("ArrowDown", CTRL_ALT, true), false)).toBe("next");
    expect(commandFor(press("q", CTRL_ALT, true), false)).toBeNull();
    expect(commandFor(press("@", CTRL_ALT, true), true)).toBeNull();
  });
});
