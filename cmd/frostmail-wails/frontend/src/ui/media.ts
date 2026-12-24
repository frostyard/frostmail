/** NARROW_QUERY is the media query of a narrow window, and of theme.css's narrow variant. */
export const NARROW_QUERY = "(max-width: 599px)";

/** MediaWindow is the part of a window this module reads: window, or a test's. */
export interface MediaWindow {
  matchMedia(query: string): MediaQueryList;
}

/** isNarrow reports whether the window is narrow now. */
export function isNarrow(win: MediaWindow = globalThis.window): boolean {
  return win.matchMedia(NARROW_QUERY).matches;
}

/** onNarrowChange calls `onChange` when the window becomes narrow or wide; it returns the unsubscribe. */
export function onNarrowChange(win: MediaWindow, onChange: (narrow: boolean) => void): () => void {
  const query = win.matchMedia(NARROW_QUERY);
  const listener = (event: MediaQueryListEvent) => onChange(event.matches);
  query.addEventListener("change", listener);
  return () => query.removeEventListener("change", listener);
}
