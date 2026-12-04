// happy-dom answers getModifierState("AltGraph") with the event's altKey,
// so every press with Alt reads as AltGr. A browser answers from the AltGr
// key alone, which no test's press holds unless it says so (lib/keymap.ts
// reads it; plan 0022, Phase 3, row 12).

const held = new WeakSet<Event>();
const PATCHED = Symbol.for("frostmail.testing.altgraph");

/** withAltGraph marks a key event as made with AltGr held. */
export function withAltGraph<E extends KeyboardEvent>(event: E): E {
  held.add(event);
  return event;
}

/** browserAltGraph makes a key event answer for AltGraph as a browser's does. The tests' setup calls it once. */
export function browserAltGraph(): void {
  const proto = KeyboardEvent.prototype as KeyboardEvent & { [PATCHED]?: true };
  if (proto[PATCHED]) return;
  const original = proto.getModifierState;
  proto.getModifierState = function getModifierState(this: KeyboardEvent, key: string): boolean {
    if (String(key).toLowerCase() === "altgraph") return held.has(this);
    return original.call(this, key);
  };
  proto[PATCHED] = true;
}
