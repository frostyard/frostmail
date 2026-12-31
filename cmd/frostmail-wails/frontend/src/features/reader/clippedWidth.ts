// Measure in the existing srcdoc. A scrollWidth deficit alone also finds
// decorative overflow, preheaders and intentional truncation. Look for
// rendered text cut by a clip at the normal page's right content edge.
export function clippedWidth(page: Document, viewport: number, scale: number): number {
  const { body, defaultView: view } = page;
  if (!view || !body || !viewport) return 0;
  const pad = (Number.parseFloat(view.getComputedStyle(body).paddingRight) || 0) * scale;
  const edge = Math.min(viewport, body.getBoundingClientRect().right) - pad;
  const range = page.createRange();
  let width = 0;
  for (const box of page.querySelectorAll("body, body *")) {
    const extra = box.scrollWidth - box.clientWidth;
    if (extra <= 1 || box.clientWidth <= 1 || box.clientHeight <= 1) continue;
    const rect = box.getBoundingClientRect();
    if (rect.right < edge - 1 || rect.right > viewport + 1) continue;
    const css = view.getComputedStyle(box);
    if ((css.overflowX !== "hidden" && css.overflowX !== "clip") || css.textOverflow !== "clip") continue;
    const zoom = box.currentCSSZoom ?? scale;
    const right = rect.left + (box.clientLeft + box.clientWidth) * zoom;
    const text = page.createTreeWalker(box, NodeFilter.SHOW_TEXT);
    for (let node = text.nextNode(); node; node = text.nextNode()) {
      if (
        !node.textContent?.trim() ||
        !node.parentElement?.checkVisibility({ opacityProperty: true, visibilityProperty: true })
      )
        continue;
      range.selectNodeContents(node);
      if (
        [...range.getClientRects()].some((r) => {
          const y = (r.top + r.bottom) / 2;
          if (r.right <= right + 1 || r.top >= rect.bottom || r.bottom <= rect.top) return false;
          if (r.left >= right - 1) {
            if (y >= rect.bottom || y <= rect.top) return false;
            // An entire column may lie past the edge, where hit testing
            // cannot see it. Exclude text already clipped inside the box.
            for (let parent = node.parentElement; parent && parent !== box; parent = parent.parentElement) {
              const style = view.getComputedStyle(parent);
              const bounds = parent.getBoundingClientRect();
              const zoom = parent.currentCSSZoom ?? scale;
              const left = bounds.left + parent.clientLeft * zoom;
              const top = bounds.top + parent.clientTop * zoom;
              if (style.overflowX !== "visible" && (r.right <= left || r.left >= left + parent.clientWidth * zoom))
                return false;
              if (style.overflowY !== "visible" && (y <= top || y >= top + parent.clientHeight * zoom)) return false;
            }
            return true;
          }
          // Inside the edge, the glyph's line must be exposed rather than
          // buried in another clip (for example, an ellipsized table cell).
          return (
            page.elementFromPoint(right - 1, y) === node.parentElement &&
            page.elementFromPoint(right + 1, y) !== node.parentElement
          );
        })
      ) {
        width = Math.max(width, Math.ceil(viewport + extra * zoom));
        break;
      }
    }
  }
  return width;
}
