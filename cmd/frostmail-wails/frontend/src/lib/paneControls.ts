import type { KeyboardEvent } from "react";

/** Move from a pane to its controls and back, without adding Tab stops to the pane cycle. */
export function movePaneControl(event: KeyboardEvent<HTMLElement>, selector: string): void {
  if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  if (event.key !== "ArrowRight" && event.key !== "ArrowLeft") return;
  if (!(event.target instanceof HTMLElement)) return;
  const pane = event.currentTarget;
  const controls = [...pane.querySelectorAll<HTMLElement>(selector)].filter(
    (control) => control.getClientRects().length > 0,
  );
  if (controls.length === 0) return;
  const stops = [pane, ...controls];
  const index = stops.indexOf(event.target);
  if (index < 0) return;
  const step = event.key === "ArrowRight" ? 1 : -1;
  // Leave the key to native scrolling until this direction has no room left.
  const overflow = pane.scrollWidth - pane.clientWidth;
  if (overflow > 0 && (step > 0 ? pane.scrollLeft < overflow - 0.5 : pane.scrollLeft > 0)) {
    const { overflowX } = getComputedStyle(pane);
    if (overflowX === "auto" || overflowX === "scroll") return;
  }
  const next = stops[(index + step + stops.length) % stops.length];
  if (!next) return;
  event.preventDefault();
  event.stopPropagation();
  next.focus({ focusVisible: true });
}
