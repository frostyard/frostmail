// The desktop app's text size (docs/specs/ui.md, Tokens; P-957): the user's
// choice in Settings, kept by maild as settings.textSize. The message
// list's rows and the reader's page draw at the scale; the web build keeps
// its own size.
import type { Settings, TextSize } from "../rpc/gen/api";

/** TEXT_SIZES are the choices, in the row's order, with the scale each draws at. */
export const TEXT_SIZES: readonly { value: TextSize; label: string; scale: number }[] = [
  { value: "smaller", label: "Smaller", scale: 0.9 },
  { value: "default", label: "Default", scale: 1 },
  { value: "larger", label: "Larger", scale: 1.15 },
  { value: "largest", label: "Largest", scale: 1.3 },
];

/** textSize is the user's choice, or Default when there is none or it is one this app does not know. */
export function textSize(settings: Settings | null | undefined): TextSize {
  const choice = settings?.textSize;
  return TEXT_SIZES.some((size) => size.value === choice) && choice !== undefined ? choice : "default";
}

/** textScale is how much larger than usual the text draws: 0.9, 1, 1.15 or 1.3. */
export function textScale(settings: Settings | null | undefined): number {
  const choice = textSize(settings);
  return TEXT_SIZES.find((size) => size.value === choice)?.scale ?? 1;
}

/**
 * zoomStyle is the style that makes a page of the reader draw at scale times
 * its size: nothing at 1, so the page is the one the app always made. The
 * zoom is for the screen; paper keeps its size. It is !important in a
 * cascade layer of its own, which comes before any the message has: a
 * layered important declaration beats an unlayered one, so no style of the
 * message, !important or not, can undo it (internal/desktop/mail,
 * ZoomStyle, writes the same).
 */
export function zoomStyle(scale: number): string {
  if (!(scale > 0) || scale === 1) return "";
  return `@layer text-size{@media screen{:root{zoom:${scale}!important}}}`;
}
