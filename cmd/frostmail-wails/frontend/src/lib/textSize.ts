// The desktop app's text size (docs/specs/ui.md, Tokens; P-957): the user's
// choice in Settings, kept by maild as settings.textSize. The message
// list's rows and the reader's page draw at the scale.
import type { ReadingFont, Settings, TextSize } from "../rpc/gen/api";

/** TEXT_SIZES are the choices, in the row's order, with the scale each draws at. */
export const TEXT_SIZES: readonly { value: TextSize; label: string; scale: number }[] = [
  { value: "smaller", label: "Smaller", scale: 0.9 },
  { value: "default", label: "Default", scale: 1 },
  { value: "larger", label: "Larger", scale: 1.15 },
  { value: "largest", label: "Largest", scale: 1.3 },
];

/** READING_FONTS are the reading choices, in Settings' row order. */
export const READING_FONTS: readonly { value: ReadingFont; label: string }[] = [
  { value: "default", label: "Default" },
  { value: "system", label: "System" },
  { value: "serif", label: "Serif" },
];

/** readingFont is the user's choice, or Default for an older daemon or unknown choice. */
export function readingFont(settings: Settings | null | undefined): ReadingFont {
  const choice = settings?.readingFont;
  return READING_FONTS.some((font) => font.value === choice) && choice !== undefined ? choice : "default";
}

/** readingFontFamily is the CSS family for mail text; Default preserves today's Inter stack exactly. */
export function readingFontFamily(font: ReadingFont): string {
  if (font === "system") return "system-ui,sans-serif";
  if (font === "serif") return 'Georgia,"Times New Roman",serif';
  return '"Inter Variable",system-ui,sans-serif';
}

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
 * message, !important or not, can undo it.
 */
export function zoomStyle(scale: number): string {
  if (!(scale > 0) || scale === 1) return "";
  return `@layer text-size{@media screen{:root{zoom:${scale}!important}}}`;
}
